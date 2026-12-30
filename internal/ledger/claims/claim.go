package claims

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// Claims: expenses that somebody else is to pay back, followed until the money arrives. Nothing of
// what was received is stored: it is computed on reading, from what the caller sees, so that whoever
// does not read the account of a refund sees the claim still open.

const (
	maxClaimCandidates = 50
	maxClaimLinks      = 50
	// claimLate is the age in days from which an open claim is something to do.
	claimLate = 60
)

// Claim is what is expected back of one expense.
type Claim struct {
	Operation uuid.UUID  `json:"operation_id"`
	Account   uuid.UUID  `json:"account_id"`
	On        terms.Date `json:"on"`
	// Payee is that of the expense; From is who pays back.
	Payee    string     `json:"payee,omitempty"`
	From     *uuid.UUID `json:"from_payee_id,omitempty"`
	FromName string     `json:"from_name,omitempty"`
	// Amount is what was asked, at most the expense as it is now.
	Amount   money.Money `json:"amount"`
	Received money.Money `json:"received"`
	Left     money.Money `json:"left"`
	Closed   bool        `json:"closed"`
	Parts    []ClaimPart `json:"parts"`
}

// Open reports a claim that still waits for money.
func (c Claim) Open() bool { return !c.Closed && c.Left.Amount.Sign() > 0 }

// ClaimPart is what one money entry paid back of one claim.
type ClaimPart struct {
	Operation uuid.UUID   `json:"operation_id"`
	Refund    uuid.UUID   `json:"refund_id"`
	On        terms.Date  `json:"on"`
	Amount    money.Money `json:"amount"`
}

// ClaimBook is the claims of what the caller reads; Totals are what is still expected, by currency.
type ClaimBook struct {
	Claims []Claim       `json:"claims"`
	Totals []money.Money `json:"totals"`
}

// OperationClaims is what one operation has to do with claims: its own, those a money entry may be
// linked to, and what was paid.
type OperationClaims struct {
	Claim      *Claim      `json:"claim,omitempty"`
	Candidates []Claim     `json:"candidates"`
	Parts      []ClaimPart `json:"parts"`
}

// ClaimInput asks for Amount of an expense; From, a payee name, is optional.
type ClaimInput struct {
	Amount money.Money `json:"amount"`
	From   string      `json:"from"`
}

// ClaimLink is the amount of a money entry that goes to the claim of one expense.
type ClaimLink struct {
	Operation uuid.UUID   `json:"operation_id"`
	Amount    money.Money `json:"amount"`
}

// paidPart is a part as stored, with what its money entry is now.
type paidPart struct {
	ClaimPart
	entry money.Money
}

// Smaller is the smaller of two amounts in one currency.
func Smaller(a, b money.Money) money.Money {
	if a.Amount.Cmp(&b.Amount) <= 0 {
		return a
	}
	return b
}

// settle gives each claim its parts, in the order given, never more than the claim asks or than the
// money entry is now: what was linked before a correction, or out of the sight of who linked, stops there.
func settle(claims []Claim, parts []paidPart) error {
	at := map[uuid.UUID]int{}
	for i, c := range claims {
		at[c.Operation] = i
	}
	free := map[uuid.UUID]money.Money{}
	for _, p := range parts {
		i, ok := at[p.Operation]
		if !ok || p.Amount.Currency != claims[i].Amount.Currency {
			continue
		}
		c := &claims[i]
		rest, ok := free[p.Refund]
		if !ok {
			rest = p.entry
		}
		left, err := c.Amount.Add(c.Received.Neg())
		if err != nil {
			return err
		}
		p.Amount = Smaller(p.Amount, Smaller(rest, left))
		if p.Amount.Amount.Sign() <= 0 {
			continue
		}
		if free[p.Refund], err = rest.Add(p.Amount.Neg()); err != nil {
			return err
		}
		if c.Received, err = c.Received.Add(p.Amount); err != nil {
			return err
		}
		c.Parts = append(c.Parts, p.ClaimPart)
	}
	for i := range claims {
		left, err := claims[i].Amount.Add(claims[i].Received.Neg())
		if err != nil {
			return err
		}
		claims[i].Left = left
	}
	return nil
}

