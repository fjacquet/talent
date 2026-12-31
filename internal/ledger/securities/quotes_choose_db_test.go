package securities_test

import (
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/securities"
	"github.com/fjacquet/talent/internal/quotes"
	"github.com/fjacquet/talent/internal/store"
)

const chosenISIN = "CH0000000001"

// chooseBook holds 10 units of a fund bought at 10 CHF, with an ISIN and no listing.
func chooseBook(t *testing.T, f *fakeSource) (ledgertest.Book, securities.Holding) {
	base, h := ledgertest.InvestBook(t)
	b := quotesFrom(base, f, today)
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-02", "buy", "10", "100.00", ""))
	h, err := b.Securities.UpdateHolding(ctx, b.Alice, h.ID, securities.HoldingPatch{ISIN: ledgertest.Ptr(chosenISIN)})
	b.Must(err)
	return b, h
}

func chooseListings(b ledgertest.Book, who store.Who) {
	b.Securities.ChooseQuotes(who)
	b.Securities.WaitQuotes()
}

func fundSource(currency string) *fakeSource {
	return &fakeSource{found: map[string][]string{chosenISIN: {"INV.SW"}},
		listings: map[string]quotes.History{"INV.SW": listing("INV.SW", currency, "2026-02-02", "10.2", "2026-04-14", "11")}}
}

func TestListingChosenByItself(t *testing.T) {
	f := fundSource("CHF")
	b, h := chooseBook(t, f)
	byAlice := func() int {
		return b.RowCount("SELECT count(*) FROM talent.change_log WHERE object = 'holding' AND author = '" + b.Alice.User.String() + "'")
	}
	before := byAlice()
	chooseListings(b, b.Alice)
	// The ISIN, the day of the price known, then the closes from the first movement: nothing else.
	if got := f.take(); !slices.Equal(got, []string{"INV.SW 2026-01-25", "INV.SW 2026-02-01", "search " + chosenISIN}) {
		t.Fatalf("asked %v", got)
	}
	if d := detail(b, h.ID); d.QuoteSymbol != "INV.SW" || d.Price != "11" || !d.Quoted {
		t.Fatalf("detail = %+v", d.Position)
	}
	if n := byAlice(); n != before+1 {
		t.Fatal("the history does not show the choice under that person")
	}
}

// The ISIN gives a listing in dollars alone; the same root on the Swiss exchange is kept when its price
// agrees, in francs, with what the books say.
func TestListingGuessedOnTheSwissExchange(t *testing.T) {
	for name, x := range map[string]struct{ currency, price, want string }{
		"agrees":     {"CHF", "10.2", "INV.SW"},
		"another":    {"CHF", "20", "INV.L"},
		"in dollars": {"USD", "10", "INV.L"},
		"nothing":    {"", "", "INV.L"},
	} {
		f := &fakeSource{found: map[string][]string{chosenISIN: {"INV.L"}}, listings: map[string]quotes.History{
			"INV.L": listing("INV.L", "USD", "2026-02-02", "13", "2026-04-14", "14")}}
		if x.currency != "" {
			f.listings["INV.SW"] = listing("INV.SW", x.currency, "2026-02-02", x.price)
		}
		b, h := chooseBook(t, f)
		chooseListings(b, b.Alice)
		asked := f.take()
		if d := detail(b, h.ID); d.QuoteSymbol != x.want {
			t.Fatalf("%s: %+v, asked %v", name, d.Position, asked)
		}
		if !slices.Contains(asked, "INV.SW 2026-01-25") || !slices.Contains(asked, "search "+chosenISIN) {
			t.Fatalf("%s: asked %v", name, asked)
		}
	}
}

// A file of Revolut names its securities by a symbol alone: its listing is kept when currency and price agree.
func TestListingChosenByItsSymbol(t *testing.T) {
	for name, x := range map[string]struct{ currency, price, want string }{
		"agrees":           {"CHF", "10.2", "SMPL.SW"},
		"another price":    {"CHF", "20", ""},
		"another currency": {"USD", "10", ""},
	} {
		base, h := ledgertest.InvestBook(t)
		f := &fakeSource{found: map[string][]string{"SMPL": {"SMPLX", "SMPL.SW"}}, listings: map[string]quotes.History{
			"SMPLX": listing("SMPLX", "CHF", "2026-02-02", "10"), "SMPL.SW": listing("SMPL.SW", x.currency, "2026-02-02", x.price)}}
		b := quotesFrom(base, f, today)
		b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-02", "buy", "10", "100.00", ""))
		coin, err := b.Securities.CreateHolding(ctx, b.Alice, securities.Holding{ID: uuid.NewV7(), Account: h.Account,
			Name: "Coin", Symbol: "COIN", Nature: "crypto", Currency: "CHF"})
		b.Must(err)
		b.Trade(b.Alice, ledgertest.Deal(coin, "2026-02-02", "buy", "1", "10.00", ""))
		chooseListings(b, b.Alice)
		asked := f.take()
		if d := detail(b, h.ID); d.QuoteSymbol != x.want {
			t.Errorf("%s: %+v, asked %v", name, d.Position, asked)
		}
		// Another symbol that the search gives is not asked, nor is a coin.
		if slices.ContainsFunc(asked, func(s string) bool { return s == "search COIN" || strings.HasPrefix(s, "SMPLX") }) {
			t.Errorf("%s: asked %v", name, asked)
		}
	}
}

