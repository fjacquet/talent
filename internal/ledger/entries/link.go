package entries

import (
	"context"
	"errors"
	"slices"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/fjacquet/talent/statement"
	"github.com/jackc/pgx/v5"
)

// Linking bank lines and operations by hand (allocations.md). A bank line never changes; its links and
// the operations do, and every change of a link writes its operation, with a new version, so that
// « Défaire » sees what changed since.

// OpenLine is a bank line that is not fully linked.
type OpenLine struct {
	ID      uuid.UUID   `json:"id"`
	Account uuid.UUID   `json:"account_id"`
	Date    terms.Date  `json:"date"`
	Amount  money.Money `json:"amount"`
	// Left is what no operation accounts for yet.
	Left money.Money `json:"left"`
	Text string      `json:"text"`
	// Payee is a name to start an operation from.
	Payee string `json:"payee,omitempty"`

	operatedOn, bookedOn, valueOn string
}

// Candidate is an operation that a line may be linked to; Left is what no line accounts for yet.
type Candidate struct {
	Operation Operation   `json:"operation"`
	Left      money.Money `json:"left"`
}

// LineView is one open line with the operations that may take it, the closest in date first.
type LineView struct {
	Line       OpenLine    `json:"line"`
	Candidates []Candidate `json:"candidates"`
}

// Correction changes an operation as it is linked: a bank never disagrees in silence.
type Correction struct {
	Amount money.Money  `json:"amount"`
	Splits []SplitInput `json:"splits"` // may be absent with a single line, which follows
}

// LineLink puts Amount of a line on an operation.
type LineLink struct {
	Operation uuid.UUID   `json:"id"`
	Version   int         `json:"version"`
	Amount    money.Money `json:"amount"`
	Correct   *Correction `json:"correct,omitempty"`
}

// MatchResult is what linking left.
type MatchResult struct {
	Left       money.Money `json:"left"`
	Operations []Operation `json:"operations"`
}

// FromLineInput makes an operation from what is left of a line.
type FromLineInput struct {
	Category *uuid.UUID `json:"category_id"`
	Payee    string     `json:"payee"`
	Note     string     `json:"note"`
}

const selectLines = `SELECT b.id, b.account_id, coalesce(b.booked_on, b.operated_on, b.value_on)::text, b.amount::text,
	(b.amount - coalesce((SELECT sum(x.amount) FROM allocation x WHERE x.space_id = b.space_id AND x.line_id = b.id), 0))::text,
	b.currency, b.text, coalesce(b.payee, ''), coalesce(b.operated_on::text, ''), coalesce(b.booked_on::text, ''),
	coalesce(b.value_on::text, '')
	FROM bank_line b WHERE b.space_id = ` + base.CurSpace

// OpenOnly keeps the bank lines b that are not used up by the operations linked to them. It filters no
// account: the query must.
const OpenOnly = ` AND b.amount <> coalesce((SELECT sum(x.amount) FROM allocation x
	WHERE x.space_id = b.space_id AND x.line_id = b.id), 0)`

func scanLine(row pgx.CollectableRow) (l OpenLine, err error) {
	var amount, left, currency, payee string
	if err := row.Scan(&l.ID, &l.Account, &l.Date, &amount, &left, &currency, &l.Text, &payee, &l.operatedOn, &l.bookedOn,
		&l.valueOn); err != nil {
		return l, err
	}
	if payee == "" {
		payee = l.Text
	}
	if l.Payee, err = names.CleanPayee(statement.CleanPayee(payee)); err != nil {
		l.Payee = "" // a text too long to be a name
	}
	var err1, err2 error
	l.Amount, err1 = money.Parse(amount, currency)
	l.Left, err2 = money.Parse(left, currency)
	return l, errors.Join(err1, err2)
}

// BankLines are the lines of an account that are not fully linked, oldest first.
func (s *Service) BankLines(ctx context.Context, who store.Who, account uuid.UUID) (list []OpenLine, err error) {
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		if err := s.db.Require(ctx, tx, account, terms.LevelRead); err != nil {
			return err
		}
		// Without the Go check too, an account out of sight is not an account without lines.
		var seen bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM account_private WHERE space_id = "+base.CurSpace+
			" AND account_id = $1)", account).Scan(&seen); err != nil {
			return err
		}
		if !seen {
			return terms.ErrNotFound
		}
		rows, err := tx.Query(ctx, selectLines+" AND b.account_id = $1"+OpenOnly+" ORDER BY 3, b.id", account)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, scanLine)
		return err
	})
	return list, err
}