// NoTransfer is the SQL condition, beginning with AND, that the operation alias is not a side of a transfer;
// alias goes into the SQL as is, so it is never from input.
func NoTransfer(alias string) string {
	return " AND NOT EXISTS (SELECT FROM split x WHERE x.space_id = " + alias + ".space_id AND x.operation_id = " +
		alias + ".id AND x.kind = 'transfer')"
}

// ClaimsTx is the one reading of what is expected: the claims of the expenses that the caller reads, oldest
// first, with the parts of the money entries that they read too. The entry without, if any, is left out, as if
// it had paid nothing. It filters by what the caller reads itself.
func (s *Service) ClaimsTx(ctx context.Context, tx pgx.Tx, without uuid.UUID) (out []Claim, err error) {
	rows, err := tx.Query(ctx, `SELECT o.id, o.account_id, o.op_date::text, coalesce(e.name, ''), t.id, coalesce(t.name, ''),
		o.currency, least(c.amount, -o.amount)::text, c.closed_at IS NOT NULL
		FROM claim c
		JOIN operation o ON o.space_id = c.space_id AND o.id = c.operation_id AND o.account_id = c.account_id
		LEFT JOIN payee e ON e.space_id = o.space_id AND e.id = o.payee_id
		LEFT JOIN payee f ON f.space_id = c.space_id AND f.id = c.from_payee_id
		LEFT JOIN payee t ON t.space_id = f.space_id AND t.id = coalesce(f.merged_into, f.id)
		WHERE c.space_id = `+base.CurSpace+` AND o.state = 'posted' AND o.amount < 0`+NoTransfer("o")+s.db.Readable("o")+`
		ORDER BY o.op_date, o.id`)
	if err != nil {
		return nil, err
	}
	var c Claim
	var amount, currency string
	out = []Claim{}
	if _, err := pgx.ForEachRow(rows, []any{&c.Operation, &c.Account, &c.On, &c.Payee, &c.From, &c.FromName, &currency,
		&amount, &c.Closed}, func() (err error) {
		if c.Amount, err = money.Parse(amount, currency); err != nil {
			return err
		}
		if c.Received, err = money.Parse("0", currency); err != nil {
			return err
		}
		c.Parts = []ClaimPart{}
		out = append(out, c)
		return nil
	}); err != nil {
		return nil, err
	}
	rows, err = tx.Query(ctx, `SELECT p.operation_id, p.refund_id, r.op_date::text, r.currency, p.amount::text, r.amount::text
		FROM claim_part p
		JOIN operation r ON r.space_id = p.space_id AND r.id = p.refund_id AND r.account_id = p.refund_account_id
		WHERE p.space_id = `+base.CurSpace+` AND p.refund_id <> $1 AND r.state = 'posted' AND r.amount > 0`+
		NoTransfer("r")+s.db.Readable("r")+s.db.Readable("p")+`
		ORDER BY p.operation_id, r.op_date, r.id`, without)
	if err != nil {
		return nil, err
	}
	var parts []paidPart
	var p paidPart
	var entry string
	if _, err := pgx.ForEachRow(rows, []any{&p.Operation, &p.Refund, &p.On, &currency, &amount, &entry}, func() (err error) {
		if p.Amount, err = money.Parse(amount, currency); err != nil {
			return err
		}
		if p.entry, err = money.Parse(entry, currency); err != nil {
			return err
		}
		parts = append(parts, p)
		return nil
	}); err != nil {
		return nil, err
	}
	return out, settle(out, parts)
}

