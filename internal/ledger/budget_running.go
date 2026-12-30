package ledger

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"time"
	"uuid"

	"github.com/cockroachdb/apd/v3"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// RunningQuery selects what is added up: either the posted lines of a category, as the operation list
// selects them for one side and currency, or what the line of a budget counts in the period that holds
// Date (today without one). With Budget, only Line and Date are read.
type RunningQuery struct {
	From, To terms.Date
	Category *uuid.UUID
	// Subcategories takes those of Category with it; Uncategorized selects the lines without one.
	Subcategories, Uncategorized bool
	// Side is "spent" or "received".
	Side, Currency string
	// Among keeps the lines of these accounts only; empty, all.
	Among        []uuid.UUID
	Budget, Line *uuid.UUID
	Date         terms.Date
}

// Running is what was added up from From, at the end of each step; the last point is To. A category
// without anything to add has no point, a budget line has them at zero once its period has begun. Months
// is of a category alone, Planned of a budget line, what is carried over included.
type Running struct {
	From    terms.Date      `json:"from"`
	To      terms.Date      `json:"to"`
	Points  []NetWorthPoint `json:"points"`
	Months  []MonthTotal    `json:"months,omitempty"`
	Planned *money.Money    `json:"planned,omitempty"`
}

// MonthTotal is what the days of one calendar month (YYYY-MM) within From and To add up to; Total is
// absent when no amount can hold it.
type MonthTotal struct {
	Month string       `json:"month"`
	Total *money.Money `json:"total,omitempty"`
}

// RunningTotal adds up a category or a budget line day by day, in steps as those of NetWorth's "auto".
// It ends at To, at most today, and without From begins with the first operation. An operation can be
// posted a day ahead: the last point holds it, as the list and the report do.
func (s *Service) RunningTotal(ctx context.Context, who store.Who, q RunningQuery) (out Running, err error) {
	out.Points = []NetWorthPoint{}
	if q.Budget != nil || q.Line != nil {
		if q.Budget == nil || q.Line == nil {
			return out, base.Invalid("line")
		}
		err = s.db.Read(ctx, who, func(tx pgx.Tx) error { return s.runningLine(ctx, tx, q, &out) })
		return out, err
	}
	if q.Category == nil && !q.Uncategorized {
		return out, base.Invalid("category")
	}
	if q.Side != "spent" && q.Side != "received" {
		return out, base.Invalid("side")
	}
	if _, err := money.Parse("0", q.Currency); err != nil {
		return out, base.Invalid("currency")
	}
	w, err := s.Selection(q.From, q.To)
	if err != nil {
		return out, err
	}
	w.Add("o.currency = ?", q.Currency)
	if len(q.Among) > 0 {
		w.Add("o.account_id = ANY(?)", q.Among)
	}
	// The lines of the operation list, so that the two cannot differ.
	f := entries.ListFilter{Category: q.Category, Subcategories: q.Subcategories, Uncategorized: q.Uncategorized, Side: q.Side}
	category := ""
	if q.Category != nil {
		w.Args = append(w.Args, *q.Category)
		category = "$" + strconv.Itoa(len(w.Args))
	}
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		last, err := s.db.Today(ctx, tx)
		if err != nil {
			return err
		}
		if to, _ := time.Parse(time.DateOnly, string(q.To)); q.To != "" && to.Before(last) {
			last = to
		}
		sum := "sum(m.amount)"
		if q.Side == "spent" {
			sum = "-sum(m.amount)"
		}
		rows, err := tx.Query(ctx, "SELECT o.op_date, ("+sum+")::text FROM operation o JOIN ("+f.Lines(category, "")+
			") m ON m.operation_id = o.id WHERE o.state = 'posted' AND "+w.SQL.String()+" GROUP BY o.op_date", w.Args...)
		if err != nil {
			return err
		}
		byDay := map[time.Time]*apd.Decimal{}
		var day time.Time
		var value string
		if _, err := pgx.ForEachRow(rows, []any{&day, &value}, func() error {
			d, _, err := base.Exact.NewFromString(value)
			if err != nil {
				return err
			}
			byDay[day] = d
			return nil
		}); err != nil {
			return err
		}
		out = daysRunning(byDay, q.From, last, q.Currency)
		return nil
	})
	return out, err
}

// daysRunning is the running total of a category, up to last, from what it has on each day; from "" is
// the first of those days.
func daysRunning(byDay map[time.Time]*apd.Decimal, from terms.Date, last time.Time, currency string) Running {
	first, _ := time.Parse(time.DateOnly, string(from))
	if from == "" {
		first = last
		if len(byDay) > 0 {
			if d := slices.MinFunc(slices.Collect(maps.Keys(byDay)), time.Time.Compare); d.Before(last) {
				first = d
			}
		}
	}
	out := Running{From: Day2date(first), To: Day2date(last), Points: []NetWorthPoint{}}
	if first.After(last) {
		out.To = out.From
	}
	if len(byDay) > 0 {
		out.Points = addedUp(byDay, first, last, currency)
		out.Months = monthTotals(byDay, first, last, currency)
	}
	return out
}

