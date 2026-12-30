package ledger

import (
	"cmp"
	"errors"
	"maps"
	"slices"
	"time"
	"uuid"

	"github.com/cockroachdb/apd/v3"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
)

// The computations of the forecast: nothing here reads the database or the clock.

// forecastLines projects the accounts, currency by currency. A currency with a figure that no amount can
// hold has no line and is named.
func forecastLines(accounts []*flow, today, until time.Time) (out []ForecastLine, outOfRange []string, err error) {
	out = []ForecastLine{}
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
				outOfRange = append(outOfRange, currency)
				lines = nil
				break
			}
			if err != nil {
				return nil, nil, err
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
		out = append(out, lines...)
	}
	return out, outOfRange, nil
}

// unwritten are the operations that the series has still to write from day to until, day by day. Their
// amounts and accounts alone are sure: no name is looked up.
func (se *Series) unwritten(marks []Mark, day, until terms.Date) (out []toWrite, err error) {
	var ops []*entries.Operation
	for _, d := range se.unheld(marks, day, until) {
		if ops == nil {
			if ops, err = drafts(se, d); err != nil {
				return nil, err
			}
		}
		for _, o := range ops {
			out = append(out, toWrite{d, o.Account, o.Amount})
		}
	}
	return out, nil
}

// wholeMonthFrom is the first day of the first month that a history begun on day has whole.
func wholeMonthFrom(day time.Time) time.Time {
	if day.Day() > 1 {
		return time.Date(day.Year(), day.Month()+1, 1, 0, 0, 0, 0, time.UTC)
	}
	return day
}

// habitsOf is what an average day spends and receives, from the payments of the whole months between start
// and end. With fewer than habitFewest of them there is none.
func habitsOf(lines []past, start, end time.Time) (out averageDay, err error) {
	if window := end.AddDate(0, -habitMonths, 0); start.Before(window) {
		start = window
	}
	months := (end.Year()-start.Year())*12 + int(end.Month()-start.Month())
	if months < habitFewest {
		return out, nil
	}
	days := apd.New(int64(end.Sub(start)/(24*time.Hour)), 0)
	out.months = months
	out.spent, out.received = new(apd.Decimal), new(apd.Decimal)
	for _, side := range []struct {
		spent bool
		rate  *apd.Decimal
	}{{true, out.spent}, {false, out.received}} {
		sum, oneOffs, err := usual(lines, side.spent, months)
		out.leftOut = append(out.leftOut, oneOffs...)
		if err != nil {
			return averageDay{}, err
		}
		if _, err := base.Exact.Quo(side.rate, sum, days); err != nil {
			return averageDay{}, err
		}
		for _, p := range lines {
			if p.spent != side.spent || p.ends == "" || slices.ContainsFunc(oneOffs, func(o past) bool { return o.id == p.id }) {
				continue
			}
			d := drop{from: p.ends, spent: p.spent}
			if _, err := base.Exact.Quo(&d.rate, &p.sum, days); err != nil {
				return averageDay{}, err
			}
			out.drops = append(out.drops, d)
		}
	}
	return out, nil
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
		if _, err := base.Exact.Add(total, total, &p.sum); err != nil {
			return nil, nil, err
		}
		if _, err := base.Exact.Add(size, size, abs(p)); err != nil {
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
			if _, err := base.Exact.Mul(twice, abs(side[2]), two); err != nil {
				return nil, nil, err
			}
			often = twice.Cmp(big) >= 0
		}
		rest, month := new(apd.Decimal), new(apd.Decimal)
		if _, err := base.Exact.Sub(rest, size, big); err != nil {
			return nil, nil, err
		}
		if _, err := base.Exact.Mul(month, big, n); err != nil {
			return nil, nil, err
		}
		if !often && month.Cmp(rest) > 0 {
			if _, err := base.Exact.Sub(total, total, &side[i].sum); err != nil {
				return nil, nil, err
			}
			size = rest
			out = append(out, side[i])
		}
	}
	return total, out, nil
}

