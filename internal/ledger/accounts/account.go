package accounts

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
	"uuid"

	"github.com/cockroachdb/apd/v3"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var accountTypes = []string{"current", "savings", "cash", "card", "asset", "invest", "loan"}

// AccountInput creates an account.
type AccountInput struct {
	// ID is chosen by the browser, which may not know that a first sending arrived; absent, made here.
	ID             uuid.UUID   `json:"id"`
	Name           string      `json:"name"`
	Type           string      `json:"type"`
	Currency       string      `json:"currency"`
	IBAN           string      `json:"iban"`
	Note           string      `json:"note"`
	OpeningBalance money.Money `json:"opening_balance"`
	OpeningDate    string      `json:"opening_date"`
	// Pension marks a pension account: "2", "3a" or none.
	Pension string `json:"pension"`
}

// AccountPatch changes what it names; an empty IBAN, note or pension mark removes it.
type AccountPatch struct {
	Name           *string      `json:"name"`
	Type           *string      `json:"type"`
	Currency       *string      `json:"currency"`
	IBAN           *string      `json:"iban"`
	Note           *string      `json:"note"`
	OpeningBalance *money.Money `json:"opening_balance"`
	OpeningDate    *string      `json:"opening_date"`
	Pension        *string      `json:"pension"`
}

// Account is one account as one person sees it. The balance level has neither the cleared balance
// nor anything private. A balance that no amount can hold is left out and said to be out of range.
type Account struct {
	ID             uuid.UUID    `json:"id"`
	Name           string       `json:"name"`
	Type           string       `json:"type"`
	Currency       string       `json:"currency"`
	Closed         bool         `json:"closed"`
	Pension        string       `json:"pension,omitempty"`
	Level          string       `json:"level"`
	Balance        *money.Money `json:"balance,omitempty"`
	ClearedBalance *money.Money `json:"cleared_balance,omitempty"`
	IBANLast4      string       `json:"iban_last4,omitempty"`
	Note           string       `json:"note,omitempty"`
	OpeningBalance *money.Money `json:"opening_balance,omitempty"`
	OpeningDate    string       `json:"opening_date,omitempty"`
	// The arrangement of the caller alone.
	Group    string `json:"group,omitempty"`
	Position int32  `json:"position"`
	Hidden   bool   `json:"hidden"`
	InTotal  bool   `json:"in_total"`
	// Of the balance or of the cleared balance.
	BalanceOutOfRange bool `json:"balance_out_of_range,omitempty"`
	// Minimum is the caller's own floor for the account. Below says it is crossed: "now", or "ahead"
	// by what is planned, which the balance level does not read.
	Minimum  *money.Money `json:"minimum,omitempty"`
	Below    string       `json:"below,omitempty"`
	Logo     *uuid.UUID   `json:"logo,omitempty"`
	LogoSite string       `json:"logo_site,omitempty"`
	// Values are those of the positions of an account of securities, per currency of quotation, beside
	// the money, which is the balance. Unpriced says what they lack.
	Values   []money.Money `json:"values,omitempty"`
	Unpriced []Unpriced    `json:"unpriced,omitempty"`
}

// Accounts is the list of a person, with one total per currency of the open accounts in the total: the
// balances and the values of the positions. What has no price is named in Unpriced, not counted.
// A currency whose total no amount can hold has none and is named in TotalsOutOfRange.
type Accounts struct {
	Accounts         []Account     `json:"accounts"`
	Totals           []money.Money `json:"totals"`
	TotalsOutOfRange []string      `json:"totals_out_of_range,omitempty"`
	Unpriced         []Unpriced    `json:"unpriced,omitempty"`
	// Pension is the sum, per currency, of the open pension accounts left out of the total.
	Pension         []money.Money `json:"pension,omitempty"`
	PensionUnpriced []Unpriced    `json:"pension_unpriced,omitempty"`
}

