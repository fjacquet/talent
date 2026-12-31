package securities

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"math/big"
	"regexp"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/invest"
	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/quotes"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// Automatic quotes. What goes to the source is a symbol, an ISIN and a day. The quotes are no part of
// the books: the server writes them for nobody, without next_seq, and they leave no history.

// ErrQuotesRefused: the source refused or is down, and nothing is asked of it until tomorrow.
var ErrQuotesRefused = base.Conflict("quotes_refused")

// QuoteChoices bounds the listings that one person makes the server ask for: chosen or searched in an
// hour, or brought by an export.
const QuoteChoices = 60

// quoteSymbol keeps what goes into the address of a request to the symbols of the source.
var quoteSymbol = regexp.MustCompile(`^[A-Z0-9^][A-Z0-9.=^-]{0,30}$`)

// CleanQuoteSymbol reads a confirmed symbol; "-" is "no quotes for this one", empty no choice.
func CleanQuoteSymbol(s string) (string, error) {
	s = strings.ToUpper(strings.TrimSpace(s))
	if s != "" && s != "-" && !quoteSymbol.MatchString(s) {
		return "", base.Invalid("quote_symbol")
	}
	return s, nil
}

// changeQuotes drops what the former listing of a holding gave, save what was dismissed, and lets the
// new one be asked even if the position was today.
func changeQuotes(ctx context.Context, tx pgx.Tx, holding uuid.UUID) error {
	for _, sql := range []string{"DELETE FROM quote WHERE space_id = " + base.CurSpace + " AND holding_id = $1",
		"DELETE FROM quote_split WHERE space_id = " + base.CurSpace + " AND holding_id = $1 AND NOT dismissed",
		"SELECT quote_forget($1)"} {
		if _, err := tx.Exec(ctx, sql, holding); err != nil {
			return err
		}
	}
	return nil
}

// AnnouncedSplit turns Denominator units into Numerator new ones from Day on, as the source says.
type AnnouncedSplit struct {
	Day         terms.Date `json:"day"`
	Numerator   string     `json:"numerator"`
	Denominator string     `json:"denominator"`
	// Entered is the day of the movement that says it, when another movement of the position lies between
	// the two days: that day then counts, and Trade is the movement to correct.
	Entered terms.Date `json:"entered_day,omitempty"`
	Trade   *uuid.UUID `json:"trade_id,omitempty"`
}

// SplitFact is an announced split as stored, with the movement that answers to it, if one does, and the
// day that movement counts from, as split_matches pairs them.
type SplitFact struct {
	AnnouncedSplit
	dismissed     bool
	trade         *uuid.UUID
	entered, from *terms.Date
}

// SplitFactsTx reads those the caller reads that match condition, per holding, oldest first; it filters by
// what the caller reads itself. condition is SQL of the program, never of a request, joined by AND: an OR in
// it must be inside parentheses.
func (s *Service) SplitFactsTx(ctx context.Context, tx pgx.Tx, condition string, of any) (map[uuid.UUID][]SplitFact, error) {
	rows, err := tx.Query(ctx, "SELECT p.holding_id, p.day::text, trim_scale(p.numerator)::text, trim_scale(p.denominator)::text,"+
		" p.dismissed, m.trade, m.entered_day::text, m.counts::text FROM quote_split p"+
		" LEFT JOIN LATERAL split_matches(p.space_id, p.holding_id) m ON m.announced = p.day"+
		" WHERE p.space_id = "+base.CurSpace+s.db.Readable("p")+" AND "+condition+" ORDER BY p.day", of)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID][]SplitFact{}
	var holding uuid.UUID
	var row SplitFact
	_, err = pgx.ForEachRow(rows, []any{&holding, &row.Day, &row.Numerator, &row.Denominator, &row.dismissed, &row.trade,
		&row.entered, &row.from}, func() error {
		out[holding] = append(out[holding], row)
		return nil
	})
	return out, err
}

