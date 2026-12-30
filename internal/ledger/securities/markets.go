package securities

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"maps"
	"math/big"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/fjacquet/talent/internal/invest"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/quotes"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// The market indices: the same for every family, so asked once a day for all and kept in memory. What
// goes to the source is a symbol of the list and a day.

// DefaultIndices is the list of indices that the program is shipped with.
//
//go:embed markets.csv
var DefaultIndices []byte

// Index is one market index.
type Index struct {
	symbol, name string
	crypto       bool
}

// ReadIndices reads a list of "symbol;name" lines, with ";crypto" for what is quoted every day.
func ReadIndices(file []byte) ([]Index, error) {
	var list []Index
	seen := map[string]bool{}
	for i, line := range strings.Split(string(file), "\n") {
		if line = strings.TrimSpace(line); line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		symbol, rest, _ := strings.Cut(line, ";")
		name, kind, _ := strings.Cut(rest, ";")
		if !quoteSymbol.MatchString(symbol) || name == "" || kind != "" && kind != "crypto" || seen[symbol] {
			return nil, fmt.Errorf("line %d: want a symbol, once, and a name: \"^SSMI;SMI\"", i+1)
		}
		seen[symbol] = true
		list = append(list, Index{symbol, name, kind == "crypto"})
	}
	if len(list) == 0 {
		return nil, fmt.Errorf("no index in the list")
	}
	return list, nil
}

// MarketClose is the level of an index at the end of a day: no amount.
type MarketClose struct {
	Day   string `json:"day"`
	Price string `json:"price"`
}

// Market is an index with its last month. Ratio is the last close over the one before, minus one.
type Market struct {
	Symbol string        `json:"symbol"`
	Name   string        `json:"name"`
	Day    string        `json:"day"`
	Ratio  string        `json:"ratio"`
	Closes []MarketClose `json:"closes"`
}

// Markets are the indices that have something to show; Pending says that they are being asked.
type Markets struct {
	Pending bool     `json:"pending"`
	Markets []Market `json:"markets"`
}

// MarketState is what the server remembers of the indices.
type MarketState struct {
	mu      sync.Mutex
	asked   string // the day of the last run
	running bool
	closes  map[string][]quotes.Close
}

// claim takes the run of a day: one at a time, one a day.
func (m *MarketState) claim(day string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.running || m.asked == day {
		return false
	}
	m.asked, m.running = day, true
	return true
}

// done ends a run. What it did not get keeps its former closes.
func (m *MarketState) done(got map[string][]quotes.Close) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closes == nil {
		m.closes = map[string][]quotes.Close{}
	}
	maps.Copy(m.closes, got)
	m.running = false
}

// askIndices gives the closes of the last month before the day of now, of those that answer with two at
// least. A refusal stops the list.
func askIndices(ctx context.Context, source quotes.Source, list []Index, now time.Time) (map[string][]quotes.Close, error) {
	now = now.UTC()
	today, month := now.Format(time.DateOnly), now.AddDate(0, -1, 0).Format(time.DateOnly)
	out := map[string][]quotes.Close{}
	var failed error
	for _, x := range list {
		history, err := source.History(ctx, x.symbol, now.AddDate(0, 0, -40))
		if errors.Is(err, quotes.ErrRefused) {
			return out, err
		}
		var closes []quotes.Close
		for _, c := range history.Closes {
			_, badDay := time.Parse(time.DateOnly, c.Day)
			price, badPrice := invest.Decimal(c.Price, invest.PriceDecimals)
			if badDay == nil && badPrice == nil && price.Sign() > 0 && c.Day >= month && c.Day < today {
				closes = append(closes, c)
			}
		}
		if err != nil || len(closes) < 2 {
			failed = quotes.ErrFailed
			continue
		}
		slices.SortFunc(closes, func(a, b quotes.Close) int { return strings.Compare(a.Day, b.Day) })
		out[x.symbol] = closes
	}
	return out, failed
}

// marketViews are the indices of the list with two closes, the last not too old, in its order.
func marketViews(list []Index, closes map[string][]quotes.Close, today string) []Market {
	out := []Market{}
	for _, x := range list {
		c := closes[x.symbol]
		if len(c) < 2 || invest.Old(c[len(c)-1].Day, today, x.crypto) {
			continue
		}
		// Both were read by askIndices, and are above zero.
		last, _ := new(big.Rat).SetString(c[len(c)-1].Price)
		before, _ := new(big.Rat).SetString(c[len(c)-2].Price)
		ratio := last.Quo(last, before).Sub(last, big.NewRat(1, 1))
		m := Market{Symbol: x.symbol, Name: x.name, Day: c[len(c)-1].Day, Ratio: ratio.FloatString(6)}
		for _, v := range c {
			m.Closes = append(m.Closes, MarketClose{v.Day, v.Price})
		}
		out = append(out, m)
	}
	return out
}

// Markets gives the indices to a member of the family, and starts their run of the day if it was not. It
// never waits for the source.
func (s *Service) Markets(ctx context.Context, who store.Who) (Markets, error) {
	out := Markets{Markets: []Market{}}
	err := s.db.Read(ctx, who, func(tx pgx.Tx) error {
		var member bool
		if err := tx.QueryRow(ctx, "SELECT is_member()").Scan(&member); err != nil {
			return err
		}
		if !member {
			return terms.ErrNotFound
		}
		return nil
	})
	if err != nil || s.Quotes == nil {
		return out, err
	}
	// Before the answer is composed, so that the first one says that it is pending.
	s.RefreshMarkets()
	s.markets.mu.Lock()
	defer s.markets.mu.Unlock()
	out.Pending = s.markets.running
	out.Markets = marketViews(s.indices, s.markets.closes, s.quoteDay())
	return out, nil
}

// RefreshMarkets asks for the indices in the background, once a day: it returns at once. WaitQuotes waits
// for it too.
func (s *Service) RefreshMarkets() {
	day := s.quoteDay()
	if s.Quotes == nil || !s.markets.claim(day) {
		return
	}
	s.asking.Go(func() {
		var got map[string][]quotes.Close
		defer func() { s.markets.done(got) }()
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		// A refusal of the securities holds for the indices; theirs does not stop the securities.
		var stopped bool
		err := s.db.ReadUntranslated(ctx, store.Who{}, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, "SELECT quote_stopped($1::text::date)", day).Scan(&stopped)
		})
		if err == nil && !stopped {
			got, err = askIndices(ctx, s.Quotes, s.indices, s.db.Now())
		}
		if err != nil && s.Log != nil {
			s.Log.Warn("markets", "error", err)
		}
	})
}
