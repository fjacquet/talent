package budgets

import (
	"testing"
	"time"
)

func TestMonthsLeft(t *testing.T) {
	for _, c := range []struct {
		today, due string
		months     int
	}{
		{"2027-01-31", "2027-02-01", 1},
		{"2027-01-01", "2027-02-28", 1},
		{"2027-01-01", "2027-03-01", 2},
		{"2027-01-15", "2027-04-14", 2},
		{"2027-01-15", "2027-04-15", 3},
		{"2027-01-31", "2027-02-28", 1}, // the end of a shorter month is its monthly date
		{"2027-01-15", "2027-01-15", 1},
	} {
		today, _ := time.Parse(time.DateOnly, c.today)
		due, _ := time.Parse(time.DateOnly, c.due)
		if got := monthsLeft(today, due); got != c.months {
			t.Errorf("%s to %s: %d months, want %d", c.today, c.due, got, c.months)
		}
	}
}