// Its price and currency are counted as they are, without a gain across two.
func TestListingInAnotherCurrency(t *testing.T) {
	f := fundSource("USD")
	b, h := chooseBook(t, f)
	chooseListings(b, b.Alice)
	// INV.SW answers in dollars, and there is no other root to try.
	if got := f.take(); !slices.Equal(got, []string{"INV.SW 2026-01-25", "INV.SW 2026-02-01", "search " + chosenISIN}) {
		t.Fatalf("asked %v", got)
	}
	d := detail(b, h.ID)
	if d.QuoteSymbol != "INV.SW" || d.Price != "11" || d.PriceCurrency != "USD" || d.Value.Currency != "USD" || d.Unrealised != nil {
		t.Fatalf("detail = %+v", d.Position)
	}
}

func TestNoListingChosenInDoubt(t *testing.T) {
	f := fundSource("USD")
	coin := f.listings["INV.SW"]
	coin.Crypto = true
	f.listings["INV.SW"] = coin
	b, h := chooseBook(t, f)
	chooseListings(b, b.Alice)
	if d := detail(b, h.ID); d.QuoteSymbol != "" || d.Quoted {
		t.Fatalf("another nature: %+v", d.Position)
	}
	f.take()
	// Once a day for a position.
	chooseListings(b, b.Alice)
	if got := f.take(); len(got) != 0 {
		t.Fatalf("asked twice a day: %v", got)
	}
}

func TestARefusedListingStaysRefused(t *testing.T) {
	f := fundSource("CHF")
	b, h := chooseBook(t, f)
	confirm(b, h.ID, "-")
	chooseListings(b, b.Alice)
	if got := f.take(); len(got) != 0 || detail(b, h.ID).QuoteSymbol != "-" {
		t.Fatalf("asked %v", got)
	}
}

func TestNobodyElseAsksForAPosition(t *testing.T) {
	// With the Go checks off, the database alone refuses.
	for _, skip := range []bool{false, true} {
		f := fundSource("CHF")
		b, h := chooseBook(t, f)
		b.SetSkipAccessChecks(skip)
		// A member who only reads.
		chooseListings(b, b.Chloe)
		if got := f.take(); len(got) != 0 {
			t.Fatalf("asked for a reader (%v): %v", skip, got)
		}
		confirm(b, h.ID, "-")
		hidden := b.Holding(b.Alice, b.Invest(b.Private), "Hidden", "HID", "CHF")
		b.Trade(b.Alice, ledgertest.Deal(hidden, "2026-02-02", "buy", "1", "10.00", ""))
		_, err := b.Securities.UpdateHolding(ctx, b.Alice, hidden.ID, securities.HoldingPatch{ISIN: ledgertest.Ptr(chosenISIN)})
		b.Must(err)
		chooseListings(b, b.Bruno)
		if got := f.take(); len(got) != 0 {
			t.Fatalf("asked a private position (%v): %v", skip, got)
		}
	}
}

func TestARefusalStopsTheChoice(t *testing.T) {
	f := fundSource("CHF")
	f.refuse = true
	b, h := chooseBook(t, f)
	other := b.Holding(b.Alice, b.Joint, "Other", "OTH", "CHF")
	b.Trade(b.Alice, ledgertest.Deal(other, "2026-02-02", "buy", "1", "10.00", ""))
	_, err := b.Securities.UpdateHolding(ctx, b.Alice, other.ID, securities.HoldingPatch{ISIN: ledgertest.Ptr("CH0000000002")})
	b.Must(err)
	chooseListings(b, b.Alice)
	if got := f.take(); len(got) != 1 {
		t.Fatalf("asked %v", got)
	}
	if _, err := b.Securities.SuggestQuotes(ctx, b.Alice, h.ID, "INV.SW"); err != securities.ErrQuotesRefused {
		t.Fatal(err)
	}
}
