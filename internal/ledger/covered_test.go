package ledger

import (
	"slices"
	"testing"
	"time"

	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
)

// R1: after an occurrence is paid, a first day moved earlier or later never asks for that payment again
// within a few days, and never leaves a whole step without one. The next payment comes at least half a
// step and at most a step and a half after the one made; of a single month it is the calendar that
// says so, and a month is never left out. Paid on the 1st, a new day late in that same month, 24 days
// or more away, is the next payment: counted as paid, the one after would come 60 days later.
func TestNewFirstDayAfterAPayment(t *testing.T) {
	at := func(d terms.Date, days int) terms.Date { return base.AddDays(d, days) }
	for _, step := range []struct {
		every  int
		unit   string
		length int // of one step, in days
	}{{1, "month", 30}, {2, "month", 60}, {3, "month", 91}, {6, "month", 182}, {12, "month", 365}, {1, "year", 365}} {
		half := step.length / 2
		for _, paid := range []terms.Date{"2027-01-01", "2027-01-28", "2027-03-28", "2027-12-15"} {
			for _, move := range []int{4, -4, half - 4, -(half - 4), half + 4, -(half + 4), step.length - 4, -(step.length - 4)} {
				rule := Rule{Every: step.every, Unit: step.unit, Start: at(paid, move)}
				written := slices.DeleteFunc(rule.Days(at(paid, 1), at(paid, 3*step.length)),
					func(d terms.Date) bool { return covered(rule, []Mark{{Day: paid}}, d) })
				next, after := written[0], daysApart(written[0], paid)
				if step.every == 1 && step.unit == "month" {
					if after <= 7 || monthsApart(paid, next) < 1 && after < 24 || monthsApart(paid, next) > 1 && daysApart(at(paid, 30), next) > 24 {
						t.Errorf("%d %s, paid %s, moved %d days: next %s", step.every, step.unit, paid, move, next)
					}
				} else if after < half-3 || after > step.length+half+3 {
					t.Errorf("%d %s, paid %s, moved %d days: next %s, %d days after", step.every, step.unit, paid, move, next, after)
				}
			}
		}
	}
}

func monthsApart(a, b terms.Date) int {
	x, _ := time.Parse(time.DateOnly, string(a))
	y, _ := time.Parse(time.DateOnly, string(b))
	return base.Apart(x.Year()*12+int(x.Month()), y.Year()*12+int(y.Month()))
}

// The check of the review: a first day moved by three days or less, after any day of a year was paid,
// whatever the step: the next payment comes neither early nor more than a few days late.
func TestFirstDayMovedByAFewDays(t *testing.T) {
	for _, every := range []int{1, 2, 3, 6, 12} {
		for paid := terms.Date("2027-01-01"); paid < "2028-01-01"; paid = base.AddDays(paid, 1) {
			due := Rule{Every: every, Unit: "month", Start: paid}.Days(base.AddDays(paid, 1), base.AddDays(paid, 800))[0]
			for move := -3; move <= 3; move++ {
				rule := Rule{Every: every, Unit: "month", Start: base.AddDays(paid, move)}
				written := slices.DeleteFunc(rule.Days(base.AddDays(paid, 1), base.AddDays(paid, 1200)),
					func(d terms.Date) bool { return covered(rule, []Mark{{Day: paid}}, d) })
				late := daysApart(written[0], due)
				if written[0] < due {
					late = -late
				}
				if late < -8 || late > 8 {
					t.Errorf("every %d months, paid %s, moved %d days: next %s, due %s", every, paid, move, written[0], due)
				}
			}
		}
	}
}

// C3: a daily series of six years is walked day by day each hour, under the family's lock.
func TestCoversALongDailySeries(t *testing.T) {
	step := terms.Date("2027-01-02")
	se := &Series{Rule: Rule{Every: 1, Unit: "day", Start: "2027-01-01"}, StepFrom: &step}
	days := se.Rule.Days(se.Rule.Start, base.AddDays(se.Rule.Start, 6*365))
	marks := make([]Mark, len(days))
	for i, d := range days {
		marks[i] = Mark{Day: d}
	}
	began := time.Now()
	for _, d := range days {
		if !se.covers(marks, d) {
			t.Fatalf("%s is written and not covered", d)
		}
	}
	if took := time.Since(began); took > 200*time.Millisecond {
		t.Errorf("%d days took %s", len(days), took)
	}
}
