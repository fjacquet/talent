package securities_test

import (
	"errors"
	"slices"
	"strconv"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/securities"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/quotes"
)

func TestQuotesWaitForTheSymbol(t *testing.T) {
	base, h := ledgertest.InvestBook(t)
	f := &fakeSource{listings: map[string]quotes.History{
		"SMPL.SW": listing("SMPL.SW", "CHF", "2026-02-02", "11", "2026-04-14", "12.5")}}
	b := quotesFrom(base, f, today)
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-02", "buy", "10", "100.00", ""))
	refresh(b)
	if got := f.take(); len(got) != 0 {
		t.Fatalf("asked before a symbol was confirmed: %v", got)
	}
	history := b.RowCount("SELECT count(*) FROM talent.change_log")
	confirm(b, h.ID, "smpl.sw")
	refresh(b)
	// One request, from the first movement.
	if got := f.take(); !slices.Equal(got, []string{"SMPL.SW 2026-02-01"}) {
		t.Fatalf("asked %v", got)
	}
	d := detail(b, h.ID)
	if d.Price != "12.5" || d.PriceDay != "2026-04-14" || !d.Quoted || d.QuoteSymbol != "SMPL.SW" || !d.QuotesOn ||
		d.Value.Amount.Text('f') != "125.00" || d.Unrealised.Amount.Text('f') != "25.00" || d.PriceCurrency != "" {
		t.Fatalf("detail = %+v", d.Position)
	}
	// The confirmation is in the history; the quotes are not.
	if n := b.RowCount("SELECT count(*) FROM talent.change_log"); n != history+1 {
		t.Fatalf("history grew by %d", n-history)
	}
	// Quotes are not listed with the prices that people give.
	if len(d.Prices) != 0 {
		t.Fatalf("prices = %+v", d.Prices)
	}

	// Once a day for the server.
	refresh(b)
	if got := f.take(); len(got) != 0 {
		t.Fatalf("asked twice a day: %v", got)
	}
	// A price typed wins over the quote of the same day, and gives way when removed.
	b.Must(b.Securities.SetPrice(ctx, b.Alice, h.ID, "2026-04-14", "20"))
	if d := detail(b, h.ID); d.Price != "20" || d.Quoted || d.Value.Amount.Text('f') != "200.00" {
		t.Fatalf("typed = %+v", d.Position)
	}
	b.Must(b.Securities.SetPrice(ctx, b.Alice, h.ID, "2026-04-14", ""))
	// The next day, from the last quote on, which may have been taken during the day.
	b = quotesFrom(b, f, "2026-04-16T10:00:00Z")
	f.listings["SMPL.SW"] = listing("SMPL.SW", "CHF", "2026-04-14", "13", "2026-04-15", "14")
	refresh(b)
	if got := f.take(); !slices.Equal(got, []string{"SMPL.SW 2026-04-13"}) {
		t.Fatalf("asked %v", got)
	}
	if d := detail(b, h.ID); d.Price != "14" {
		t.Fatalf("next day = %+v", d.Position)
	}

	// "No quotes for this one" removes them, and nothing more is asked.
	confirm(b, h.ID, "-")
	if d := detail(b, h.ID); d.Quoted || d.Price != "10" || d.QuoteSymbol != "-" {
		t.Fatalf("off = %+v", d.Position)
	}
	b = quotesFrom(b, f, "2026-04-17T10:00:00Z")
	refresh(b)
	if got := f.take(); len(got) != 0 {
		t.Fatalf("asked without quotes: %v", got)
	}
	_, err := b.Securities.UpdateHolding(ctx, b.Alice, h.ID, securities.HoldingPatch{QuoteSymbol: ledgertest.Ptr("a/b")})
	ledgertest.InvalidField(t, err, "quote_symbol")
}