// Claims lists what is still expected; all adds what is closed or paid. Totals are of the open ones.
func (s *Service) Claims(ctx context.Context, who store.Who, all bool) (out ClaimBook, err error) {
	out = ClaimBook{Claims: []Claim{}, Totals: []money.Money{}}
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		list, err := s.ClaimsTx(ctx, tx, uuid.Nil())
		if err != nil {
			return err
		}
		totals := map[string]money.Money{}
		for _, c := range list {
			if c.Open() {
				sum, ok := totals[c.Left.Currency]
				if !ok {
					sum = c.Left
				} else if sum, err = sum.Add(c.Left); err != nil {
					return err
				}
				totals[c.Left.Currency] = sum
			}
			if all || c.Open() {
				out.Claims = append(out.Claims, c)
			}
		}
		for _, m := range totals {
			out.Totals = append(out.Totals, m)
		}
		slices.SortFunc(out.Totals, func(a, b money.Money) int { return cmp.Compare(a.Currency, b.Currency) })
		return nil
	})
	return out, err
}

func expense(o *entries.Operation) bool {
	return o.State == "posted" && o.Amount.Amount.Sign() < 0 && o.TransferLine() == nil
}

func moneyEntry(o *entries.Operation) bool {
	return o.State == "posted" && o.Amount.Amount.Sign() > 0 && o.TransferLine() == nil
}

// mayChange says of which accounts the caller may change the operations.
func (s *Service) mayChange(ctx context.Context, tx pgx.Tx) (func(uuid.UUID) bool, error) {
	if s.db.SkipAccessChecks() {
		return func(uuid.UUID) bool { return true }, nil
	}
	rows, err := tx.Query(ctx, "SELECT account_id FROM account_access WHERE space_id = "+base.CurSpace+
		" AND user_id = "+base.CurUser+" AND level >= $1", terms.LevelEdit)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	return func(id uuid.UUID) bool { return slices.Contains(ids, id) }, err
}

// OperationClaims reads the claim of an expense, or for a money entry what it paid and what it could:
// the open claims in its currency that the caller may change, those of the same payee first, then the oldest.
func (s *Service) OperationClaims(ctx context.Context, who store.Who, id uuid.UUID) (out OperationClaims, err error) {
	out = OperationClaims{Candidates: []Claim{}, Parts: []ClaimPart{}}
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		o, err := s.entries.VisibleTx(ctx, tx, id, terms.LevelRead)
		if err != nil {
			return err
		}
		list, err := s.ClaimsTx(ctx, tx, uuid.Nil())
		if err != nil {
			return err
		}
		linked := map[uuid.UUID]bool{}
		for _, c := range list {
			if c.Operation == id {
				out.Claim, out.Parts = &c, c.Parts
			}
			for _, p := range c.Parts {
				if p.Refund == id {
					linked[c.Operation] = true
					out.Parts = append(out.Parts, p)
				}
			}
		}
		if !moneyEntry(o) {
			return nil
		}
		// What is left is told without this entry, which its new links replace.
		others, err := s.ClaimsTx(ctx, tx, id)
		if err != nil {
			return err
		}
		mine, err := s.mayChange(ctx, tx)
		if err != nil {
			return err
		}
		for _, c := range others {
			if c.Amount.Currency == o.Amount.Currency && mine(c.Account) && (c.Open() || linked[c.Operation]) {
				out.Candidates = append(out.Candidates, c)
			}
		}
		// The linked ones first, so that the limit never drops one.
		rank := func(c Claim) int {
			switch {
			case linked[c.Operation]:
				return 0
			case o.Payee != "" && (strings.EqualFold(c.FromName, o.Payee) || strings.EqualFold(c.Payee, o.Payee)):
				return 1
			}
			return 2
		}
		slices.SortStableFunc(out.Candidates, func(a, b Claim) int { return cmp.Compare(rank(a), rank(b)) })
		out.Candidates = out.Candidates[:min(len(out.Candidates), maxClaimCandidates)]
		return nil
	})
	return out, err
}