// writtenBy is what the series that still run on day write, in the names they were given.
func writtenBy(list []Series, day terms.Date) (out []payment, err error) {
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
		if _, _, err := base.Exact.SetString(&tolerance, se.Tolerance); err != nil {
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
			if _, err := base.Exact.Mul(&x.margin, new(apd.Decimal).Abs(&x.amount), apd.New(1, -1)); err != nil {
				return nil, err
			}
			if tolerance.Cmp(&x.margin) > 0 {
				x.margin = tolerance
			}
			out = append(out, x)
		}
	}
	return out, nil
}

// renamed are the payments under the payees and categories that theirs have become.
func renamed(list []payment, now map[uuid.UUID]uuid.UUID) []payment {
	out := slices.Clone(list)
	for i := range out {
		if id := out[i].payee; id != nil {
			if to, ok := now[*id]; ok {
				out[i].payee = &to
			}
		}
		out[i].categories = slices.Clone(out[i].categories)
		for j, c := range out[i].categories {
			if to, ok := now[c]; ok {
				out[i].categories[j] = to
			}
		}
	}
	return out
}

// is reports that p is on the account of x, to its payee (without one, in its categories) and of
// about its amount.
func (p past) is(x payment) bool {
	if p.account != x.account || !entries.Same(p.payee, x.payee) {
		return false
	}
	if p.payee == nil && (len(x.categories) != len(p.categories) || slices.ContainsFunc(x.categories, func(c uuid.UUID) bool {
		return !slices.Contains(p.categories, c)
	})) {
		return false
	}
	var gap apd.Decimal
	if _, err := base.Exact.Sub(&gap, &p.amount, &x.amount); err != nil {
		return false
	}
	return gap.Abs(&gap).Cmp(&x.margin) <= 0
}

// besides is p as a habit beside the payments of the series now running: of a series that has begun it
// is none; of one to come, it is one until then.
func (p past) besides(running []payment) (past, bool) {
	for _, series := range running {
		if !p.is(series) {
			continue
		}
		if series.from == "" {
			return p, false
		}
		if p.ends == "" || series.from < p.ends {
			p.ends = series.from
		}
	}
	return p, true
}