func TestOnlyWhatIsHeldIsAsked(t *testing.T) {
	base, h := ledgertest.InvestBook(t)
	f := &fakeSource{listings: map[string]quotes.History{"AAA": listing("AAA", "CHF"), "BBB": listing("BBB", "CHF")}}
	b := quotesFrom(base, f, today)
	empty := b.Holding(b.Alice, b.Joint, "Never bought", "BBB", "CHF")
	confirm(b, empty.ID, "BBB")
	confirm(b, h.ID, "AAA")
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-02", "buy", "10", "100.00", ""))
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-03", "split", "3", "", ""))
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-04", "sell", "30", "100.00", ""))
	refresh(b)
	if got := f.take(); len(got) != 0 {
		t.Fatalf("asked for what is not held: %v", got)
	}
}

// Two servers, or two tabs: one request.
func TestTwoServersAskOnce(t *testing.T) {
	base, h := ledgertest.InvestBook(t)
	f := &fakeSource{listings: map[string]quotes.History{"AAA": listing("AAA", "CHF", "2026-04-14", "1")}}
	b, other := quotesFrom(base, f, today), quotesFrom(base, f, today)
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-02", "buy", "10", "100.00", ""))
	confirm(b, h.ID, "AAA")
	b.Securities.RefreshQuotes()
	other.Securities.RefreshQuotes()
	b.Securities.WaitQuotes()
	other.Securities.WaitQuotes()
	if got := f.take(); len(got) != 1 {
		t.Fatalf("asked %v", got)
	}
}

// What one is quoted says nothing of who else holds the symbol.
func TestQuotesTellNothingOfOtherHolders(t *testing.T) {
	base, h := ledgertest.InvestBook(t)
	f := &fakeSource{listings: map[string]quotes.History{"AAA": listing("AAA", "CHF", "2026-04-14", "7")}}
	b := quotesFrom(base, f, today)
	confirm(b, h.ID, "AAA")
	refresh(b)
	mine := b.Holding(b.Alice, b.Invest(b.Private), "Hidden", "AAA", "CHF")
	b.Trade(b.Alice, ledgertest.Deal(mine, "2026-01-05", "buy", "1", "1.00", ""))
	confirm(b, mine.ID, "AAA")
	refresh(b)
	f.take()
	// Bruno's own purchase comes after: quoted the same day, as if nobody else held it.
	b.Trade(b.Bruno, ledgertest.Deal(h, "2026-02-02", "buy", "1", "5.00", ""))
	refresh(b)
	if d := detail(b, h.ID); d.Price != "7" || len(f.take()) != 1 {
		t.Fatalf("own = %+v", d.Position)
	}
	// And another who begins to hold it changes nothing of his.
	f.listings["AAA"] = listing("AAA", "CHF", "2026-04-14", "8")
	third := b.Holding(b.Alice, b.Private, "Hidden too", "AAA", "CHF")
	b.Trade(b.Alice, ledgertest.Deal(third, "2026-01-05", "buy", "1", "1.00", ""))
	confirm(b, third.ID, "AAA")
	refresh(b)
	if d, got := detail(b, h.ID), f.take(); d.Price != "7" || !slices.Equal(got, []string{"AAA 2026-01-04"}) {
		t.Fatalf("own = %+v, asked %v", d.Position, got)
	}
}

// A symbol that the source always fails on does not keep the others waiting for good.
func TestOneBrokenSymbolDoesNotStopTheOthers(t *testing.T) {
	base, h := ledgertest.InvestBook(t)
	f := &fakeSource{broken: map[string]bool{"AAA": true}, listings: map[string]quotes.History{"BBB": listing("BBB", "CHF", "2026-04-14", "2")}}
	b := quotesFrom(base, f, today)
	other := b.Holding(b.Alice, b.Joint, "Other", "BBB", "CHF")
	for i, x := range []securities.Holding{h, other} {
		b.Trade(b.Alice, ledgertest.Deal(x, "2026-02-02", "buy", "1", "1.00", ""))
		confirm(b, x.ID, []string{"AAA", "BBB"}[i])
	}
	for _, day := range []string{"2026-04-15", "2026-04-16", "2026-04-17"} {
		b = quotesFrom(b, f, day+"T10:00:00Z")
		refresh(b)
	}
	if d := detail(b, other.ID); !d.Quoted {
		t.Fatalf("other = %+v", d.Position)
	}
}