// SetClaim asks for an expense to be paid back, or changes what is asked, for who may edit
// the expense.
func (s *Service) SetClaim(ctx context.Context, who store.Who, id uuid.UUID, in ClaimInput) error {
	from, err := names.CleanPayee(in.From)
	if err != nil {
		return err
	}
	return s.db.Write(ctx, who, func(tx pgx.Tx, _ int64) error {
		o, err := s.entries.VisibleTx(ctx, tx, id, terms.LevelEdit)
		if err != nil {
			return err
		}
		switch {
		case !expense(o):
			return base.Conflict("invalid_state")
		case in.Amount.Currency != o.Amount.Currency:
			return &terms.ErrRule{Code: "currency_mismatch"}
		}
		if spent := o.Amount.Neg(); in.Amount.Amount.Sign() <= 0 || in.Amount.Amount.Cmp(&spent.Amount) > 0 {
			return base.Invalid("amount")
		}
		payee, _, err := names.ResolvePayeeTx(ctx, tx, from)
		if err != nil {
			return err
		}
		return base.One(ctx, tx, `INSERT INTO claim (space_id, operation_id, account_id, amount, from_payee_id)
			VALUES (`+base.CurSpace+`, $1, $2, $3::text::numeric, $4)
			ON CONFLICT (space_id, operation_id) DO UPDATE SET amount = excluded.amount, from_payee_id = excluded.from_payee_id`,
			id, o.Account, in.Amount.String(), payee)
	})
}

// changeClaim runs sql, whose $1 is the expense, on the claim of an operation that the caller may edit.
func (s *Service) changeClaim(ctx context.Context, who store.Who, id uuid.UUID, sql string, args ...any) error {
	return s.db.Write(ctx, who, func(tx pgx.Tx, _ int64) error {
		if _, err := s.entries.VisibleTx(ctx, tx, id, terms.LevelEdit); err != nil {
			return err
		}
		return base.One(ctx, tx, sql, append([]any{id}, args...)...)
	})
}

// DeleteClaim stops expecting anything. Its parts stay unread, for the claim asked again. It is for who may
// edit the expense.
func (s *Service) DeleteClaim(ctx context.Context, who store.Who, id uuid.UUID) error {
	return s.changeClaim(ctx, who, id, "DELETE FROM claim WHERE space_id = "+base.CurSpace+" AND operation_id = $1")
}

// CloseClaim says that the rest will not come, or takes that back, for who may edit the expense.
func (s *Service) CloseClaim(ctx context.Context, who store.Who, id uuid.UUID, closed bool) error {
	return s.changeClaim(ctx, who, id, "UPDATE claim SET closed_at = CASE WHEN $2 THEN coalesce(closed_at, now()) END"+
		" WHERE space_id = "+base.CurSpace+" AND operation_id = $1", closed)
}