// asSource gives each split movement the day it counts from, as valuation_facts does in the database.
func asSource(trades []invest.Trade, announced []SplitFact) []invest.Trade {
	out := slices.Clone(trades)
	for i, t := range out {
		for _, a := range announced {
			if a.trade != nil && a.trade.String() == t.ID {
				out[i].Day = string(*a.from)
			}
		}
	}
	return out
}

// pending is the oldest announced split that is past, that nobody dismissed, and that either no movement
// says, of a position that held units then, or one says on a day that does not count as that of the source.
func pending(trades []invest.Trade, announced []SplitFact, today string) *AnnouncedSplit {
	for _, a := range announced {
		day := string(a.Day)
		if a.dismissed || day > today || a.trade != nil && *a.from == a.Day {
			continue
		}
		out := a.AnnouncedSplit
		if a.trade != nil {
			out.Entered, out.Trade = *a.entered, a.trade
			return &out
		}
		before, err := time.Parse(time.DateOnly, day)
		if err == nil && invest.Quantities(trades, []string{before.AddDate(0, 0, -1).Format(time.DateOnly)})[0].Sign() != 0 {
			return &out
		}
	}
	return nil
}

// dismissSplit hides for good the split announced for day. The caller edits the account.
func dismissSplit(ctx context.Context, tx pgx.Tx, seq int64, h Holding, day terms.Date) error {
	tag, err := tx.Exec(ctx, "UPDATE quote_split SET dismissed = true WHERE space_id = "+base.CurSpace+
		" AND holding_id = $1 AND day::text = $2", h.ID, string(day))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return base.Invalid("dismiss_split")
	}
	return base.Record(ctx, tx, seq, base.Change{Object: "holding", ID: h.ID, Account: h.Account, Action: "update", Before: h, After: struct {
		Holding
		DismissedSplit terms.Date `json:"dismissed_split"`
	}{h, day}})
}

// quoteDay is the day of the server, by which a symbol is asked once.
func (s *Service) quoteDay() string { return s.db.Now().UTC().Format(time.DateOnly) }

// RefreshQuotes asks for the closes of the held positions that were not asked today, in the background: it
// returns at once. One run at a time.
func (s *Service) RefreshQuotes() {
	if s.Quotes == nil || !s.quoting.CompareAndSwap(false, true) {
		return
	}
	s.background(func() { s.quoting.Store(false) }, s.refreshQuotes)
}

// background runs a task that asks the source, then done.
func (s *Service) background(done func(), run func(context.Context) error) {
	s.asking.Go(func() {
		defer done()
		// Longer than any list of one family, and an end for a source that only hangs.
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
		defer cancel()
		if err := run(ctx); err != nil && s.Log != nil {
			s.Log.Warn("quotes", "error", err)
		}
	})
}

// WaitQuotes waits for the runs there may be.
func (s *Service) WaitQuotes() { s.asking.Wait() }

func (s *Service) refreshQuotes(ctx context.Context) error {
	day := s.quoteDay()
	latest := s.db.Now().UTC().AddDate(0, 0, 1).Format(time.DateOnly)
	var failed error
	for {
		// Out of time: what was not asked is left for another run.
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var claim uuid.UUID
		var symbol string
		var since time.Time
		err := s.db.WriteUnnumbered(ctx, store.Who{}, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, "SELECT claim, symbol, since FROM quote_claim($1::text::date)", day).Scan(&claim, &symbol, &since)
		})
		if errors.Is(err, pgx.ErrNoRows) {
			return failed
		}
		if err != nil {
			return err
		}
		// A day before: the exchanges ahead of UTC stamp a day on the one before it.
		history, err := s.Quotes.History(ctx, symbol, since.AddDate(0, 0, -1))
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
		if err := s.storeQuotes(ctx, claim, history, latest); err != nil {
			failed = err
		}
	}
}

