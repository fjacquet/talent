package ledger_test

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/cockroachdb/apd/v3"
	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/quotes"
	"github.com/fjacquet/talent/internal/store"
)

// fakeSource answers from what it is given, and keeps what it was asked. Nothing leaves.
type fakeSource struct {
	mu       sync.Mutex
	asked    []string
	found    map[string][]string
	listings map[string]quotes.History
	refuse   bool
	broken   map[string]bool
}

func (f *fakeSource) note(text string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.asked = append(f.asked, text)
}

func (f *fakeSource) Search(_ context.Context, query string) ([]string, error) {
	f.note("search " + query)
	if f.refuse {
		return nil, quotes.ErrRefused
	}
	return f.found[query], nil
}

func (f *fakeSource) History(_ context.Context, symbol string, from time.Time) (quotes.History, error) {
	f.note(symbol + " " + from.Format(time.DateOnly))
	if f.refuse || f.broken[symbol] {
		return quotes.History{}, quotes.ErrRefused
	}
	h, ok := f.listings[symbol]
	if !ok {
		return h, quotes.ErrFailed
	}
	return h, nil
}

// take is what was asked since the last time.
func (f *fakeSource) take() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.asked
	f.asked = nil
	slices.Sort(out)
	return out
}

func listing(symbol, currency string, closes ...string) quotes.History {
	h := quotes.History{Listing: quotes.Listing{Symbol: symbol, Name: "Name of " + symbol, Exchange: "Example", Currency: currency}}
	for i := 0; i+1 < len(closes); i += 2 {
		h.Closes = append(h.Closes, quotes.Close{Day: closes[i], Price: closes[i+1]})
	}
	return h
}

func (b book) quotesFrom(f *fakeSource, instant string) book {
	b = b.at(instant)
	b.Quotes = f
	return b
}

func (b book) refresh() {
	b.RefreshQuotes()
	b.WaitQuotes()
}

func (b book) confirm(id uuid.UUID, symbol string) {
	b.t.Helper()
	_, err := b.UpdateHolding(ctx, b.Alice, id, ledger.HoldingPatch{QuoteSymbol: &symbol})
	b.must(err)
}

func (b book) detail(id uuid.UUID) ledger.HoldingDetail {
	b.t.Helper()
	d, err := b.HoldingDetail(ctx, b.Alice, id)
	b.must(err)
	return d
}

const today = "2026-04-15T10:00:00Z"

func TestQuotesWaitForTheSymbol(t *testing.T) {
	base, h := investBook(t)
	f := &fakeSource{listings: map[string]quotes.History{
		"SMPL.SW": listing("SMPL.SW", "CHF", "2026-02-02", "11", "2026-04-14", "12.5")}}
	b := base.quotesFrom(f, today)
	b.trade(b.Alice, deal(h, "2026-02-02", "buy", "10", "100.00", ""))
	b.refresh()
	if got := f.take(); len(got) != 0 {
		t.Fatalf("asked before a symbol was confirmed: %v", got)
	}
	history := b.rowCount("SELECT count(*) FROM talent.change_log")
	b.confirm(h.ID, "smpl.sw")
	b.refresh()
	// One request, from the first movement.
	if got := f.take(); !slices.Equal(got, []string{"SMPL.SW 2026-02-01"}) {
		t.Fatalf("asked %v", got)
	}
	d := b.detail(h.ID)
	if d.Price != "12.5" || d.PriceDay != "2026-04-14" || !d.Quoted || d.QuoteSymbol != "SMPL.SW" || !d.QuotesOn ||
		d.Value.Amount.Text('f') != "125.00" || d.Unrealised.Amount.Text('f') != "25.00" || d.PriceCurrency != "" {
		t.Fatalf("detail = %+v", d.Position)
	}
	// The confirmation is in the history; the quotes are not.
	if n := b.rowCount("SELECT count(*) FROM talent.change_log"); n != history+1 {
		t.Fatalf("history grew by %d", n-history)
	}
	// Quotes are not listed with the prices that people give.
	if len(d.Prices) != 0 {
		t.Fatalf("prices = %+v", d.Prices)
	}

	// Once a day for the server.
	b.refresh()
	if got := f.take(); len(got) != 0 {
		t.Fatalf("asked twice a day: %v", got)
	}
	// A price typed wins over the quote of the same day, and gives way when removed.
	b.must(b.SetPrice(ctx, b.Alice, h.ID, "2026-04-14", "20"))
	if d := b.detail(h.ID); d.Price != "20" || d.Quoted || d.Value.Amount.Text('f') != "200.00" {
		t.Fatalf("typed = %+v", d.Position)
	}
	b.must(b.SetPrice(ctx, b.Alice, h.ID, "2026-04-14", ""))
	// The next day, from the last quote on, which may have been taken during the day.
	b = b.quotesFrom(f, "2026-04-16T10:00:00Z")
	f.listings["SMPL.SW"] = listing("SMPL.SW", "CHF", "2026-04-14", "13", "2026-04-15", "14")
	b.refresh()
	if got := f.take(); !slices.Equal(got, []string{"SMPL.SW 2026-04-13"}) {
		t.Fatalf("asked %v", got)
	}
	if d := b.detail(h.ID); d.Price != "14" {
		t.Fatalf("next day = %+v", d.Position)
	}

	// "No quotes for this one" removes them, and nothing more is asked.
	b.confirm(h.ID, "-")
	if d := b.detail(h.ID); d.Quoted || d.Price != "10" || d.QuoteSymbol != "-" {
		t.Fatalf("off = %+v", d.Position)
	}
	b = b.quotesFrom(f, "2026-04-17T10:00:00Z")
	b.refresh()
	if got := f.take(); len(got) != 0 {
		t.Fatalf("asked without quotes: %v", got)
	}
	_, err := b.UpdateHolding(ctx, b.Alice, h.ID, ledger.HoldingPatch{QuoteSymbol: ref("a/b")})
	invalidField(t, err, "quote_symbol")
}

