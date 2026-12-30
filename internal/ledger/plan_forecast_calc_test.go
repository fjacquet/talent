package ledger

import (
	"fmt"
	"testing"
	"time"
	"uuid"

	"github.com/cockroachdb/apd/v3"

	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
)

func calcMoney(t *testing.T, amount, currency string) money.Money {
	t.Helper()
	m, err := money.Parse(amount, currency)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func calcDay(t *testing.T, d terms.Date) time.Time {
	t.Helper()
	day, err := time.Parse(time.DateOnly, string(d))
	if err != nil {
		t.Fatal(err)
	}
	return day
}

// Each line said as "currency name today planned end lowest below".
func TestForecastLines(t *testing.T) {
	account := func(name, currency, balance string, total bool, planned ...string) *flow {
		f := &flow{id: uuid.NewV7(), name: name, currency: currency, inTotal: total, planned: map[terms.Date]*base.ApdSum{}}
		if _, _, err := base.Exact.SetString(&f.today, balance); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < len(planned); i += 2 {
			f.plan(terms.Date(planned[i]), calcMoney(t, planned[i+1], currency))
		}
		return f
	}
	minimum := func(f *flow, amount string) *flow {
		m := calcMoney(t, amount, f.currency)
		f.minimum = &m
		return f
	}
	for name, c := range map[string]struct {
		accounts []*flow
		want     string
	}{
		"nothing": {nil, "[] []"},
		"a total before its accounts, by currency": {[]*flow{
			account("A", "EUR", "5", true),
			account("B", "CHF", "100", true, "2027-03-12", "-30"),
			account("C", "CHF", "50", true),
			account("D", "CHF", "7", false),
		}, "[CHF  150.00 -30.00 120.00 120.00  CHF B 100.00 -30.00 70.00 70.00  CHF C 50.00 0.00 50.00 50.00  " +
			"CHF D 7.00 0.00 7.00 7.00  EUR A 5.00 0.00 5.00 5.00 ] []"},
		"under the minimum, which the total has none of": {[]*flow{
			minimum(account("A", "CHF", "100", false, "2027-03-12", "-80"), "50"),
		}, "[CHF A 100.00 -80.00 20.00 20.00 2027-03-12] []"},
		"a currency that no amount holds is named alone": {[]*flow{
			account("A", "CHF", "999999999999999", true),
			account("B", "CHF", "999999999999999", true),
			account("C", "EUR", "1", true),
		}, "[EUR C 1.00 0.00 1.00 1.00 ] [CHF]"},
	} {
		lines, out, err := forecastLines(c.accounts, calcDay(t, "2027-03-10"), calcDay(t, "2027-03-15"))
		if err != nil {
			t.Fatal(name, err)
		}
		var said []string
		for _, l := range lines {
			said = append(said, fmt.Sprintf("%s %s %s %s %s %s %s", l.Currency, l.Name, l.Today, l.Planned, l.End,
				l.Lowest.Balance, l.Below))
		}
		if got := fmt.Sprint(said, " ", out); got != c.want || lines == nil {
			t.Errorf("%s:\n got %s\nwant %s", name, got, c.want)
		}
	}
}

// The average day of the months from the first whole one, and what a series to come takes over from it.
func TestHabitsOf(t *testing.T) {
	end := calcDay(t, "2027-04-01")
	number := func(s string) (d apd.Decimal) {
		if _, _, err := base.Exact.SetString(&d, s); err != nil {
			t.Fatal(err)
		}
		return d
	}
	short := func(d *apd.Decimal) string {
		var r apd.Decimal
		r.Reduce(d)
		return r.Text('f')
	}
	// Paid three times, so that it is no one-off.
	rent := past{amount: number("-90"), sum: number("90"), spent: true}
	for name, c := range map[string]struct {
		begun   terms.Date
		running []payment
		want    string
	}{
		"too little history": {"2027-01-02", nil, "0 - -"},
		"three whole months": {"2027-01-01", nil, "3 3 0"},
		"six at most":        {"2020-05-05", nil, "6 1.4835164835164835164835164835164835165 0"},
		"of a series begun":  {"2027-01-01", []payment{{amount: number("-90")}}, "3 0 0"},
		"of a series to come": {"2027-01-01", []payment{{amount: number("-90"), from: "2027-05-01"}},
			"3 3 0 2027-05-01:1 2027-05-01:1 2027-05-01:1"},
	} {
		var lines []past
		if p, habit := rent.besides(c.running); habit {
			for range 3 {
				p.id = uuid.NewV7()
				lines = append(lines, p)
			}
		}
		f, err := habitsOf(lines, wholeMonthFrom(calcDay(t, c.begun)), end)
		if err != nil {
			t.Fatal(name, err)
		}
		got := fmt.Sprint(f.months, " - -")
		if f.spent != nil {
			got = fmt.Sprint(f.months, " ", short(f.spent), " ", short(f.received))
		}
		for _, d := range f.drops {
			got += fmt.Sprint(" ", d.from, ":", short(&d.rate))
		}
		if got != c.want {
			t.Errorf("%s: got %s, want %s", name, got, c.want)
		}
	}
}