// storeQuotes writes an answer for the position of a claim. A row that the books cannot hold is dropped,
// not the answer.
func (s *Service) storeQuotes(ctx context.Context, claim uuid.UUID, history quotes.History, latest string) error {
	known := func(day string) bool {
		_, err := time.Parse(time.DateOnly, day)
		return err == nil && day >= "1900-01-01" && day <= latest
	}
	number := func(text string, places int) bool {
		r, err := invest.Decimal(text, places)
		return err == nil && r.Sign() > 0
	}
	// The last of a day wins.
	closes := map[string]string{}
	for _, c := range history.Closes {
		if known(c.Day) && number(c.Price, invest.PriceDecimals) {
			closes[c.Day] = c.Price
		}
	}
	days := slices.Sorted(maps.Keys(closes))
	prices := make([]string, len(days))
	for i, d := range days {
		prices[i] = closes[d]
	}
	splitDays, numerators, denominators := []string{}, []string{}, []string{}
	for _, x := range history.Splits {
		if known(x.Day) && !slices.Contains(splitDays, x.Day) && number(x.Numerator, invest.QuantityDecimals) &&
			number(x.Denominator, invest.QuantityDecimals) {
			splitDays, numerators, denominators = append(splitDays, x.Day), append(numerators, x.Numerator), append(denominators, x.Denominator)
		}
	}
	return s.db.WriteUnnumbered(ctx, store.Who{}, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "SELECT quote_store($1, $2, $3::text[]::date[], $4::text[]::numeric[], $5::text[]::date[],"+
			" $6::text[]::numeric[], $7::text[]::numeric[])", claim, history.Currency, days, prices, splitDays, numerators, denominators)
		return err
	})
}

func (s *Service) quotesRefused(ctx context.Context) error {
	return s.db.WriteUnnumbered(ctx, store.Who{}, func(tx pgx.Tx) error {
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
	Nature   string `json:"nature"`
	// Split says that a split came since the day asked, or between the last close and that day: the price
	// is then not that of the units of that day, and none is given.
	Split bool `json:"split,omitempty"`
}

// QuoteSuggestions are the listings found, that of the account's currency first, and the price of the
// last purchase or sale, in the currency of the holding, to compare with.
type QuoteSuggestions struct {
	Candidates []QuoteCandidate `json:"candidates"`
	TradePrice string           `json:"trade_price,omitempty"`
	TradeDay   terms.Date       `json:"trade_day,omitempty"`
}

// maxCandidates bounds what one search shows, and the requests for each list of symbols. It leaves room for
// every exchange that a search by ISIN may name: the one in the currency of the holding may come last.
const maxCandidates = 12

// SuggestQuotes asks the source for the listings of a holding, for who may edit it: by the symbol typed,
// else by its ISIN, else by its symbol.
func (s *Service) SuggestQuotes(ctx context.Context, who store.Who, id uuid.UUID, typed string) (out QuoteSuggestions, err error) {
	out.Candidates = []QuoteCandidate{}
	if typed, err = CleanQuoteSymbol(typed); err != nil || typed == "-" {
		return out, base.Invalid("symbol")
	}
	var h Holding
	var currency string
	var stopped bool
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		if h, err = s.holding(ctx, tx, id, terms.LevelEdit); err != nil {
			return err
		}
		if err := mayEdit(ctx, tx, h.Account); err != nil {
			return err
		}
		if currency, err = base.AccountCurrency(ctx, tx, h.Account); err != nil {
			return err
		}
		trades, err := s.TradesTx(ctx, tx, "t.holding_id = $1", id)
		if err != nil {
			return err
		}
		out.TradePrice, out.TradeDay = tradePrice(trades)
		return tx.QueryRow(ctx, "SELECT quote_stopped($1::text::date)", s.quoteDay()).Scan(&stopped)
	})
	if err = s.mayAsk(err, stopped); err != nil {
		return out, err
	}
	a := s.asker(ctx, &out, "")
	search := func(query string) error {
		if query == "" || len(out.Candidates) > 0 {
			return nil
		}
		return a.search(query)
	}
	if typed != "" {
		if err = a.listings(typed); err == nil {
			err = search(typed)
		}
	} else if err = search(h.ISIN); err == nil {
		if err = a.swiss(h.Currency); err == nil {
			err = search(h.Symbol)
		}
	}
	currencyFirst(out.Candidates, currency)
	return out, err
}

