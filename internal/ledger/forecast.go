package ledger

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"time"
	"uuid"

	"github.com/cockroachdb/apd/v3"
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
	Date    Date        `json:"date"`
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
	Date   Date        `json:"date"`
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
	Below      Date         `json:"below,omitempty"`
	BelowAbout bool         `json:"below_about,omitempty"`
	LeftOut    *Exceptional `json:"left_out,omitempty"`
	// Stopped counts the series of these accounts that are stopped: their days to come are not counted.
	Stopped int `json:"stopped,omitempty"`
}

// ForecastReport has, per currency, the line of the currency when it has several accounts, then theirs.
type ForecastReport struct {
	Until      Date           `json:"until"`
	Lines      []ForecastLine `json:"lines"`
	OutOfRange []string       `json:"out_of_range,omitempty"`
}

// flow is what moves one account: its balance today, what is planned per day, and what an average day
// spends and receives, nil when the history is too short.
type flow struct {
	id              uuid.UUID
	name, currency  string
	kind            string
	inTotal         bool
	today           apd.Decimal
	planned         map[Date]*apdSum
	spent, received *apd.Decimal
	months          int
	minimum         *money.Money
	leftOut         []past
	stopped         []uuid.UUID
	drops           []drop
}

// drop is what an average day loses from the day a series begins: what was paid by hand until then.
type drop struct {
	from  Date
	spent bool
	rate  apd.Decimal
}

var exact = apd.BaseContext.WithPrecision(38)

func (f *flow) plan(day Date, m money.Money) {
	if f.planned[day] == nil {
		f.planned[day] = &apdSum{}
	}
	f.planned[day].add(m)
}

// Forecast gives the balances expected over the next months of the open accounts the caller reads.
func (s *Service) Forecast(ctx context.Context, who store.Who, months int) (out ForecastReport, err error) {
	if months != 3 && months != 6 && months != 12 {
		return out, invalid("months")
	}
	out.Lines = []ForecastLine{}
	err = s.read(ctx, who, func(tx pgx.Tx) error {
		today, err := s.today(ctx, tx)
		if err != nil {
			return err
		}
		// Calendar months, the end of a short month kept.
		until := Rule{Every: 1, Unit: "month"}.nth(today, months)
		out.Until = Date(until.Format(time.DateOnly))
		accounts, err := s.flows(ctx, tx)
		if err != nil {
			return err
		}
		series, err := s.loadSeries(ctx, tx, uuid.Nil())
		if err != nil {
			return err
		}
		if err := s.planned(ctx, tx, accounts, series, today, out.Until); err != nil {
			return err
		}
		if err := s.habits(ctx, tx, accounts, series, today); err != nil {
			return err
		}

		byCurrency := map[string][]*flow{}
		for _, f := range accounts {
			byCurrency[f.currency] = append(byCurrency[f.currency], f)
		}
		for _, currency := range slices.Sorted(maps.Keys(byCurrency)) {
			var lines []ForecastLine
			var total []*flow
			for _, f := range byCurrency[currency] {
				if f.inTotal {
					total = append(total, f)
				}
			}
			groups := [][]*flow{}
			if len(total) > 1 {
				groups = append(groups, total)
			}
			own := len(groups)
			for _, f := range byCurrency[currency] {
				groups = append(groups, []*flow{f})
			}
			for i, group := range groups {
				var minimum *money.Money
				if i >= own {
					minimum = group[0].minimum
				}
				line, err := projection(currency, group, today, until, minimum)
				if errors.Is(err, money.ErrAmount) {
					out.OutOfRange = append(out.OutOfRange, currency)
					lines = nil
					break
				}
				if err != nil {
					return err
				}
				if i >= own {
					f := group[0]
					line.Account, line.Name = &f.id, f.name
					if line.Habits != nil {
						line.Habits.Months = f.months
					}
				}
				lines = append(lines, line)
			}
			out.Lines = append(out.Lines, lines...)
		}
		return nil
	})
	return out, err
}