// projection walks the days from today to until over the accounts of group, taken as one.
func projection(currency string, group []*flow, today, until time.Time, minimum *money.Money) (line ForecastLine, err error) {
	line = ForecastLine{Currency: currency, Minimum: minimum, Points: []ForecastPoint{}}
	all, without, err := together(group)
	if err != nil {
		return line, err
	}
	line.WithoutHabits = without
	habits := without < len(group)
	spent, received, planned, drops := all.spent, all.received, all.planned, all.drops
	if line.Today, err = money.Round(all.today, currency); err != nil {
		return line, err
	}
	stopped := map[uuid.UUID]bool{}
	for _, id := range all.stopped {
		stopped[id] = true
	}
	line.Stopped = len(stopped)
	if line.LeftOut, err = exceptional(currency, all.leftOut); err != nil {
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
	ahead := &base.ApdSum{}
	var habit Habits
	var lowest money.Money
	// The first day that what is planned alone would be under the minimum.
	var plannedBelow terms.Date
	days := 0
	var spentSoFar, receivedSoFar apd.Decimal
	for k, day := 0, today; !day.After(until); k, day = k+1, day.AddDate(0, 0, 1) {
		date := terms.Date(day.Format(time.DateOnly))
		if p := planned[date]; p != nil {
			ahead.Add(money.Money{Amount: p.Sum})
		}
		// The average days gone by, added up and then rounded once: cents do not drift.
		for _, side := range []struct {
			spent bool
			rate  *apd.Decimal
			sum   *apd.Decimal
			into  *money.Money
		}{{true, spent, &spentSoFar, &habit.Spent}, {false, received, &receivedSoFar, &habit.Received}} {
			if k > 0 {
				gone, err := rateOn(side.rate, drops, side.spent, date)
				if err != nil {
					return line, err
				}
				if _, err := base.Exact.Add(side.sum, side.sum, gone); err != nil {
					return line, err
				}
			}
			if *side.into, err = toCents(side.sum, currency); err != nil {
				return line, err
			}
		}
		sum := base.ApdSum{}
		for _, m := range []money.Money{line.Today, {Amount: ahead.Sum}, habit.Spent, habit.Received} {
			sum.Add(m)
		}
		at, err := money.Round(sum.Sum, currency)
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
			without := base.ApdSum{}
			without.Add(line.Today)
			without.Add(money.Money{Amount: ahead.Sum})
			if without.Sum.Cmp(&minimum.Amount) < 0 {
				plannedBelow = date
			}
		}
		if minimum != nil && line.Below == "" && at.Amount.Cmp(&minimum.Amount) < 0 {
			line.Below = date
		}
		if k == 0 || !day.Before(until) || planned[date] != nil || planned[base.AddDays(date, 1)] != nil {
			line.Points = append(line.Points, point)
		}
		line.End = shown
	}
	line.BelowAbout = line.Below != "" && line.Below != plannedBelow
	// Under the minimum, the lowest point is rounded away from it: it must not read as the minimum.
	if minimum != nil && line.Estimated && line.Lowest.Date != terms.Date(today.Format(time.DateOnly)) &&
		lowest.Amount.Cmp(&minimum.Amount) < 0 {
		if line.Lowest.Balance, err = roundEstimate(lowest, apd.RoundFloor); err != nil {
			return line, err
		}
	}
	if line.Planned, err = money.Round(ahead.Sum, currency); err != nil {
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

// together adds up the accounts of group as one: what they have today, what is planned on them, what an
// average day does, and what is left out or stopped. without counts those with no habits.
func together(group []*flow) (all flow, without int, err error) {
	all = flow{planned: map[terms.Date]*base.ApdSum{}, spent: new(apd.Decimal), received: new(apd.Decimal)}
	for _, f := range group {
		all.drops = append(all.drops, f.drops...)
		all.leftOut = append(all.leftOut, f.leftOut...)
		all.stopped = append(all.stopped, f.stopped...)
		if _, err := base.Exact.Add(&all.today, &all.today, &f.today); err != nil {
			return all, 0, err
		}
		for day, sum := range f.planned {
			all.plan(day, money.Money{Amount: sum.Sum})
		}
		if f.spent == nil {
			without++
			continue
		}
		if _, err := base.Exact.Add(all.spent, all.spent, f.spent); err != nil {
			return all, 0, err
		}
		if _, err := base.Exact.Add(all.received, all.received, f.received); err != nil {
			return all, 0, err
		}
	}
	return all, without, nil
}

// rateOn is what one average day of a side does on date: rate, less what the series begun by then have
// taken over.
func rateOn(rate *apd.Decimal, drops []drop, spent bool, date terms.Date) (*apd.Decimal, error) {
	out := new(apd.Decimal).Set(rate)
	for _, d := range drops {
		if d.spent == spent && d.from <= date {
			if _, err := base.Exact.Sub(out, out, &d.rate); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

// toCents rounds a sum of average days to the currency.
func toCents(sum *apd.Decimal, currency string) (money.Money, error) {
	// Far below a cent: what the adding up of an endless quotient leaves short of a half.
	var x apd.Decimal
	if _, err := base.Exact.Quantize(&x, sum, -20); err != nil {
		return money.Money{}, err
	}
	return money.Round(x, currency)
}

// roundEstimate rounds an estimate to the ten of the currency, to the hundred from 10 000. What would
// become zero is kept: a zero is a zero.
func roundEstimate(m money.Money, rounding apd.Rounder) (money.Money, error) {
	step := int32(1)
	if new(apd.Decimal).Abs(&m.Amount).Cmp(apd.New(1, 4)) >= 0 {
		step = 2
	}
	rounded := *base.Exact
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
	list = slices.Clone(list)
	slices.SortStableFunc(list, func(a, b past) int { return cmp.Compare(a.day, b.day) })
	out := &Exceptional{}
	var spent, received base.ApdSum
	for _, p := range list {
		m, err := money.Round(p.sum, currency)
		if err != nil {
			return nil, err
		}
		if p.spent {
			spent.Add(m)
		} else {
			received.Add(m)
		}
		out.Operations = append(out.Operations, ExceptionOp{p.id, p.day, m})
	}
	var err error
	if out.Spent, err = money.Round(spent.Sum, currency); err != nil {
		return nil, err
	}
	out.Received, err = money.Round(received.Sum, currency)
	return out, err
}
