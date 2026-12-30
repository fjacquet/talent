package ledger

// Payments that come back are found in the history, so that they can be proposed as schedules
// (ADR-025). Computed on reading from what the caller reads; only what they no longer want proposed
// is stored.

import (
	"cmp"
	"context"
	"maps"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/cockroachdb/apd/v3"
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
	LastOn    Date         `json:"last_on"`
	Before    *money.Money `json:"before,omitempty"`
	Next      Date         `json:"next_on"`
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
	on     Date
	amount money.Money
}

// near reports that a is within 25 % of b.
func near(a, b money.Money) bool {
	var gap, margin apd.Decimal
	if _, err := exact.Sub(&gap, &a.Amount, &b.Amount); err != nil {
		return false
	}
	if _, err := exact.Mul(&margin, &b.Amount, apd.New(25, -2)); err != nil {
		return false
	}
	return gap.Abs(&gap).Cmp(&margin) <= 0
}

// findRegular decides which of the payments to one payee from one account, oldest first, come back.
// They are told apart by their amounts first: each joins the chain whose last amount is the closest.
func findRegular(list []paid, today Date) (out []Regular, err error) {
	var chains [][]paid
	for _, p := range list {
		best := -1
		var closest apd.Decimal
		for i, c := range chains {
			// Two payments of one day are two things: the premiums of two people at one insurer.
			last := c[len(c)-1].amount
			if c[len(c)-1].on == p.on || !near(p.amount, last) {
				continue
			}
			var gap apd.Decimal
			if _, err := exact.Sub(&gap, &p.amount.Amount, &last.Amount); err != nil {
				return nil, err
			}
			if gap.Abs(&gap); best < 0 || gap.Cmp(&closest) < 0 {
				best, closest = i, gap
			}
		}
		if best < 0 {
			chains = append(chains, []paid{p})
		} else {
			chains[best] = append(chains[best], p)
		}
	}
	for _, chain := range chains {
		for _, r := range rhythms {
			// The end of the chain that keeps this step: what came before a pause does not count.
			from := len(chain) - 1
			for from > 0 {
				if d := daysApart(chain[from-1].on, chain[from].on); d < r.from || d > r.to {
					break
				}
				from--
			}
			run := chain[from:]
			if len(run) < r.fewest || amongOthers(list, run) {
				continue
			}
			last := run[len(run)-1]
			on, err := time.Parse(time.DateOnly, string(last.on))
			if err != nil {
				return nil, err
			}
			after := func(steps int) Date {
				return Date(Rule{Every: r.months, Unit: "month"}.nth(on, steps).Format(time.DateOnly))
			}
			// Two steps without a payment: it has stopped.
			if today > after(2) {
				continue
			}
			x := Regular{Operation: last.id, Every: r.months, Last: last.amount, LastOn: last.on, Next: after(1)}
			x.Missing = today > addDays(x.Next, missingAfter)
			if before := run[len(run)-2].amount; last.amount.Amount.Cmp(&before.Amount) > 0 {
				x.Before = &before
			}
			if x.Yearly, err = times(last.amount, int64(12/r.months), 1); err != nil {
				return nil, err
			}
			out = append(out, x)
		}
	}
	return out, nil
}

// amongOthers reports that, while run lasted, the payee was also paid about the same outside it: a
// shop visited often, where a few visits are a month apart by chance. What is paid on the same days as run
// goes along with it.
func amongOthers(list, run []paid) bool {
	in := map[uuid.UUID]bool{}
	for _, p := range run {
		in[p.id] = true
	}
	return slices.ContainsFunc(list, func(p paid) bool {
		return !in[p.id] && p.on >= run[0].on && p.on <= run[len(run)-1].on &&
			!slices.ContainsFunc(run, func(q paid) bool { return q.on == p.on }) &&
			slices.ContainsFunc(run, func(q paid) bool { return near(p.amount, q.amount) })
	})
}

// times is m multiplied by num/den, rounded to its currency.
func times(m money.Money, num, den int64) (money.Money, error) {
	var x apd.Decimal
	if _, err := exact.Mul(&x, &m.Amount, apd.New(num, 0)); err != nil {
		return money.Money{}, err
	}
	if _, err := exact.Quo(&x, &x, apd.New(den, 0)); err != nil {
		return money.Money{}, err
	}
	return money.Round(x, m.Currency)
}

