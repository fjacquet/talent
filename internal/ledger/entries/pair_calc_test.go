package entries

import (
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/money"
)

func TestSameMoment(t *testing.T) {
	for _, x := range []struct {
		at      string
		seconds []string
		want    bool
	}{
		{"2026-01-05T10:00:00", []string{"2026-01-05T10:00:00"}, true},
		{"2026-01-05T10:00:00", []string{"2026-01-04T08:00:00", "2026-01-05T10:00:02"}, true},
		{"2026-01-05T10:00:00", []string{"2026-01-05T10:00:03"}, false},
		{"2026-01-05T23:59:59", []string{"2026-01-06T00:00:01"}, true},
		{"", []string{""}, false},
		{"2026-01-05T10:00:00", nil, false},
	} {
		if got := SameMoment(x.at, x.seconds, NearSeconds); got != x.want {
			t.Errorf("SameMoment(%q, %q) = %v", x.at, x.seconds, got)
		}
	}
}

func TestFitOf(t *testing.T) {
	one, two := uuid.NewV7(), uuid.NewV7()
	const at, later = "2026-01-05T10:00:00", "2026-01-05T11:00:00"
	side := func(account uuid.UUID, day int, amount, currency string, change ...func(*Side)) Side {
		m, err := money.Parse(amount, currency)
		if err != nil {
			t.Fatal(err)
		}
		s := Side{ID: uuid.NewV7(), Account: account, Day: day, Moved: m, Awaiting: true}
		for _, f := range change {
			f(&s)
		}
		return s
	}
	second := func(at, source string) func(*Side) {
		return func(s *Side) { s.Seconds, s.Sources = []string{at}, []string{source} }
	}
	invest := func(s *Side) { s.Invest = true }
	plain := func(s *Side) { s.Awaiting = false }
	out := side(one, 10, "-500", "CHF")
	for name, x := range map[string]struct {
		a, b Side
		want Fit
	}{
		"three days":                    {out, side(two, 13, "500", "CHF"), FitAmount},
		"four days":                     {out, side(two, 14, "500", "CHF"), NoFit},
		"one account":                   {out, side(one, 10, "500", "CHF"), NoFit},
		"one way":                       {out, side(two, 10, "-500", "CHF"), NoFit},
		"nothing":                       {side(one, 10, "0", "CHF"), side(two, 10, "0", "CHF"), NoFit},
		"plain on both sides":           {side(one, 10, "-5", "CHF", plain), side(two, 10, "5", "CHF", plain), FitAmount},
		"a fee":                         {out, side(two, 10, "495", "CHF"), FitFee},
		"more arrives":                  {out, side(two, 10, "505", "CHF"), NoFit},
		"above ten":                     {side(one, 10, "-1000", "CHF"), side(two, 10, "985", "CHF"), NoFit},
		"above two in a hundred":        {side(one, 10, "-100", "CHF"), side(two, 10, "97", "CHF"), NoFit},
		"a fee between plain ones":      {side(one, 10, "-500", "CHF", plain), side(two, 10, "495", "CHF", plain), NoFit},
		"an exchange":                   {side(one, 10, "-30", "CHF", second(at, "revolut")), side(two, 10, "31", "EUR", second(at, "revolut")), FitMoment},
		"an exchange, no moment":        {side(one, 10, "-30", "CHF"), side(two, 10, "31", "EUR"), NoFit},
		"a payment of that second":      {side(one, 10, "-30", "CHF", plain, second(at, "revolut")), side(two, 10, "31", "EUR", second(at, "revolut")), NoFit},
		"one second, one amount":        {side(one, 10, "-1", "CHF", second(at, "revolut")), side(two, 10, "1", "CHF", second(at, "revolut")), FitMoment},
		"other seconds of one file":     {side(one, 10, "-1", "CHF", second(at, "revolut")), side(two, 10, "1", "CHF", second(later, "revolut")), NoFit},
		"the clocks of two files":       {side(one, 10, "-1", "CHF", second(at, "revolut")), side(two, 10, "1", "CHF", second(later, "csv:x")), FitAmount},
		"a broker, the same day":        {side(one, 10, "-100", "CHF"), side(two, 10, "110", "USD", invest), FitDay},
		"a broker, seven seconds later": {side(one, 10, "-1", "CHF", second(at, "revolut")), side(two, 10, "1.1", "EUR", invest, second("2026-01-05T10:00:07", "revolut-invest")), FitMoment},
		"a pocket, seven seconds later": {side(one, 10, "-1", "CHF", second(at, "revolut")), side(two, 10, "1.1", "EUR", second("2026-01-05T10:00:07", "revolut")), NoFit},
		"a broker, the day after":       {side(one, 10, "-100", "CHF"), side(two, 11, "110", "USD", invest), NoFit},
	} {
		if got := FitOf(x.a, x.b); got != x.want {
			t.Errorf("%s: %d, want %d", name, got, x.want)
		}
		if FitOf(x.a, x.b) != FitOf(x.b, x.a) {
			t.Errorf("%s: not the same both ways", name)
		}
	}
}