func ref[T any](v T) *T { return &v }

func invalidField(t *testing.T, err error, field string) {
	t.Helper()
	var e *ledger.ErrRule
	if !errors.As(err, &e) || e.Field != field {
		t.Fatalf("err = %v", err)
	}
}

func TestOnlyWhatIsHeldIsAsked(t *testing.T) {
	base, h := investBook(t)
	f := &fakeSource{listings: map[string]quotes.History{"AAA": listing("AAA", "CHF"), "BBB": listing("BBB", "CHF")}}
	b := base.quotesFrom(f, today)
	empty := b.holding(b.Alice, b.Joint, "Never bought", "BBB", "CHF")
	b.confirm(empty.ID, "BBB")
	b.confirm(h.ID, "AAA")
	b.trade(b.Alice, deal(h, "2026-02-02", "buy", "10", "100.00", ""))
	b.trade(b.Alice, deal(h, "2026-02-03", "split", "3", "", ""))
	b.trade(b.Alice, deal(h, "2026-02-04", "sell", "30", "100.00", ""))
	b.refresh()
	if got := f.take(); len(got) != 0 {
		t.Fatalf("asked for what is not held: %v", got)
	}
}

// Two servers, or two tabs: one request.
func TestTwoServersAskOnce(t *testing.T) {
	base, h := investBook(t)
	f := &fakeSource{listings: map[string]quotes.History{"AAA": listing("AAA", "CHF", "2026-04-14", "1")}}
	b, other := base.quotesFrom(f, today), base.quotesFrom(f, today)
	b.trade(b.Alice, deal(h, "2026-02-02", "buy", "10", "100.00", ""))
	b.confirm(h.ID, "AAA")
	b.RefreshQuotes()
	other.RefreshQuotes()
	b.WaitQuotes()
	other.WaitQuotes()
	if got := f.take(); len(got) != 1 {
		t.Fatalf("asked %v", got)
	}
}

// What one is quoted says nothing of who else holds the symbol.
func TestQuotesTellNothingOfOtherHolders(t *testing.T) {
	base, h := investBook(t)
	f := &fakeSource{listings: map[string]quotes.History{"AAA": listing("AAA", "CHF", "2026-04-14", "7")}}
	b := base.quotesFrom(f, today)
	b.confirm(h.ID, "AAA")
	b.refresh()
	mine := b.holding(b.Alice, b.invest(b.Private), "Hidden", "AAA", "CHF")
	b.trade(b.Alice, deal(mine, "2026-01-05", "buy", "1", "1.00", ""))
	b.confirm(mine.ID, "AAA")
	b.refresh()
	f.take()
	// Bruno's own purchase comes after: quoted the same day, as if nobody else held it.
	b.trade(b.Bruno, deal(h, "2026-02-02", "buy", "1", "5.00", ""))
	b.refresh()
	if d := b.detail(h.ID); d.Price != "7" || len(f.take()) != 1 {
		t.Fatalf("own = %+v", d.Position)
	}
	// And another who begins to hold it changes nothing of his.
	f.listings["AAA"] = listing("AAA", "CHF", "2026-04-14", "8")
	third := b.holding(b.Alice, b.Private, "Hidden too", "AAA", "CHF")
	b.trade(b.Alice, deal(third, "2026-01-05", "buy", "1", "1.00", ""))
	b.confirm(third.ID, "AAA")
	b.refresh()
	if d, got := b.detail(h.ID), f.take(); d.Price != "7" || !slices.Equal(got, []string{"AAA 2026-01-04"}) {
		t.Fatalf("own = %+v, asked %v", d.Position, got)
	}
}

// A symbol that the source always fails on does not keep the others waiting for good.
func TestOneBrokenSymbolDoesNotStopTheOthers(t *testing.T) {
	base, h := investBook(t)
	f := &fakeSource{broken: map[string]bool{"AAA": true}, listings: map[string]quotes.History{"BBB": listing("BBB", "CHF", "2026-04-14", "2")}}
	b := base.quotesFrom(f, today)
	other := b.holding(b.Alice, b.Joint, "Other", "BBB", "CHF")
	for i, x := range []ledger.Holding{h, other} {
		b.trade(b.Alice, deal(x, "2026-02-02", "buy", "1", "1.00", ""))
		b.confirm(x.ID, []string{"AAA", "BBB"}[i])
	}
	for _, day := range []string{"2026-04-15", "2026-04-16", "2026-04-17"} {
		b = b.quotesFrom(f, day+"T10:00:00Z")
		b.refresh()
	}
	if d := b.detail(other.ID); !d.Quoted {
		t.Fatalf("other = %+v", d.Position)
	}
}