// A row that the books cannot hold is dropped, and the rest of the answer kept.
func TestOneBadRowDoesNotLoseTheAnswer(t *testing.T) {
	base, h := ledgertest.InvestBook(t)
	f := &fakeSource{listings: map[string]quotes.History{"AAA": listing("AAA", "CHF", "10000-01-01", "1", "1800-01-01", "1",
		"2026-04-13", "1000000000000000", "2026-04-14", "7", "2026-04-14", "7.5", "2026-04-10", "6", "nonsense", "1")}}
	b := quotesFrom(base, f, today)
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-02", "buy", "1", "5.00", ""))
	confirm(b, h.ID, "AAA")
	refresh(b)
	if d := detail(b, h.ID); d.Price != "7.5" || b.RowCount("SELECT count(*) FROM talent.quote") != 2 {
		t.Fatalf("detail = %+v", d.Position)
	}
}

// A listing younger than the position is asked whole once, then from its last day.
func TestYoungListingIsAskedWholeOnce(t *testing.T) {
	base, h := ledgertest.InvestBook(t)
	f := &fakeSource{listings: map[string]quotes.History{"AAA": listing("AAA", "CHF", "2026-04-14", "7")}}
	b := quotesFrom(base, f, today)
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-02", "buy", "1", "5.00", ""))
	confirm(b, h.ID, "AAA")
	refresh(b)
	b = quotesFrom(b, f, "2026-04-16T10:00:00Z")
	refresh(b)
	// A movement entered afterwards, older than what was asked: the whole again.
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-01-12", "buy", "1", "5.00", ""))
	b = quotesFrom(b, f, "2026-04-17T10:00:00Z")
	refresh(b)
	if got := f.take(); !slices.Equal(got, []string{"AAA 2026-01-11", "AAA 2026-02-01", "AAA 2026-04-13"}) {
		t.Fatalf("asked %v", got)
	}
}

// A listing that comes back in another currency is not mixed with what was stored.
func TestAChangedCurrencyIsNotStored(t *testing.T) {
	base, h := ledgertest.InvestBook(t)
	f := &fakeSource{listings: map[string]quotes.History{"AAA": listing("AAA", "CHF", "2026-04-14", "7")}}
	b := quotesFrom(base, f, today)
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-02", "buy", "1", "5.00", ""))
	confirm(b, h.ID, "AAA")
	refresh(b)
	f.listings["AAA"] = listing("AAA", "USD", "2026-04-15", "9")
	b = quotesFrom(b, f, "2026-04-16T10:00:00Z")
	refresh(b)
	if d := detail(b, h.ID); d.Price != "7" || d.PriceCurrency != "" {
		t.Fatalf("detail = %+v", d.Position)
	}
}

func TestARefusalStopsUntilTheNextDay(t *testing.T) {
	base, h := ledgertest.InvestBook(t)
	f := &fakeSource{refuse: true, listings: map[string]quotes.History{
		"AAA": listing("AAA", "CHF", "2026-04-14", "1"), "BBB": listing("BBB", "CHF", "2026-04-14", "2")}}
	b := quotesFrom(base, f, today)
	other := b.Holding(b.Alice, b.Joint, "Other", "BBB", "CHF")
	for i, x := range []securities.Holding{h, other} {
		b.Trade(b.Alice, ledgertest.Deal(x, "2026-02-02", "buy", "1", "1.00", ""))
		confirm(b, x.ID, []string{"AAA", "BBB"}[i])
	}
	refresh(b)
	if got := f.take(); len(got) != 1 {
		t.Fatalf("asked %v", got)
	}
	f.refuse = false
	confirm(b, h.ID, "BBB")
	refresh(b)
	_, err := b.Securities.SuggestQuotes(ctx, b.Alice, h.ID, "AAA")
	if got := f.take(); len(got) != 0 || !errors.Is(err, securities.ErrQuotesRefused) {
		t.Fatalf("asked %v after a refusal, %v", got, err)
	}
	// The day after: all again.
	b = quotesFrom(b, f, "2026-04-16T10:00:00Z")
	refresh(b)
	// Both positions follow BBB now: each is asked.
	if got := f.take(); !slices.Equal(got, []string{"BBB 2026-02-01", "BBB 2026-02-01"}) {
		t.Fatalf("asked %v", got)
	}
}

