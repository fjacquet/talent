package plan

import (
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/budgets"
	"github.com/fjacquet/talent/internal/ledger/claims"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// What is left to spend until the next income, from the money of the accounts (version 0.8). Computed at
// each reading from what the caller reads, never stored.

// LeewayIncome is an income that was planned: the one the figure runs to, or one not yet come.
type LeewayIncome struct {
	Amount    money.Money `json:"amount"`
	Name      string      `json:"name"`
	Date      terms.Date  `json:"date"`
	Operation *uuid.UUID  `json:"operation_id,omitempty"`
}

// LeewayItem is one line of the calculation, with its sign: Kind is balance, planned, fees, minimum,
// set_aside or to_set_aside.
type LeewayItem struct {
	Kind      string      `json:"kind"`
	Amount    money.Money `json:"amount"`
	Name      string      `json:"name,omitempty"`
	Date      terms.Date  `json:"date,omitempty"`
	Account   *uuid.UUID  `json:"account_id,omitempty"`
	Operation *uuid.UUID  `json:"operation_id,omitempty"`
	Goal      *uuid.UUID  `json:"goal_id,omitempty"`
}

// Unscheduled are the regular payments expected until then that no series holds: said, not taken off.
type Unscheduled struct {
	Count int         `json:"count"`
	About money.Money `json:"about"`
}

// Leeway is the figure of one currency. Left is exactly the sum of Items.
type Leeway struct {
	Currency string `json:"currency"`
	// Until is the day of Income, or without one the last day of the month.
	Until  terms.Date    `json:"until"`
	Income *LeewayIncome `json:"income,omitempty"`
	// LateIncome was due today or before and is not confirmed: neither counted nor run to.
	LateIncome []LeewayIncome `json:"late_income"`
	Left       money.Money    `json:"left"`
	// PerDay is over Days, from today to the eve of the income, rounded down; absent when Left is short.
	PerDay      *money.Money `json:"per_day,omitempty"`
	Days        int          `json:"days"`
	Items       []LeewayItem `json:"items"`
	Unscheduled *Unscheduled `json:"unscheduled,omitempty"`
	// Stopped counts the stopped series with a day before Until: their payments are not in the figure.
	Stopped int `json:"stopped,omitempty"`
}

// LeewayReport has one figure per currency of the accounts counted.
type LeewayReport struct {
	Currencies []Leeway `json:"currencies"`
	OutOfRange []string `json:"out_of_range,omitempty"`
}

type leewayAccount struct {
	id      uuid.UUID
	name    string
	balance money.Money
	minimum *money.Money
}

// dueEntry is what is planned on one account: an operation, or a day that a series has still to write.
type dueEntry struct {
	account uuid.UUID
	// other is the account across a transfer, zero when the caller does not read it.
	other    uuid.UUID
	transfer bool
	// done: the other side has happened. pair names the transfer of a written operation.
	done   bool
	pair   uuid.UUID
	on     terms.Date
	amount money.Money
	name   string
	// operation is nil for a day not written.
	operation *uuid.UUID
	// stopped names the stopped series of the entry, which counts for nothing.
	stopped uuid.UUID
}

// incomeWindow is over a month, so that a salary paid a few days late is still in each window.
const incomeWindow = 35

// usualIncomes gives per currency the largest income that these accounts receive month after month: the
// smaller of the largest of the last window and of the one before it, so that a bonus alone is none.
func (s *Service) usualIncomes(ctx context.Context, tx pgx.Tx, accounts []uuid.UUID, today time.Time) (map[string]money.Money, error) {
	day := budgets.DateOf(today)
	rows, err := tx.Query(ctx, `SELECT o.currency, least(max(o.amount) FILTER (WHERE o.op_date > $2::text::date),
		max(o.amount) FILTER (WHERE o.op_date <= $2::text::date))::text
		FROM operation o WHERE o.space_id = `+base.CurSpace+s.db.Readable("o")+` AND o.account_id = ANY($1) AND o.state = 'posted'
		AND o.amount > 0 AND o.op_date > $3::text::date AND o.op_date <= $4::text::date`+claims.NoTransfer("o")+`
		GROUP BY o.currency HAVING count(DISTINCT o.op_date > $2::text::date) = 2`,
		accounts, string(base.AddDays(day, -incomeWindow)), string(base.AddDays(day, -2*incomeWindow)), string(day))
	if err != nil {
		return nil, err
	}
	out := map[string]money.Money{}
	var currency, amount string
	_, err = pgx.ForEachRow(rows, []any{&currency, &amount}, func() (err error) {
		out[currency], err = money.Parse(amount, currency)
		return err
	})
	return out, err
}

// arrived is what the transfers of this month brought, less what they took back, to the accounts of goals
// other than the counted ones, per currency.
func (s *Service) arrived(ctx context.Context, tx pgx.Tx, goals []budgets.Goal, counted []uuid.UUID, today time.Time) (map[string]map[uuid.UUID]money.Money, error) {
	var ids []uuid.UUID
	for _, g := range goals {
		if !slices.Contains(counted, g.Account) {
			ids = append(ids, g.Account)
		}
	}
	rows, err := tx.Query(ctx, `SELECT o.account_id, o.currency, sum(o.amount)::text FROM operation o
		WHERE o.space_id = `+base.CurSpace+s.db.Readable("o")+` AND o.account_id = ANY($1) AND o.state = 'posted'
		AND o.op_date BETWEEN date_trunc('month', $2::date)::date AND $2::date
		AND EXISTS (SELECT FROM split x WHERE x.space_id = o.space_id AND x.operation_id = o.id AND x.kind = 'transfer')
		GROUP BY 1, 2 HAVING sum(o.amount) > 0`, ids, today)
	if err != nil {
		return nil, err
	}
	out := map[string]map[uuid.UUID]money.Money{}
	var id uuid.UUID
	var currency, amount string
	_, err = pgx.ForEachRow(rows, []any{&id, &currency, &amount}, func() error {
		m, err := money.Parse(amount, currency)
		if out[currency] == nil {
			out[currency] = map[uuid.UUID]money.Money{}
		}
		out[currency][id] = m
		return err
	})
	return out, err
}

// Leeway gives what is left until the next income on the current, card and cash accounts that the caller
// reads and counts in their total.
func (s *Service) Leeway(ctx context.Context, who store.Who) (out LeewayReport, err error) {
	out.Currencies = []Leeway{}
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		today, err := s.db.Today(ctx, tx)
		if err != nil {
			return err
		}
		flows, err := s.flows(ctx, tx)
		if err != nil {
			return err
		}
		accounts, currencyOf, outOfRange, err := leewayAccounts(flows)
		if err != nil {
			return err
		}
		entries, err := s.dueEntries(ctx, tx, currencyOf, today)
		if err != nil {
			return err
		}
		book, err := s.budgets.GoalsTx(ctx, tx)
		if err != nil {
			return err
		}
		var ids []uuid.UUID
		for _, list := range accounts {
			for _, a := range list {
				ids = append(ids, a.id)
			}
		}
		usual, err := s.usualIncomes(ctx, tx, ids, today)
		if err != nil {
			return err
		}
		arrived, err := s.arrived(ctx, tx, book.Goals, ids, today)
		if err != nil {
			return err
		}
		regular, err := s.regulars(ctx, tx, today)
		if err != nil {
			return err
		}
		out, err = leewayReport(today, accounts, entries, book.Goals, usual, arrived, regular, outOfRange)
		return err
	})
	return out, err
}