// A row that the books cannot hold is dropped, and the rest of the answer kept.
func TestOneBadRowDoesNotLoseTheAnswer(t *testing.T) {
	base, h := investBook(t)
	f := &fakeSource{listings: map[string]quotes.History{"AAA": listing("AAA", "CHF", "10000-01-01", "1", "1800-01-01", "1",
		"2026-04-13", "1000000000000000", "2026-04-14", "7", "2026-04-14", "7.5", "2026-04-10", "6", "nonsense", "1")}}
	b := base.quotesFrom(f, today)
	b.trade(b.Alice, deal(h, "2026-02-02", "buy", "1", "5.00", ""))
	b.confirm(h.ID, "AAA")
	b.refresh()
	if d := b.detail(h.ID); d.Price != "7.5" || b.rowCount("SELECT count(*) FROM talent.quote") != 2 {
		t.Fatalf("detail = %+v", d.Position)
	}
}

// A listing younger than the position is asked whole once, then from its last day.
func TestYoungListingIsAskedWholeOnce(t *testing.T) {
	base, h := investBook(t)
	f := &fakeSource{listings: map[string]quotes.History{"AAA": listing("AAA", "CHF", "2026-04-14", "7")}}
	b := base.quotesFrom(f, today)
	b.trade(b.Alice, deal(h, "2026-02-02", "buy", "1", "5.00", ""))
	b.confirm(h.ID, "AAA")
	b.refresh()
	b = b.quotesFrom(f, "2026-04-16T10:00:00Z")
	b.refresh()
	// A movement entered afterwards, older than what was asked: the whole again.
	b.trade(b.Alice, deal(h, "2026-01-12", "buy", "1", "5.00", ""))
	b = b.quotesFrom(f, "2026-04-17T10:00:00Z")
	b.refresh()
	if got := f.take(); !slices.Equal(got, []string{"AAA 2026-01-11", "AAA 2026-02-01", "AAA 2026-04-13"}) {
		t.Fatalf("asked %v", got)
	}
}

// A listing that comes back in another currency is not mixed with what was stored.
func TestAChangedCurrencyIsNotStored(t *testing.T) {
	base, h := investBook(t)
	f := &fakeSource{listings: map[string]quotes.History{"AAA": listing("AAA", "CHF", "2026-04-14", "7")}}
	b := base.quotesFrom(f, today)
	b.trade(b.Alice, deal(h, "2026-02-02", "buy", "1", "5.00", ""))
	b.confirm(h.ID, "AAA")
	b.refresh()
	f.listings["AAA"] = listing("AAA", "USD", "2026-04-15", "9")
	b = b.quotesFrom(f, "2026-04-16T10:00:00Z")
	b.refresh()
	if d := b.detail(h.ID); d.Price != "7" || d.PriceCurrency != "" {
		t.Fatalf("detail = %+v", d.Position)
	}
}

func (b book) invest(account uuid.UUID) uuid.UUID {
	b.t.Helper()
	_, err := b.UpdateAccount(ctx, b.Alice, account, ledger.AccountPatch{Type: ref("invest")})
	b.must(err)
	return account
}

func TestARefusalStopsUntilTheNextDay(t *testing.T) {
	base, h := investBook(t)
	f := &fakeSource{refuse: true, listings: map[string]quotes.History{
		"AAA": listing("AAA", "CHF", "2026-04-14", "1"), "BBB": listing("BBB", "CHF", "2026-04-14", "2")}}
	b := base.quotesFrom(f, today)
	other := b.holding(b.Alice, b.Joint, "Other", "BBB", "CHF")
	for i, x := range []ledger.Holding{h, other} {
		b.trade(b.Alice, deal(x, "2026-02-02", "buy", "1", "1.00", ""))
		b.confirm(x.ID, []string{"AAA", "BBB"}[i])
	}
	b.refresh()
	if got := f.take(); len(got) != 1 {
		t.Fatalf("asked %v", got)
	}
	f.refuse = false
	b.confirm(h.ID, "BBB")
	b.refresh()
	_, err := b.SuggestQuotes(ctx, b.Alice, h.ID, "AAA")
	if got := f.take(); len(got) != 0 || !errors.Is(err, ledger.ErrQuotesRefused) {
		t.Fatalf("asked %v after a refusal, %v", got, err)
	}
	// The day after: all again.
	b = b.quotesFrom(f, "2026-04-16T10:00:00Z")
	b.refresh()
	// Both positions follow BBB now: each is asked.
	if got := f.take(); !slices.Equal(got, []string{"BBB 2026-02-01", "BBB 2026-02-01"}) {
		t.Fatalf("asked %v", got)
	}
}