// A quote keeps its currency: the value is in it, and no gain is computed across two.
func TestQuoteInAnotherCurrency(t *testing.T) {
	base, h := ledgertest.InvestBook(t)
	f := &fakeSource{listings: map[string]quotes.History{"SMPL.DE": listing("SMPL.DE", "EUR", "2026-03-02", "8")}}
	b := quotesFrom(base, f, today)
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-02", "buy", "10", "100.00", ""))
	// A reward of the day of a quote in another currency is not valued by it.
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-03-02", "reward", "1", "", ""))
	confirm(b, h.ID, "SMPL.DE")
	refresh(b)
	d := detail(b, h.ID)
	if d.Price != "8" || d.PriceCurrency != "EUR" || d.Value.Currency != "EUR" || d.Value.Amount.Text('f') != "88.00" ||
		d.Unrealised != nil || d.Cost.Currency != "CHF" || d.Cost.Amount.Text('f') != "100.00" || !d.UnpricedReward {
		t.Fatalf("detail = %+v", d.Position)
	}
	// The curve keeps to the currency of the last price: the purchase in francs is not on it.
	if want := []securities.CurvePoint{{Day: "2026-03-02", Price: "8"}}; !slices.Equal(d.Curve, want) {
		t.Fatalf("curve = %v", d.Curve)
	}
	// A typed price of the day of a quote wins, for a reader and for the balance level.
	b.Must(b.Securities.SetPrice(ctx, b.Alice, h.ID, "2026-03-02", "9"))
	b.Must(b.Accounts.SetAccess(ctx, b.Alice, b.Joint, b.Bruno.User, terms.LevelBalance))
	for _, list := range []accounts.Accounts{b.AccountList(b.Alice), b.AccountList(b.Bruno)} {
		values := ledgertest.Find(t, list, b.Joint).Values
		if len(values) != 1 || values[0].Currency != "CHF" || values[0].Amount.Text('f') != "99.00" {
			t.Fatalf("typed = %v", values)
		}
	}
	b.Must(b.Securities.SetPrice(ctx, b.Alice, h.ID, "2026-03-02", ""))
	// Who sees the balance alone gets the same total, which the database adds up.
	for _, list := range []accounts.Accounts{b.AccountList(b.Alice), b.AccountList(b.Bruno)} {
		values := ledgertest.Find(t, list, b.Joint).Values
		if len(values) != 1 || values[0].Currency != "EUR" || values[0].Amount.Text('f') != "88.00" {
			t.Fatalf("values = %v", values)
		}
	}
}

