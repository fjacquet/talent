package ledger

import (
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/cockroachdb/apd/v3"
	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// The forecast of a balance (RAP-6): what is planned, plus habits. Computed, never stored.

const (
	habitMonths = 6 // the whole months that habits are read over
	habitFewest = 3 // below this many there are none
)

// Habits is what the average day of the last months adds up to until the end of the forecast.
type Habits struct {
	Spent    money.Money `json:"spent"`
	Received money.Money `json:"received"`
	// Months are the whole months averaged; absent on the line of a currency.
	Months int `json:"months,omitempty"`
}

// ForecastPoint is a balance expected at the end of a day.
type ForecastPoint struct {
	Date    terms.Date  `json:"date"`
	Balance money.Money `json:"balance"`
}

// Exceptional is what was left out of the habits as one-offs, with its exact amounts.
type Exceptional struct {
	Spent      money.Money   `json:"spent"`
	Received   money.Money   `json:"received"`
	Operations []ExceptionOp `json:"operations"`
}

// ExceptionOp is one operation left out, as far as one side of it counts.
type ExceptionOp struct {
	ID     uuid.UUID   `json:"id"`
	Date   terms.Date  `json:"date"`
	Amount money.Money `json:"amount"`
}

// ForecastLine is the forecast of one account, or of the accounts of a currency counted in the total.
type ForecastLine struct {
	Currency string     `json:"currency"`
	Account  *uuid.UUID `json:"account_id,omitempty"`
	Name     string     `json:"name,omitempty"`
	// Today is the real balance; Planned and Habits are what is expected on top of it, End their sum.
	Today   money.Money `json:"today"`
	Planned money.Money `json:"planned"`
	Habits  *Habits     `json:"habits,omitempty"`
	End     money.Money `json:"end"`
	// Estimated: habits move the line, so what depends on them is rounded (about).
	Estimated bool `json:"estimated,omitempty"`
	// WithoutHabits counts the accounts of the line with too little history for habits.
	WithoutHabits int `json:"without_habits,omitempty"`
	// Points are today, each day before and of a planned change, and the last day: straight between them.
	Points  []ForecastPoint `json:"points"`
	Lowest  ForecastPoint   `json:"lowest"`
	Minimum *money.Money    `json:"minimum,omitempty"`
	// Below is the first day under the minimum, today when the balance already is. BelowAbout: the habits
	// decide that day, which is then about.
	Below      terms.Date   `json:"below,omitempty"`
	BelowAbout bool         `json:"below_about,omitempty"`
	LeftOut    *Exceptional `json:"left_out,omitempty"`
	// Stopped counts the series of these accounts that are stopped: their days to come are not counted.
	Stopped int `json:"stopped,omitempty"`
}

// ForecastReport has, per currency, the line of the currency when it has several accounts, then theirs.
type ForecastReport struct {
	Until      terms.Date     `json:"until"`
	Lines      []ForecastLine `json:"lines"`
	OutOfRange []string       `json:"out_of_range,omitempty"`
}

// flow is what moves one account: its balance today, what is planned per day, and what an average day
// spends and receives, nil when the history is too short.
type flow struct {
	id             uuid.UUID
	name, currency string
	kind           string
	inTotal        bool
	today          apd.Decimal
	planned        map[terms.Date]*base.ApdSum
	averageDay
	minimum *money.Money
	stopped []uuid.UUID
}

// averageDay is what the history of an account says of its days.
type averageDay struct {
	spent, received *apd.Decimal
	months          int
	leftOut         []past
	drops           []drop
}

// drop is what an average day loses from the day a series begins: what was paid by hand until then.
type drop struct {
	from  terms.Date
	spent bool
	rate  apd.Decimal
}

func (f *flow) plan(day terms.Date, m money.Money) {
	if f.planned[day] == nil {
		f.planned[day] = &base.ApdSum{}
	}
	f.planned[day].Add(m)
}

// Forecast gives the balances expected over the next months of the open accounts the caller reads.
func (s *Service) Forecast(ctx context.Context, who store.Who, months int) (out ForecastReport, err error) {
	if months != 3 && months != 6 && months != 12 {
		return out, base.Invalid("months")
	}
	out.Lines = []ForecastLine{}
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		today, err := s.db.Today(ctx, tx)
		if err != nil {
			return err
		}
		// Calendar months, the end of a short month kept.
		until := Rule{Every: 1, Unit: "month"}.nth(today, months)
		out.Until = terms.Date(until.Format(time.DateOnly))
		accounts, err := s.flows(ctx, tx)
		if err != nil {
			return err
		}
		series, err := s.LoadSeriesTx(ctx, tx, uuid.Nil())
		if err != nil {
			return err
		}
		if err := s.planned(ctx, tx, accounts, series, today, out.Until); err != nil {
			return err
		}
		if err := s.habits(ctx, tx, accounts, series, today); err != nil {
			return err
		}

		out.Lines, out.OutOfRange, err = forecastLines(accounts, today, until)
		return err
	})
	return out, err
}

