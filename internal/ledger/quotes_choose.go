package ledger

import (
	"context"
	"math/big"
	"slices"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/invest"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// The listing of a position that has an ISIN is chosen by the server when there is no doubt. A wrong one
// is a wrong net worth: in doubt, none.

// chosenListing is the first candidate of the currency and nature of the holding whose close is within
// 5 % of price, that known from the books for the day the candidates were asked for.
func chosenListing(candidates []QuoteCandidate, currency, nature, price string) (string, bool) {
	known, ok := new(big.Rat).SetString(price)
	if !ok || known.Sign() <= 0 {
		return "", false
	}
	most := new(big.Rat).Mul(known, big.NewRat(5, 100))
	for _, c := range candidates {
		last, ok := new(big.Rat).SetString(c.Price)
		if ok && !c.Split && c.Currency == currency && c.Nature == nature && last.Sub(last, known).Abs(last).Cmp(most) <= 0 {
			return c.Symbol, true
		}
	}
	return "", false
}

// knownPrice is what the books say a unit of h was worth, and when: the last purchase or sale, else the
// last price given by a file or by hand. stored is newest first; nothing after latest counts.
func knownPrice(h Holding, trades []Trade, stored []priced, latest Date) (string, Date) {
	past := slices.DeleteFunc(slices.Clone(trades), func(t Trade) bool { return t.Day > latest })
	if price, day := tradePrice(past); price != "" {
		return price, day
	}
	for _, p := range stored {
		if p.Source != "quote" && p.Day <= latest {
			if p.currency != h.Currency {
				break
			}
			return p.Price, p.Day
		}
	}
	return "", ""
}

// ChooseQuotes chooses the listing of the positions of who that have none, in the background: it returns
// at once. One run at a time for a person.
func (s *Service) ChooseQuotes(who store.Who) {
	if s.Quotes == nil {
		return
	}
	if _, running := s.choosing.LoadOrStore(who, true); running {
		return
	}
	s.background(func() { s.choosing.Delete(who) }, func(ctx context.Context) error { return s.chooseQuotes(ctx, who) })
}

func (s *Service) chooseQuotes(ctx context.Context, who store.Who) error {
	type unlisted struct {
		Holding
		price string
		on    Date
	}
	day, latest := s.quoteDay(), Date(s.now().UTC().AddDate(0, 0, 1).Format(time.DateOnly))
	var list []unlisted
	err := s.read(ctx, who, func(tx pgx.Tx) error {
		// accounts_at: the database too says which positions this person edits.
		held, err := s.holdings(ctx, tx, "h.isin IS NOT NULL AND h.quote_symbol IS NULL AND h.account_id IN (SELECT accounts_at(3::smallint))"+
			" AND h.account_id IN (SELECT id FROM account WHERE space_id = "+curSpace+" AND closed_at IS NULL)")
		if err != nil || len(held) == 0 {
			return err
		}
		ids := make([]uuid.UUID, len(held))
		for i, h := range held {
			ids[i] = h.ID
		}
		trades, err := s.trades(ctx, tx, "t.holding_id = ANY($1)", ids)
		if err != nil {
			return err
		}
		of := map[uuid.UUID][]Trade{}
		for _, t := range trades {
			of[t.Holding] = append(of[t.Holding], t)
		}
		prices, err := s.storedPrices(ctx, tx, "p.holding_id = ANY($1)", ids)
		if err != nil {
			return err
		}
		for _, h := range held {
			if invest.Quantities(movements(of[h.ID]), []string{"9999-12-31"})[0].Sign() == 0 {
				continue
			}
			if price, on := knownPrice(h, of[h.ID], prices[h.ID], latest); price != "" {
				list = append(list, unlisted{h, price, on})
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	var failed error
	for _, x := range list {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		// Once a day for a position, whoever reads it.
		if last, ok := s.tried.Swap(x.ID, day); ok && last == day {
			continue
		}
		var stopped bool
		if err := s.read(ctx, who, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, "SELECT quote_stopped($1::text::date)", day).Scan(&stopped)
		}); err != nil || stopped {
			return err
		}
		var found QuoteSuggestions
		// Only a refusal is an error here, and it stops the run.
		if err := s.asker(ctx, &found, x.on).search(x.ISIN); err != nil {
			return err
		}
		symbol, ok := chosenListing(found.Candidates, x.Currency, x.Nature, x.price)
		if !ok {
			continue
		}
		if _, err := s.UpdateHolding(ctx, who, x.ID, HoldingPatch{QuoteSymbol: &symbol, asRead: &x.Holding}); err != nil {
			failed = err
			continue
		}
		s.RefreshQuotes()
	}
	return failed
}
