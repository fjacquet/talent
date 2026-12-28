package ledger

import (
	"slices"
	"time"
	"uuid"

	"github.com/cockroachdb/apd/v3"
)

// The periods of a budget, the line that takes each entry, and what is carried over. No database here.

// budgetAmount is what a line allows in each period from the one that starts on from.
type budgetAmount struct {
	from   time.Time
	amount apd.Decimal
}

type budgetLine struct {
	ID uuid.UUID
	// Category is nil for the line of the others.
	Category *uuid.UUID
	Side     string
	Every    int
	Unit     string
	Carry    bool
	starts   time.Time
	// ends is a day of the last period; nil without one.
	ends *time.Time
	// amounts is ordered by from.
	amounts []budgetAmount
}

// budgetEntry is what the category lines of one day add up to, for one category, side and shift.
type budgetEntry struct {
	category *uuid.UUID
	spent    bool
	day      time.Time
	// shift is -1 for the period before, 1 for the one after.
	shift int
	// floor is today for what is planned: it counts in no period, nor month, before that one.
	floor time.Time
	value apd.Decimal
}

func sideName(spent bool) string {
	if spent {
		return "spent"
	}
	return "received"
}

// addMonths keeps the day, or takes the last one of a month that is too short.
func addMonths(d time.Time, n int) time.Time {
	first := time.Date(d.Year(), d.Month()+time.Month(n), 1, 0, 0, 0, 0, time.UTC)
	return first.AddDate(0, 0, min(d.Day(), first.AddDate(0, 1, -1).Day())-1)
}

func (l budgetLine) months() int {
	if l.Unit == "year" {
		return 12 * l.Every
	}
	return l.Every
}

// periodStart is the first day of period k; period 0 starts with the line. Each is counted from the
// start, so that 31 January gives 28 February and then 31 March.
func (l budgetLine) periodStart(k int) time.Time {
	if l.Unit == "week" {
		return l.starts.AddDate(0, 0, 7*l.Every*k)
	}
	return addMonths(l.starts, l.months()*k)
}

// periodAt is the number of the period that holds d, negative before the start.
func (l budgetLine) periodAt(d time.Time) int {
	var k int
	if l.Unit == "week" {
		k = int(d.Sub(l.starts).Hours()/24) / (7 * l.Every)
	} else {
		k = ((d.Year()-l.starts.Year())*12 + int(d.Month()-l.starts.Month())) / l.months()
	}
	for l.periodStart(k).After(d) {
		k--
	}
	for !l.periodStart(k + 1).After(d) {
		k++
	}
	return k
}

func (l budgetLine) activeAt(k int) bool {
	return k >= 0 && (l.ends == nil || !l.periodStart(k).After(*l.ends))
}

// amountAt is what period k allows.
func (l budgetLine) amountAt(k int) (out apd.Decimal) {
	start := l.periodStart(k)
	for _, a := range l.amounts {
		if a.from.After(start) {
			break
		}
		out.Set(&a.amount)
	}
	return out
}

// sum is the context of the additions: exact, whatever the number of entries.
var sum = apd.BaseContext.WithPrecision(60)

// carried is what the periods before k leave to it: what they allowed less what was spent, without end.
func (l budgetLine) carried(k int, spent map[int]*apd.Decimal) (out apd.Decimal) {
	if !l.Carry {
		return out
	}
	for j := range k {
		a := l.amountAt(j)
		_, _ = sum.Add(&out, &out, &a)
		if s := spent[j]; s != nil {
			_, _ = sum.Sub(&out, &out, s)
		}
	}
	return out
}

// setAmount gives the amounts of the line after a change at period k: "period" for it alone, "from" for
// it and those that follow, "all" for every one.
func setAmount(l budgetLine, k int, amount apd.Decimal, scope string) []budgetAmount {
	at := l.periodStart(k)
	if scope == "all" {
		return []budgetAmount{{l.starts, amount}}
	}
	out := slices.DeleteFunc(slices.Clone(l.amounts), func(a budgetAmount) bool {
		return a.from.Equal(at) || scope == "from" && a.from.After(at)
	})
	out = append(out, budgetAmount{at, amount})
	next := l.periodStart(k + 1)
	if scope == "period" && !slices.ContainsFunc(out, func(a budgetAmount) bool { return a.from.Equal(next) }) {
		out = append(out, budgetAmount{next, l.amountAt(k + 1)})
	}
	slices.SortFunc(out, func(a, b budgetAmount) int { return a.from.Compare(b.from) })
	return out
}

// assign gives the one line that takes an entry, and the period: the line of its category, else that of
// the parent, else that of the others, among those that have a period for it. -1 when none has.
func assign(lines []budgetLine, parents map[uuid.UUID]uuid.UUID, e budgetEntry) (line, period int) {
	wanted := []*uuid.UUID{nil}
	if e.category != nil {
		wanted = []*uuid.UUID{e.category, nil}
		if parent, ok := parents[*e.category]; ok {
			wanted = []*uuid.UUID{e.category, &parent, nil}
		}
	}
	side := sideName(e.spent)
	for _, category := range wanted {
		for i, l := range lines {
			if l.Side != side || !same(l.Category, category) {
				continue
			}
			k := l.periodAt(e.day) + e.shift
			// The zero floor of a posted entry is not one: periodAt would walk back to it period by period.
			if !e.floor.IsZero() {
				k = max(k, l.periodAt(e.floor))
			}
			if l.activeAt(k) {
				return i, k
			}
		}
	}
	return -1, 0
}

