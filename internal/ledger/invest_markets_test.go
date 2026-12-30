package ledger_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/fjacquet/talent/internal/ledger"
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

func (b book) markets(who store.Who) ledger.Markets {
	b.t.Helper()
	m, err := b.Markets(ctx, who)
	b.must(err)
	return m
}

func TestMarketsAreAskedOnceADay(t *testing.T) {
	b := newBook(t)
	now := time.Date(2026, 4, 15, 10, 0, 0, 0, time.UTC)
	b.Service = ledger.New(b.db.App, func() time.Time { return now })
	f := &fakeSource{listings: indexListings()}
	b.Quotes = f
	b.markets(b.Alice)
	b.WaitQuotes()
	got := b.markets(b.David)
	b.WaitQuotes()
	if asked := f.take(); !slices.Equal(asked, marketAsks) {
		t.Fatalf("asked %v", asked)
	}
	if got.Pending || len(got.Markets) != 3 || got.Markets[0].Name != "SMI" || got.Markets[0].Ratio != "0.100000" ||
		got.Markets[0].Day != "2026-04-14" || len(got.Markets[0].Closes) != 2 {
		t.Fatalf("markets %+v", got)
	}
	now = now.AddDate(0, 0, 1)
	b.markets(b.Alice)
	b.WaitQuotes()
	if asked := f.take(); len(asked) != 3 {
		t.Fatalf("the next day %v", asked)
	}
	if _, err := b.Markets(ctx, store.Who{User: b.David.User, Space: b.Alice.Space}); !errors.Is(err, ledger.ErrNotFound) {
		t.Errorf("an outsider: %v", err)
	}
}

func TestMarketsRefused(t *testing.T) {
	base, h := investBook(t)
	f := &fakeSource{listings: map[string]quotes.History{"AAA": listing("AAA", "CHF")}, broken: map[string]bool{"^SSMI": true}}
	b := base.quotesFrom(f, today)
	b.markets(b.Alice)
	b.WaitQuotes()
	b.markets(b.Alice)
	b.WaitQuotes()
	if asked := f.take(); !slices.Equal(asked, []string{"^SSMI 2026-03-06"}) {
		t.Fatalf("asked %v", asked)
	}
	// The securities are still asked.
	b.confirm(h.ID, "AAA")
	b.trade(b.Alice, deal(h, "2026-02-02", "buy", "10", "100.00", ""))
	b.refresh()
	if asked := f.take(); !slices.Equal(asked, []string{"AAA 2026-02-01"}) {
		t.Fatalf("securities %v", asked)
	}
}

func TestMarketsAfterQuotesStopped(t *testing.T) {
	base, h := investBook(t)
	f := &fakeSource{refuse: true}
	b := base.quotesFrom(f, today)
	b.confirm(h.ID, "AAA")
	b.trade(b.Alice, deal(h, "2026-02-02", "buy", "10", "100.00", ""))
	b.refresh()
	f.take()
	b.markets(b.Alice)
	b.WaitQuotes()
	got := b.markets(b.Alice)
	if asked := f.take(); len(asked) != 0 || got.Pending || len(got.Markets) != 0 {
		t.Fatalf("asked %v, markets %+v", asked, got)
	}
}

func TestMarketsOff(t *testing.T) {
	b := newBook(t)
	got := b.markets(b.Alice)
	b.WaitQuotes()
	if got.Pending || got.Markets == nil || len(got.Markets) != 0 {
		t.Fatalf("markets %+v", got)
	}
}

func TestMarketsAskNothingElse(t *testing.T) {
	f := &fakeSource{}
	b := newBook(t).quotesFrom(f, today)
	b.RefreshMarkets()
	b.WaitQuotes()
	if asked := f.take(); !slices.Equal(asked, marketAsks) {
		t.Fatalf("asked %v", asked)
	}
}
