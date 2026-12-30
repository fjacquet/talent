package ledger

import (
	"fmt"
	"slices"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
)

// paidOn is "day amount" pairs, one per payment.
func paidOn(t *testing.T, list ...string) (out []paid) {
	t.Helper()
	for i := 0; i < len(list); i += 2 {
		m, err := money.Parse(list[i+1], "CHF")
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, paid{id: uuid.NewV7(), on: terms.Date(list[i]), amount: m})
	}
	return out
}

// found says each regular as "every last before next missing yearly".
func found(t *testing.T, today terms.Date, list []paid) (out []string) {
	t.Helper()
	got, err := findRegular(list, today)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range got {
		before := "-"
		if r.Before != nil {
			before = r.Before.String()
		}
		out = append(out, fmt.Sprintf("%d %s %s %s %t %s", r.Every, r.Last, before, r.Next, r.Missing, r.Yearly))
	}
	slices.Sort(out)
	return out
}

func TestFindRegular(t *testing.T) {
	// Two visits a week, of amounts that now and then come back a month apart.
	var shop []string
	for month := 1; month <= 6; month++ {
		for i, day := range []int{1, 4, 8, 11, 15, 18, 22, 25} {
			shop = append(shop, fmt.Sprintf("2026-%02d-%02d", month, day), []string{"23.00", "41.00", "67.00", "25.00", "48.00", "80.00", "30.00", "55.00"}[(i+month)%8])
		}
	}
	for name, x := range map[string]struct {
		today terms.Date
		paid  []string
		want  []string
	}{
		"monthly with a rise": {"2026-03-10", []string{"2026-01-03", "12.90", "2026-02-03", "12.90", "2026-03-03", "14.90"},
			[]string{"1 14.90 12.90 2026-04-03 false 178.80"}},
		"two at one payee": {"2026-03-20", []string{"2026-01-03", "9.90", "2026-01-15", "24.90", "2026-02-03", "9.90",
			"2026-02-15", "24.90", "2026-03-03", "9.90", "2026-03-15", "24.90"},
			[]string{"1 24.90 - 2026-04-15 false 298.80", "1 9.90 - 2026-04-03 false 118.80"}},
		"a shop": {"2026-07-01", shop, nil},
		"yearly with two": {"2026-06-01", []string{"2025-05-02", "300.00", "2026-05-02", "300.00"},
			[]string{"12 300.00 - 2027-05-02 false 300.00"}},
		"quarterly": {"2026-08-01", []string{"2026-01-10", "90.00", "2026-04-10", "90.00", "2026-07-10", "90.00"},
			[]string{"3 90.00 - 2026-10-10 false 360.00"}},
		"two on one day": {"2026-03-20", []string{"2026-01-05", "350.00", "2026-01-05", "380.00", "2026-02-05", "380.00", "2026-02-05", "350.00",
			"2026-03-05", "350.00", "2026-03-05", "380.00"},
			[]string{"1 350.00 - 2026-04-05 false 4200.00", "1 380.00 - 2026-04-05 false 4560.00"}},
		"monthly with two":   {"2026-02-10", []string{"2026-01-03", "12.90", "2026-02-03", "12.90"}, nil},
		"irregular":          {"2026-03-10", []string{"2026-01-03", "12.90", "2026-01-20", "12.90", "2026-03-03", "12.90"}, nil},
		"too far apart":      {"2026-03-10", []string{"2026-01-03", "10.00", "2026-02-03", "10.00", "2026-03-03", "14.00"}, nil},
		"ten days late":      {"2026-04-13", []string{"2026-01-03", "5.00", "2026-02-03", "5.00", "2026-03-03", "5.00"}, []string{"1 5.00 - 2026-04-03 false 60.00"}},
		"missing":            {"2026-04-14", []string{"2026-01-03", "5.00", "2026-02-03", "5.00", "2026-03-03", "5.00"}, []string{"1 5.00 - 2026-04-03 true 60.00"}},
		"gone after two":     {"2026-05-04", []string{"2026-01-03", "5.00", "2026-02-03", "5.00", "2026-03-03", "5.00"}, nil},
		"an old pause, then": {"2026-09-10", []string{"2026-01-03", "5.00", "2026-06-03", "5.00", "2026-07-03", "5.00", "2026-08-03", "5.00", "2026-09-03", "5.00"}, []string{"1 5.00 - 2026-10-03 false 60.00"}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := found(t, x.today, paidOn(t, x.paid...)); !slices.Equal(got, x.want) {
				t.Errorf("found %q, want %q", got, x.want)
			}
		})
	}
}