// monthNumber counts the months, so that a shift moves to the neighbour.
func monthNumber(d time.Time) int { return d.Year()*12 + int(d.Month()) - 1 }

func addTo[K comparable](into map[K]*apd.Decimal, key K, v *apd.Decimal) {
	if into[key] == nil {
		into[key] = new(apd.Decimal)
	}
	_, _ = sum.Add(into[key], into[key], v)
}

// valueOf is a copy of the sum at key, zero without one.
func valueOf[K comparable](from map[K]*apd.Decimal, key K) (out apd.Decimal) {
	if v := from[key]; v != nil {
		out.Set(v)
	}
	return out
}

// monthly gives the period of the monthly spending lines, and the lines that have it: the period most of
// them share, the later one on a tie. None without an active one.
func monthly(lines []LineStatus) (from, to Date, in []uuid.UUID) {
	periods := map[[2]Date][]uuid.UUID{}
	for _, l := range lines {
		if l.Active && l.Side == "spent" && l.Every == 1 && l.Unit == "month" {
			key := [2]Date{l.From, l.To}
			periods[key] = append(periods[key], l.ID)
		}
	}
	for p, ids := range periods {
		// The end tells apart two periods of one start, so that the order of a map decides nothing.
		if len(ids) > len(in) || len(ids) == len(in) && (p[0] > from || p[0] == from && p[1] > to) {
			from, to, in = p[0], p[1], ids
		}
	}
	return from, to, in
}

// status is the line as it stands on asOf, without its figures.
func (l budgetLine) status(asOf time.Time) LineStatus {
	k := l.shown(asOf)
	out := LineStatus{ID: l.ID, Category: l.Category, Side: l.Side, Every: l.Every, Unit: l.Unit, Starts: day2date(l.starts),
		Carry: l.Carry, Active: l.activeAt(l.periodAt(asOf)), From: day2date(l.periodStart(k)), To: day2date(l.periodStart(k+1).AddDate(0, 0, -1))}
	if l.ends != nil {
		end := day2date(*l.ends)
		out.Ends = &end
	}
	return out
}

// outsideDays are the days over which what no line takes is said, on the page, on the home page and in
// the list alike: the period that monthly gives, else the calendar month of asOf.
func outsideDays(shown []LineStatus, asOf time.Time) (first, last time.Time) {
	from, to, in := monthly(shown)
	if in == nil {
		first = time.Date(asOf.Year(), asOf.Month(), 1, 0, 0, 0, 0, time.UTC)
		return first, first.AddDate(0, 1, -1)
	}
	// Both are dates that day2date wrote.
	first, _ = time.Parse(time.DateOnly, string(from))
	last, _ = time.Parse(time.DateOnly, string(to))
	return first, last
}

// isOutside: spent, taken by no line, and its day moved by its shift in months lies from first to last.
func isOutside(lines []budgetLine, parents map[uuid.UUID]uuid.UUID, e budgetEntry, first, last time.Time) bool {
	day := addMonths(e.day, e.shift)
	if day.Before(e.floor) {
		day = e.floor
	}
	i, _ := assign(lines, parents, e)
	return i < 0 && e.spent && !day.Before(first) && !day.After(last)
}

func outsideBetween(lines []budgetLine, parents map[uuid.UUID]uuid.UUID, entries []budgetEntry, first, last time.Time) (out apd.Decimal) {
	for _, e := range entries {
		if isOutside(lines, parents, e, first, last) {
			_, _ = sum.Add(&out, &out, &e.value)
		}
	}
	return out
}

// budgetMonth adds up the lines that monthly gives; nil without one, or when no amount can hold a figure.
func budgetMonth(currency string, shown []LineStatus) *BudgetMonth {
	from, to, in := monthly(shown)
	if in == nil {
		return nil
	}
	var amount, spent, planned, left apd.Decimal
	for _, l := range shown {
		if !slices.Contains(in, l.ID) {
			continue
		}
		if l.Carried == nil || l.Spent == nil || l.Planned == nil {
			return nil
		}
		_, _ = sum.Add(&amount, &amount, &l.Amount.Amount)
		_, _ = sum.Add(&amount, &amount, &l.Carried.Amount)
		_, _ = sum.Add(&spent, &spent, &l.Spent.Amount)
		_, _ = sum.Add(&planned, &planned, &l.Planned.Amount)
	}
	_, _ = sum.Sub(&left, &amount, &spent)
	_, _ = sum.Sub(&left, &left, &planned)
	a, s, p, l := asMoney(&amount, currency), asMoney(&spent, currency), asMoney(&planned, currency), asMoney(&left, currency)
	if a == nil || s == nil || p == nil || l == nil {
		return nil
	}
	return &BudgetMonth{From: from, To: to, Lines: in, Amount: *a, Spent: *s, Planned: *p, Left: *l}
}

// spread adds up, per line and period, the entries that a line takes.
func spread(lines []budgetLine, parents map[uuid.UUID]uuid.UUID, entries []budgetEntry) []map[int]*apd.Decimal {
	out := make([]map[int]*apd.Decimal, len(lines))
	for i := range out {
		out[i] = map[int]*apd.Decimal{}
	}
	for _, e := range entries {
		if i, k := assign(lines, parents, e); i >= 0 {
			addTo(out[i], k, &e.value)
		}
	}
	return out
}