// A quote keeps its currency: the value is in it, and no gain is computed across two.
func TestQuoteInAnotherCurrency(t *testing.T) {
	base, h := investBook(t)
	f := &fakeSource{listings: map[string]quotes.History{"SMPL.DE": listing("SMPL.DE", "EUR", "2026-03-02", "8")}}
	b := base.quotesFrom(f, today)
	b.trade(b.Alice, deal(h, "2026-02-02", "buy", "10", "100.00", ""))
	// A reward of the day of a quote in another currency is not valued by it.
	b.trade(b.Alice, deal(h, "2026-03-02", "reward", "1", "", ""))
	b.confirm(h.ID, "SMPL.DE")
	b.refresh()
	d := b.detail(h.ID)
	if d.Price != "8" || d.PriceCurrency != "EUR" || d.Value.Currency != "EUR" || d.Value.Amount.Text('f') != "88.00" ||
		d.Unrealised != nil || d.Cost.Currency != "CHF" || d.Cost.Amount.Text('f') != "100.00" || !d.UnpricedReward {
		t.Fatalf("detail = %+v", d.Position)
	}
	// The curve keeps to the currency of the last price: the purchase in francs is not on it.
	if want := []ledger.CurvePoint{{Day: "2026-03-02", Price: "8"}}; !slices.Equal(d.Curve, want) {
		t.Fatalf("curve = %v", d.Curve)
	}
	// A typed price of the day of a quote wins, for a reader and for the balance level.
	b.must(b.SetPrice(ctx, b.Alice, h.ID, "2026-03-02", "9"))
	b.must(b.SetAccess(ctx, b.Alice, b.Joint, b.Bruno.User, ledger.LevelBalance))
	for _, list := range []ledger.Accounts{b.accounts(b.Alice), b.accounts(b.Bruno)} {
		values := find(t, list, b.Joint).Values
		if len(values) != 1 || values[0].Currency != "CHF" || values[0].Amount.Text('f') != "99.00" {
			t.Fatalf("typed = %v", values)
		}
	}
	b.must(b.SetPrice(ctx, b.Alice, h.ID, "2026-03-02", ""))
	// Who sees the balance alone gets the same total, which the database adds up.
	for _, list := range []ledger.Accounts{b.accounts(b.Alice), b.accounts(b.Bruno)} {
		values := find(t, list, b.Joint).Values
		if len(values) != 1 || values[0].Currency != "EUR" || values[0].Amount.Text('f') != "88.00" {
			t.Fatalf("values = %v", values)
		}
	}
}

// lastWorth is the last point of the net worth in each currency.
func (b book) lastWorth() map[string]*apd.Decimal {
	b.t.Helper()
	worth, err := b.NetWorth(ctx, b.Alice, ledger.NetWorthQuery{From: "2026-04-01", Step: "month"})
	b.must(err)
	out := map[string]*apd.Decimal{}
	for _, c := range worth.Currencies {
		if last := c.Points[len(c.Points)-1].Balance; last != nil {
			out[c.Currency] = &last.Amount
		}
	}
	return out
}

// In the net worth, nothing of the euros is added to the francs.
func TestNetWorthKeepsTheCurrencyOfAQuote(t *testing.T) {
	base, h := investBook(t)
	f := &fakeSource{listings: map[string]quotes.History{"SMPL.DE": listing("SMPL.DE", "EUR", "2026-03-02", "8")}}
	b := base.quotesFrom(f, today)
	b.trade(b.Alice, deal(h, "2026-02-02", "buy", "10", "100.00", ""))
	before := b.lastWorth()
	b.confirm(h.ID, "SMPL.DE")
	b.refresh()
	after := b.lastWorth()
	for currency, change := range map[string]string{"CHF": "-100", "EUR": "80"} {
		var got apd.Decimal
		if _, err := apd.BaseContext.WithPrecision(38).Sub(&got, after[currency], before[currency]); err != nil {
			t.Fatal(err)
		}
		want, _, err := apd.NewFromString(change)
		b.must(err)
		if got.Cmp(want) != 0 {
			t.Errorf("%s changed by %s, want %s", currency, got.Text('f'), change)
		}
	}
}