// runningLine is RunningTotal for the line of a budget: each entry that the line counts in the period,
// one shifted from before it on its first day and one from after it on its last.
func (s *Service) runningLine(ctx context.Context, tx pgx.Tx, q RunningQuery, out *Running) error {
	b, err := s.budget(ctx, tx, *q.Budget)
	if err != nil {
		return err
	}
	want := slices.IndexFunc(b.Lines, func(l budgetLine) bool { return l.ID == *q.Line })
	if want < 0 {
		return terms.ErrNotFound
	}
	asOf, err := s.asOf(ctx, tx, q.Date)
	if err != nil {
		return err
	}
	today, err := s.db.Today(ctx, tx)
	if err != nil {
		return err
	}
	parents, err := parentsOf(ctx, tx)
	if err != nil {
		return err
	}
	entries, _, err := s.budgetEntries(ctx, tx, b, asOf, today, "posted", false)
	if err != nil {
		return err
	}
	*out, err = lineRunning(b, want, parents, entries, asOf, today)
	return err
}

// lineRunning is the running total of the line want of b, in its period that holds asOf, from the posted
// entries of the budget.
func lineRunning(b *budgetRow, want int, parents map[uuid.UUID]uuid.UUID, entries []budgetEntry, asOf, today time.Time) (Running, error) {
	out := Running{Points: []NetWorthPoint{}}
	l := b.Lines[want]
	k := l.shown(asOf)
	first, last := l.periodStart(k), l.periodStart(k+1).AddDate(0, 0, -1)
	// Under way, the period stops today.
	if !first.After(today) && today.Before(last) {
		last = today
	}
	byDay := map[time.Time]*apd.Decimal{}
	for _, e := range entries {
		if i, period := assign(b.Lines, parents, e); i == want && period == k {
			base.AddTo(byDay, e.day, &e.value)
		}
	}
	amount := l.amountAt(k)
	carried := l.carried(k, spread(b.Lines, parents, entries)[want])
	if _, err := base.Sum.Add(&amount, &amount, &carried); err != nil {
		return out, err
	}
	out.Planned = AsMoney(&amount, b.Currency)
	out.From, out.To = Day2date(first), Day2date(last)
	// A period that has not begun has no day to show.
	if !first.After(today) {
		out.Points = addedUp(byDay, first, last, b.Currency)
	}
	return out, nil
}

// totalsAt gives the sum of byDay at the end of each of days, which are in order: what is before the
// first is in it, and what is after the last is in that one.
func totalsAt(byDay map[time.Time]*apd.Decimal, days []time.Time) []apd.Decimal {
	held := slices.SortedFunc(maps.Keys(byDay), time.Time.Compare)
	out := make([]apd.Decimal, len(days))
	var total apd.Decimal
	for i, day := range days {
		for len(held) > 0 && (i == len(days)-1 || !held[0].After(day)) {
			_, _ = base.Sum.Add(&total, &total, byDay[held[0]])
			held = held[1:]
		}
		out[i].Set(&total)
	}
	return out
}

// addedUp gives the running total at the end of each step from first to last, none when first is after
// last. A sum that no amount can hold is a point without one.
func addedUp(byDay map[time.Time]*apd.Decimal, first, last time.Time, currency string) []NetWorthPoint {
	points := []NetWorthPoint{}
	if first.After(last) {
		return points
	}
	step := base.Finest(first, last)
	var days []time.Time
	if months, long := base.StepMonths[step]; long {
		days = base.Ends(first, last, months)
	} else {
		days = base.BackTo(first, last, base.StepDays[step].Days)
	}
	for i, total := range totalsAt(byDay, days) {
		points = append(points, NetWorthPoint{Date: Day2date(days[i]), Balance: AsMoney(&total, currency)})
	}
	return points
}

// monthTotals is the difference of the running total over each calendar month from first to last, so
// that the months add up to the last point. None beyond maxShort of them, as for the points: a day typed
// far in the past would give thousands.
func monthTotals(byDay map[time.Time]*apd.Decimal, first, last time.Time, currency string) []MonthTotal {
	if first.After(last) {
		return nil
	}
	days := base.Ends(first, last, 1)
	if len(days) > base.MaxShort {
		return nil
	}
	totals := totalsAt(byDay, days)
	out := make([]MonthTotal, len(days))
	for i := range days {
		var before, of apd.Decimal
		if i > 0 {
			before = totals[i-1]
		}
		_, _ = base.Sum.Sub(&of, &totals[i], &before)
		out[i] = MonthTotal{days[i].Format("2006-01"), AsMoney(&of, currency)}
	}
	return out
}