// line reads one line, open or not, for who has min on its account.
func (s *Service) line(ctx context.Context, tx pgx.Tx, id uuid.UUID, min int) (OpenLine, error) {
	rows, err := tx.Query(ctx, selectLines+" AND b.id = $1", id)
	if err != nil {
		return OpenLine{}, err
	}
	l, err := pgx.CollectExactlyOneRow(rows, scanLine)
	if errors.Is(err, pgx.ErrNoRows) {
		return l, terms.ErrNotFound
	}
	if err != nil {
		return l, err
	}
	return l, s.db.Require(ctx, tx, l.Account, min)
}

// BankLine is one line with what it may be linked to.
func (s *Service) BankLine(ctx context.Context, who store.Who, id uuid.UUID) (out LineView, err error) {
	out.Candidates = []Candidate{}
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		if out.Line, err = s.line(ctx, tx, id, terms.LevelRead); err != nil {
			return err
		}
		// shortcut: the 100 closest in date; add a search when someone does not find theirs there.
		rows, err := tx.Query(ctx, `SELECT o.id, (o.amount - coalesce(x.total, 0))::text FROM operation o
			LEFT JOIN LATERAL (SELECT sum(amount) AS total FROM allocation WHERE space_id = o.space_id AND operation_id = o.id) x ON true
			WHERE o.space_id = `+base.CurSpace+` AND o.account_id = $1 AND o.state <> 'cancelled' AND o.statement_id IS NULL
			AND o.amount <> coalesce(x.total, 0)
			ORDER BY abs(o.book_date - $2::text::date), o.id LIMIT 100`, out.Line.Account, out.Line.Date)
		if err != nil {
			return err
		}
		var ids []uuid.UUID
		var op uuid.UUID
		var text string
		left := map[uuid.UUID]money.Money{}
		if _, err := pgx.ForEachRow(rows, []any{&op, &text}, func() (err error) {
			ids = append(ids, op)
			left[op], err = money.Parse(text, out.Line.Amount.Currency)
			return err
		}); err != nil {
			return err
		}
		ops, err := s.OperationsTx(ctx, tx, ids)
		for _, o := range ops {
			out.Candidates = append(out.Candidates, Candidate{o, left[o.ID]})
		}
		return err
	})
	return out, err
}

// opLink is one allocation of an operation, as the history of links keeps it.
type opLink struct {
	Line   uuid.UUID `json:"line_id"`
	Amount string    `json:"amount"`
	Method string    `json:"method"`
}

// OpLinks is what the history keeps of the links of one operation.
type OpLinks struct {
	Operation uuid.UUID `json:"operation_id"`
	Lines     []opLink  `json:"lines"`
}

// LinksOfTx are the bank lines that an operation is linked to. It does not check rights: the caller must have
// seen the operation.
func LinksOfTx(ctx context.Context, tx pgx.Tx, operation uuid.UUID) ([]opLink, error) {
	rows, err := tx.Query(ctx, "SELECT line_id, amount::text, method FROM allocation WHERE space_id = "+base.CurSpace+
		" AND operation_id = $1 ORDER BY line_id", operation)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[opLink])
}

// UnlinkAllTx removes the bank links of the operations. It does not check rights: the caller must have
// required edit on their accounts. It writes no history: the caller records the `allocation` change, as relink
// and takeBack do.
func UnlinkAllTx(ctx context.Context, tx pgx.Tx, operations []uuid.UUID) error {
	_, err := tx.Exec(ctx, "DELETE FROM allocation WHERE space_id = "+base.CurSpace+" AND operation_id = ANY($1)", operations)
	return err
}

