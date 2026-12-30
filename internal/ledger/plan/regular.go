package plan

// Payments that come back are found in the history, so that they can be proposed as schedules
// (ADR-025). Computed on reading from what the caller reads; only what they no longer want proposed
// is stored.

import (
	"context"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/claims"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

const (
	// regularHistory is how many months are read: a yearly payment that is missing is two payments
	// up to 13 months apart, the last of them up to 24 months old.
	regularHistory = 38
	// missingAfter is how many days after it was expected a payment is said not to be seen.
	missingAfter = 10
)

// rhythms are the steps that payments are looked for in: the gap between two, in days.
var rhythms = []struct{ months, from, to, fewest int }{{1, 25, 35, 3}, {3, 80, 100, 3}, {12, 350, 380, 2}}

// Regular is one payment that comes back. Its amounts are positive; Operation is the last payment.
type Regular struct {
	Payee     uuid.UUID    `json:"payee_id"`
	Name      string       `json:"name"`
	Account   uuid.UUID    `json:"account_id"`
	Operation uuid.UUID    `json:"operation_id"`
	Every     int          `json:"every_months"`
	Last      money.Money  `json:"last"`
	LastOn    terms.Date   `json:"last_on"`
	Before    *money.Money `json:"before,omitempty"`
	Next      terms.Date   `json:"next_on"`
	Missing   bool         `json:"missing"`
	Yearly    money.Money  `json:"yearly"`
}

// RegularBook is what comes back and is not in the schedules. Yearly is what a year of it costs, with
// the expense series that run, by currency.
type RegularBook struct {
	Regulars []Regular     `json:"regulars"`
	Yearly   []money.Money `json:"yearly"`
}

// paid is one payment, its amount positive.
type paid struct {
	id     uuid.UUID
	on     terms.Date
	amount money.Money
}

// regulars lists the payments of the accounts the caller reads that come back, are not in a schedule
// and that the caller did not set aside, by name.
func (s *Service) regulars(ctx context.Context, tx pgx.Tx, today time.Time) ([]Regular, error) {
	ignored := map[[2]uuid.UUID]bool{}
	// Row-level security shows a person their own rows alone; the condition says it again.
	rows, err := tx.Query(ctx, `SELECT i.account_id, coalesce(p.merged_into, p.id) FROM regular_ignored i
		JOIN payee p ON p.space_id = i.space_id AND p.id = i.payee_id
		WHERE i.space_id = `+base.CurSpace+` AND i.user_id = `+base.CurUser)
	if err != nil {
		return nil, err
	}
	var pair [2]uuid.UUID
	if _, err := pgx.ForEachRow(rows, []any{&pair[0], &pair[1]}, func() error {
		ignored[pair] = true
		return nil
	}); err != nil {
		return nil, err
	}

	// The row-level conditions make the planner expect one row, with fresh statistics or not: it crosses all
	// the payments with all the payees. Without nested loops it joins by hash, whatever it expects.
	if _, err := tx.Exec(ctx, "SET LOCAL enable_nestloop = off"); err != nil {
		return nil, err
	}
	rows, err = tx.Query(ctx, `SELECT o.id, o.account_id, o.op_date::text, o.amount::text, o.currency, t.id, t.name,
		EXISTS (SELECT FROM schedule_occurrence m JOIN schedule se ON se.space_id = m.space_id AND se.id = m.schedule_id
		  WHERE m.space_id = o.space_id AND m.operation_id = o.id`+s.ReadableSeries("se")+`)
		FROM operation o
		JOIN payee e ON e.space_id = o.space_id AND e.id = o.payee_id
		JOIN payee t ON t.space_id = e.space_id AND t.id = coalesce(e.merged_into, e.id)
		WHERE o.space_id = `+base.CurSpace+s.db.Readable("o")+` AND o.state = 'posted' AND o.amount < 0`+claims.NoTransfer("o")+`
		AND NOT EXISTS (SELECT FROM trade r WHERE r.space_id = o.space_id AND r.operation_id = o.id)
		AND o.op_date BETWEEN $1::date AND $2::date
		ORDER BY o.op_date, o.id`, today.AddDate(0, -regularHistory, 0), today)
	if err != nil {
		return nil, err
	}
	// By account and payee.
	payments, names, scheduled := map[[2]uuid.UUID][]paid{}, map[uuid.UUID]string{}, map[uuid.UUID]bool{}
	var p paid
	var amount, currency, name string
	var written bool
	if _, err := pgx.ForEachRow(rows, []any{&p.id, &pair[0], &p.on, &amount, &currency, &pair[1], &name, &written}, func() error {
		m, err := money.Parse(amount, currency)
		if err != nil {
			return err
		}
		p.amount = m.Neg()
		payments[pair] = append(payments[pair], p)
		names[pair[1]], scheduled[p.id] = name, written
		return nil
	}); err != nil {
		return nil, err
	}
	if _, err := tx.Exec(ctx, "SET LOCAL enable_nestloop = on"); err != nil {
		return nil, err
	}

	list, err := s.LoadSeriesTx(ctx, tx, uuid.Nil())
	if err != nil {
		return nil, err
	}
	running, err := s.running(ctx, tx, list, today)
	if err != nil {
		return nil, err
	}
	return proposed(payments, names, scheduled, ignored, running, terms.Date(today.Format(time.DateOnly)))
}

// perYear is how many times a year a rule of each unit comes, every 1.
var perYear = map[string]int64{"day": 365, "week": 52, "month": 12, "year": 1}

// Regulars lists what comes back, with what a year of it and of the expense series costs.
// It is computed from the accounts and series that the caller reads, without what the caller set aside, so two
// people may see two figures.
func (s *Service) Regulars(ctx context.Context, who store.Who) (out RegularBook, err error) {
	out = RegularBook{Regulars: []Regular{}, Yearly: []money.Money{}}
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		today, err := s.db.Today(ctx, tx)
		if err != nil {
			return err
		}
		if out.Regulars, err = s.regulars(ctx, tx, today); err != nil {
			return err
		}
		series, err := s.LoadSeriesTx(ctx, tx, uuid.Nil())
		if err != nil {
			return err
		}
		out.Yearly, err = yearly(out.Regulars, series, terms.Date(today.Format(time.DateOnly)))
		return err
	})
	return out, err
}

