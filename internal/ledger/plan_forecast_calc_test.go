package ledger

import (
	"fmt"
	"testing"
	"time"
	"uuid"

	"github.com/cockroachdb/apd/v3"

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

func calcDay(t *testing.T, d Date) time.Time {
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
		f := &flow{id: uuid.NewV7(), name: name, currency: currency, inTotal: total, planned: map[Date]*apdSum{}}
		if _, _, err := exact.SetString(&f.today, balance); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < len(planned); i += 2 {
			f.plan(Date(planned[i]), calcMoney(t, planned[i+1], currency))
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

// What a series expects, said as "day:amount" then how often it is counted as stopped. Today is 10 March.
func TestSeriesExpect(t *testing.T) {
	account := uuid.NewV7()
	se := &series{ID: uuid.NewV7(), Account: account, WriteFrom: "2027-03-01",
		Rule: Rule{Every: 1, Unit: "month", Start: "2027-03-15"}, Template: Template{Amount: calcMoney(t, "-10", "CHF")}}
	late, stopped := *se, *se
	late.Rule.Start = "2027-03-10"
	stopped.Stopped = new(time.Time)
	written := []mark{{Day: "2027-03-15"}, {Day: "2027-04-15"}}
	for name, c := range map[string]struct {
		se       *series
		currency string
		marks    []mark
		want     string
	}{
		"to come":                  {se, "CHF", nil, "map[2027-03-15:-10.00 2027-04-15:-10.00] 0"},
		"due today is tomorrow's":  {&late, "CHF", nil, "map[2027-03-11:-10.00 2027-04-10:-10.00] 0"},
		"written already":          {se, "CHF", written, "map[] 0"},
		"the account changed":      {se, "EUR", nil, "map[] 0"},
		"stopped is only counted":  {&stopped, "CHF", nil, "map[] 1"},
		"stopped with nothing due": {&stopped, "CHF", written, "map[] 0"},
	} {
		f := &flow{id: account, currency: c.currency, planned: map[Date]*apdSum{}}
		if err := c.se.expect(map[uuid.UUID]*flow{account: f}, c.marks, "2027-03-10", "2027-04-30"); err != nil {
			t.Fatal(name, err)
		}
		planned := map[Date]string{}
		for day, sum := range f.planned {
			planned[day] = sum.sum.Text('f')
		}
		if got := fmt.Sprint(planned, " ", len(f.stopped)); got != c.want {
			t.Errorf("%s: got %s, want %s", name, got, c.want)
		}
	}
}

// The average day of the months from the first whole one, and what a series to come takes over from it.
func TestFlowAverage(t *testing.T) {
	end := calcDay(t, "2027-04-01")
	number := func(s string) (d apd.Decimal) {
		if _, _, err := exact.SetString(&d, s); err != nil {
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
		begun   Date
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
		f := &flow{}
		if err := f.average(lines, wholeMonthFrom(calcDay(t, c.begun)), end); err != nil {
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

// What running series write, then under the names those have now.
func TestWrittenByAndRename(t *testing.T) {
	old, merged, category, replaced := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	of := func(start Date, amount, tolerance string) series {
		return series{Tolerance: tolerance, Rule: Rule{Every: 1, Unit: "month", Start: start},
			Template: Template{Amount: calcMoney(t, amount, "CHF"), PayeeID: &old,
				Splits: []SplitInput{{Category: &category, Amount: calcMoney(t, amount, "CHF")}}}}
	}
	ended := of("2027-01-01", "-1", "0")
	ended.Rule.Count = 1
	out, err := writtenBy([]series{of("2027-01-01", "-100", "0"), of("2027-04-01", "-100", "25"), ended}, "2027-03-10")
	if err != nil || len(out) != 2 {
		t.Fatal(out, err)
	}
	rename(out, map[uuid.UUID]uuid.UUID{old: merged, category: replaced})
	for i, want := range []string{"10.000 ", "25 2027-04-01"} {
		x := out[i]
		if got := fmt.Sprint(x.margin.Text('f'), " ", x.from); got != want || *x.payee != merged || x.categories[0] != replaced {
			t.Errorf("series %d: got %q, payee %v, categories %v", i, got, x.payee, x.categories)
		}
	}
}
