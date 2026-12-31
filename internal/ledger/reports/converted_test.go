package reports

import (
	"slices"
	"strings"
	"testing"

	"github.com/cockroachdb/apd/v3"
	"github.com/fjacquet/talent/internal/ledger/budgets"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/rates"
)

// Invented rates: one euro is 0.8 francs then 0.9, 1.6 dollars then 1.8. The 3rd of January 2026 is a Saturday.
func someRates(t *testing.T) *rates.Table {
	t.Helper()
	x, err := rates.Parse(strings.NewReader("Date,USD,CHF,\n2026-01-05,1.8,0.9,\n2026-01-02,1.6,0.8,\n"), "2025-01-01")
	if err != nil {
		t.Fatal(err)
	}
	return x
}

func line(t *testing.T, currency string, balances ...string) NetWorthLine {
	t.Helper()
	l := NetWorthLine{Currency: currency}
	for i, b := range balances {
		p := budgets.NetWorthPoint{Date: []terms.Date{"2026-01-02", "2026-01-03", "2026-01-05"}[i]}
		if b != "" {
			m, err := money.Parse(b, currency)
			if err != nil {
				t.Fatal(err)
			}
			p.Balance = &m
		}
		l.Points = append(l.Points, p)
	}
	return l
}

func change(t *testing.T, currency, was, is string) SituationLine {
	t.Helper()
	l := SituationLine{Currency: currency}
	for _, x := range []struct {
		text string
		into **apd.Decimal
	}{{was, &l.was}, {is, &l.is}} {
		d, _, err := apd.NewFromString(x.text)
		if err != nil {
			t.Fatal(err)
		}
		*x.into = d
	}
	return l
}

func amounts(c Converted) (out []string) {
	for _, p := range c.Points {
		s := string(p.Date)
		if p.Balance != nil {
			s += " " + p.Balance.String()
		}
		out = append(out, s)
	}
	return out
}

func TestConverted(t *testing.T) {
	worth := NetWorthReport{LeftOut: 1, Currencies: []NetWorthLine{line(t, "CHF", "100", "100", "100"), line(t, "EUR", "10", "10", "20"), line(t, "USD", "", "16", "18")}}
	worth.Currencies[2].Points[2].Unpriced = []string{"Fund"}
	since := Situation{Since: "2026-01-02", Currencies: []SituationLine{change(t, "CHF", "100", "100"), change(t, "EUR", "10", "20")}}
	got := convert(since, worth, someRates(t), "CHF", "2026-01-05")
	// Each point at the rate of its day, that of Friday on Saturday: 100 + 8, 100 + 8 + 8, 100 + 18 + 9.
	if want := []string{"2026-01-02 108.00", "2026-01-03 116.00", "2026-01-05 127.00"}; !slices.Equal(amounts(got), want) {
		t.Errorf("points = %q", amounts(got))
	}
	if got.Total.String() != "127.00" || got.Change.String() != "10.00" || got.RatesOn != "2026-01-05" || !got.Ready ||
		len(got.WithoutRate) != 0 || !slices.Equal(got.Unpriced, []string{"Fund"}) || got.LeftOut != 1 {
		t.Errorf("converted = %+v", got)
	}
}

// A currency without a rate is nowhere, and named: neither one for one, nor in some points only.
func TestConvertedWithoutARate(t *testing.T) {
	worth := NetWorthReport{Currencies: []NetWorthLine{line(t, "CHF", "100", "100", "100"), line(t, "SEK", "5", "5", "5")}}
	since := Situation{Since: "2026-01-02", Currencies: []SituationLine{change(t, "CHF", "90", "100"), change(t, "SEK", "1", "5")}}
	got := convert(since, worth, someRates(t), "CHF", "2026-01-05")
	if !slices.Equal(got.WithoutRate, []string{"SEK"}) || got.Total.String() != "100.00" || got.Change.String() != "10.00" || got.RatesOn != "" {
		t.Fatalf("converted = %+v", got)
	}
	// Known now and not then: left out of all the points.
	early := NetWorthReport{Currencies: []NetWorthLine{line(t, "CHF", "100"), line(t, "USD", "18")}}
	early.Currencies[0].Points[0].Date, early.Currencies[1].Points[0].Date = "2025-06-01", "2025-06-01"
	if got := convert(Situation{Since: "2025-06-01"}, early, someRates(t), "CHF", "2026-01-05"); !slices.Equal(got.WithoutRate, []string{"USD"}) {
		t.Fatalf("early = %+v", got)
	}
}

func TestConvertedNeedsRates(t *testing.T) {
	worth := NetWorthReport{Currencies: []NetWorthLine{line(t, "CHF", "100", "100", "100")}}
	if got := convert(Situation{Since: "2026-01-02"}, worth, nil, "CHF", "2026-01-05"); got.Ready || got.Total != nil {
		t.Fatalf("without rates = %+v", got)
	}
}