// IgnoreRegular stops proposing to the caller what is paid from account to payee, or takes that back.
// It is personal and leaves no history.
// It asks to read the account: ErrNotFound to who has no access to it or for an unknown payee, ErrForbidden to who
// sees the balance only.
func (s *Service) IgnoreRegular(ctx context.Context, who store.Who, account, payee uuid.UUID, ignored bool) error {
	return s.db.Write(ctx, who, func(tx pgx.Tx, _ int64) error {
		if err := s.db.Require(ctx, tx, account, terms.LevelRead); err != nil {
			return err
		}
		// Asked before writing: a foreign key would tell a payee that is hidden from one that is missing.
		var known bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM account_access x, payee p WHERE x.space_id = `+base.CurSpace+`
			AND x.account_id = $1 AND x.user_id = `+base.CurUser+` AND x.level >= 2 AND p.space_id = `+base.CurSpace+` AND p.id = $2)`,
			account, payee).Scan(&known); err != nil {
			return err
		}
		if !known {
			return terms.ErrNotFound
		}
		sql := `INSERT INTO regular_ignored (space_id, user_id, account_id, payee_id)
			VALUES (` + base.CurSpace + `, ` + base.CurUser + `, $1, $2) ON CONFLICT DO NOTHING`
		if !ignored {
			// What was set aside before a merge goes too.
			sql = `DELETE FROM regular_ignored WHERE space_id = ` + base.CurSpace + ` AND user_id = ` + base.CurUser + ` AND account_id = $1
				AND payee_id IN (SELECT id FROM payee WHERE space_id = ` + base.CurSpace + ` AND coalesce(merged_into, id) = $2)`
		}
		_, err := tx.Exec(ctx, sql, account, payee)
		return err
	})
}