// dueEntries reads what is planned over the next two months on the open accounts the caller reads, per
// currency: the planned operations, late ones too, and the days that the series have still to write.
func (s *Service) dueEntries(ctx context.Context, tx pgx.Tx, currencyOf map[uuid.UUID]string, today time.Time) (map[string][]dueEntry, error) {
	day, until := budgets.DateOf(today), budgets.DateOf(base.AddMonths(today, 2))
	out := map[string][]dueEntry{}
	rows, err := tx.Query(ctx, `SELECT o.id, o.account_id, o.op_date::text, o.amount::text,
		coalesce(p.name, o.note, ''), t.transfer_id, far.account_id, coalesce(far.state = 'posted', false)
		FROM operation o
		LEFT JOIN payee y ON y.space_id = o.space_id AND y.id = o.payee_id
		LEFT JOIN payee p ON p.space_id = y.space_id AND p.id = coalesce(y.merged_into, y.id)
		LEFT JOIN LATERAL (SELECT transfer_id FROM split WHERE space_id = o.space_id AND operation_id = o.id
		  AND kind = 'transfer' LIMIT 1) t ON true
		LEFT JOIN LATERAL (SELECT x.account_id, x.state FROM split l JOIN operation x ON x.space_id = l.space_id AND x.id = l.operation_id
		  WHERE l.space_id = o.space_id AND l.transfer_id = t.transfer_id AND l.operation_id <> o.id
		  AND x.state <> 'cancelled'`+s.db.Readable("x")+` LIMIT 1) far ON true
		WHERE o.space_id = `+base.CurSpace+s.db.Readable("o")+` AND o.state = 'planned' AND o.op_date <= $1::text::date
		ORDER BY o.op_date, o.id`, string(until))
	if err != nil {
		return nil, err
	}
	var id, account uuid.UUID
	var far, pair *uuid.UUID
	var on terms.Date
	var amount, name string
	var done bool
	if _, err := pgx.ForEachRow(rows, []any{&id, &account, &on, &amount, &name, &pair, &far, &done}, func() error {
		currency, open := currencyOf[account]
		if !open {
			return nil
		}
		m, err := money.Parse(amount, currency)
		if err != nil {
			return err
		}
		e := dueEntry{account: account, transfer: pair != nil, done: done, on: on, amount: m, name: name, operation: new(id)}
		if pair != nil {
			e.pair = *pair
		}
		if far != nil {
			e.other = *far
		}
		out[currency] = append(out[currency], e)
		return nil
	}); err != nil {
		return nil, err
	}

	if err := s.unwrittenEntries(ctx, tx, currencyOf, day, until, out); err != nil {
		return nil, err
	}
	return out, nil
}

