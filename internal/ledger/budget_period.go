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
			if k := l.periodAt(e.day) + e.shift; l.activeAt(k) {
				return i, k
			}
		}
	}
	return -1, 0
}

// budgetSpent is where the entries went: per line and period, and per side and month for those that no
// line takes.
type budgetSpent struct {
	lines   []map[int]*apd.Decimal
	outside map[string]map[int]*apd.Decimal
}

// monthNumber counts the months, so that a shift moves to the neighbour.
func monthNumber(d time.Time) int { return d.Year()*12 + int(d.Month()) - 1 }

func addTo[K comparable](into map[K]*apd.Decimal, key K, v *apd.Decimal) {
	if into[key] == nil {
		into[key] = new(apd.Decimal)
	}
	_, _ = sum.Add(into[key], into[key], v)
}

func spread(lines []budgetLine, parents map[uuid.UUID]uuid.UUID, entries []budgetEntry) budgetSpent {
	out := budgetSpent{lines: make([]map[int]*apd.Decimal, len(lines)), outside: map[string]map[int]*apd.Decimal{}}
	for i := range out.lines {
		out.lines[i] = map[int]*apd.Decimal{}
	}
	for _, e := range entries {
		if i, k := assign(lines, parents, e); i >= 0 {
			addTo(out.lines[i], k, &e.value)
			continue
		}
		side := sideName(e.spent)
		if out.outside[side] == nil {
			out.outside[side] = map[int]*apd.Decimal{}
		}
		addTo(out.outside[side], monthNumber(e.day)+e.shift, &e.value)
	}
	return out
}