// flows reads the open accounts the caller reads, with their balance today.
func (s *Service) flows(ctx context.Context, tx pgx.Tx) ([]*flow, error) {
	level := ""
	if !s.SkipAccessChecks {
		level = " AND x.level >= 2"
	}
	rows, err := tx.Query(ctx, `SELECT a.id, a.name, a.currency, `+inTotal+`, a.type, balance_today(a.id)::text,
		CASE WHEN v.minimum_currency = a.currency THEN v.minimum::text END
		FROM account a
		JOIN account_access x ON x.space_id = a.space_id AND x.account_id = a.id AND x.user_id = `+curUser+`
		LEFT JOIN account_view v ON v.space_id = a.space_id AND v.account_id = a.id AND v.user_id = `+curUser+`
		WHERE a.space_id = `+curSpace+` AND a.closed_at IS NULL`+level+`
		ORDER BY coalesce(v.position, 0), a.name, a.id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (*flow, error) {
		f := &flow{planned: map[Date]*apdSum{}}
		var balance string
		var minimum *string
		if err := row.Scan(&f.id, &f.name, &f.currency, &f.inTotal, &f.kind, &balance, &minimum); err != nil {
			return nil, err
		}
		if _, _, err := exact.SetString(&f.today, balance); err != nil {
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
func (s *Service) planned(ctx context.Context, tx pgx.Tx, accounts []*flow, list []series, today time.Time, until Date) error {
	of := map[uuid.UUID]*flow{}
	for _, f := range accounts {
		of[f.id] = f
	}
	day := Date(today.Format(time.DateOnly))
	tomorrow := addDays(day, 1)
	rows, err := tx.Query(ctx, `SELECT o.account_id, greatest(o.op_date, $1::text::date)::text, sum(o.amount)::text
		FROM operation o WHERE o.space_id = `+curSpace+s.readable("o")+` AND o.state = 'planned' AND o.op_date <= $2::text::date
		GROUP BY 1, 2`, string(tomorrow), string(until))
	if err != nil {
		return err
	}
	var account uuid.UUID
	var on Date
	var sum string
	if _, err := pgx.ForEachRow(rows, []any{&account, &on, &sum}, func() error {
		f := of[account]
		if f == nil {
			return nil
		}
		m := money.Money{Currency: f.currency}
		if _, _, err := exact.SetString(&m.Amount, sum); err != nil {
			return err
		}
		f.plan(on, m)
		return nil
	}); err != nil {
		return err
	}
	for i := range list {
		se := &list[i]
		marks, err := marksOf(ctx, tx, se.ID)
		if err != nil {
			return err
		}
		if se.Stopped != nil {
			// Counted when a day of the forecast is missing, so that the screen can say so.
			if slices.ContainsFunc(se.Rule.Days(max(se.WriteFrom, day), until), func(d Date) bool { return !se.covers(marks, d) }) {
				for _, account := range se.accounts() {
					if f := of[account]; f != nil {
						f.stopped = append(f.stopped, se.ID)
					}
				}
			}
			continue
		}
		err = se.unwritten(marks, day, until, func(d Date, o *Operation) {
			// An account that changed currency since makes the series write nothing.
			if f := of[o.Account]; f != nil && f.currency == o.Amount.Currency {
				f.plan(max(d, tomorrow), o.Amount)
			}
		})
		if err != nil {
			return err
		}
	}
	return nil
}

// unwritten calls each with the operations that the series has still to write from day to until. Their
// amounts and accounts alone are sure: no name is looked up.
func (se *series) unwritten(marks []mark, day, until Date, each func(Date, *Operation)) error {
	var ops []*Operation
	for _, d := range se.Rule.Days(se.WriteFrom, until) {
		if d < day || se.covers(marks, d) {
			continue
		}
		if ops == nil {
			var err error
			if ops, err = drafts(se, d); err != nil {
				return err
			}
		}
		for _, o := range ops {
			each(d, o)
		}
	}
	return nil
}

// past is one operation of the months that habits are read from, as far as one side of it counts.
type past struct {
	id         uuid.UUID
	day        Date
	account    uuid.UUID
	amount     apd.Decimal
	payee      *uuid.UUID
	categories []uuid.UUID
	spent      bool
	sum        apd.Decimal
	// ends is the day a series that has not begun takes this payment over; empty, none.
	ends Date
}

// habits sets what an average day spends and receives on each account with enough history.
func (s *Service) habits(ctx context.Context, tx pgx.Tx, accounts []*flow, list []series, today time.Time) error {
	end := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)
	ids := make([]uuid.UUID, len(accounts))
	for i, f := range accounts {
		ids[i] = f.id
	}
	// The history of an account begins with its first posted operation: its month counts from the 1st only.
	rows, err := tx.Query(ctx, `SELECT a.id, f.day::text FROM unnest($1::uuid[]) a(id) CROSS JOIN LATERAL
		(SELECT min(o.op_date) AS day FROM operation o WHERE o.space_id = `+curSpace+s.readable("o")+`
		AND o.account_id = a.id AND o.state = 'posted') f WHERE f.day IS NOT NULL`, ids)
	if err != nil {
		return err
	}
	since := map[uuid.UUID]time.Time{}
	var id uuid.UUID
	var first Date
	if _, err := pgx.ForEachRow(rows, []any{&id, &first}, func() error {
		day, err := time.Parse(time.DateOnly, string(first))
		if day.Day() > 1 {
			day = time.Date(day.Year(), day.Month()+1, 1, 0, 0, 0, 0, time.UTC)
		}
		since[id] = day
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
		CROSS JOIN LATERAL (SELECT `+spentSide+` AS spent) x
		WHERE o.space_id = `+curSpace+s.readable("o")+` AND o.state = 'posted'
		AND o.account_id = ANY($1) AND o.op_date >= $2::date AND o.op_date < $3::date
		AND NOT EXISTS (SELECT FROM trade t WHERE t.space_id = o.space_id AND t.operation_id = o.id)
		AND NOT EXISTS (SELECT FROM schedule_occurrence m JOIN schedule se ON se.space_id = m.space_id AND se.id = m.schedule_id
		  WHERE m.space_id = o.space_id AND m.operation_id = o.id`+s.readableSeries("se")+`)
		GROUP BY o.space_id, o.id, x.spent`, ids, end.AddDate(0, -habitMonths, 0), end)
	if err != nil {
		return err
	}
	lines := map[uuid.UUID][]past{}
	var p past
	var amount, sum string
	var on Date
	if _, err := pgx.ForEachRow(rows, []any{&p.id, &p.account, &amount, &p.payee, &p.categories, &p.spent, &on, &sum}, func() error {
		day, err := time.Parse(time.DateOnly, string(on))
		if err != nil || day.Before(since[p.account]) {
			return err
		}
		x := past{id: p.id, day: on, account: p.account, payee: clone(p.payee), categories: slices.Clone(p.categories), spent: p.spent}
		if _, _, err := exact.SetString(&x.amount, amount); err != nil {
			return err
		}
		if _, _, err := exact.SetString(&x.sum, sum); err != nil {
			return err
		}
		// Of a series that has begun it is no habit; of one to come, it is until then.
		for _, series := range running {
			if !x.is(series) {
				continue
			}
			if series.from == "" {
				return nil
			}
			if x.ends == "" || series.from < x.ends {
				x.ends = series.from
			}
		}
		lines[x.account] = append(lines[x.account], x)
		return nil
	}); err != nil {
		return err
	}

	for _, f := range accounts {
		start, ok := since[f.id]
		if !ok {
			continue
		}
		if window := end.AddDate(0, -habitMonths, 0); start.Before(window) {
			start = window
		}
		months := (end.Year()-start.Year())*12 + int(end.Month()-start.Month())
		if months < habitFewest {
			continue
		}
		days := apd.New(int64(end.Sub(start)/(24*time.Hour)), 0)
		f.months = months
		f.spent, f.received = new(apd.Decimal), new(apd.Decimal)
		for _, side := range []struct {
			spent bool
			rate  *apd.Decimal
		}{{true, f.spent}, {false, f.received}} {
			sum, out, err := usual(lines[f.id], side.spent, months)
			f.leftOut = append(f.leftOut, out...)
			if err != nil {
				return err
			}
			if _, err := exact.Quo(side.rate, sum, days); err != nil {
				return err
			}
			for _, p := range lines[f.id] {
				if p.spent != side.spent || p.ends == "" || slices.ContainsFunc(out, func(o past) bool { return o.id == p.id }) {
					continue
				}
				d := drop{from: p.ends, spent: p.spent}
				if _, err := exact.Quo(&d.rate, &p.sum, days); err != nil {
					return err
				}
				f.drops = append(f.drops, d)
			}
		}
	}
	return nil
}