func TestSuggestQuotes(t *testing.T) {
	base, h := investBook(t)
	f := &fakeSource{found: map[string][]string{"CH0000000001": {"INV.DE", "INV.SW", "INV.XX"}, "SMPL": {"SMPL.L"}},
		listings: map[string]quotes.History{
			"INV.DE": listing("INV.DE", "EUR", "2026-04-14", "8"),
			"INV.SW": listing("INV.SW", "CHF", "2026-04-13", "8.9", "2026-04-14", "9"),
			"INV.XX": listing("INV.XX", "XXQ", "2026-04-14", "1"), // a currency that Talent does not have
			"SMPL.L": listing("SMPL.L", "GBP", "2026-04-14", "2"),
			"TYPED":  listing("TYPED", "CHF", "2026-04-14", "3"),
		}}
	b := base.quotesFrom(f, today)
	b.trade(b.Alice, deal(h, "2026-02-02", "buy", "10", "101.00", "2.00"))
	// By the symbol when there is no ISIN.
	out, err := b.SuggestQuotes(ctx, b.Alice, h.ID, "")
	b.must(err)
	if got := f.take(); len(out.Candidates) != 1 || out.Candidates[0].Symbol != "SMPL.L" || !slices.Contains(got, "search SMPL") {
		t.Fatalf("%+v %v", out, got)
	}
	// By the ISIN, the listing in the currency of the account first, with the last price of the movements.
	_, err = b.UpdateHolding(ctx, b.Alice, h.ID, ledger.HoldingPatch{ISIN: ref("CH0000000001")})
	b.must(err)
	out, err = b.SuggestQuotes(ctx, b.Alice, h.ID, "")
	b.must(err)
	got := f.take()
	want := ledger.QuoteCandidate{Symbol: "INV.SW", Name: "Name of INV.SW", Exchange: "Example", Currency: "CHF", Price: "9", Day: "2026-04-14", Nature: "security"}
	if len(out.Candidates) != 2 || out.Candidates[0] != want || out.TradePrice != "10.1" || out.TradeDay != "2026-02-02" ||
		!slices.Contains(got, "search CH0000000001") || slices.Contains(got, "search SMPL") {
		t.Fatalf("%+v %v", out, got)
	}
	// Typed by hand: that one.
	out, err = b.SuggestQuotes(ctx, b.Alice, h.ID, "typed")
	b.must(err)
	if got := f.take(); len(out.Candidates) != 1 || out.Candidates[0].Symbol != "TYPED" || len(got) != 1 {
		t.Fatalf("%+v %v", out, got)
	}
	// Who may not edit asks nothing outside; who may not know learns nothing.
	_, err = b.SuggestQuotes(ctx, b.Chloe, h.ID, "")
	if !errors.Is(err, ledger.ErrForbidden) {
		t.Fatal(err)
	}
	hidden := b.holding(b.Alice, b.invest(b.Private), "Hidden", "HID", "CHF")
	_, err = b.SuggestQuotes(ctx, b.Bruno, hidden.ID, "")
	if !errors.Is(err, ledger.ErrNotFound) || len(f.take()) != 0 {
		t.Fatal(err)
	}
}

// The listing on the Swiss exchange that the search by ISIN leaves out is offered too, first.
func TestSuggestQuotesTriesTheSwissExchange(t *testing.T) {
	base, h := investBook(t)
	f := &fakeSource{found: map[string][]string{"CH0000000001": {"INV.L"}, "SMPL": {"SMPL.L"}},
		listings: map[string]quotes.History{
			"INV.L":   listing("INV.L", "USD", "2026-04-14", "8"),
			"INV.SW":  listing("INV.SW", "CHF", "2026-04-14", "7"),
			"SMPL.L":  listing("SMPL.L", "GBP", "2026-04-14", "2"),
			"SMPL.SW": listing("SMPL.SW", "CHF", "2026-04-14", "3"),
		}}
	b := base.quotesFrom(f, today)
	suggest := func() ([]string, []string) {
		t.Helper()
		out, err := b.SuggestQuotes(ctx, b.Alice, h.ID, "")
		b.must(err)
		return symbols(out.Candidates), f.take()
	}
	// Not for a search by symbol: the root is proven by the ISIN alone.
	if got, asked := suggest(); !slices.Equal(got, []string{"SMPL.L"}) || !slices.Equal(asked, []string{"SMPL.L 2026-04-01", "search SMPL"}) {
		t.Fatalf("%v, asked %v", got, asked)
	}
	_, err := b.UpdateHolding(ctx, b.Alice, h.ID, ledger.HoldingPatch{ISIN: ref("CH0000000001")})
	b.must(err)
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
	base, h := investBook(t)
	b := base.at(today)
	b.trade(b.Alice, deal(h, "2026-02-02", "buy", "10", "100.00", ""))
	b.confirm(h.ID, "AAA")
	b.refresh()
	if d := b.detail(h.ID); d.QuotesOn || d.Quoted {
		t.Fatalf("detail = %+v", d.Position)
	}
	if _, err := b.SuggestQuotes(ctx, b.Alice, h.ID, ""); !errors.Is(err, ledger.ErrNotFound) {
		t.Fatal(err)
	}
}

// The move is that of the prices: what a purchase paid is none of them.
func TestPositionMove(t *testing.T) {
	base, h := investBook(t)
	quoted := listing("AAA", "CHF", "2026-04-13", "100", "2026-04-14", "102")
	f := &fakeSource{listings: map[string]quotes.History{"AAA": quoted}}
	b := base.quotesFrom(f, today)
	b.trade(b.Alice, deal(h, "2026-02-02", "buy", "2", "160.00", ""))
	b.trade(b.Alice, deal(h, "2026-04-14", "buy", "1", "90.00", ""))
	b.confirm(h.ID, "AAA")
	b.refresh()
	check := func(m *ledger.Move) {
		t.Helper()
		if m == nil || m.Change.Amount.Text('f') != "6.00" || m.Before.Amount.Text('f') != "300.00" ||
			m.Ratio != "0.020000" || m.Day != "2026-04-14" {
			t.Fatalf("move = %+v", m)
		}
	}
	check(b.detail(h.ID).Move)
	for _, account := range []*uuid.UUID{&b.Joint, nil} {
		list, err := b.Portfolio(ctx, b.Alice, account)
		b.must(err)
		check(list.Positions[0].Move)
	}
	// Nothing held, nothing moved.
	b.trade(b.Alice, deal(h, "2026-04-15", "sell", "3", "306.00", ""))
	if m := b.detail(h.ID).Move; m != nil {
		t.Fatalf("move of nothing = %+v", m)
	}
}

