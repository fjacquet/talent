package ledger

import (
	"math/rand/v2"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/cockroachdb/apd/v3"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
)

func day(s string) time.Time {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return t
}

func dec(s string) apd.Decimal {
	d, _, err := apd.NewFromString(s)
	if err != nil {
		panic(err)
	}
	return *d
}

// A month is counted from the day of the start, never from the period before: 31 January, 28 February,
// 31 March.
func TestPeriods(t *testing.T) {
	for _, c := range []struct {
		unit   string
		every  int
		starts string
		k      int
		from   string
	}{
		{"month", 1, "2026-01-31", 1, "2026-02-28"},
		{"month", 1, "2026-01-31", 2, "2026-03-31"},
		{"month", 1, "2028-01-31", 1, "2028-02-29"},
		{"month", 3, "2026-01-15", -1, "2025-10-15"},
		{"year", 1, "2028-02-29", 1, "2029-02-28"},
		{"year", 1, "2028-02-29", 4, "2032-02-29"},
		{"week", 2, "2026-03-23", 1, "2026-04-06"},
		{"week", 1, "2026-03-02", -1, "2026-02-23"},
	} {
		l := budgetLine{Unit: c.unit, Every: c.every, starts: day(c.starts)}
		if got := l.periodStart(c.k).Format(time.DateOnly); got != c.from {
			t.Errorf("%d %s from %s: period %d starts %s, want %s", c.every, c.unit, c.starts, c.k, got, c.from)
		}
		// Every day from a start to the next one is of that period.
		for d := l.periodStart(c.k); d.Before(l.periodStart(c.k + 1)); d = d.AddDate(0, 0, 1) {
			if got := l.periodAt(d); got != c.k {
				t.Fatalf("%d %s from %s: %s is in period %d, want %d", c.every, c.unit, c.starts, d.Format(time.DateOnly), got, c.k)
			}
		}
	}
}

func TestCarryOver(t *testing.T) {
	l := budgetLine{Unit: "month", Every: 1, starts: day("2026-01-01"), Carry: true,
		amounts: []budgetAmount{{day("2026-01-01"), dec("100")}, {day("2026-03-01"), dec("50")}}}
	spent := map[int]*apd.Decimal{}
	for k, s := range []string{"60", "170", "10"} {
		d := dec(s)
		spent[k] = &d
	}
	for k, want := range []string{"0", "40", "-30", "10"} {
		got := l.carried(k, spent)
		w := dec(want)
		if got.Cmp(&w) != 0 {
			t.Errorf("carried into %d = %s, want %s", k, got.Text('f'), want)
		}
	}
	l.Carry = false
	if got := l.carried(3, spent); !got.IsZero() {
		t.Errorf("without carry-over: %s", got.Text('f'))
	}
}

func TestSetAmount(t *testing.T) {
	line := budgetLine{Unit: "month", Every: 1, starts: day("2026-01-01"),
		amounts: []budgetAmount{{day("2026-01-01"), dec("100")}, {day("2026-05-01"), dec("200")}}}
	for scope, want := range map[string][]string{
		"period": {"100", "100", "70", "100", "200", "200"},
		"from":   {"100", "100", "70", "70", "70", "70"},
		"all":    {"70", "70", "70", "70", "70", "70"},
	} {
		l := line
		l.amounts = setAmount(line, 2, dec("70"), scope)
		for k, w := range want {
			got := l.amountAt(k)
			if d := dec(w); got.Cmp(&d) != 0 {
				t.Errorf("%s: period %d = %s, want %s", scope, k, got.Text('f'), w)
			}
		}
	}
}