// flows reads the open accounts the caller reads, with their balance today.
func (s *Service) flows(ctx context.Context, tx pgx.Tx) ([]*flow, error) {
	level := ""
	if !s.db.SkipAccessChecks() {
		level = " AND x.level >= 2"
	}
	rows, err := tx.Query(ctx, `SELECT a.id, a.name, a.currency, `+accounts.InTotal+`, a.type, balance_today(a.id)::text,
		CASE WHEN v.minimum_currency = a.currency THEN v.minimum::text END
		FROM account a
		JOIN account_access x ON x.space_id = a.space_id AND x.account_id = a.id AND x.user_id = `+base.CurUser+`
		LEFT JOIN account_view v ON v.space_id = a.space_id AND v.account_id = a.id AND v.user_id = `+base.CurUser+`
		WHERE a.space_id = `+base.CurSpace+` AND a.closed_at IS NULL`+level+`
		ORDER BY coalesce(v.position, 0), a.name, a.id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (*flow, error) {
		f := &flow{planned: map[terms.Date]*base.ApdSum{}}
		var balance string
		var minimum *string
		if err := row.Scan(&f.id, &f.name, &f.currency, &f.inTotal, &f.kind, &balance, &minimum); err != nil {
			return nil, err
		}
		if _, _, err := base.Exact.SetString(&f.today, balance); err != nil {
			return nil, err
		}
		if minimum != nil {
			m, err := money.Parse(*minimum, f.currency)
			if err != nil {
				return nil, err
			}
			f.minimum = &m
		}
		return f, nil
	})
}

// planned puts on each account what is still to come: the planned operations, and the days of the
// series that are not written. What is late, or due today, is expected tomorrow.
func (s *Service) planned(ctx context.Context, tx pgx.Tx, accounts []*flow, list []Series, today time.Time, until terms.Date) error {
	of := map[uuid.UUID]*flow{}
	for _, f := range accounts {
		of[f.id] = f
	}
	day := terms.Date(today.Format(time.DateOnly))
	tomorrow := base.AddDays(day, 1)
	rows, err := tx.Query(ctx, `SELECT o.account_id, greatest(o.op_date, $1::text::date)::text, sum(o.amount)::text
		FROM operation o WHERE o.space_id = `+base.CurSpace+s.db.Readable("o")+` AND o.state = 'planned' AND o.op_date <= $2::text::date
		GROUP BY 1, 2`, string(tomorrow), string(until))
	if err != nil {
		return err
	}
	var account uuid.UUID
	var on terms.Date
	var sum string
	if _, err := pgx.ForEachRow(rows, []any{&account, &on, &sum}, func() error {
		f := of[account]
		if f == nil {
			return nil
		}
		m := money.Money{Currency: f.currency}
		if _, _, err := base.Exact.SetString(&m.Amount, sum); err != nil {
			return err
		}
		f.plan(on, m)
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
		if se.Stopped != nil {
			// Counted when a day of the forecast is missing, so that the screen can say so.
			if len(se.unheld(marks, day, until)) > 0 {
				for _, account := range se.Accounts() {
					if f := of[account]; f != nil {
						f.stopped = append(f.stopped, se.ID)
					}
				}
			}
			continue
		}
		coming, err := se.unwritten(marks, day, until)
		if err != nil {
			return err
		}
		for _, w := range coming {
			// An account that changed currency since makes the series write nothing.
			if f := of[w.account]; f != nil && f.currency == w.amount.Currency {
				f.plan(max(w.on, tomorrow), w.amount)
			}
		}
	}
	return nil
}

// toWrite is one side of a day that a series has still to write.
type toWrite struct {
	on      terms.Date
	account uuid.UUID
	amount  money.Money
}

// past is one operation of the months that habits are read from, as far as one side of it counts.
type past struct {
	id         uuid.UUID
	day        terms.Date
	account    uuid.UUID
	amount     apd.Decimal
	payee      *uuid.UUID
	categories []uuid.UUID
	spent      bool
	sum        apd.Decimal
	// ends is the day a series that has not begun takes this payment over; empty, none.
	ends terms.Date
}

// habits sets what an average day spends and receives on each account with enough history.
func (s *Service) habits(ctx context.Context, tx pgx.Tx, accounts []*flow, list []Series, today time.Time) error {
	end := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)
	ids := make([]uuid.UUID, len(accounts))
	for i, f := range accounts {
		ids[i] = f.id
	}
	// The history of an account begins with its first posted operation: its month counts from the 1st only.
	rows, err := tx.Query(ctx, `SELECT a.id, f.day::text FROM unnest($1::uuid[]) a(id) CROSS JOIN LATERAL
		(SELECT min(o.op_date) AS day FROM operation o WHERE o.space_id = `+base.CurSpace+s.db.Readable("o")+`
		AND o.account_id = a.id AND o.state = 'posted') f WHERE f.day IS NOT NULL`, ids)
	if err != nil {
		return err
	}
	since := map[uuid.UUID]time.Time{}
	var id uuid.UUID
	var first terms.Date
	if _, err := pgx.ForEachRow(rows, []any{&id, &first}, func() error {
		day, err := time.Parse(time.DateOnly, string(first))
		since[id] = wholeMonthFrom(day)
		return err
	}); err != nil {
		return err
	}

	running, err := s.running(ctx, tx, list, today)
	if err != nil {
		return err
	}
	rows, err = tx.Query(ctx, `SELECT o.id, o.account_id, o.amount::text, o.payee_id,
		coalesce(array_agg(DISTINCT s.category_id) FILTER (WHERE s.category_id IS NOT NULL), '{}'),
		x.spent, o.op_date::text, sum(s.amount)::text
		FROM operation o
		JOIN split s ON s.space_id = o.space_id AND s.operation_id = o.id AND s.kind = 'category' AND NOT s.excluded
		LEFT JOIN category c ON c.space_id = s.space_id AND c.id = s.category_id
		CROSS JOIN LATERAL (SELECT `+entries.SpentSide+` AS spent) x
		WHERE o.space_id = `+base.CurSpace+s.db.Readable("o")+` AND o.state = 'posted'
		AND o.account_id = ANY($1) AND o.op_date >= $2::date AND o.op_date < $3::date AND o.project_id IS NULL
		AND NOT EXISTS (SELECT FROM trade t WHERE t.space_id = o.space_id AND t.operation_id = o.id)
		AND NOT EXISTS (SELECT FROM schedule_occurrence m JOIN schedule se ON se.space_id = m.space_id AND se.id = m.schedule_id
		  WHERE m.space_id = o.space_id AND m.operation_id = o.id`+s.ReadableSeries("se")+`)
		GROUP BY o.space_id, o.id, x.spent`, ids, end.AddDate(0, -habitMonths, 0), end)
	if err != nil {
		return err
	}
	lines := map[uuid.UUID][]past{}
	var p past
	var amount, sum string
	var on terms.Date
	if _, err := pgx.ForEachRow(rows, []any{&p.id, &p.account, &amount, &p.payee, &p.categories, &p.spent, &on, &sum}, func() error {
		day, err := time.Parse(time.DateOnly, string(on))
		if err != nil || day.Before(since[p.account]) {
			return err
		}
		x := past{id: p.id, day: on, account: p.account, payee: base.Clone(p.payee), categories: slices.Clone(p.categories), spent: p.spent}
		if _, _, err := base.Exact.SetString(&x.amount, amount); err != nil {
			return err
		}
		if _, _, err := base.Exact.SetString(&x.sum, sum); err != nil {
			return err
		}
		x, habit := x.besides(running)
		if !habit {
			return nil
		}
		lines[x.account] = append(lines[x.account], x)
		return nil
	}); err != nil {
		return err
	}

	for _, f := range accounts {
		if start, ok := since[f.id]; ok {
			if f.averageDay, err = habitsOf(lines[f.id], start, end); err != nil {
				return err
			}
		}
	}
	return nil
}

// payment is what a series now running writes on an account: an operation that looks like it is that
// payment, entered without the series.
type payment struct {
	account    uuid.UUID
	payee      *uuid.UUID
	categories []uuid.UUID
	amount     apd.Decimal
	margin     apd.Decimal
	// from is the first day of a series that has not begun; empty once it has.
	from terms.Date
}

// running reads what the series now running write, as the books name it today: a payee merged, a
// category replaced. One query for all: asking series by series costs too much.
func (s *Service) running(ctx context.Context, tx pgx.Tx, list []Series, today time.Time) (out []payment, err error) {
	out, err = writtenBy(list, terms.Date(today.Format(time.DateOnly)))
	if err != nil {
		return nil, err
	}
	var payees, categories []uuid.UUID
	for _, x := range out {
		if x.payee != nil {
			payees = append(payees, *x.payee)
		}
		categories = append(categories, x.categories...)
	}
	now := map[uuid.UUID]uuid.UUID{}
	rows, err := tx.Query(ctx, "SELECT id, coalesce(merged_into, id) FROM payee WHERE space_id = "+base.CurSpace+
		" AND id = ANY($1) UNION ALL SELECT c, follow_category(c) FROM unnest($2::uuid[]) c", payees, categories)
	if err != nil {
		return nil, err
	}
	var was uuid.UUID
	var is *uuid.UUID
	if _, err := pgx.ForEachRow(rows, []any{&was, &is}, func() error {
		if is != nil {
			now[was] = *is
		}
		return nil
	}); err != nil {
		return nil, err
	}
	return renamed(out, now), nil
}