// InTotal is whether the account a is in the total of the caller, whose view of it is v: what they
// chose, and without a choice every account but the pension ones.
const InTotal = "coalesce(v.in_total, a.pension IS NULL)"

// AccountsTx reads in one query the accounts the caller sees, or only the one of id only.
// The left joins leave row-level security to decide what comes back.
// The caller has nothing to check: the answer holds what they read, and only that.
func (s *Service) AccountsTx(ctx context.Context, tx pgx.Tx, only uuid.UUID) ([]Account, error) {
	rows, err := tx.Query(ctx, `SELECT a.id, a.name, a.type, a.currency, a.closed_at IS NOT NULL,
		coalesce(x.level, 0), balance_today(a.id)::text,
		(p.opening_balance + coalesce(c.total, 0))::text,
		coalesce(p.iban, ''), coalesce(p.note, ''), p.opening_balance::text, coalesce(p.opening_date::text, ''),
		coalesce(v.group_name, ''), coalesce(v.position, 0), coalesce(v.hidden, false), `+InTotal+`, coalesce(a.pension, ''),
		l.id, coalesce(l.site, ''),
		CASE WHEN v.minimum_currency = a.currency THEN v.minimum::text END,
		-- The lowest that the planned operations take the balance, day by day.
		CASE WHEN v.minimum IS NOT NULL THEN (SELECT min(running)::text FROM (
		  SELECT sum(sum(o.amount)) OVER (ORDER BY o.op_date) AS running FROM operation o
		  WHERE o.space_id = a.space_id AND o.account_id = a.id AND o.state = 'planned' GROUP BY o.op_date) days) END
		FROM account a
		LEFT JOIN logo l ON l.space_id = a.space_id AND l.account_id = a.id
		LEFT JOIN account_access x ON x.space_id = a.space_id AND x.account_id = a.id AND x.user_id = `+base.CurUser+`
		LEFT JOIN account_private p ON p.space_id = a.space_id AND p.account_id = a.id
		LEFT JOIN account_view v ON v.space_id = a.space_id AND v.account_id = a.id AND v.user_id = `+base.CurUser+`
		LEFT JOIN (SELECT account_id, sum(amount) AS total FROM operation
		           WHERE space_id = `+base.CurSpace+` AND state = 'posted'
		             AND (cleared_by IS NOT NULL OR statement_id IS NOT NULL)
		           GROUP BY account_id) c ON c.account_id = a.id
		WHERE a.space_id = `+base.CurSpace+` AND ($1::uuid IS NULL OR a.id = $1)
		ORDER BY coalesce(v.position, 0), a.name, a.id`, base.Optional(only))
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (a Account, err error) {
		var level int
		var balance string
		var cleared, opening, minimum, ahead *string
		var iban string
		err = row.Scan(&a.ID, &a.Name, &a.Type, &a.Currency, &a.Closed, &level, &balance, &cleared,
			&iban, &a.Note, &opening, &a.OpeningDate, &a.Group, &a.Position, &a.Hidden, &a.InTotal, &a.Pension,
			&a.Logo, &a.LogoSite, &minimum, &ahead)
		if err != nil {
			return a, err
		}
		a.Level, a.IBANLast4 = terms.LevelNames[level], Last4(iban)
		// The books may add up to more than an amount holds: that figure is left out, not the list.
		for text, dst := range map[*string]**money.Money{&balance: &a.Balance, cleared: &a.ClearedBalance, opening: &a.OpeningBalance} {
			if text == nil {
				continue
			}
			m, err := money.Parse(*text, a.Currency)
			switch {
			case errors.Is(err, money.ErrAmount):
				a.BalanceOutOfRange = true
			case err != nil:
				return a, err
			default:
				*dst = &m
			}
		}
		if !s.db.SkipAccessChecks() && level < terms.LevelRead {
			ahead = nil
		}
		if err := a.floor(minimum, ahead); err != nil {
			return a, err
		}
		// Said again in Go: the balance level gets the balance and nothing else.
		if !s.db.SkipAccessChecks() && level < terms.LevelRead {
			a.ClearedBalance, a.OpeningBalance, a.IBANLast4, a.Note, a.OpeningDate = nil, nil, "", "", ""
		}
		return a, nil
	})
	if err == nil && only != uuid.Nil() && len(list) == 0 {
		err = terms.ErrNotFound
	}
	if err == nil {
		err = s.positions.AddValues(ctx, tx, list)
	}
	return list, err
}