// unwrittenEntries adds to out, per currency, the days that the series have still to write.
func (s *Service) unwrittenEntries(ctx context.Context, tx pgx.Tx, currencyOf map[uuid.UUID]string, day, until terms.Date,
	out map[string][]dueEntry) error {
	list, err := s.LoadSeriesTx(ctx, tx, uuid.Nil())
	if err != nil {
		return err
	}
	var payees []uuid.UUID
	for _, se := range list {
		if se.Template.PayeeID != nil {
			payees = append(payees, *se.Template.PayeeID)
		}
	}
	names := map[uuid.UUID]string{}
	rows, err := tx.Query(ctx, `SELECT y.id, p.name FROM payee y JOIN payee p ON p.space_id = y.space_id
		AND p.id = coalesce(y.merged_into, y.id) WHERE y.space_id = `+base.CurSpace+` AND y.id = ANY($1)`, payees)
	if err != nil {
		return err
	}
	var payee uuid.UUID
	var name string
	if _, err := pgx.ForEachRow(rows, []any{&payee, &name}, func() error {
		names[payee] = name
		return nil
	}); err != nil {
		return err
	}
	for i := range list {
		se := &list[i]
		marks, err := MarksOfTx(ctx, tx, se.ID)
		if err != nil {
			return err
		}
		entries, err := se.due(marks, names, currencyOf, day, until)
		if err != nil {
			return err
		}
		for _, e := range entries {
			out[e.amount.Currency] = append(out[e.amount.Currency], e)
		}
	}
	return nil
}