func TestSuggestQuotes(t *testing.T) {
	base, h := ledgertest.InvestBook(t)
	f := &fakeSource{found: map[string][]string{"CH0000000001": {"INV.DE", "INV.SW", "INV.XX"}, "SMPL": {"SMPL.L"}},
		listings: map[string]quotes.History{
			"INV.DE": listing("INV.DE", "EUR", "2026-04-14", "8"),
			"INV.SW": listing("INV.SW", "CHF", "2026-04-13", "8.9", "2026-04-14", "9"),
			"INV.XX": listing("INV.XX", "XXQ", "2026-04-14", "1"), // a currency that Talent does not have
			"SMPL.L": listing("SMPL.L", "GBP", "2026-04-14", "2"),
			"TYPED":  listing("TYPED", "CHF", "2026-04-14", "3"),
		}}
	b := quotesFrom(base, f, today)
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-02", "buy", "10", "101.00", "2.00"))
	// By the symbol when there is no ISIN.
	out, err := b.Securities.SuggestQuotes(ctx, b.Alice, h.ID, "")
	b.Must(err)
	if got := f.take(); len(out.Candidates) != 1 || out.Candidates[0].Symbol != "SMPL.L" || !slices.Contains(got, "search SMPL") {
		t.Fatalf("%+v %v", out, got)
	}
	// By the ISIN, the listing in the currency of the account first, with the last price of the movements.
	_, err = b.Securities.UpdateHolding(ctx, b.Alice, h.ID, securities.HoldingPatch{ISIN: ledgertest.Ptr("CH0000000001")})
	b.Must(err)
	out, err = b.Securities.SuggestQuotes(ctx, b.Alice, h.ID, "")
	b.Must(err)
	got := f.take()
	want := securities.QuoteCandidate{Symbol: "INV.SW", Name: "Name of INV.SW", Exchange: "Example", Currency: "CHF", Price: "9", Day: "2026-04-14", Nature: "security"}
	if len(out.Candidates) != 2 || out.Candidates[0] != want || out.TradePrice != "10.1" || out.TradeDay != "2026-02-02" ||
		!slices.Contains(got, "search CH0000000001") || slices.Contains(got, "search SMPL") {
		t.Fatalf("%+v %v", out, got)
	}
	// Typed by hand: that one.
	out, err = b.Securities.SuggestQuotes(ctx, b.Alice, h.ID, "typed")
	b.Must(err)
	if got := f.take(); len(out.Candidates) != 1 || out.Candidates[0].Symbol != "TYPED" || len(got) != 1 {
		t.Fatalf("%+v %v", out, got)
	}
	// Who may not edit asks nothing outside; who may not know learns nothing.
	_, err = b.Securities.SuggestQuotes(ctx, b.Chloe, h.ID, "")
	if !errors.Is(err, terms.ErrForbidden) {
		t.Fatal(err)
	}
	hidden := b.Holding(b.Alice, b.Invest(b.Private), "Hidden", "HID", "CHF")
	_, err = b.Securities.SuggestQuotes(ctx, b.Bruno, hidden.ID, "")
	if !errors.Is(err, terms.ErrNotFound) || len(f.take()) != 0 {
		t.Fatal(err)
	}
}

// The listing on the Swiss exchange that the search by ISIN leaves out is offered too, first.
func TestSuggestQuotesTriesTheSwissExchange(t *testing.T) {
	base, h := ledgertest.InvestBook(t)
	f := &fakeSource{found: map[string][]string{"CH0000000001": {"INV.L"}, "SMPL": {"SMPL.L"}},
		listings: map[string]quotes.History{
			"INV.L":   listing("INV.L", "USD", "2026-04-14", "8"),
			"INV.SW":  listing("INV.SW", "CHF", "2026-04-14", "7"),
			"SMPL.L":  listing("SMPL.L", "GBP", "2026-04-14", "2"),
			"SMPL.SW": listing("SMPL.SW", "CHF", "2026-04-14", "3"),
		}}
	b := quotesFrom(base, f, today)
	suggest := func() ([]string, []string) {
		t.Helper()
		out, err := b.Securities.SuggestQuotes(ctx, b.Alice, h.ID, "")
		b.Must(err)
		return symbols(out.Candidates), f.take()
	}
	// Not for a search by symbol: the root is proven by the ISIN alone.
	if got, asked := suggest(); !slices.Equal(got, []string{"SMPL.L"}) || !slices.Equal(asked, []string{"SMPL.L 2026-04-01", "search SMPL"}) {
		t.Fatalf("%v, asked %v", got, asked)
	}
	_, err := b.Securities.UpdateHolding(ctx, b.Alice, h.ID, securities.HoldingPatch{ISIN: ledgertest.Ptr("CH0000000001")})
	b.Must(err)
	if got, asked := suggest(); !slices.Equal(got, []string{"INV.SW", "INV.L"}) ||
		!slices.Equal(asked, []string{"INV.L 2026-04-01", "INV.SW 2026-04-01", "search CH0000000001"}) {
		t.Fatalf("%v, asked %v", got, asked)
	}
	// In another currency than the francs, it is not offered.
	f.listings["INV.SW"] = listing("INV.SW", "USD", "2026-04-14", "7")
	if got, _ := suggest(); !slices.Equal(got, []string{"INV.L"}) {
		t.Fatalf("%v", got)
	}
}