// floor sets the minimum of the account and whether it is crossed. A balance that no amount holds is
// compared with nothing.
func (a *Account) floor(minimum, ahead *string) error {
	if minimum == nil {
		return nil
	}
	m, err := money.Parse(*minimum, a.Currency)
	if err != nil {
		return err
	}
	a.Minimum = &m
	if a.Balance == nil {
		return nil
	}
	if a.Balance.Amount.Cmp(&m.Amount) < 0 {
		a.Below = "now"
		return nil
	}
	if ahead == nil {
		return nil
	}
	change, err := money.Parse(*ahead, a.Currency)
	if errors.Is(err, money.ErrAmount) {
		return nil
	}
	if err != nil {
		return err
	}
	if low, err := a.Balance.Add(change); err == nil && low.Amount.Cmp(&m.Amount) < 0 {
		a.Below = "ahead"
	}
	return nil
}

// AccountTx is AccountsTx for one account: ErrNotFound when the caller does not see it.
func (s *Service) AccountTx(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Account, error) {
	list, err := s.AccountsTx(ctx, tx, id)
	if err != nil {
		return Account{}, err
	}
	return list[0], nil
}

// ListAccounts returns the accounts of who and the totals.
func (s *Service) ListAccounts(ctx context.Context, who store.Who) (out Accounts, err error) {
	err = s.db.Read(ctx, who, func(tx pgx.Tx) (err error) {
		out.Accounts, err = s.AccountsTx(ctx, tx, uuid.Nil())
		return err
	})
	if err != nil {
		return Accounts{}, err
	}
	if err := out.Sum(); err != nil {
		return Accounts{}, err
	}
	return out, nil
}

// Sum fills the totals and the pension line from the accounts.
func (l *Accounts) Sum() (err error) {
	l.Totals, l.TotalsOutOfRange, l.Unpriced, err = totals(l.Accounts, func(a Account) bool { return a.InTotal })
	if err != nil {
		return err
	}
	// shortcut: a pension sum too large for an amount is left out unsaid; name it if 10^15 is ever near.
	l.Pension, _, l.PensionUnpriced, err = totals(l.Accounts, func(a Account) bool { return a.Pension != "" && !a.InTotal })
	return err
}

// totals adds up per currency. The sum is exact, so that only the result has to fit.
func totals(accounts []Account, counted func(Account) bool) (sums []money.Money, outOfRange []string, missing []Unpriced, err error) {
	exact, unknown := map[string]*apd.Decimal{}, map[string]bool{}
	for _, a := range accounts {
		if a.Closed || !counted(a) {
			continue
		}
		for _, u := range a.Unpriced {
			missing = append(missing, Unpriced{u.Currency, cmp.Or(u.Name, a.Name)})
		}
		for _, v := range a.Values {
			base.AddTo(exact, v.Currency, &v.Amount)
		}
		balance := new(apd.Decimal)
		if a.Balance == nil {
			unknown[a.Currency] = true
		} else {
			balance = &a.Balance.Amount
		}
		base.AddTo(exact, a.Currency, balance)
	}
	slices.SortFunc(missing, CompareUnpriced)
	missing = slices.Compact(missing)
	sums = []money.Money{}
	for _, currency := range slices.Sorted(maps.Keys(exact)) {
		m, err := money.Parse(exact[currency].Text('f'), currency)
		switch {
		case unknown[currency] || errors.Is(err, money.ErrAmount):
			outOfRange = append(outOfRange, currency)
		case err != nil:
			return nil, nil, nil, err
		default:
			sums = append(sums, m)
		}
	}
	return sums, outOfRange, missing, nil
}