// regulars lists the payments of the accounts the caller reads that come back, are not in a schedule
// and that the caller did not set aside, by name.
func (s *Service) regulars(ctx context.Context, tx pgx.Tx, today time.Time) ([]Regular, error) {
	ignored := map[[2]uuid.UUID]bool{}
	// Row-level security shows a person their own rows alone; the condition says it again.
	rows, err := tx.Query(ctx, `SELECT i.account_id, coalesce(p.merged_into, p.id) FROM regular_ignored i
		JOIN payee p ON p.space_id = i.space_id AND p.id = i.payee_id
		WHERE i.space_id = `+curSpace+` AND i.user_id = `+curUser)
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
		  WHERE m.space_id = o.space_id AND m.operation_id = o.id`+s.readableSeries("se")+`)
		FROM operation o
		JOIN payee e ON e.space_id = o.space_id AND e.id = o.payee_id
		JOIN payee t ON t.space_id = e.space_id AND t.id = coalesce(e.merged_into, e.id)
		WHERE o.space_id = `+curSpace+s.readable("o")+` AND o.state = 'posted' AND o.amount < 0`+noTransfer("o")+`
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

	list, err := s.loadSeries(ctx, tx, uuid.Nil())
	if err != nil {
		return nil, err
	}
	running, err := s.running(ctx, tx, list, today)
	if err != nil {
		return nil, err
	}
	day := Date(today.Format(time.DateOnly))
	out := []Regular{}
	for key, all := range payments {
		if ignored[key] {
			continue
		}
		found, err := findRegular(all, day)
		if err != nil {
			return nil, err
		}
		for _, r := range found {
			r.Account, r.Payee, r.Name = key[0], key[1], names[key[1]]
			signed := r.Last.Neg()
			last := past{account: r.Account, payee: &r.Payee, amount: signed.Amount}
			if scheduled[r.Operation] || slices.ContainsFunc(running, last.is) {
				continue
			}
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b Regular) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), a.Account.Compare(b.Account),
			a.Last.Amount.Cmp(&b.Last.Amount), a.Operation.Compare(b.Operation))
	})
	return out, nil
}

// perYear is how many times a year a rule of each unit comes, every 1.
var perYear = map[string]int64{"day": 365, "week": 52, "month": 12, "year": 1}

// Regulars lists what comes back, with what a year of it and of the expense series costs.
func (s *Service) Regulars(ctx context.Context, who store.Who) (out RegularBook, err error) {
	out = RegularBook{Regulars: []Regular{}, Yearly: []money.Money{}}
	err = s.read(ctx, who, func(tx pgx.Tx) error {
		today, err := s.today(ctx, tx)
		if err != nil {
			return err
		}
		if out.Regulars, err = s.regulars(ctx, tx, today); err != nil {
			return err
		}
		totals := map[string]money.Money{}
		add := func(m money.Money) error {
			if sum, ok := totals[m.Currency]; ok {
				if m, err = sum.Add(m); err != nil {
					return err
				}
			}
			totals[m.Currency] = m
			return nil
		}
		for _, r := range out.Regulars {
			if err := add(r.Yearly); err != nil {
				return err
			}
		}
		series, err := s.loadSeries(ctx, tx, uuid.Nil())
		if err != nil {
			return err
		}
		day := Date(today.Format(time.DateOnly))
		for _, se := range series {
			if se.To != nil || se.Template.Amount.Amount.Sign() >= 0 || se.Rule.ended(day) {
				continue
			}
			year, err := times(se.Template.Amount.Neg(), perYear[se.Rule.Unit], int64(se.Rule.Every))
			if err != nil {
				return err
			}
			if err := add(year); err != nil {
				return err
			}
		}
		for _, currency := range slices.Sorted(maps.Keys(totals)) {
			out.Yearly = append(out.Yearly, totals[currency])
		}
		return nil
	})
	return out, err
}

// IgnoreRegular stops proposing to the caller what is paid from account to payee, or takes that back.
// It is personal and leaves no history.
func (s *Service) IgnoreRegular(ctx context.Context, who store.Who, account, payee uuid.UUID, ignored bool) error {
	return s.write(ctx, who, func(tx pgx.Tx, _ int64) error {
		if err := s.require(ctx, tx, account, LevelRead); err != nil {
			return err
		}
		// Asked before writing: a foreign key would tell a payee that is hidden from one that is missing.
		var known bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM account_access x, payee p WHERE x.space_id = `+curSpace+`
			AND x.account_id = $1 AND x.user_id = `+curUser+` AND x.level >= 2 AND p.space_id = `+curSpace+` AND p.id = $2)`,
			account, payee).Scan(&known); err != nil {
			return err
		}
		if !known {
			return ErrNotFound
		}
		sql := `INSERT INTO regular_ignored (space_id, user_id, account_id, payee_id)
			VALUES (` + curSpace + `, ` + curUser + `, $1, $2) ON CONFLICT DO NOTHING`
		if !ignored {
			// What was set aside before a merge goes too.
			sql = `DELETE FROM regular_ignored WHERE space_id = ` + curSpace + ` AND user_id = ` + curUser + ` AND account_id = $1
				AND payee_id IN (SELECT id FROM payee WHERE space_id = ` + curSpace + ` AND coalesce(merged_into, id) = $2)`
		}
		_, err := tx.Exec(ctx, sql, account, payee)
		return err
	})
}