// AddLinksTx links o to the bank lines of links. It does not check rights: the caller must have required edit
// on the account of o. It writes no history: the caller records the `allocation` change, as relink and
// takeBack do.
func AddLinksTx(ctx context.Context, tx pgx.Tx, o *Operation, links []opLink) error {
	for _, l := range links {
		if _, err := tx.Exec(ctx, `INSERT INTO allocation (space_id, line_id, operation_id, account_id, currency, amount, method, author)
			VALUES (`+base.CurSpace+`, $1, $2, $3, $4, $5::text::numeric, $6, `+base.CurUser+`)`,
			l.Line, o.ID, o.Account, o.Amount.Currency, l.Amount, l.Method); err != nil {
			return err
		}
	}
	return nil
}

// relink writes an operation and its links as one: the database keeps the amount of a linked
// operation, so its links leave and come back around the change. cur is nil for a new operation.
func (s *Service) relink(ctx context.Context, tx pgx.Tx, seq int64, action string, cur, next *Operation, links []opLink) error {
	before := []opLink{}
	if cur != nil {
		var err error
		if before, err = LinksOfTx(ctx, tx, cur.ID); err != nil {
			return err
		}
		if err := UnlinkAllTx(ctx, tx, []uuid.UUID{cur.ID}); err != nil {
			return err
		}
	}
	if err := s.ApplyTx(ctx, tx, seq, action, cur, next, 0); err != nil {
		return err
	}
	if err := AddLinksTx(ctx, tx, next, links); err != nil {
		return err
	}
	return base.Record(ctx, tx, seq, base.Change{Object: "allocation", ID: uuid.NewV7(), Account: next.Account, Action: action,
		Before: OpLinks{next.ID, before}, After: OpLinks{next.ID, links}})
}

// TakeBank gives an operation the dates of the bank line it is linked to; day is that of the line.
func TakeBank(next *Operation, operatedOn, bookedOn, valueOn string, day, latest terms.Date) {
	next.State = "posted"
	if bookedOn != "" {
		next.BookedOn = (*terms.Date)(&bookedOn)
	}
	if valueOn != "" {
		next.ValueOn = (*terms.Date)(&valueOn)
	}
	switch {
	case operatedOn != "":
		next.OperatedOn = (*terms.Date)(&operatedOn)
	// A planned day after the bank's own would leave a posted operation in the future.
	case next.OperatedOn != nil && *next.OperatedOn > latest:
		next.OperatedOn = &day
	}
}

// correct changes the amount and the lines of next as c says. The line of a complete transfer stays
// what it is.
func correct(next *Operation, c Correction) error {
	if c.Amount.Currency != next.Amount.Currency {
		return &terms.ErrRule{Code: "currency_mismatch"}
	}
	line := next.TransferLine()
	next.Amount = c.Amount
	switch {
	case c.Splits != nil:
		split, err := lines(c.Splits, true)
		if err != nil {
			return err
		}
		if err := keepTransfer(split, line); err != nil {
			return err
		}
		next.Splits = split
	case len(next.Splits) == 1:
		next.Splits = slices.Clone(next.Splits)
		next.Splits[0].Amount = c.Amount
	default:
		return base.Invalid("splits")
	}
	if line != nil && next.Transfer.State == "complete" {
		if now := next.TransferLine(); now == nil || !base.SameMoney(&now.Amount, &line.Amount) {
			return base.Conflict("transfer_other_side")
		}
	}
	return CheckCurrency(next, c.Amount.Currency)
}

// addedTo is the links of an operation with amount more of a line, and what they add up to.
func addedTo(links []opLink, line uuid.UUID, amount money.Money, currency string) ([]opLink, money.Money, error) {
	total := money.Money{Currency: currency}
	links = slices.Clone(links)
	i := slices.IndexFunc(links, func(x opLink) bool { return x.Line == line })
	if i < 0 {
		links, i = append(links, opLink{Line: line, Amount: "0", Method: "manual"}), len(links)
	}
	for j, x := range links {
		m, err := money.Parse(x.Amount, total.Currency)
		if err != nil {
			return nil, total, err
		}
		if j == i {
			if m, err = m.Add(amount); err != nil {
				return nil, total, &terms.ErrRule{Code: "amount_range"}
			}
			links[j].Amount = m.String()
		}
		if total, err = total.Add(m); err != nil {
			return nil, total, &terms.ErrRule{Code: "amount_range"}
		}
	}
	return links, total, nil
}

