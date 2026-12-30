package reports

import (
	"slices"
	"testing"

	"github.com/fjacquet/talent/internal/money"
)

// The part of securities of each point, from points built by hand: no database.
func TestNetWorthLinesTellSecurities(t *testing.T) {
	m := func(a string) money.Money {
		x, err := money.Parse(a, "CHF")
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	points := netPoints{}
	add := func(currency, day string, v money.Money, security bool) {
		p := points.at(currency, day)
		p.sum.Add(v)
		p.known = true
		if security {
			p.securities.Add(v)
			p.valued = true
		}
	}
	// Money alone, money and securities, all sold.
	add("CHF", "2026-01-01", m("1000.00"), false)
	add("CHF", "2026-01-02", m("1000.00"), false)
	add("CHF", "2026-01-02", m("300.00"), true)
	add("CHF", "2026-01-03", m("1300.00"), false)
	add("CHF", "2026-01-03", m("0"), true)
	// Securities no amount can hold, under money that brings the balance back within reach.
	huge := m("900000000000000.00")
	add("EUR", "2026-01-01", huge.Neg(), false)
	add("EUR", "2026-01-01", huge, true)
	add("EUR", "2026-01-01", huge, true)

	lines, bad := netWorthLines(points, []string{"2026-01-01", "2026-01-02", "2026-01-03"})
	var got []string
	for _, l := range lines {
		for _, p := range l.Points {
			securities := "-"
			if p.Securities != nil {
				securities = p.Securities.String()
			}
			got = append(got, l.Currency+" "+p.Balance.String()+" "+securities)
		}
	}
	if want := []string{"CHF 1000.00 -", "CHF 1300.00 300.00", "CHF 1300.00 0.00"}; !slices.Equal(got, want) || !slices.Equal(bad, []string{"EUR"}) {
		t.Fatalf("%q, out of range %q", got, bad)
	}
}