// A split that the source announces and no movement says is told, until entered or dismissed. Entered on
// a neighbouring day, the prices are brought back once, on the day of the source.
func TestAnnouncedSplit(t *testing.T) {
	base, h := investBook(t)
	split := listing("AAA", "CHF", "2026-04-10", "400", "2026-04-14", "100")
	split.Splits = []quotes.Split{{Day: "2026-01-05", Numerator: "2", Denominator: "1"},
		{Day: "2026-04-13", Numerator: "4", Denominator: "1"}}
	f := &fakeSource{listings: map[string]quotes.History{"AAA": split}}
	b := base.quotesFrom(f, today)
	b.trade(b.Alice, deal(h, "2026-02-02", "buy", "10", "4000.00", ""))
	b.confirm(h.ID, "AAA")
	b.refresh()
	// The one before the first movement is of no concern.
	want := ledger.AnnouncedSplit{Day: "2026-04-13", Numerator: "4", Denominator: "1"}
	d := b.detail(h.ID)
	if d.Announced == nil || *d.Announced != want || d.Value.Amount.Text('f') != "1000.00" {
		t.Fatalf("announced = %+v %+v", d.Announced, d.Position)
	}
	// It would show a false fall.
	if d.Move != nil {
		t.Fatalf("move = %+v", d.Move)
	}
	list, err := b.Portfolio(ctx, b.Alice, &b.Joint)
	b.must(err)
	if list.Positions[0].Announced == nil {
		t.Fatal("not on the account")
	}
	// Booked two days later: 40 units, and the price of the 14th is not divided again.
	entered := b.trade(b.Alice, deal(h, "2026-04-15", "split", "4", "", ""))
	d = b.detail(h.ID)
	if d.Announced != nil || d.Price != "100" || d.Value.Amount.Text('f') != "4000.00" || d.Quantity != "40" {
		t.Fatalf("entered = %+v %+v", d.Announced, d.Position)
	}
	// 400 before a split of 4 is the 100 of since.
	if d.Move == nil || d.Move.Ratio != "0.000000" || d.Move.Before.Amount.Text('f') != "4000.00" {
		t.Fatalf("move after the split = %+v", d.Move)
	}
	// The days between too, for a reader and for the balance level.
	b.must(b.SetAccess(ctx, b.Alice, b.Joint, b.Bruno.User, ledger.LevelBalance))
	for _, who := range []store.Who{b.Alice, b.Bruno} {
		if v := find(t, b.accounts(who), b.Joint).Values; len(v) != 1 || v[0].Amount.Text('f') != "4000.00" {
			t.Fatalf("values = %v", v)
		}
	}
	at := func(day string) string {
		worth, err := b.NetWorth(ctx, b.Alice, ledger.NetWorthQuery{From: "2026-04-01", To: ledger.Date(day), Step: "month"})
		b.must(err)
		for _, c := range worth.Currencies {
			if c.Currency == "CHF" {
				return c.Points[len(c.Points)-1].Balance.Amount.Text('f')
			}
		}
		return ""
	}
	before, between := at("2026-04-10"), at("2026-04-14")
	if before != between {
		t.Fatalf("net worth %s before the split, %s after it", before, between)
	}

	// "It is not so": hidden for good.
	_, err = b.TransitionTrade(ctx, b.Alice, entered.ID, 1, "cancel")
	b.must(err)
	if b.detail(h.ID).Announced == nil {
		t.Fatal("announced again once the movement is cancelled")
	}
	_, err = b.UpdateHolding(ctx, b.Chloe, h.ID, ledger.HoldingPatch{DismissSplit: ref(ledger.Date("2026-04-13"))})
	if !errors.Is(err, ledger.ErrForbidden) {
		t.Fatal(err)
	}
	_, err = b.UpdateHolding(ctx, b.Alice, h.ID, ledger.HoldingPatch{DismissSplit: ref(ledger.Date("2026-04-13"))})
	b.must(err)
	b = b.quotesFrom(f, "2026-04-16T10:00:00Z")
	b.refresh()
	if d := b.detail(h.ID); d.Announced != nil {
		t.Fatalf("said again: %+v", d.Announced)
	}
	// Another listing and back: still hidden.
	b.confirm(h.ID, "-")
	b.confirm(h.ID, "AAA")
	b.refresh()
	if d := b.detail(h.ID); d.Announced != nil || !d.Quoted {
		t.Fatalf("said again: %+v", d.Announced)
	}
	_, err = b.UpdateHolding(ctx, b.Alice, h.ID, ledger.HoldingPatch{DismissSplit: ref(ledger.Date("2026-04-09"))})
	invalidField(t, err, "dismiss_split")
}