// usual adds up one side without its one-offs, which it also answers: an operation larger than an
// average month of all the others, unless three of them (itself included) reach half its size. What is
// left out counts for nothing in the judgement of the next one.
func usual(lines []past, spent bool, months int) (total *apd.Decimal, out []past, err error) {
	var side []past
	total, size := new(apd.Decimal), new(apd.Decimal)
	abs := func(p past) *apd.Decimal { return new(apd.Decimal).Abs(&p.sum) }
	for _, p := range lines {
		if p.spent != spent {
			continue
		}
		side = append(side, p)
		if _, err := exact.Add(total, total, &p.sum); err != nil {
			return nil, nil, err
		}
		if _, err := exact.Add(size, size, abs(p)); err != nil {
			return nil, nil, err
		}
	}
	slices.SortStableFunc(side, func(a, b past) int { return abs(b).Cmp(abs(a)) })
	two, n := apd.New(2, 0), apd.New(int64(months), 0)
	// Only the two largest can have fewer than three at half their size.
	for i := range min(2, len(side)) {
		big := abs(side[i])
		var often bool
		if len(side) > 2 {
			twice := new(apd.Decimal)
			if _, err := exact.Mul(twice, abs(side[2]), two); err != nil {
				return nil, nil, err
			}
			often = twice.Cmp(big) >= 0
		}
		rest, month := new(apd.Decimal), new(apd.Decimal)
		if _, err := exact.Sub(rest, size, big); err != nil {
			return nil, nil, err
		}
		if _, err := exact.Mul(month, big, n); err != nil {
			return nil, nil, err
		}
		if !often && month.Cmp(rest) > 0 {
			if _, err := exact.Sub(total, total, &side[i].sum); err != nil {
				return nil, nil, err
			}
			size = rest
			out = append(out, side[i])
		}
	}
	return total, out, nil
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
	from Date
}