// snapshot is what the history keeps of an account: what a reader may see, and nothing personal.
func snapshot(a Account) map[string]any {
	s := map[string]any{"name": a.Name, "type": a.Type, "currency": a.Currency, "closed": a.Closed,
		"iban_last4": a.IBANLast4, "note": a.Note, "opening_balance": a.OpeningBalance, "opening_date": a.OpeningDate}
	if a.Pension != "" {
		s["pension"] = a.Pension
	}
	return s
}

// hasOperations reports the foreign key to an account and its currency from its operations, from
// its bank lines or from its statements.
func hasOperations(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && (pg.ConstraintName == "operation_space_id_account_id_currency_fkey" ||
		pg.ConstraintName == "bank_line_space_id_account_id_currency_fkey" ||
		pg.ConstraintName == "statement_space_id_account_id_currency_fkey" ||
		pg.ConstraintName == "trade_space_id_holding_id_account_id_currency_fkey")
}

func checkType(t string) error {
	if !slices.Contains(accountTypes, t) {
		return base.Invalid("type")
	}
	return nil
}

// checkPension allows a mark on an account that saves only.
func checkPension(mark, accountType string) error {
	switch {
	case mark == "":
		return nil
	case (mark == "2" || mark == "3a") && slices.Contains([]string{"savings", "asset", "invest"}, accountType):
		return nil
	}
	return base.Invalid("pension")
}

// setPension marks an account, or removes its mark with "". The database lets holders do it.
func setPension(ctx context.Context, tx pgx.Tx, account uuid.UUID, mark string) error {
	tag, err := tx.Exec(ctx, "UPDATE account SET pension = nullif($2, '') WHERE space_id = "+base.CurSpace+" AND id = $1", account, mark)
	if err == nil && tag.RowsAffected() != 1 {
		return terms.ErrNotFound
	}
	return err
}

// CheckDate refuses, naming field, what is not a day of the years that the database takes.
func CheckDate(d, field string) error {
	// The years are those of the date_range constraints.
	if t, err := time.Parse(time.DateOnly, d); err != nil || t.Year() < 1900 || t.Year() > 2200 {
		return base.Invalid(field)
	}
	return nil
}

// CheckNote refuses a note that is too long or holds a zero byte.
func CheckNote(n string) error {
	if strings.ContainsRune(n, 0) || utf8.RuneCountInString(n) > 2000 {
		return base.Invalid("note")
	}
	return nil
}

// Check cleans what a person gives for a new account.
func (in *AccountInput) Check() (err error) {
	if in.Name, err = base.CleanName(in.Name, "name"); err != nil {
		return err
	}
	if in.IBAN, err = CleanIBAN(in.IBAN); err != nil {
		return err
	}
	for _, err := range []error{checkType(in.Type), CheckDate(in.OpeningDate, "opening_date"), CheckNote(in.Note), checkPension(in.Pension, in.Type)} {
		if err != nil {
			return err
		}
	}
	if _, err := money.Parse("0", in.Currency); err != nil {
		return base.Invalid("currency")
	}
	if in.OpeningBalance.Currency != in.Currency {
		return base.Invalid("opening_balance")
	}
	return nil
}

// CreateAccount makes who the holder of a new account.
func (s *Service) CreateAccount(ctx context.Context, who store.Who, in AccountInput) (out Account, err error) {
	if err := in.Check(); err != nil {
		return out, err
	}
	err = s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) (err error) {
		out, err = s.AddAccountTx(ctx, tx, seq, in)
		return err
	})
	return out, err
}

