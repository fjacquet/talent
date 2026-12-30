package securities_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/securities"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/quotes"
	"github.com/fjacquet/talent/internal/store"
)

var marketAsks = []string{"BTC-USD 2026-03-06", "^GSPC 2026-03-06", "^SSMI 2026-03-06"}

func indexListings() map[string]quotes.History {
	out := map[string]quotes.History{}
	for _, s := range []string{"^SSMI", "^GSPC", "BTC-USD"} {
		out[s] = listing(s, "USD", "2026-04-13", "100", "2026-04-14", "110", "2026-04-15", "999")
	}
	return out
}

func markets(b ledgertest.Book, who store.Who) securities.Markets {
	b.T.Helper()
	m, err := b.Securities.Markets(ctx, who)
	b.Must(err)
	return m
}

func TestMarketsAreAskedOnceADay(t *testing.T) {
	b := ledgertest.New(t)
	now := time.Date(2026, 4, 15, 10, 0, 0, 0, time.UTC)
	b.Service = ledger.New(b.DB.App, func() time.Time { return now })
	f := &fakeSource{listings: indexListings()}
	b.Securities.Quotes = f
	markets(b, b.Alice)
	b.Securities.WaitQuotes()
	got := markets(b, b.David)
	b.Securities.WaitQuotes()
	if asked := f.take(); !slices.Equal(asked, marketAsks) {
		t.Fatalf("asked %v", asked)
	}
	if got.Pending || len(got.Markets) != 3 || got.Markets[0].Name != "SMI" || got.Markets[0].Ratio != "0.100000" ||
		got.Markets[0].Day != "2026-04-14" || len(got.Markets[0].Closes) != 2 {
		t.Fatalf("markets %+v", got)
	}
	now = now.AddDate(0, 0, 1)
	markets(b, b.Alice)
	b.Securities.WaitQuotes()
	if asked := f.take(); len(asked) != 3 {
		t.Fatalf("the next day %v", asked)
	}
	if _, err := b.Securities.Markets(ctx, store.Who{User: b.David.User, Space: b.Alice.Space}); !errors.Is(err, terms.ErrNotFound) {
		t.Errorf("an outsider: %v", err)
	}
}

func TestMarketsRefused(t *testing.T) {
	base, h := ledgertest.InvestBook(t)
	f := &fakeSource{listings: map[string]quotes.History{"AAA": listing("AAA", "CHF")}, broken: map[string]bool{"^SSMI": true}}
	b := quotesFrom(base, f, today)
	markets(b, b.Alice)
	b.Securities.WaitQuotes()
	markets(b, b.Alice)
	b.Securities.WaitQuotes()
	if asked := f.take(); !slices.Equal(asked, []string{"^SSMI 2026-03-06"}) {
		t.Fatalf("asked %v", asked)
	}
	// The securities are still asked.
	confirm(b, h.ID, "AAA")
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-02", "buy", "10", "100.00", ""))
	refresh(b)
	if asked := f.take(); !slices.Equal(asked, []string{"AAA 2026-02-01"}) {
		t.Fatalf("securities %v", asked)
	}
}

func TestMarketsAfterQuotesStopped(t *testing.T) {
	base, h := ledgertest.InvestBook(t)
	f := &fakeSource{refuse: true}
	b := quotesFrom(base, f, today)
	confirm(b, h.ID, "AAA")
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-02", "buy", "10", "100.00", ""))
	refresh(b)
	f.take()
	markets(b, b.Alice)
	b.Securities.WaitQuotes()
	got := markets(b, b.Alice)
	if asked := f.take(); len(asked) != 0 || got.Pending || len(got.Markets) != 0 {
		t.Fatalf("asked %v, markets %+v", asked, got)
	}
}

func TestMarketsOff(t *testing.T) {
	b := ledgertest.New(t)
	got := markets(b, b.Alice)
	b.Securities.WaitQuotes()
	if got.Pending || got.Markets == nil || len(got.Markets) != 0 {
		t.Fatalf("markets %+v", got)
	}
}

func TestMarketsAskNothingElse(t *testing.T) {
	f := &fakeSource{}
	b := quotesFrom(ledgertest.New(t), f, today)
	b.Securities.RefreshMarkets()
	b.Securities.WaitQuotes()
	if asked := f.take(); !slices.Equal(asked, marketAsks) {
		t.Fatalf("asked %v", asked)
	}
}