// recleared is next cleared once the bank accounts for all of it, and no longer when it stops doing so:
// total is what its links add up to now, added what this linking put on them, was the amount before it.
func recleared(next Operation, was, total, added money.Money, by uuid.UUID, at time.Time) (Operation, error) {
	before, err := Minus(total, added)
	if err != nil {
		return next, err
	}
	switch {
	case base.SameMoney(&total, &next.Amount):
		if next.ClearedBy == nil {
			next.ClearedBy, next.ClearedAt = &by, &at
		}
	case !before.IsZero() && base.SameMoney(&before, &was):
		next.ClearedBy, next.ClearedAt = nil, nil
	}
	return next, nil
}

// Match links a line to operations. What it does not take is left on the line.
func (s *Service) Match(ctx context.Context, who store.Who, id uuid.UUID, in []LineLink) (out MatchResult, err error) {
	if len(in) == 0 || len(in) > MaxSplits {
		return out, base.Invalid("operations")
	}
	seen := map[uuid.UUID]bool{}
	for _, l := range in {
		if seen[l.Operation] || l.Amount.Currency == "" || l.Amount.Amount.IsZero() {
			return out, base.Invalid("operations")
		}
		seen[l.Operation] = true
	}
	err = s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		line, err := s.line(ctx, tx, id, terms.LevelEdit)
		if err != nil {
			return err
		}
		if line.Left.Amount.IsZero() {
			return base.Conflict("line_linked")
		}
		latest, err := s.LatestTx(ctx, tx)
		if err != nil {
			return err
		}
		at := s.db.Now().UTC().Truncate(time.Microsecond)
		for _, l := range in {
			cur, err := s.editable(ctx, tx, l.Operation, l.Version)
			if err != nil {
				return err
			}
			switch {
			case cur.Account != line.Account:
				return terms.ErrNotFound
			case cur.State == "cancelled":
				return base.Conflict("invalid_state")
			case cur.StatementID != nil:
				return base.Conflict("operation_locked")
			case l.Amount.Currency != line.Amount.Currency:
				return &terms.ErrRule{Code: "currency_mismatch"}
			}
			next := *cur
			next.Version++
			if l.Correct != nil {
				if err := correct(&next, *l.Correct); err != nil {
					return err
				}
			}
			TakeBank(&next, line.operatedOn, line.bookedOn, line.valueOn, line.Date, latest)
			links, err := LinksOfTx(ctx, tx, cur.ID)
			if err != nil {
				return err
			}
			links, total, err := addedTo(links, id, l.Amount, next.Amount.Currency)
			if err != nil {
				return err
			}
			if next, err = recleared(next, cur.Amount, total, l.Amount, who.User, at); err != nil {
				return err
			}
			// Both sides of a planned transfer happened, for who may say so of both.
			var other *Operation
			if cur.State == "planned" {
				if other, err = s.PartnerTx(ctx, tx, cur); err != nil {
					return err
				}
			}
			if err := s.relink(ctx, tx, seq, "match", cur, &next, links); err != nil {
				return err
			}
			if other != nil && other.State == "planned" && !seen[other.ID] {
				both := *other
				both.Version++
				both.State = "posted"
				if both.Effective() > latest {
					day := line.Date
					both.OperatedOn = &day
				}
				if err := s.ApplyTx(ctx, tx, seq, "match", other, &both, 0); err != nil {
					return err
				}
			}
			out.Operations = append(out.Operations, next)
		}
		after, err := s.line(ctx, tx, id, terms.LevelEdit)
		if err != nil {
			return err
		}
		out.Left = after.Left
		ops := make([]*Operation, len(out.Operations))
		for i := range out.Operations {
			ops[i] = &out.Operations[i]
		}
		return s.DecorateTx(ctx, tx, ops...)
	})
	return out, base.OtherSide(err)
}