// AddAccountTx writes a checked account and its history, and makes the caller its holder. The caller
// must have run in.Check, and be in the write that seq numbers; no right on an account is needed. An id
// sent again answers with the account as it is.
func (s *Service) AddAccountTx(ctx context.Context, tx pgx.Tx, seq int64, in AccountInput) (out Account, err error) {
	id := in.ID
	if id == uuid.Nil() {
		id = uuid.NewV7()
	} else {
		// Sent again: the account as it is now. Anything else under this id is refused by create_account.
		sent, err := s.AccountTx(ctx, tx, id)
		switch {
		case err == nil && sent.Level == terms.LevelNames[terms.LevelHolder] && sent.Name == in.Name && sent.Type == in.Type && sent.Currency == in.Currency && sent.Pension == in.Pension:
			return sent, nil
		case err != nil && !errors.Is(err, terms.ErrNotFound):
			return out, err
		}
	}
	_, err = tx.Exec(ctx, "SELECT create_account($1, $2, $3, $4, nullif($5, ''), nullif($6, ''), $7::text::numeric, $8::text::date)",
		id, in.Name, in.Type, in.Currency, in.IBAN, in.Note, in.OpeningBalance.String(), in.OpeningDate)
	if err != nil {
		return out, err
	}
	if in.Pension != "" {
		if err = setPension(ctx, tx, id, in.Pension); err != nil {
			return out, err
		}
	}
	if out, err = s.AccountTx(ctx, tx, id); err != nil {
		return out, err
	}
	return out, base.Record(ctx, tx, seq, base.Change{Object: "account", ID: id, Account: id, Action: "create", After: snapshot(out)})
}

func (p *AccountPatch) check() (err error) {
	if p.Name != nil {
		if *p.Name, err = base.CleanName(*p.Name, "name"); err != nil {
			return err
		}
	}
	if p.IBAN != nil {
		if *p.IBAN, err = CleanIBAN(*p.IBAN); err != nil {
			return err
		}
	}
	if p.Type != nil {
		if err := checkType(*p.Type); err != nil {
			return err
		}
	}
	if p.OpeningDate != nil {
		if err := CheckDate(*p.OpeningDate, "opening_date"); err != nil {
			return err
		}
	}
	if p.Note != nil {
		if err := CheckNote(*p.Note); err != nil {
			return err
		}
	}
	if p.Currency != nil {
		if _, err := money.Parse("0", *p.Currency); err != nil {
			return base.Invalid("currency")
		}
	}
	return nil
}

// UpdateAccount is for holders.
func (s *Service) UpdateAccount(ctx context.Context, who store.Who, id uuid.UUID, p AccountPatch) (out Account, err error) {
	if err := p.check(); err != nil {
		return out, err
	}
	err = s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) (err error) {
		out, err = s.changeAccount(ctx, tx, seq, id, p)
		return err
	})
	return out, err
}

