package ledger

import (
	"slices"
	"testing"
)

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
		byISIN, guessed []QuoteCandidate
		price           string
		want            string
	}{
		"the same":        {[]QuoteCandidate{at("A", "CHF", "100")}, nil, "100", "A"},
		"5 % above":       {nil, []QuoteCandidate{at("A", "CHF", "105")}, "100", "A"},
		"5 % below":       {nil, []QuoteCandidate{at("A", "CHF", "95")}, "100", "A"},
		"just above":      {nil, []QuoteCandidate{at("A", "CHF", "105.000001")}, "100", ""},
		"just below":      {nil, []QuoteCandidate{at("A", "CHF", "94.999999")}, "100", ""},
		"a guess in USD":  {nil, []QuoteCandidate{at("A", "USD", "100")}, "100", ""},
		"no price known":  {[]QuoteCandidate{at("A", "CHF", "100")}, nil, "", ""},
		"a price of zero": {[]QuoteCandidate{at("A", "CHF", "0")}, nil, "0", ""},
		"no close":        {[]QuoteCandidate{at("A", "CHF", "")}, nil, "100", ""},
		"split":           {[]QuoteCandidate{split}, nil, "100", ""},
		"nothing":         {nil, nil, "100", ""},
		"another nature":  {[]QuoteCandidate{coin}, nil, "100", ""},
		"two that fit":    {[]QuoteCandidate{at("A", "CHF", "101"), at("B", "CHF", "100")}, nil, "100", "A"},
		// The price check comes before the order of the search.
		"a guess that fits": {[]QuoteCandidate{at("U", "USD", "130")}, []QuoteCandidate{at("B", "CHF", "99")}, "100", "B"},
		// The ISIN proves the security: its first listing, as it is.
		"another currency":        {[]QuoteCandidate{at("U", "USD", "130"), at("G", "GBP", "100")}, nil, "100", "U"},
		"a guess that differs":    {[]QuoteCandidate{at("U", "USD", "130")}, []QuoteCandidate{at("B", "CHF", "200")}, "100", "U"},
		"a price that differs":    {[]QuoteCandidate{at("A", "CHF", "200")}, nil, "100", "A"},
		"first split":             {[]QuoteCandidate{split, at("U", "USD", "100")}, nil, "100", ""},
		"first of another nature": {[]QuoteCandidate{coin, at("U", "USD", "100")}, nil, "100", ""},
	} {
		got, ok := chosenListing(x.byISIN, x.guessed, "CHF", "security", x.price)
		if got != x.want || ok != (x.want != "") {
			t.Errorf("%s: %q %v", name, got, ok)
		}
	}
}

func TestSwissGuesses(t *testing.T) {
	at := func(symbol, currency string) QuoteCandidate {
		return QuoteCandidate{Symbol: symbol, Currency: currency}
	}
	for name, x := range map[string]struct {
		found    []QuoteCandidate
		currency string
		want     []string
	}{
		"a suffix":            {[]QuoteCandidate{at("INV.L", "GBP")}, "CHF", []string{"INV.SW"}},
		"no suffix":           {[]QuoteCandidate{at("INV", "USD")}, "CHF", []string{"INV.SW"}},
		"each root":           {[]QuoteCandidate{at("AAA.L", "GBP"), at("BBB.AS", "EUR")}, "CHF", []string{"AAA.SW", "BBB.SW"}},
		"the .SW is there":    {[]QuoteCandidate{at("INV.SW", "CHF")}, "CHF", nil},
		"a listing in CHF":    {[]QuoteCandidate{at("INV.L", "USD"), at("OTH.S", "CHF")}, "CHF", nil},
		"a holding in USD":    {[]QuoteCandidate{at("INV.L", "GBP")}, "USD", nil},
		"nothing to start on": {nil, "CHF", nil},
	} {
		if got := swissGuesses(x.found, x.currency); !slices.Equal(got, x.want) {
			t.Errorf("%s: %v", name, got)
		}
	}
}