// OperationFromLine enters what is left of a line as an operation linked to it.
func (s *Service) OperationFromLine(ctx context.Context, who store.Who, id uuid.UUID, in FromLineInput) (out Operation, err error) {
	payee, err := names.CleanPayee(in.Payee)
	if err != nil {
		return out, err
	}
	if err := accounts.CheckNote(in.Note); err != nil {
		return out, err
	}
	err = s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		line, err := s.line(ctx, tx, id, terms.LevelEdit)
		if err != nil {
			return err
		}
		if line.Left.Amount.IsZero() {
			return base.Conflict("line_linked")
		}
		at := s.db.Now().UTC().Truncate(time.Microsecond)
		o := Operation{ID: uuid.NewV7(), Account: line.Account, Amount: line.Left, Note: in.Note, State: "posted",
			CreatedBy: who.User, ClearedBy: &who.User, ClearedAt: &at, Version: 1}
		TakeBank(&o, line.operatedOn, line.bookedOn, line.valueOn, line.Date, "")
		if o.OperatedOn == nil && o.BookedOn == nil {
			o.BookedOn = o.ValueOn
		}
		split := Split{ID: uuid.NewV7(), Kind: "category", Category: in.Category, Amount: line.Left}
		if in.Category != nil {
			c, err := names.CategoryTx(ctx, tx, *in.Category)
			if errors.Is(err, terms.ErrNotFound) {
				return base.Invalid("category_id")
			}
			if err != nil {
				return err
			}
			split.Refund = c.Sense == "expense" && line.Left.Amount.Sign() > 0
		}
		o.Splits = []Split{split}
		if o.PayeeID, o.Payee, err = names.ResolvePayeeTx(ctx, tx, payee); err != nil {
			return err
		}
		if err := s.relink(ctx, tx, seq, "create", nil, &o, []opLink{{id, line.Left.String(), "manual"}}); err != nil {
			return err
		}
		out = o
		return s.DecorateTx(ctx, tx, &out)
	})
	return out, err
}

// Detach takes every bank line off an operation, which is an ordinary entry again.
func (s *Service) Detach(ctx context.Context, who store.Who, id uuid.UUID, version int) (out Operation, err error) {
	err = s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		cur, err := s.editable(ctx, tx, id, version)
		if err != nil {
			return err
		}
		if cur.StatementID != nil {
			return base.Conflict("operation_locked")
		}
		links, err := LinksOfTx(ctx, tx, id)
		if err != nil {
			return err
		}
		if len(links) == 0 {
			return base.Conflict("invalid_state")
		}
		next := *cur
		next.Version++
		next.ClearedBy, next.ClearedAt = nil, nil
		if err := s.relink(ctx, tx, seq, "detach", cur, &next, []opLink{}); err != nil {
			return err
		}
		out = next
		return s.DecorateTx(ctx, tx, &out)
	})
	return out, err
}

// SplitOperation puts the lines move of an operation on a new one, so that the lines of two
// statements are on two operations. Their sum is unchanged, and so is every balance.
func (s *Service) SplitOperation(ctx context.Context, who store.Who, id uuid.UUID, version int, move []uuid.UUID) (out []Operation, err error) {
	err = s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		cur, err := s.editable(ctx, tx, id, version)
		if err != nil {
			return err
		}
		switch {
		case cur.StatementID != nil:
			return base.Conflict("operation_locked")
		// A complete transfer has one amount on the other account too.
		case cur.TransferLine() != nil && cur.Transfer.State == "complete":
			return base.Conflict("split_transfer")
		}
		links, err := LinksOfTx(ctx, tx, id)
		if err != nil {
			return err
		}
		kept, moved, part, linked, err := shareLinks(links, move, cur.Amount.Currency)
		if err != nil {
			return err
		}
		rest, err := cur.Amount.Add(part.Neg())
		if err != nil {
			return &terms.ErrRule{Code: "amount_range"}
		}
		if len(moved) != len(move) || part.Amount.IsZero() || rest.Amount.IsZero() {
			return base.Invalid("line_ids")
		}
		at := s.db.Now().UTC().Truncate(time.Microsecond)
		old := *cur
		old.Version++
		old.Amount, old.Original = rest, nil
		fresh := old
		fresh.ID, fresh.Amount, fresh.Version, fresh.CreatedBy = uuid.NewV7(), part, 1, who.User
		if old.Splits, fresh.Splits, err = divide(cur.Splits, part); err != nil {
			return err
		}
		keptTotal, err := linked.Add(part.Neg())
		if err != nil {
			return &terms.ErrRule{Code: "amount_range"}
		}
		for _, x := range []struct {
			o     *Operation
			links []opLink
			total money.Money
		}{{&old, kept, keptTotal}, {&fresh, moved, part}} {
			if len(x.links) > 0 {
				if err := bankDates(ctx, tx, x.o, x.links); err != nil {
					return err
				}
			}
			x.o.ClearedBy, x.o.ClearedAt = nil, nil
			if base.SameMoney(&x.total, &x.o.Amount) {
				x.o.ClearedBy, x.o.ClearedAt = &who.User, &at
			}
		}
		if err := s.relink(ctx, tx, seq, "split", cur, &old, append([]opLink{}, kept...)); err != nil {
			return err
		}
		if err := s.relink(ctx, tx, seq, "split", nil, &fresh, moved); err != nil {
			return err
		}
		out = []Operation{old, fresh}
		return s.DecorateTx(ctx, tx, &out[0], &out[1])
	})
	return out, err
}