// SetRefund replaces what a money entry pays back. The sums are those of what the caller sees: a refusal
// that counted more would tell that something is there. It is for who may edit the money
// entry and the accounts of the expenses.
func (s *Service) SetRefund(ctx context.Context, who store.Who, id uuid.UUID, links []ClaimLink) error {
	if len(links) > maxClaimLinks {
		return base.Invalid("links")
	}
	return s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		o, err := s.entries.VisibleTx(ctx, tx, id, terms.LevelEdit)
		if err != nil {
			return err
		}
		if !moneyEntry(o) {
			return base.Conflict("invalid_state")
		}
		list, err := s.ClaimsTx(ctx, tx, id)
		if err != nil {
			return err
		}
		claimed := map[uuid.UUID]Claim{}
		for _, c := range list {
			claimed[c.Operation] = c
		}
		total := money.Money{Currency: o.Amount.Currency}
		var expenses []uuid.UUID
		for _, l := range links {
			c, ok := claimed[l.Operation]
			if !ok {
				return terms.ErrNotFound
			}
			if err := s.db.Require(ctx, tx, c.Account, terms.LevelEdit); err != nil {
				return err
			}
			switch {
			case slices.Contains(expenses, l.Operation):
				return base.Invalid("links")
			case l.Amount.Currency != o.Amount.Currency || c.Amount.Currency != o.Amount.Currency:
				return &terms.ErrRule{Code: "currency_mismatch"}
			case l.Amount.Amount.Sign() <= 0:
				return base.Invalid("amount")
			case l.Amount.Amount.Cmp(&c.Left.Amount) > 0:
				return &terms.ErrRule{Code: "claim_over_left"}
			}
			expenses = append(expenses, l.Operation)
			if total, err = total.Add(l.Amount); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, "DELETE FROM claim_part WHERE space_id = "+base.CurSpace+" AND refund_id = $1", id); err != nil {
			return err
		}
		// What stays is seen but not the caller's to change: it counts.
		var kept string
		if err := tx.QueryRow(ctx, `SELECT coalesce(sum(p.amount), 0)::text FROM claim_part p
			JOIN claim c ON c.space_id = p.space_id AND c.operation_id = p.operation_id
			WHERE p.space_id = `+base.CurSpace+" AND p.refund_id = $1"+s.db.Readable("p"), id).Scan(&kept); err != nil {
			return err
		}
		stays, err := money.Parse(kept, o.Amount.Currency)
		if err != nil {
			return err
		}
		if total, err = total.Add(stays); err != nil {
			return err
		}
		if total.Amount.Cmp(&o.Amount.Amount) > 0 {
			return &terms.ErrRule{Code: "claim_over_refund"}
		}
		for _, l := range links {
			if err := base.One(ctx, tx, `INSERT INTO claim_part (space_id, operation_id, account_id, refund_id, refund_account_id, amount)
				VALUES (`+base.CurSpace+`, $1, $2, $3, $4, $5::text::numeric)`,
				l.Operation, claimed[l.Operation].Account, id, o.Account, l.Amount.String()); err != nil {
				return err
			}
		}
		return s.fileRefund(ctx, tx, seq, o, expenses)
	})
}

// fileRefund gives a money entry without category that of the expenses it pays back, as a refund of it,
// when they have only one. A validated operation keeps what it has.
func (s *Service) fileRefund(ctx context.Context, tx pgx.Tx, seq int64, o *entries.Operation, expenses []uuid.UUID) error {
	if len(expenses) == 0 || o.StatementID != nil || o.Trade != nil ||
		len(o.Splits) != 1 || o.Splits[0].Kind != "category" || o.Splits[0].Category != nil {
		return nil
	}
	rows, err := tx.Query(ctx, "SELECT DISTINCT category_id FROM split WHERE space_id = "+base.CurSpace+
		" AND kind = 'category' AND operation_id = ANY($1)", expenses)
	if err != nil {
		return err
	}
	found, err := pgx.CollectRows(rows, pgx.RowTo[*uuid.UUID])
	if err != nil || len(found) != 1 || found[0] == nil {
		return err
	}
	c, err := names.CategoryTx(ctx, tx, *found[0])
	if err != nil {
		return err
	}
	next := *o
	next.Version++
	next.Splits = slices.Clone(o.Splits)
	next.Splits[0].Category, next.Splits[0].Refund = found[0], c.Sense == "expense"
	return s.entries.ApplyTx(ctx, tx, seq, "update", o, &next, 0)
}

// LateTx are the open claims of the accounts ids that have waited long, among those that the caller
// reads. It asks for no level: the caller chooses the accounts.
func (s *Service) LateTx(ctx context.Context, tx pgx.Tx, ids []uuid.UUID, today terms.Date) ([]Claim, error) {
	list, err := s.ClaimsTx(ctx, tx, uuid.Nil())
	if err != nil {
		return nil, err
	}
	since := base.AddDays(today, -claimLate)
	return slices.DeleteFunc(list, func(c Claim) bool {
		return !c.Open() || c.On >= since || !slices.Contains(ids, c.Account)
	}), nil
}
