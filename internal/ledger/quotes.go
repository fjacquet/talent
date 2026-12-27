package ledger

import (
	"cmp"
	"context"
	"errors"
	"math/big"
	"regexp"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/quotes"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// Automatic quotes. What goes to the source is a symbol, an ISIN and a day. The quotes are no part of
// the books: the server writes them for nobody, without next_seq, and they leave no history.

// ErrQuotesRefused: the source refused or is down, and nothing is asked of it until tomorrow.
var ErrQuotesRefused = conflict("quotes_refused")

// quoteSymbol keeps what goes into the address of a request to the symbols of the source.
var quoteSymbol = regexp.MustCompile(`^[A-Z0-9^][A-Z0-9.=^-]{0,30}$`)

// cleanQuoteSymbol reads a confirmed symbol; "-" is "no quotes for this one", empty no choice.
func cleanQuoteSymbol(s string) (string, error) {
	s = strings.ToUpper(strings.TrimSpace(s))
	if s != "" && s != "-" && !quoteSymbol.MatchString(s) {
		return "", invalid("quote_symbol")
	}
	return s, nil
}

// changeQuotes drops the quotes of the former symbol of a holding, and lets the new one be asked even if
// it was today.
func changeQuotes(ctx context.Context, tx pgx.Tx, holding uuid.UUID, symbol string) error {
	if _, err := tx.Exec(ctx, "DELETE FROM quote WHERE space_id = "+curSpace+" AND holding_id = $1", holding); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, "SELECT quote_forget($1)", symbol)
	return err
}

// quoteDay is the day of the server, by which a symbol is asked once.
func (s *Service) quoteDay() string { return s.now().UTC().Format(time.DateOnly) }

// RefreshQuotes asks for the closes of the held symbols that were not asked today, in the background: it
// returns at once. One run at a time.
func (s *Service) RefreshQuotes() {
	if s.Quotes == nil || !s.quoting.CompareAndSwap(false, true) {
		return
	}
	s.asking.Go(func() {
		defer s.quoting.Store(false)
		// Longer than any list of one family, and an end for a source that only hangs.
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		if err := s.refreshQuotes(ctx); err != nil && s.Log != nil {
			s.Log.Warn("quotes", "error", err)
		}
	})
}

// WaitQuotes waits for the run there may be.
func (s *Service) WaitQuotes() { s.asking.Wait() }

func (s *Service) refreshQuotes(ctx context.Context) error {
	day := s.quoteDay()
	latest := s.now().UTC().AddDate(0, 0, 1).Format(time.DateOnly)
	var failed error
	for {
		// Out of time: what was not asked is left for another run.
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var symbol string
		var since time.Time
		err := s.db.Write(ctx, store.Who{}, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, "SELECT symbol, since FROM quote_claim($1::text::date)", day).Scan(&symbol, &since)
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return failed
		}
		if err != nil {
			return err
		}
		history, err := s.Quotes.History(ctx, symbol, since)
		if errors.Is(err, quotes.ErrRefused) {
			return errors.Join(err, s.quotesRefused(ctx))
		}
		if err != nil {
			// The last quote stays with its day; tomorrow is another.
			failed = err
			continue
		}
		if _, err := money.Parse("0", history.Currency); err != nil {
			continue
		}
		var days, prices []string
		for _, c := range history.Closes {
			if c.Day <= latest {
				days, prices = append(days, c.Day), append(prices, c.Price)
			}
		}
		if err := s.db.Write(ctx, store.Who{}, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, "SELECT quote_store($1, $2, $3::text[]::date[], $4::text[]::numeric[])", symbol, history.Currency, days, prices)
			return err
		}); err != nil {
			failed = err
		}
	}
}

func (s *Service) quotesRefused(ctx context.Context) error {
	return s.db.Write(ctx, store.Who{}, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "SELECT quote_refused($1::text::date)", s.quoteDay())
		return err
	})
}

// QuoteCandidate is one listing that may be that of a holding, with its last close.
type QuoteCandidate struct {
	Symbol   string `json:"symbol"`
	Name     string `json:"name"`
	Exchange string `json:"exchange"`
	Currency string `json:"currency"`
	Price    string `json:"price,omitempty"`
	Day      string `json:"day,omitempty"`
}