func TestQuotesOff(t *testing.T) {
	base, h := ledgertest.InvestBook(t)
	b := base.At(today)
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-02", "buy", "10", "100.00", ""))
	confirm(b, h.ID, "AAA")
	refresh(b)
	if d := detail(b, h.ID); d.QuotesOn || d.Quoted {
		t.Fatalf("detail = %+v", d.Position)
	}
	if _, err := b.Securities.SuggestQuotes(ctx, b.Alice, h.ID, ""); !errors.Is(err, terms.ErrNotFound) {
		t.Fatal(err)
	}
}

// Friday the 10th and the Friday after: five working days; the Monday after is a sixth.
func TestNear(t *testing.T) {
	db := ledgertest.New(t)
	for b, want := range map[string]bool{"2026-04-17": true, "2026-04-20": false, "2026-04-03": true, "2026-04-02": false, "2026-04-10": true} {
		var got bool
		db.Must(db.DB.Super.QueryRow(ctx, "SELECT talent.near_days('2026-04-10', $1::text::date)", b).Scan(&got))
		if got != want {
			t.Errorf("%s = %v", b, got)
		}
	}
}

// One movement answers to one announcement, of its own ratio.
func TestSplitMovementAnswersOneAnnouncementOfItsRatio(t *testing.T) {
	b, h := splitBook(t, fourForOne)
	// Typed the wrong way round.
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-04-13", "split", "1", "", ""))
	if said := detail(b, h.ID).Announced; said == nil || said.Day != "2026-04-13" || said.Entered != "" {
		t.Fatalf("wrong ratio: announced = %+v", said)
	}

	two := []quotes.Split{{Day: "2026-04-09", Numerator: "2", Denominator: "1"}, {Day: "2026-04-13", Numerator: "2", Denominator: "1"}}
	b, h = splitBook(t, two...)
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-04-13", "split", "2", "", ""))
	if said := detail(b, h.ID).Announced; said == nil || said.Day != "2026-04-09" {
		t.Fatalf("one entered: announced = %+v", said)
	}
	// Both booked late: the first is not left without its movement.
	b, h = splitBook(t, quotes.Split{Day: "2026-04-08", Numerator: "2", Denominator: "1"},
		quotes.Split{Day: "2026-04-10", Numerator: "2", Denominator: "1"})
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-04-11", "split", "2", "", ""))
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-04-14", "split", "2", "", ""))
	if said := detail(b, h.ID).Announced; said != nil && said.Entered == "" {
		t.Fatalf("both entered: announced = %+v", said)
	}
}

