package plan_test

import (
	"slices"
	"testing"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/ledger/plan"
)

func TestRuleDays(t *testing.T) {
	until := ledger.Date("2026-03-31")
	for _, c := range []struct {
		name     string
		rule     plan.Rule
		from, to ledger.Date
		want     []ledger.Date
	}{
		{"end of month", plan.Rule{Every: 1, Unit: "month", Start: "2027-01-31"}, "2027-01-01", "2027-05-31",
			[]ledger.Date{"2027-01-31", "2027-02-28", "2027-03-31", "2027-04-30", "2027-05-31"}},
		{"leap year", plan.Rule{Every: 1, Unit: "month", Start: "2028-01-30"}, "2028-02-01", "2028-03-30",
			[]ledger.Date{"2028-02-29", "2028-03-30"}},
		{"29 February", plan.Rule{Every: 1, Unit: "year", Start: "2028-02-29"}, "2028-01-01", "2032-12-31",
			[]ledger.Date{"2028-02-29", "2029-02-28", "2030-02-28", "2031-02-28", "2032-02-29"}},
		{"every 2 weeks over the change of hour", plan.Rule{Every: 2, Unit: "week", Start: "2027-03-20"}, "2027-03-20", "2027-04-18",
			[]ledger.Date{"2027-03-20", "2027-04-03", "2027-04-17"}},
		{"every 10 days, from a later day", plan.Rule{Every: 10, Unit: "day", Start: "2027-12-25"}, "2028-01-01", "2028-01-20",
			[]ledger.Date{"2028-01-04", "2028-01-14"}},
		{"count", plan.Rule{Every: 3, Unit: "month", Start: "2026-11-30", Count: 3}, "2027-01-01", "2030-01-01",
			[]ledger.Date{"2027-02-28", "2027-05-30"}},
		{"end", plan.Rule{Every: 1, Unit: "month", Start: "2026-01-31", Until: &until}, "2026-01-31", "2027-01-01",
			[]ledger.Date{"2026-01-31", "2026-02-28", "2026-03-31"}},
		{"nothing before the start", plan.Rule{Every: 1, Unit: "day", Start: "2027-05-01"}, "2027-01-01", "2027-04-30", nil},
		{"last year of the books", plan.Rule{Every: 1000, Unit: "year", Start: "2026-01-01"}, "2026-01-02", "2200-12-31", nil},
	} {
		if got := c.rule.Days(c.from, c.to); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}