// Every category line is counted once and only once: by the line of its category, else that of its
// parent, else the others, else outside, whatever the tree, the lines, their periods and the shifts.
func TestEveryLineIsCountedOnce(t *testing.T) {
	units := []string{"week", "month", "year"}
	for seed := range 300 {
		r := rand.New(rand.NewPCG(uint64(seed), 7))
		parents := map[uuid.UUID]uuid.UUID{}
		var categories []uuid.UUID
		for range 1 + r.IntN(4) {
			top := uuid.NewV7()
			categories = append(categories, top)
			for range r.IntN(4) {
				child := uuid.NewV7()
				categories, parents[child] = append(categories, child), top
			}
		}
		pick := func() *uuid.UUID {
			if r.IntN(8) == 0 {
				return nil
			}
			return &categories[r.IntN(len(categories))]
		}
		var lines []budgetLine
		taken := map[string]bool{}
		for range r.IntN(8) {
			l := budgetLine{Category: pick(), Side: []string{"spent", "received"}[r.IntN(2)], Every: 1 + r.IntN(3),
				Unit: units[r.IntN(3)], starts: day("2026-01-01").AddDate(0, 0, r.IntN(400))}
			if r.IntN(3) == 0 {
				end := l.starts.AddDate(0, 0, r.IntN(500))
				l.ends = &end
			}
			key := l.Side
			if l.Category != nil {
				key += l.Category.String()
			}
			if !taken[key] {
				taken[key], lines = true, append(lines, l)
			}
		}
		var entries []budgetEntry
		total, counted := map[string]*apd.Decimal{}, map[string]*apd.Decimal{}
		for range 200 {
			e := budgetEntry{category: pick(), spent: r.IntN(2) == 0, day: day("2025-06-01").AddDate(0, 0, r.IntN(1200)),
				shift: r.IntN(3) - 1, value: dec("0")}
			e.value.SetFinite(int64(r.IntN(20000)-5000), -2)
			entries = append(entries, e)
			base.AddTo(total, sideName(e.spent), &e.value)

			// The rule, said another way than the code does: among the lines that take it.
			best, rank := -1, 4
			for i, l := range lines {
				k := l.periodAt(e.day) + e.shift
				if l.Side != sideName(e.spent) || !l.activeAt(k) {
					continue
				}
				n := 4
				switch {
				case l.Category == nil:
					n = 3
				case e.category != nil && *l.Category == *e.category:
					n = 1
				case e.category != nil && parents[*e.category] == *l.Category:
					n = 2
				}
				if n < rank {
					best, rank = i, n
				}
			}
			got, _ := assign(lines, parents, e)
			if got < 0 {
				base.AddTo(counted, sideName(e.spent), &e.value)
			}
			if got != best {
				t.Fatalf("seed %d: assigned to %d, want %d", seed, got, best)
			}
		}
		for i, periods := range spread(lines, parents, entries) {
			for _, v := range periods {
				base.AddTo(counted, lines[i].Side, v)
			}
		}
		for side, want := range total {
			if got := counted[side]; got == nil || got.Cmp(want) != 0 {
				t.Fatalf("seed %d, %s: counted %v, entered %s", seed, side, got, want.Text('f'))
			}
		}
	}
}

// The lines of one month add up over the period that most of them share, the later one on a tie.
func TestMonthly(t *testing.T) {
	line := func(n byte, from terms.Date, change ...func(*LineStatus)) LineStatus {
		l := LineStatus{ID: uuid.UUID{n}, Side: "spent", Every: 1, Unit: "month", Active: true, From: from,
			To: day2date(base.AddMonths(day(string(from)), 1).AddDate(0, 0, -1))}
		for _, c := range change {
			c(&l)
		}
		return l
	}
	const first, pay = terms.Date("2026-12-01"), terms.Date("2026-12-25")
	for name, c := range map[string]struct {
		lines []LineStatus
		from  terms.Date
		in    []uuid.UUID
	}{
		"most frequent": {[]LineStatus{line(1, first), line(2, pay), line(3, first)}, first, []uuid.UUID{{1}, {3}}},
		"tie":           {[]LineStatus{line(1, pay), line(2, first)}, pay, []uuid.UUID{{1}}},
		"pay to pay":    {[]LineStatus{line(1, pay), line(2, pay)}, pay, []uuid.UUID{{1}, {2}}},
		"none": {[]LineStatus{
			line(1, first, func(l *LineStatus) { l.Unit = "year" }),
			line(2, first, func(l *LineStatus) { l.Every = 2 }),
			line(3, first, func(l *LineStatus) { l.Active = false }),
			line(4, first, func(l *LineStatus) { l.Side = "received" }),
		}, "", nil},
	} {
		from, to, in := monthly(c.lines)
		if from != c.from || !slices.Equal(in, c.in) {
			t.Errorf("%s: %s %v, want %s %v", name, from, in, c.from, c.in)
		}
		if from == pay && to != "2027-01-24" {
			t.Errorf("%s: to = %s", name, to)
		}
	}
}

// A posted entry has no floor: the zero date is not a period to walk back to, week by week.
func TestAssignPostedIsQuick(t *testing.T) {
	lines := []budgetLine{{Side: "spent", Every: 1, Unit: "week", starts: time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)}}
	e := budgetEntry{spent: true, day: time.Date(2026, 4, 10, 0, 0, 0, 0, time.UTC)}
	start := time.Now()
	for range 1000 {
		if i, k := assign(lines, nil, e); i != 0 || k != 13 {
			t.Fatal(i, k)
		}
	}
	if d := time.Since(start); d > 50*time.Millisecond {
		t.Fatalf("1000 entries take %v", d)
	}
}