func TestFindListings(t *testing.T) {
	base, _ := ledgertest.InvestBook(t)
	f := &fakeSource{found: map[string][]string{"BTC": {"BTC", "BTC-USD"}, "CH0000000001": {"INV.DE", "INV.SW"},
		"NESN.SW": {"NESN.SW"}, "SHR": {"SHR"}},
		listings: map[string]quotes.History{
			"BTC":     listing("BTC", "USD", "2026-04-14", "30"),
			"SHR":     listing("SHR", "USD", "2026-04-14", "5"),
			"BTC-CHF": coin("BTC-CHF", "CHF", "2026-04-13", "7", "2026-04-14", "8"),
			"BTC-USD": coin("BTC-USD", "USD", "2026-04-14", "9"),
			"INV.DE":  listing("INV.DE", "EUR", "2026-04-14", "8"),
			"INV.SW":  listing("INV.SW", "CHF", "2026-04-14", "9"),
			"NESN.SW": listing("NESN.SW", "CHF", "2026-04-14", "80"),
		}}
	for i := range 13 {
		s := "M" + strconv.Itoa(i+1)
		f.found["MANY"] = append(f.found["MANY"], s)
		f.listings[s] = listing(s, "CHF")
	}
	b := quotesFrom(base, f, today)
	find := func(query string) []securities.QuoteCandidate {
		t.Helper()
		out, err := b.Securities.FindListings(ctx, b.Alice, b.Joint, query, "")
		b.Must(err)
		return out.Candidates
	}
	// A symbol may be a coin and a listed fund: both, each with its nature, the account's currency first.
	got := find(" btc ")
	want := securities.QuoteCandidate{Symbol: "BTC-CHF", Name: "Bitcoin", Exchange: "Example", Currency: "CHF", Price: "8",
		Day: "2026-04-14", Nature: "crypto"}
	if !slices.Equal(symbols(got), []string{"BTC-CHF", "BTC-USD", "BTC"}) || got[0] != want || got[1].Nature != "crypto" ||
		got[2].Nature != "security" || got[2].Name != "Name of BTC" {
		t.Fatalf("%+v", got)
	}
	if asked := f.take(); !slices.Equal(asked, []string{"BTC 2026-04-01", "BTC-CHF 2026-04-01", "BTC-USD 2026-04-01"}) {
		t.Fatalf("asked %v", asked)
	}
	// A plain share has no pair that answers: the search is asked too.
	got = find("SHR")
	if asked := f.take(); !slices.Equal(symbols(got), []string{"SHR"}) ||
		!slices.Equal(asked, []string{"SHR 2026-04-01", "SHR-CHF 2026-04-01", "SHR-USD 2026-04-01", "search SHR"}) {
		t.Fatalf("%+v, asked %v", got, asked)
	}
	// An ISIN goes to the search alone.
	got = find("ch00 0000 0001")
	if asked := f.take(); !slices.Equal(symbols(got), []string{"INV.SW", "INV.DE"}) ||
		!slices.Equal(asked, []string{"INV.DE 2026-04-01", "INV.SW 2026-04-01", "search CH0000000001"}) {
		t.Fatalf("%+v, asked %v", got, asked)
	}
	// A symbol that names its exchange has no pair.
	got = find("NESN.SW")
	if asked := f.take(); len(got) != 1 || !slices.Equal(asked, []string{"NESN.SW 2026-04-01", "search NESN.SW"}) {
		t.Fatalf("%+v, asked %v", got, asked)
	}
	// Twelve at most, and the guesses that find nothing take no place.
	got = find("MANY")
	if !slices.Equal(symbols(got), f.found["MANY"][:12]) {
		t.Fatalf("%+v", got)
	}
	f.take()

	// Who may not edit asks nothing outside; who may not know learns nothing.
	if _, err := b.Securities.FindListings(ctx, b.Chloe, b.Joint, "BTC", ""); !errors.Is(err, terms.ErrForbidden) {
		t.Fatal(err)
	}
	for _, account := range []uuid.UUID{b.Private, uuid.NewV7()} {
		if _, err := b.Securities.FindListings(ctx, b.Bruno, account, "BTC", ""); !errors.Is(err, terms.ErrNotFound) {
			t.Fatal(err)
		}
	}
	for _, query := range []string{"", "-", "a b"} {
		_, err := b.Securities.FindListings(ctx, b.Alice, b.Joint, query, "")
		ledgertest.InvalidField(t, err, "symbol")
	}
	_, err := b.Securities.FindListings(ctx, b.Alice, b.Joint, "BTC", "yesterday")
	ledgertest.InvalidField(t, err, "day")
	if asked := f.take(); len(asked) != 0 {
		t.Fatalf("asked %v", asked)
	}
	f.refuse = true
	if _, err := b.Securities.FindListings(ctx, b.Alice, b.Joint, "BTC", ""); !errors.Is(err, securities.ErrQuotesRefused) || len(f.take()) != 1 {
		t.Fatal(err)
	}
	if _, err := b.Securities.FindListings(ctx, b.Alice, b.Joint, "BTC", ""); !errors.Is(err, securities.ErrQuotesRefused) || len(f.take()) != 0 {
		t.Fatal(err)
	}
}