// Friday the 10th and the Friday after: five working days; the Monday after is a sixth.
func TestNear(t *testing.T) {
	db := newBook(t)
	for b, want := range map[string]bool{"2026-04-17": true, "2026-04-20": false, "2026-04-03": true, "2026-04-02": false, "2026-04-10": true} {
		var got bool
		db.must(db.db.Super.QueryRow(ctx, "SELECT talent.near_days('2026-04-10', $1::text::date)", b).Scan(&got))
		if got != want {
			t.Errorf("%s = %v", b, got)
		}
	}
}

// splitBook holds 10 units bought for 4000, quoted 400 and then 100, with the splits the source says.
func splitBook(t *testing.T, splits ...quotes.Split) (book, ledger.Holding) {
	base, h := investBook(t)
	history := listing("AAA", "CHF", "2026-04-10", "400", "2026-04-14", "100")
	history.Splits = splits
	b := base.quotesFrom(&fakeSource{listings: map[string]quotes.History{"AAA": history}}, today)
	b.trade(b.Alice, deal(h, "2026-02-02", "buy", "10", "4000.00", ""))
	b.confirm(h.ID, "AAA")
	b.refresh()
	return b, h
}

// agree gives the value that the page of the position, the account and the net worth all say.
func (b book) agree(h ledger.Holding) string {
	b.t.Helper()
	d := b.detail(h.ID)
	values := find(b.t, b.accounts(b.Alice), h.Account).Values
	cash := find(b.t, b.accounts(b.Alice), h.Account).Balance.Amount
	net := new(apd.Decimal)
	worth := b.lastWorth()["CHF"]
	// The joint account is the only one in francs that this book changes: its net worth, less the money
	// of every account in francs, is the value of the position.
	for _, a := range b.accounts(b.Alice).Accounts {
		if a.Currency == "CHF" && a.Balance != nil {
			_, err := apd.BaseContext.WithPrecision(38).Add(net, net, &a.Balance.Amount)
			b.must(err)
		}
	}
	_, err := apd.BaseContext.WithPrecision(38).Sub(net, worth, net)
	b.must(err)
	_ = cash
	if len(values) != 1 || values[0].Amount.Cmp(&d.Value.Amount) != 0 || net.Cmp(&d.Value.Amount) != 0 {
		b.t.Fatalf("page %s, account %v, net worth %s", d.Value.Amount.Text('f'), values, net.Text('f'))
	}
	return d.Value.Amount.Text('f')
}

var fourForOne = quotes.Split{Day: "2026-04-13", Numerator: "4", Denominator: "1"}

// A movement between the day of the source and the day entered: the entered day counts everywhere, and
// the warning stays, saying that the days differ.
func TestSplitEnteredAcrossAMovement(t *testing.T) {
	for name, x := range map[string]struct {
		entered, kind, quantity, day, value string
	}{
		"late, bought between":   {"2026-04-15", "buy", "4", "2026-04-14", "1400.00"},
		"early, sold in between": {"2026-04-10", "sell", "30", "2026-04-13", "1000.00"},
	} {
		t.Run(name, func(t *testing.T) {
			b, h := splitBook(t, fourForOne)
			split := b.trade(b.Alice, deal(h, x.entered, "split", "4", "", ""))
			b.trade(b.Alice, deal(h, x.day, x.kind, x.quantity, "400.00", ""))
			if got := b.agree(h); got != x.value {
				t.Fatalf("value = %s", got)
			}
			said := b.detail(h.ID).Announced
			if said == nil || said.Day != "2026-04-13" || string(said.Entered) != x.entered || said.Trade == nil || *said.Trade != split.ID {
				t.Fatalf("announced = %+v", said)
			}
			// Corrected to the day of the source, it is said.
			_, err := b.UpdateTrade(ctx, b.Alice, split.ID, 1, deal(h, "2026-04-13", "split", "4", "", ""))
			b.must(err)
			if d := b.detail(h.ID); d.Announced != nil {
				t.Fatalf("still said: %+v", d.Announced)
			}
			b.agree(h)
		})
	}
}

// One movement answers to one announcement, of its own ratio.
func TestSplitMovementAnswersOneAnnouncementOfItsRatio(t *testing.T) {
	b, h := splitBook(t, fourForOne)
	// Typed the wrong way round.
	b.trade(b.Alice, deal(h, "2026-04-13", "split", "1", "", ""))
	if said := b.detail(h.ID).Announced; said == nil || said.Day != "2026-04-13" || said.Entered != "" {
		t.Fatalf("wrong ratio: announced = %+v", said)
	}

	two := []quotes.Split{{Day: "2026-04-09", Numerator: "2", Denominator: "1"}, {Day: "2026-04-13", Numerator: "2", Denominator: "1"}}
	b, h = splitBook(t, two...)
	b.trade(b.Alice, deal(h, "2026-04-13", "split", "2", "", ""))
	if said := b.detail(h.ID).Announced; said == nil || said.Day != "2026-04-09" {
		t.Fatalf("one entered: announced = %+v", said)
	}
	// Both booked late: the first is not left without its movement.
	b, h = splitBook(t, quotes.Split{Day: "2026-04-08", Numerator: "2", Denominator: "1"},
		quotes.Split{Day: "2026-04-10", Numerator: "2", Denominator: "1"})
	b.trade(b.Alice, deal(h, "2026-04-11", "split", "2", "", ""))
	b.trade(b.Alice, deal(h, "2026-04-14", "split", "2", "", ""))
	if said := b.detail(h.ID).Announced; said != nil && said.Entered == "" {
		t.Fatalf("both entered: announced = %+v", said)
	}
}