// changeAccount writes a checked patch under seq, with every rule of a change.
func (s *Service) changeAccount(ctx context.Context, tx pgx.Tx, seq int64, id uuid.UUID, p AccountPatch) (out Account, err error) {
	if err := s.db.Require(ctx, tx, id, terms.LevelHolder); err != nil {
		return out, err
	}
	before, err := s.AccountTx(ctx, tx, id)
	if err != nil {
		return out, err
	}
	currency := before.Currency
	if p.Currency != nil {
		currency = *p.Currency
	}
	var opening *string
	if m := p.OpeningBalance; m != nil {
		if m.Currency != currency {
			return out, base.Invalid("opening_balance")
		}
		text := m.String()
		opening = &text
	}
	mark, accountType := before.Pension, before.Type
	if p.Pension != nil {
		mark = *p.Pension
	}
	if p.Type != nil {
		accountType = *p.Type
	}
	if err := checkPension(mark, accountType); err != nil {
		return out, err
	}
	// A closed account keeps its zero balance.
	if before.Closed && (opening != nil || currency != before.Currency) {
		return out, base.Conflict("account_closed")
	}
	if err := PositionsAllowTx(ctx, tx, id, p); err != nil {
		return out, err
	}
	if currency != before.Currency {
		// Amounts agreed in one currency say nothing in another: the terms of a loan are to be set again.
		if _, err := tx.Exec(ctx, "DELETE FROM loan WHERE space_id = "+base.CurSpace+" AND account_id = $1", id); err != nil {
			return out, err
		}
		// The claims left by deleted expenses neither.
		if _, err := tx.Exec(ctx, "DELETE FROM claim WHERE space_id = "+base.CurSpace+" AND account_id = $1", id); err != nil {
			return out, err
		}
		// The amount trigger checks the opening balance against each currency in turn.
		_, err = tx.Exec(ctx, `UPDATE account_private SET opening_balance = CASE WHEN $2 THEN 0 ELSE trim_scale(opening_balance) END
			WHERE space_id = `+base.CurSpace+` AND account_id = $1`, id, opening != nil)
		if err != nil {
			return out, err
		}
	}
	tag, err := tx.Exec(ctx, `UPDATE account SET name = coalesce($2, name), type = coalesce($3, type), currency = $4
		WHERE space_id = `+base.CurSpace+` AND id = $1`, id, p.Name, p.Type, currency)
	if hasOperations(err) {
		return out, base.Conflict("currency_frozen")
	}
	if err != nil {
		return out, err
	}
	if tag.RowsAffected() != 1 {
		return out, terms.ErrNotFound
	}
	if p.Pension != nil {
		if err := setPension(ctx, tx, id, *p.Pension); err != nil {
			return out, err
		}
	}
	if p.IBAN != nil || p.Note != nil || opening != nil || p.OpeningDate != nil {
		tag, err = tx.Exec(ctx, `UPDATE account_private SET
			iban = CASE WHEN $2::text IS NULL THEN iban ELSE nullif($2, '') END,
			note = CASE WHEN $3::text IS NULL THEN note ELSE nullif($3, '') END,
			opening_balance = coalesce($4::text::numeric, opening_balance),
			opening_date = coalesce($5::text::date, opening_date)
			WHERE space_id = `+base.CurSpace+` AND account_id = $1`, id, p.IBAN, p.Note, opening, p.OpeningDate)
		if err != nil {
			return out, err
		}
		if tag.RowsAffected() != 1 {
			return out, terms.ErrNotFound
		}
	}
	if out, err = s.AccountTx(ctx, tx, id); err != nil {
		return out, err
	}
	return out, base.Record(ctx, tx, seq, base.Change{Object: "account", ID: id, Account: id, Action: "update",
		Before: snapshot(before), After: snapshot(out)})
}

// OpeningChange moves the opening of an account together with a movement dated before it. Was is the
// opening that the new figure was computed from: changed meanwhile, nothing is written.
type OpeningChange struct {
	Date       string      `json:"date"`
	Balance    money.Money `json:"balance"`
	WasDate    string      `json:"was_date"`
	WasBalance money.Money `json:"was_balance"`
}

// MoveForTx is for holders, as any change of an account. It checks that itself, and every other rule of
// a change: the caller has only to be in the write that seq numbers.
func (s *Service) MoveForTx(ctx context.Context, tx pgx.Tx, seq int64, id uuid.UUID, o OpeningChange) error {
	if err := s.db.Require(ctx, tx, id, terms.LevelHolder); err != nil {
		return err
	}
	before, err := s.AccountTx(ctx, tx, id)
	if err != nil {
		return err
	}
	if before.OpeningDate != o.WasDate || !base.SameMoney(before.OpeningBalance, &o.WasBalance) {
		return base.Conflict("version_conflict")
	}
	p := AccountPatch{OpeningDate: &o.Date, OpeningBalance: &o.Balance}
	if err := p.check(); err != nil {
		return err
	}
	_, err = s.changeAccount(ctx, tx, seq, id, p)
	return err
}