func TestFindListingsOnADay(t *testing.T) {
	base, _ := ledgertest.InvestBook(t)
	split := listing("SPLIT", "CHF", "2026-02-27", "100", "2026-03-10", "25")
	split.Splits = []quotes.Split{{Day: "2026-03-09", Numerator: "4", Denominator: "1"}}
	// No close between Friday 2026-03-06 and the split of the Monday after.
	gap := listing("GAP", "CHF", "2026-03-06", "100")
	gap.Splits = []quotes.Split{{Day: "2026-03-09", Numerator: "4", Denominator: "1"}}
	f := &fakeSource{listings: map[string]quotes.History{
		"GAP": gap,
		// 2026-03-01 is a Sunday; what comes after is not the price of that day.
		"AAA":   listing("AAA", "CHF", "2026-02-26", "10", "2026-02-27", "11", "2026-03-02", "12"),
		"SPLIT": split,
	}}
	b := quotesFrom(base, f, today)
	on := func(symbol string, day terms.Date) securities.QuoteCandidate {
		t.Helper()
		out, err := b.Securities.FindListings(ctx, b.Alice, b.Joint, symbol, day)
		b.Must(err)
		if len(out.Candidates) != 1 {
			t.Fatalf("%+v", out)
		}
		return out.Candidates[0]
	}
	if c := on("aaa", "2026-03-01"); c.Price != "11" || c.Day != "2026-02-27" || c.Split {
		t.Fatalf("sunday = %+v", c)
	}
	// One symbol, one request: no pair, no search.
	if asked := f.take(); !slices.Equal(asked, []string{"AAA 2026-02-21"}) {
		t.Fatalf("asked %v", asked)
	}
	// Seven days before still counts; eight do not, nor a day before the listing existed.
	if c := on("AAA", "2026-03-09"); c.Price != "12" || c.Day != "2026-03-02" {
		t.Fatalf("seven days = %+v", c)
	}
	for _, day := range []terms.Date{"2026-03-10", "2026-02-25"} {
		if c := on("AAA", day); c.Price != "" || c.Day != "" || c.Split {
			t.Fatalf("%s = %+v", day, c)
		}
	}
	if c := on("SPLIT", "2026-03-01"); !c.Split || c.Price != "" || c.Day != "" {
		t.Fatalf("split = %+v", c)
	}
	// A split since the close found leaves it in units that are no longer those of the day.
	if c := on("GAP", "2026-03-09"); !c.Split || c.Price != "" || c.Day != "" {
		t.Fatalf("split after the close = %+v", c)
	}
	if c := on("GAP", "2026-03-08"); !c.Split || c.Price != "" {
		t.Fatalf("split after the day = %+v", c)
	}
	// Tomorrow is a day somewhere; what comes after is none yet.
	if c := on("AAA", "2026-04-16"); c.Price != "" {
		t.Fatalf("tomorrow = %+v", c)
	}
	f.take()
	_, err := b.Securities.FindListings(ctx, b.Alice, b.Joint, "AAA", "2026-04-17")
	ledgertest.InvalidField(t, err, "day")
	if asked := f.take(); len(asked) != 0 {
		t.Fatalf("asked %v", asked)
	}
	// A split of that day or before is in the price of a close of that day or after it.
	if c := on("SPLIT", "2026-03-10"); c.Split || c.Price != "25" {
		t.Fatalf("after the split = %+v", c)
	}
}