// shareLinks parts the links of an operation between those that stay and those on the lines move; part
// is the amount of the latter, linked that of all of them.
func shareLinks(links []opLink, move []uuid.UUID, currency string) (kept, moved []opLink, part, linked money.Money, err error) {
	zero := money.Money{Currency: currency}
	part, linked = zero, zero
	for _, l := range links {
		m, err := money.Parse(l.Amount, zero.Currency)
		if err != nil {
			return nil, nil, part, linked, err
		}
		if linked, err = linked.Add(m); err != nil {
			return nil, nil, part, linked, &terms.ErrRule{Code: "amount_range"}
		}
		if slices.Contains(move, l.Line) {
			moved = append(moved, l)
			if part, err = part.Add(m); err != nil {
				return nil, nil, part, linked, &terms.ErrRule{Code: "amount_range"}
			}
		} else {
			kept = append(kept, l)
		}
	}
	return kept, moved, part, linked, nil
}

// bankDates gives an operation the latest dates of its lines.
func bankDates(ctx context.Context, tx pgx.Tx, o *Operation, links []opLink) error {
	ids := make([]uuid.UUID, len(links))
	for i, l := range links {
		ids[i] = l.Line
	}
	var operated, booked, value *terms.Date
	if err := tx.QueryRow(ctx, `SELECT max(operated_on)::text, max(booked_on)::text, max(value_on)::text FROM bank_line
		WHERE space_id = `+base.CurSpace+` AND id = ANY($1)`, ids).Scan(&operated, &booked, &value); err != nil {
		return err
	}
	for _, d := range []struct{ to, from **terms.Date }{{&o.OperatedOn, &operated}, {&o.BookedOn, &booked}, {&o.ValueOn, &value}} {
		if *d.from != nil {
			*d.to = *d.from
		}
	}
	return nil
}

// divide takes part out of the lines, from the last one back, among those of its sign.
func divide(splits []Split, part money.Money) (kept, moved []Split, err error) {
	left := part
	kept = slices.Clone(splits)
	for i := len(kept) - 1; i >= 0 && !left.Amount.IsZero(); i-- {
		l := kept[i]
		if l.Amount.Amount.Sign() != part.Amount.Sign() {
			continue
		}
		take := l.Amount
		if a, b := size(l.Amount), size(left); a.Amount.Cmp(&b.Amount) > 0 {
			take = left
		}
		m := l
		m.ID, m.Amount = uuid.NewV7(), take
		// Each part is its own transfer, as after breaking a link.
		if m.Transfer != nil {
			fresh := uuid.NewV7()
			m.Transfer = &fresh
		}
		moved = append(moved, m)
		if kept[i].Amount, err = l.Amount.Add(take.Neg()); err != nil {
			return nil, nil, &terms.ErrRule{Code: "amount_range"}
		}
		if left, err = left.Add(take.Neg()); err != nil {
			return nil, nil, &terms.ErrRule{Code: "amount_range"}
		}
	}
	// The sum of the lines of that sign is at least the amount, and part is less than it.
	if !left.Amount.IsZero() {
		return nil, nil, base.Invalid("line_ids")
	}
	kept = slices.DeleteFunc(kept, func(l Split) bool { return l.Amount.Amount.IsZero() })
	slices.Reverse(moved)
	return kept, moved, nil
}

func size(m money.Money) money.Money {
	if m.Amount.Sign() < 0 {
		return m.Neg()
	}
	return m
}