// running reads what the series now running write, as the books name it today: a payee merged, a
// category replaced. One query for all: asking series by series costs too much.
func (s *Service) running(ctx context.Context, tx pgx.Tx, list []series, today time.Time) (out []payment, err error) {
	day := Date(today.Format(time.DateOnly))
	var payees, categories []uuid.UUID
	for i := range list {
		se := &list[i]
		if se.Stopped != nil || se.Rule.ended(day) {
			continue
		}
		ops, err := drafts(se, day)
		if err != nil {
			return nil, err
		}
		var tolerance apd.Decimal
		if _, _, err := exact.SetString(&tolerance, se.Tolerance); err != nil {
			return nil, err
		}
		for _, o := range ops {
			x := payment{account: o.Account, payee: se.Template.PayeeID, amount: o.Amount.Amount}
			if se.Rule.Start > day {
				x.from = se.Rule.Start
			}
			for _, line := range o.Splits {
				if line.Kind == "category" && line.Category != nil {
					x.categories = append(x.categories, *line.Category)
				}
			}
			// A tenth, so that a price that went up is still the same payment.
			if _, err := exact.Mul(&x.margin, new(apd.Decimal).Abs(&x.amount), apd.New(1, -1)); err != nil {
				return nil, err
			}
			if tolerance.Cmp(&x.margin) > 0 {
				x.margin = tolerance
			}
			if x.payee != nil {
				payees = append(payees, *x.payee)
			}
			categories = append(categories, x.categories...)
			out = append(out, x)
		}
	}
	now := map[uuid.UUID]uuid.UUID{}
	rows, err := tx.Query(ctx, "SELECT id, coalesce(merged_into, id) FROM payee WHERE space_id = "+curSpace+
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
	for i := range out {
		if id := out[i].payee; id != nil {
			if to, ok := now[*id]; ok {
				out[i].payee = &to
			}
		}
		for j, c := range out[i].categories {
			if to, ok := now[c]; ok {
				out[i].categories[j] = to
			}
		}
	}
	return out, nil
}

// is reports that p is on the account of x, to its payee (without one, in its categories) and of
// about its amount.
func (p past) is(x payment) bool {
	if p.account != x.account || !same(p.payee, x.payee) {
		return false
	}
	if p.payee == nil && (len(x.categories) != len(p.categories) || slices.ContainsFunc(x.categories, func(c uuid.UUID) bool {
		return !slices.Contains(p.categories, c)
	})) {
		return false
	}
	var gap apd.Decimal
	if _, err := exact.Sub(&gap, &p.amount, &x.amount); err != nil {
		return false
	}
	return gap.Abs(&gap).Cmp(&x.margin) <= 0
}

// projection walks the days from today to until over the accounts of group, taken as one.
func projection(currency string, group []*flow, today, until time.Time, minimum *money.Money) (line ForecastLine, err error) {
	line = ForecastLine{Currency: currency, Minimum: minimum, Points: []ForecastPoint{}}
	balance, spent, received := new(apd.Decimal), new(apd.Decimal), new(apd.Decimal)
	habits := false
	planned := map[Date]*apdSum{}
	stopped := map[uuid.UUID]bool{}
	var leftOut []past
	var drops []drop
	for _, f := range group {
		drops = append(drops, f.drops...)
		leftOut = append(leftOut, f.leftOut...)
		for _, id := range f.stopped {
			stopped[id] = true
		}
		if _, err := exact.Add(balance, balance, &f.today); err != nil {
			return line, err
		}
		for day, sum := range f.planned {
			if planned[day] == nil {
				planned[day] = &apdSum{}
			}
			planned[day].add(money.Money{Amount: sum.sum})
		}
		if f.spent == nil {
			line.WithoutHabits++
			continue
		}
		habits = true
		if _, err := exact.Add(spent, spent, f.spent); err != nil {
			return line, err
		}
		if _, err := exact.Add(received, received, f.received); err != nil {
			return line, err
		}
	}
	if line.Today, err = money.Round(*balance, currency); err != nil {
		return line, err
	}
	line.Stopped = len(stopped)
	if line.LeftOut, err = exceptional(currency, leftOut); err != nil {
		return line, err
	}
	line.Estimated = !spent.IsZero() || !received.IsZero()
	// said rounds what habits are part of; what is real or planned stays exact.
	said := func(m money.Money, k int) (money.Money, error) {
		if !line.Estimated || k == 0 {
			return m, nil
		}
		return roundEstimate(m, apd.RoundHalfEven)
	}
	ahead := &apdSum{}
	var habit Habits
	var lowest money.Money
	// The first day that what is planned alone would be under the minimum.
	var plannedBelow Date
	days := 0
	var spentSoFar, receivedSoFar apd.Decimal
	for k, day := 0, today; !day.After(until); k, day = k+1, day.AddDate(0, 0, 1) {
		date := Date(day.Format(time.DateOnly))
		if p := planned[date]; p != nil {
			ahead.add(money.Money{Amount: p.sum})
		}
		// The average days gone by, added up and then rounded once: cents do not drift.
		for _, side := range []struct {
			spent bool
			rate  *apd.Decimal
			sum   *apd.Decimal
			into  *money.Money
		}{{true, spent, &spentSoFar, &habit.Spent}, {false, received, &receivedSoFar, &habit.Received}} {
			if k > 0 {
				today := new(apd.Decimal).Set(side.rate)
				for _, d := range drops {
					if d.spent == side.spent && d.from <= date {
						if _, err := exact.Sub(today, today, &d.rate); err != nil {
							return line, err
						}
					}
				}
				if _, err := exact.Add(side.sum, side.sum, today); err != nil {
					return line, err
				}
			}
			// Far below a cent: what the adding up of an endless quotient leaves short of a half.
			var x apd.Decimal
			if _, err := exact.Quantize(&x, side.sum, -20); err != nil {
				return line, err
			}
			if *side.into, err = money.Round(x, currency); err != nil {
				return line, err
			}
		}
		sum := apdSum{}
		for _, m := range []money.Money{line.Today, {Amount: ahead.sum}, habit.Spent, habit.Received} {
			sum.add(m)
		}
		at, err := money.Round(sum.sum, currency)
		if err != nil {
			return line, err
		}
		days = k
		shown, err := said(at, k)
		if err != nil {
			return line, err
		}
		point := ForecastPoint{date, shown}
		// The exact balances are compared, the rounded ones said.
		if k == 0 || at.Amount.Cmp(&lowest.Amount) < 0 {
			lowest, line.Lowest = at, point
		}
		if minimum != nil && plannedBelow == "" {
			without := apdSum{}
			without.add(line.Today)
			without.add(money.Money{Amount: ahead.sum})
			if without.sum.Cmp(&minimum.Amount) < 0 {
				plannedBelow = date
			}
		}
		if minimum != nil && line.Below == "" && at.Amount.Cmp(&minimum.Amount) < 0 {
			line.Below = date
		}
		if k == 0 || !day.Before(until) || planned[date] != nil || planned[addDays(date, 1)] != nil {
			line.Points = append(line.Points, point)
		}
		line.End = shown
	}
	line.BelowAbout = line.Below != "" && line.Below != plannedBelow
	// Under the minimum, the lowest point is rounded away from it: it must not read as the minimum.
	if minimum != nil && line.Estimated && line.Lowest.Date != Date(today.Format(time.DateOnly)) &&
		lowest.Amount.Cmp(&minimum.Amount) < 0 {
		if line.Lowest.Balance, err = roundEstimate(lowest, apd.RoundFloor); err != nil {
			return line, err
		}
	}
	if line.Planned, err = money.Round(ahead.sum, currency); err != nil {
		return line, err
	}
	if habits {
		if habit.Spent, err = said(habit.Spent, days); err != nil {
			return line, err
		}
		if habit.Received, err = said(habit.Received, days); err != nil {
			return line, err
		}
		line.Habits = &habit
	}
	return line, nil
}

// roundEstimate rounds an estimate to the ten of the currency, to the hundred from 10 000. What would
// become zero is kept: a zero is a zero.
func roundEstimate(m money.Money, rounding apd.Rounder) (money.Money, error) {
	step := int32(1)
	if new(apd.Decimal).Abs(&m.Amount).Cmp(apd.New(1, 4)) >= 0 {
		step = 2
	}
	rounded := *exact
	rounded.Rounding = rounding
	var x apd.Decimal
	if _, err := rounded.Quantize(&x, &m.Amount, step); err != nil {
		return money.Money{}, err
	}
	if x.IsZero() {
		return m, nil
	}
	return money.Round(x, m.Currency)
}

// exceptional says what was left out, by day; nil when nothing was.
func exceptional(currency string, list []past) (*Exceptional, error) {
	if len(list) == 0 {
		return nil, nil
	}
	slices.SortStableFunc(list, func(a, b past) int { return cmp.Compare(a.day, b.day) })
	out := &Exceptional{}
	var spent, received apdSum
	for _, p := range list {
		m, err := money.Round(p.sum, currency)
		if err != nil {
			return nil, err
		}
		if p.spent {
			spent.add(m)
		} else {
			received.add(m)
		}
		out.Operations = append(out.Operations, ExceptionOp{p.id, p.day, m})
	}
	var err error
	if out.Spent, err = money.Round(spent.sum, currency); err != nil {
		return nil, err
	}
	out.Received, err = money.Round(received.sum, currency)
	return out, err
}
