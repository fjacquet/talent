package securities_test

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/securities"
	"github.com/fjacquet/talent/internal/quotes"
	"github.com/fjacquet/talent/internal/store"
)

// ctx is the context of these tests.
var ctx = context.Background()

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

func quotesFrom(b ledgertest.Book, f *fakeSource, instant string) ledgertest.Book {
	b = b.At(instant)
	b.Securities.Quotes = f
	return b
}

func refresh(b ledgertest.Book) {
	b.Securities.RefreshQuotes()
	b.Securities.WaitQuotes()
}

func confirm(b ledgertest.Book, id uuid.UUID, symbol string) {
	b.T.Helper()
	_, err := b.Securities.UpdateHolding(ctx, b.Alice, id, securities.HoldingPatch{QuoteSymbol: &symbol})
	b.Must(err)
}

func detail(b ledgertest.Book, id uuid.UUID) securities.HoldingDetail {
	b.T.Helper()
	d, err := b.Securities.HoldingDetail(ctx, b.Alice, id)
	b.Must(err)
	return d
}

const today = "2026-04-15T10:00:00Z"

func coin(symbol, currency string, closes ...string) quotes.History {
	h := listing(symbol, currency, closes...)
	h.Name, h.Crypto = "Bitcoin "+currency, true
	return h
}

func symbols(list []securities.QuoteCandidate) (out []string) {
	for _, c := range list {
		out = append(out, c.Symbol)
	}
	return out
}

// splitBook holds 10 units bought for 4000, quoted 400 and then 100, with the splits the source says.
func splitBook(t *testing.T, splits ...quotes.Split) (ledgertest.Book, securities.Holding) {
	base, h := ledgertest.InvestBook(t)
	history := listing("AAA", "CHF", "2026-04-10", "400", "2026-04-14", "100")
	history.Splits = splits
	b := quotesFrom(base, &fakeSource{listings: map[string]quotes.History{"AAA": history}}, today)
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-02", "buy", "10", "4000.00", ""))
	confirm(b, h.ID, "AAA")
	refresh(b)
	return b, h
}

var fourForOne = quotes.Split{Day: "2026-04-13", Numerator: "4", Denominator: "1"}

func position(b ledgertest.Book, who store.Who, account, holding uuid.UUID) securities.Position {
	b.T.Helper()
	p, err := b.Securities.Portfolio(ctx, who, &account)
	b.Must(err)
	i := slices.IndexFunc(p.Positions, func(x securities.Position) bool { return x.ID == holding })
	if i < 0 {
		b.T.Fatal("no position")
	}
	return p.Positions[i]
}