// QuoteSuggestions are the listings found, that of the account's currency first, and the price of the
// last purchase or sale, in the currency of the holding, to compare with.
type QuoteSuggestions struct {
	Candidates []QuoteCandidate `json:"candidates"`
	TradePrice string           `json:"trade_price,omitempty"`
	TradeDay   Date             `json:"trade_day,omitempty"`
}

// maxCandidates bounds the requests that one search makes.
const maxCandidates = 5

// SuggestQuotes asks the source for the listings of a holding, for who may edit it: by the symbol typed,
// else by its ISIN, else by its symbol.
func (s *Service) SuggestQuotes(ctx context.Context, who store.Who, id uuid.UUID, typed string) (out QuoteSuggestions, err error) {
	out.Candidates = []QuoteCandidate{}
	if typed, err = cleanQuoteSymbol(typed); err != nil || typed == "-" {
		return out, invalid("symbol")
	}
	var h Holding
	var currency string
	var stopped bool
	err = s.read(ctx, who, func(tx pgx.Tx) error {
		if h, err = s.holding(ctx, tx, id, LevelEdit); err != nil {
			return err
		}
		// Asked of the database too: a search writes nothing that a policy would refuse.
		var edits bool
		if err := tx.QueryRow(ctx, "SELECT $1 IN (SELECT accounts_at(3::smallint))", h.Account).Scan(&edits); err != nil {
			return err
		}
		if !edits {
			return ErrForbidden
		}
		if currency, err = accountCurrency(ctx, tx, h.Account); err != nil {
			return err
		}
		trades, err := s.trades(ctx, tx, "t.holding_id = $1", id)
		if err != nil {
			return err
		}
		for _, t := range slices.Backward(trades) {
			m := t.movement()
			if (t.Kind == "buy" || t.Kind == "sell") && !t.Cancelled && m.Quantity.Sign() > 0 {
				price := new(big.Rat).Quo(m.Amount, m.Quantity)
				out.TradePrice, out.TradeDay = strings.TrimSuffix(strings.TrimRight(price.FloatString(6), "0"), "."), t.Day
				break
			}
		}
		return tx.QueryRow(ctx, "SELECT quote_stopped($1::text::date)", s.quoteDay()).Scan(&stopped)
	})
	switch {
	case err != nil:
		return out, err
	case s.Quotes == nil:
		return out, ErrNotFound
	case stopped:
		return out, ErrQuotesRefused
	}
	// What the source answers to one that fails is no candidate; a refusal stops everything.
	refused := func(err error) error {
		if !errors.Is(err, quotes.ErrRefused) {
			return nil
		}
		return cmp.Or(s.quotesRefused(ctx), ErrQuotesRefused)
	}
	listings := func(symbols []string) error {
		seen := map[string]bool{}
		for _, symbol := range symbols {
			if seen[symbol] || !quoteSymbol.MatchString(symbol) || len(seen) == maxCandidates {
				continue
			}
			seen[symbol] = true
			history, err := s.Quotes.History(ctx, symbol, s.now().AddDate(0, 0, -14))
			if err != nil {
				if err := refused(err); err != nil {
					return err
				}
				continue
			}
			if _, err := money.Parse("0", history.Currency); err != nil {
				continue
			}
			c := QuoteCandidate{Symbol: symbol, Name: history.Name, Exchange: history.Exchange, Currency: history.Currency}
			if n := len(history.Closes); n > 0 {
				c.Price, c.Day = history.Closes[n-1].Price, history.Closes[n-1].Day
			}
			out.Candidates = append(out.Candidates, c)
		}
		return nil
	}
	search := func(query string) error {
		if query == "" || len(out.Candidates) > 0 {
			return nil
		}
		symbols, err := s.Quotes.Search(ctx, query)
		if err != nil {
			return refused(err)
		}
		return listings(symbols)
	}
	if typed != "" {
		if err = listings([]string{typed}); err == nil {
			err = search(typed)
		}
	} else if err = search(h.ISIN); err == nil {
		err = search(h.Symbol)
	}
	// The currency of the account first; otherwise the order of the source.
	other := func(c QuoteCandidate) int {
		if c.Currency == currency {
			return 0
		}
		return 1
	}
	slices.SortStableFunc(out.Candidates, func(a, b QuoteCandidate) int { return other(a) - other(b) })
	return out, err
}