func symbols(list []ledger.QuoteCandidate) (out []string) {
	for _, c := range list {
		out = append(out, c.Symbol)
	}
	return out
}

func coin(symbol, currency string, closes ...string) quotes.History {
	h := listing(symbol, currency, closes...)
	h.Name, h.Crypto = "Bitcoin "+currency, true
	return h
}

func TestFindListings(t *testing.T) {
	base, _ := investBook(t)
	f := &fakeSource{found: map[string][]string{"BTC": {"BTC", "BTC-USD"}, "CH0000000001": {"INV.DE", "INV.SW"},
		"NESN.SW": {"NESN.SW"}, "SHR": {"SHR"}, "MANY": {"M1", "M2", "M3", "M4", "M5", "M6"}},
		listings: map[string]quotes.History{
			"BTC":     listing("BTC", "USD", "2026-04-14", "30"),
			"SHR":     listing("SHR", "USD", "2026-04-14", "5"),
			"BTC-CHF": coin("BTC-CHF", "CHF", "2026-04-13", "7", "2026-04-14", "8"),
			"BTC-USD": coin("BTC-USD", "USD", "2026-04-14", "9"),
			"INV.DE":  listing("INV.DE", "EUR", "2026-04-14", "8"),
			"INV.SW":  listing("INV.SW", "CHF", "2026-04-14", "9"),
			"NESN.SW": listing("NESN.SW", "CHF", "2026-04-14", "80"),
		}}
	for i := range 6 {
		s := "M" + strconv.Itoa(i+1)
		f.listings[s] = listing(s, "CHF")
	}
	b := base.quotesFrom(f, today)
	find := func(query string) []ledger.QuoteCandidate {
		t.Helper()
		out, err := b.FindListings(ctx, b.Alice, b.Joint, query, "")
		b.must(err)
		return out.Candidates
	}
	// A symbol may be a coin and a listed fund: both, each with its nature, the account's currency first.
	got := find(" btc ")
	want := ledger.QuoteCandidate{Symbol: "BTC-CHF", Name: "Bitcoin", Exchange: "Example", Currency: "CHF", Price: "8",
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
	// Five at most, and the guesses that find nothing take no place.
	got = find("MANY")
	if !slices.Equal(symbols(got), []string{"M1", "M2", "M3", "M4", "M5"}) {
		t.Fatalf("%+v", got)
	}
	f.take()

	// Who may not edit asks nothing outside; who may not know learns nothing.
	if _, err := b.FindListings(ctx, b.Chloe, b.Joint, "BTC", ""); !errors.Is(err, ledger.ErrForbidden) {
		t.Fatal(err)
	}
	for _, account := range []uuid.UUID{b.Private, uuid.NewV7()} {
		if _, err := b.FindListings(ctx, b.Bruno, account, "BTC", ""); !errors.Is(err, ledger.ErrNotFound) {
			t.Fatal(err)
		}
	}
	for _, query := range []string{"", "-", "a b"} {
		_, err := b.FindListings(ctx, b.Alice, b.Joint, query, "")
		invalidField(t, err, "symbol")
	}
	_, err := b.FindListings(ctx, b.Alice, b.Joint, "BTC", "yesterday")
	invalidField(t, err, "day")
	if asked := f.take(); len(asked) != 0 {
		t.Fatalf("asked %v", asked)
	}
	f.refuse = true
	if _, err := b.FindListings(ctx, b.Alice, b.Joint, "BTC", ""); !errors.Is(err, ledger.ErrQuotesRefused) || len(f.take()) != 1 {
		t.Fatal(err)
	}
	if _, err := b.FindListings(ctx, b.Alice, b.Joint, "BTC", ""); !errors.Is(err, ledger.ErrQuotesRefused) || len(f.take()) != 0 {
		t.Fatal(err)
	}
}

func TestFindListingsOnADay(t *testing.T) {
	base, _ := investBook(t)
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
	b := base.quotesFrom(f, today)
	on := func(symbol string, day ledger.Date) ledger.QuoteCandidate {
		t.Helper()
		out, err := b.FindListings(ctx, b.Alice, b.Joint, symbol, day)
		b.must(err)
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
	for _, day := range []ledger.Date{"2026-03-10", "2026-02-25"} {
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
	_, err := b.FindListings(ctx, b.Alice, b.Joint, "AAA", "2026-04-17")
	invalidField(t, err, "day")
	if asked := f.take(); len(asked) != 0 {
		t.Fatalf("asked %v", asked)
	}
	// A split of that day or before is in the price of a close of that day or after it.
	if c := on("SPLIT", "2026-03-10"); c.Split || c.Price != "25" {
		t.Fatalf("after the split = %+v", c)
	}
}