// FindListings asks the source for the listings of a symbol or an ISIN typed in an account that holds
// nothing of it yet, for who may edit it. With a day, query is one of those listings, and its price is
// that of the day.
func (s *Service) FindListings(ctx context.Context, who store.Who, account uuid.UUID, query string, day terms.Date) (out QuoteSuggestions, err error) {
	out.Candidates = []QuoteCandidate{}
	// "" for what is no ISIN, refused or not: it is then read as a symbol.
	isin, _ := cleanISIN(query)
	if isin == "" {
		if query, err = CleanQuoteSymbol(query); err != nil || query == "" || query == "-" {
			return out, base.Invalid("symbol")
		}
	}
	if day != "" {
		if err := accounts.CheckDate(string(day), "day"); err != nil {
			return out, err
		}
		if string(day) > s.db.Now().UTC().AddDate(0, 0, 1).Format(time.DateOnly) {
			return out, base.Invalid("day")
		}
	}
	var currency string
	var stopped bool
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		if err := s.db.Require(ctx, tx, account, terms.LevelEdit); err != nil {
			return err
		}
		if currency, err = base.AccountCurrency(ctx, tx, account); err != nil {
			return err
		}
		if err := mayEdit(ctx, tx, account); err != nil {
			return err
		}
		return tx.QueryRow(ctx, "SELECT quote_stopped($1::text::date)", s.quoteDay()).Scan(&stopped)
	})
	if err = s.mayAsk(err, stopped); err != nil {
		return out, err
	}
	a := s.asker(ctx, &out, day)
	switch {
	case day != "":
		err = a.listings(query)
	case isin != "":
		err = a.search(isin)
	default:
		// A coin is quoted as a pair: BTC is also the symbol of a listed fund.
		if !strings.ContainsAny(query, ".-") {
			err = a.listings(query+"-"+currency, query+"-USD")
		}
		if err == nil {
			err = a.listings(query)
		}
		// A pair that answered as a coin says what was typed: no search, a coin is three requests.
		if err == nil && !slices.ContainsFunc(out.Candidates, func(c QuoteCandidate) bool { return c.Nature == "crypto" && c.Symbol != query }) {
			err = a.search(query)
		}
	}
	currencyFirst(out.Candidates, currency)
	return out, err
}

// tradePrice is the price of one unit at the last purchase or sale entered, and its day; "" without one.
func tradePrice(trades []Trade) (string, terms.Date) {
	for _, t := range slices.Backward(trades) {
		m := t.Movement()
		if (t.Kind == "buy" || t.Kind == "sell") && !t.Cancelled && m.Quantity.Sign() > 0 {
			price := new(big.Rat).Quo(m.Amount, m.Quantity)
			return strings.TrimSuffix(strings.TrimRight(price.FloatString(6), "0"), "."), t.Day
		}
	}
	return "", ""
}

// mayEdit asks the database too: a search writes nothing that a policy would refuse.
func mayEdit(ctx context.Context, tx pgx.Tx, account uuid.UUID) error {
	var edits bool
	if err := tx.QueryRow(ctx, "SELECT $1 IN (SELECT accounts_at(3::smallint))", account).Scan(&edits); err != nil {
		return err
	}
	if !edits {
		return terms.ErrForbidden
	}
	return nil
}

// mayAsk is what the reading of the books before a search leaves to say.
func (s *Service) mayAsk(err error, stopped bool) error {
	switch {
	case err != nil:
		return err
	case s.Quotes == nil:
		return terms.ErrNotFound
	case stopped:
		return ErrQuotesRefused
	}
	return nil
}

// currencyFirst puts the listings in the currency of the account first; otherwise the order of asking.
func currencyFirst(list []QuoteCandidate, currency string) {
	other := func(c QuoteCandidate) int {
		if c.Currency == currency {
			return 0
		}
		return 1
	}
	slices.SortStableFunc(list, func(a, b QuoteCandidate) int { return other(a) - other(b) })
}

