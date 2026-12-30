package ledger

import "testing"

// In doubt, nothing: a wrong listing is a wrong net worth.
func TestChosenListing(t *testing.T) {
	at := func(symbol, currency, price string) QuoteCandidate {
		return QuoteCandidate{Symbol: symbol, Currency: currency, Price: price, Nature: "security"}
	}
	split := at("S", "CHF", "")
	split.Split = true
	coin := at("COIN", "CHF", "100")
	coin.Nature = "crypto"
	for name, x := range map[string]struct {
		list  []QuoteCandidate
		price string
		want  string
	}{
		"the same":                 {[]QuoteCandidate{at("A", "CHF", "100")}, "100", "A"},
		"5 % above":                {[]QuoteCandidate{at("A", "CHF", "105")}, "100", "A"},
		"5 % below":                {[]QuoteCandidate{at("A", "CHF", "95")}, "100", "A"},
		"just above":               {[]QuoteCandidate{at("A", "CHF", "105.000001")}, "100", ""},
		"just below":               {[]QuoteCandidate{at("A", "CHF", "94.999999")}, "100", ""},
		"other currency":           {[]QuoteCandidate{at("A", "USD", "100")}, "100", ""},
		"no price known":           {[]QuoteCandidate{at("A", "CHF", "100")}, "", ""},
		"a price of zero":          {[]QuoteCandidate{at("A", "CHF", "0")}, "0", ""},
		"no close":                 {[]QuoteCandidate{at("A", "CHF", "")}, "100", ""},
		"split":                    {[]QuoteCandidate{split}, "100", ""},
		"none":                     {nil, "100", ""},
		"another nature":           {[]QuoteCandidate{coin}, "100", ""},
		"two that fit":             {[]QuoteCandidate{at("A", "CHF", "101"), at("B", "CHF", "100")}, "100", "A"},
		"the first that fits wins": {[]QuoteCandidate{at("U", "USD", "100"), at("F", "CHF", "200"), at("B", "CHF", "99")}, "100", "B"},
	} {
		got, ok := chosenListing(x.list, "CHF", "security", x.price)
		if got != x.want || ok != (x.want != "") {
			t.Errorf("%s: %q %v", name, got, ok)
		}
	}
}
