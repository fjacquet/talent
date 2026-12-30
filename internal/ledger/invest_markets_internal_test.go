package ledger

import (
	"context"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/fjacquet/talent/internal/quotes"
)

// What needs no database. invest_markets_test.go has the rest.

type indexSource struct {
	quotes.Source
	asked   []string
	closes  map[string][]quotes.Close
	refused string
}

func (f *indexSource) History(_ context.Context, symbol string, from time.Time) (quotes.History, error) {
	f.asked = append(f.asked, symbol+" "+from.Format(time.DateOnly))
	if symbol == f.refused {
		return quotes.History{}, quotes.ErrRefused
	}
	closes, ok := f.closes[symbol]
	if !ok {
		return quotes.History{}, quotes.ErrFailed
	}
	return quotes.History{Closes: closes}, nil
}

func closesOf(pairs ...string) []quotes.Close {
	var out []quotes.Close
	for i := 0; i+1 < len(pairs); i += 2 {
		out = append(out, quotes.Close{Day: pairs[i], Price: pairs[i+1]})
	}
	return out
}

func indices(t *testing.T) []Index {
	t.Helper()
	list, err := ReadIndices(DefaultIndices)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func TestReadIndices(t *testing.T) {
	want := []Index{{"^SSMI", "SMI", false}, {"^GSPC", "S&P 500", false}, {"BTC-USD", "Bitcoin", true}}
	if got := indices(t); !slices.Equal(got, want) {
		t.Errorf("list %v", got)
	}
	for _, bad := range []string{"", "^SSMI", "^SSMI;", "a/b;Name", "AAA;A;coin", "AAA;A\nAAA;B"} {
		if _, err := ReadIndices([]byte(bad)); err == nil {
			t.Errorf("%q read", bad)
		}
	}
}

func TestIndexClosesDropTheRunningDay(t *testing.T) {
	now := time.Date(2026, 4, 15, 10, 0, 0, 0, time.UTC)
	f := &indexSource{closes: map[string][]quotes.Close{
		"^SSMI": closesOf("2026-03-10", "1", "2026-04-13", "100", "2026-04-14", "101", "2026-04-15", "150", "2026-04-16", "160", "x", "1", "2026-04-12", "-1"),
		// Nothing usable: a failure.
		"^GSPC": closesOf("2026-04-15", "5"),
	}}
	got, err := askIndices(context.Background(), f, indices(t), now)
	if err == nil {
		t.Error("the failure of one is not said")
	}
	want := map[string][]quotes.Close{"^SSMI": closesOf("2026-04-13", "100", "2026-04-14", "101")}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("closes %v", got)
	}
	// A symbol and a day, 40 days back, and nothing else.
	if asked := []string{"^SSMI 2026-03-06", "^GSPC 2026-03-06", "BTC-USD 2026-03-06"}; !slices.Equal(f.asked, asked) {
		t.Errorf("asked %v", f.asked)
	}
}

func TestIndicesStopWhenRefused(t *testing.T) {
	now := time.Date(2026, 4, 15, 10, 0, 0, 0, time.UTC)
	f := &indexSource{refused: "^GSPC", closes: map[string][]quotes.Close{"^SSMI": closesOf("2026-04-13", "1", "2026-04-14", "2")}}
	got, err := askIndices(context.Background(), f, indices(t), now)
	if err == nil || len(got) != 1 || len(f.asked) != 2 {
		t.Errorf("closes %v, asked %v, %v", got, f.asked, err)
	}
}

func TestIndicesAreClaimedOnceADay(t *testing.T) {
	var m MarketState
	if !m.claim("2026-04-15") {
		t.Fatal("first")
	}
	if m.claim("2026-04-16") {
		t.Error("two runs at once")
	}
	m.done(map[string][]quotes.Close{"^SSMI": closesOf("2026-04-14", "1")})
	if m.claim("2026-04-15") {
		t.Error("twice a day")
	}
	if !m.claim("2026-04-16") {
		t.Fatal("the next day")
	}
	// A failure keeps what was there.
	m.done(nil)
	if len(m.closes["^SSMI"]) != 1 || m.running {
		t.Errorf("state %v %v", m.closes, m.running)
	}
}

func TestMarketViews(t *testing.T) {
	list := indices(t)
	closes := map[string][]quotes.Close{
		"^SSMI":   closesOf("2026-04-13", "3", "2026-04-14", "2"),
		"^GSPC":   closesOf("2026-04-14", "1"),                    // one close only
		"BTC-USD": closesOf("2026-04-10", "1", "2026-04-11", "2"), // too old for a coin
	}
	want := []Market{{Symbol: "^SSMI", Name: "SMI", Day: "2026-04-14", Ratio: "-0.333333",
		Closes: []MarketClose{{"2026-04-13", "3"}, {"2026-04-14", "2"}}}}
	if got := marketViews(list, closes, "2026-04-15"); !reflect.DeepEqual(got, want) {
		t.Errorf("markets %+v", got)
	}
	// The same days are not yet old for an exchange; after five sessions they are.
	closes = map[string][]quotes.Close{"^SSMI": closes["BTC-USD"]}
	if got := marketViews(list, closes, "2026-04-15"); len(got) != 1 || got[0].Ratio != "1.000000" {
		t.Errorf("markets %+v", got)
	}
	if got := marketViews(list, closes, "2026-04-20"); got == nil || len(got) != 0 {
		t.Errorf("old: %+v", got)
	}
}
