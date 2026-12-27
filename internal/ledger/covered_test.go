package ledger

import (
	"slices"
	"testing"
	"time"
)

// R1: after an occurrence is paid, a first day moved earlier or later never asks for that payment again
// within a few days, and never leaves a whole step without one. The next payment comes at least half a
// step and at most a step and a half after the one made; of a single month it is the calendar that
// says so, and a month is never left out.
func TestNewFirstDayAfterAPayment(t *testing.T) {
	at := func(d Date, days int) Date { return addDays(d, days) }
	for _, step := range []struct {
		every  int
		unit   string
		length int // of one step, in days
	}{{1, "month", 30}, {2, "month", 60}, {3, "month", 91}, {6, "month", 182}, {12, "month", 365}, {1, "year", 365}} {
		half := step.length / 2
		for _, paid := range []Date{"2027-01-01", "2027-01-28", "2027-03-28", "2027-12-15"} {
			for _, move := range []int{4, -4, half - 4, -(half - 4), half + 4, -(half + 4), step.length - 4, -(step.length - 4)} {
				rule := Rule{Every: step.every, Unit: step.unit, Start: at(paid, move)}
				written := slices.DeleteFunc(rule.Days(at(paid, 1), at(paid, 3*step.length)),
					func(d Date) bool { return covered(rule, []mark{{Day: paid}}, d) })
				next, after := written[0], daysApart(written[0], paid)
				if step.every == 1 && step.unit == "month" {
					if after <= 7 || monthsApart(paid, next) < 1 || monthsApart(paid, next) > 1 && daysApart(at(paid, 30), next) > 24 {
						t.Errorf("%d %s, paid %s, moved %d days: next %s", step.every, step.unit, paid, move, next)
					}
				} else if after < half-3 || after > step.length+half+3 {
					t.Errorf("%d %s, paid %s, moved %d days: next %s, %d days after", step.every, step.unit, paid, move, next, after)
				}
			}
		}
	}
}

func monthsApart(a, b Date) int {
	x, _ := time.Parse(time.DateOnly, string(a))
	y, _ := time.Parse(time.DateOnly, string(b))
	return apart(x.Year()*12+int(x.Month()), y.Year()*12+int(y.Month()))
}