// asker gathers the candidates of one search.
type asker struct {
	s    *Service
	ctx  context.Context
	out  *QuoteSuggestions
	day  terms.Date
	seen map[string]bool
}

func (s *Service) asker(ctx context.Context, out *QuoteSuggestions, day terms.Date) asker {
	return asker{s, ctx, out, day, map[string]bool{}}
}

// What the source answers to one that fails is no candidate; a refusal stops everything.
func (a asker) refused(err error) error {
	if !errors.Is(err, quotes.ErrRefused) {
		return nil
	}
	return cmp.Or(a.s.quotesRefused(a.ctx), ErrQuotesRefused)
}

func (a asker) search(query string) error {
	symbols, err := a.s.Quotes.Search(a.ctx, query)
	if err != nil {
		return a.refused(err)
	}
	return a.listings(symbols...)
}

// ticker is search for a symbol that nobody confirmed: only the listings of that very symbol, on any exchange.
func (a asker) ticker(symbol string) error {
	symbol, err := CleanQuoteSymbol(symbol)
	if err != nil || symbol == "" || symbol == "-" {
		return nil
	}
	symbols, err := a.s.Quotes.Search(a.ctx, symbol)
	if err != nil {
		return a.refused(err)
	}
	return a.listings(slices.DeleteFunc(slices.Clone(symbols), func(s string) bool {
		root, _, _ := strings.Cut(s, ".")
		return root != symbol
	})...)
}

// swiss adds, to what a search by ISIN found, the guesses of the Swiss exchange that answer in the
// currency of the holding.
func (a asker) swiss(currency string) error {
	n := len(a.out.Candidates)
	err := a.listings(swissGuesses(a.out.Candidates, currency)...)
	kept := slices.DeleteFunc(a.out.Candidates[n:], func(c QuoteCandidate) bool { return c.Currency != currency })
	a.out.Candidates = a.out.Candidates[:n+len(kept)]
	return err
}

// listings asks for each symbol not asked yet: its last close, or that of the day of the search.
func (a asker) listings(symbols ...string) error {
	from, first := a.s.db.Now().AddDate(0, 0, -14), ""
	if day, err := time.Parse(time.DateOnly, string(a.day)); err == nil {
		// The close may be seven days old; a day more for the exchanges ahead of UTC.
		from, first = day.AddDate(0, 0, -8), day.AddDate(0, 0, -7).Format(time.DateOnly)
	}
	asked := 0
	for _, symbol := range symbols {
		if a.seen[symbol] || !quoteSymbol.MatchString(symbol) || asked == maxCandidates || len(a.out.Candidates) == maxCandidates {
			continue
		}
		a.seen[symbol] = true
		asked++
		history, err := a.s.Quotes.History(a.ctx, symbol, from)
		if err != nil {
			if err := a.refused(err); err != nil {
				return err
			}
			continue
		}
		if _, err := money.Parse("0", history.Currency); err != nil {
			continue
		}
		c := QuoteCandidate{Symbol: symbol, Name: history.Name, Exchange: history.Exchange, Currency: history.Currency, Nature: "security"}
		if history.Crypto {
			c.Name, c.Nature = strings.TrimSuffix(c.Name, " "+c.Currency), "crypto"
		}
		for _, x := range history.Closes {
			if a.day == "" || x.Day >= first && x.Day <= string(a.day) {
				c.Price, c.Day = x.Price, x.Day
			}
		}
		// A split since the close, or since the day when there is none: its units are not those of today.
		since := cmp.Or(c.Day, string(a.day))
		if a.day != "" && slices.ContainsFunc(history.Splits, func(x quotes.Split) bool { return x.Day > since }) {
			c.Price, c.Day, c.Split = "", "", true
		}
		a.out.Candidates = append(a.out.Candidates, c)
	}
	return nil
}
