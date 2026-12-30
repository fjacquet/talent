package reports

import (
	"slices"
	"strconv"
	"testing"

	"github.com/cockroachdb/apd/v3"
)

func TestChanges(t *testing.T) {
	d := func(s string) *apd.Decimal {
		x, _, err := apd.NewFromString(s)
		if err != nil {
			t.Fatal(err)
		}
		return x
	}
	a, b := partKey{holding: 1}, partKey{holding: 2}
	p := func(of partKey, currency, amount string) part {
		return part{of: of, currency: currency, amount: d(amount)}
	}
	unknown := part{of: a, currency: "CHF"}
	for _, test := range []struct {
		name      string
		then, now []part
		want      []string
	}{
		{"up", []part{p(a, "CHF", "1000")}, []part{p(a, "CHF", "1620")}, []string{"CHF 620.00 0 0 0"}},
		{"account opened since", nil, []part{{of: a, currency: "CHF", amount: d("4920"), opening: d("5000")}}, []string{"CHF -80.00 1 0 0"}},
		{"no price now", []part{p(a, "CHF", "100")}, []part{unknown}, []string{"CHF - 0 0 1"}},
		{"no price then", []part{unknown}, []part{p(a, "CHF", "100")}, []string{"CHF - 0 0 1"}},
		{"bought since with the money of the account", []part{p(a, "CHF", "500")},
			[]part{p(a, "CHF", "395"), p(b, "CHF", "100")}, []string{"CHF -5.00 0 0 0"}},
		{"entered since", nil, []part{{of: a, currency: "CHF", amount: d("100"), entered: true}}, []string{"CHF - 0 1 0"}},
		{"a holding of an account opened since", nil, []part{{of: partKey{}, currency: "CHF", amount: d("40"), opening: d("40")},
			{of: a, currency: "CHF", amount: d("100"), entered: true}}, []string{"CHF 0.00 1 0 0"}},
		{"entered or taken out since, held before", []part{p(a, "CHF", "100")},
			[]part{{of: a, currency: "CHF", amount: d("250"), entered: true}}, []string{"CHF - 0 1 0"}},
		{"bought since, then entered: its money goes with it", []part{p(a, "CHF", "10000")},
			[]part{p(a, "CHF", "0"), {of: b, currency: "CHF", amount: d("10500"), entered: true, money: d("-10000"), paidIn: "CHF"}},
			[]string{"CHF 0.00 0 1 0"}},
		{"bought since, without a price", []part{p(a, "CHF", "10000")},
			[]part{p(a, "CHF", "0"), {of: b, currency: "USD", money: d("-10000"), paidIn: "CHF"}},
			[]string{"CHF 0.00 0 0 0", "USD - 0 0 1"}},
		{"one side of a swap entered", []part{p(a, "CHF", "1000")},
			[]part{{of: a, currency: "CHF", amount: d("0"), swaps: []string{"s"}},
				{of: b, currency: "CHF", amount: d("1200"), entered: true, swaps: []string{"s"}}},
			[]string{"CHF - 0 2 0"}},
		{"two currencies", []part{p(a, "CHF", "1"), p(b, "USD", "10")}, []part{p(a, "CHF", "2"), p(b, "USD", "7")},
			[]string{"CHF 1.00 0 0 0", "USD -3.00 0 0 0"}},
		{"price in another currency since", []part{p(a, "USD", "10")}, []part{p(a, "CHF", "12")},
			[]string{"CHF 12.00 0 0 0", "USD -10.00 0 0 0"}},
		{"nothing", nil, nil, nil},
	} {
		var got []string
		for _, l := range changes(test.then, test.now) {
			change := "-"
			if l.Change != nil {
				change = l.Change.String()
			}
			got = append(got, l.Currency+" "+change+" "+strconv.Itoa(l.AddedAccounts)+" "+strconv.Itoa(l.AddedHoldings)+" "+strconv.Itoa(l.Unpriced))
		}
		if !slices.Equal(got, test.want) {
			t.Errorf("%s: %q", test.name, got)
		}
	}
}
