package securities

import (
	"cmp"
	"context"
	"math/big"
	"slices"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/invest"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// What is read of the positions: computed at each request by internal/invest.

// Position is one holding with what its movements add up to, in its currency. A figure that no amount
// can hold is left out; without a price the value and the unrealised gain are unknown.
type Position struct {
	Holding
	Quantity   string       `json:"quantity"`
	Average    string       `json:"average_cost,omitempty"`
	Cost       *money.Money `json:"cost,omitempty"`
	Value      *money.Money `json:"value,omitempty"`
	Unrealised *money.Money `json:"unrealised,omitempty"`
	Realised   *money.Money `json:"realised,omitempty"`
	Dividends  *money.Money `json:"dividends,omitempty"`
	Withheld   *money.Money `json:"withheld_tax,omitempty"`
	Rewards    *money.Money `json:"rewards,omitempty"`
	Price      string       `json:"price,omitempty"`
	PriceDay   terms.Date   `json:"price_day,omitempty"`
	// Old: the price is older than five working days, three days for a crypto.
	Old bool `json:"old_price,omitempty"`
	// SplitDay is the last split that counts: the price above is that of one unit since.
	SplitDay terms.Date `json:"split_day,omitempty"`
	// UnpricedReward: a reward entered at no cost, for want of a price of its day.
	UnpricedReward bool `json:"unpriced_reward,omitempty"`
	// Quoted: the price is one of the source of quotes. PriceCurrency is set when it is not the
	// holding's: the value is then in it, and no gain is computed.
	Quoted        bool   `json:"quoted,omitempty"`
	PriceCurrency string `json:"price_currency,omitempty"`
	// QuotesOn: the server asks for quotes.
	QuotesOn bool `json:"quotes_on,omitempty"`
	// Announced is a split that the source says and no movement does: the value may be wrong meanwhile.
	Announced *AnnouncedSplit `json:"announced_split,omitempty"`
	// Move is what the quantity held today moved between the last two prices.
	Move *Move `json:"move,omitempty"`
}

// Move is a change of value due to the price alone, in its currency; Before is the value at the price
// before, Day that of the last one.
type Move struct {
	Change money.Money `json:"change"`
	Before money.Money `json:"before"`
	Ratio  string      `json:"ratio"`
	Day    terms.Date  `json:"day"`
}

// Portfolio is the positions of one account, or of all.
type Portfolio struct {
	Positions []Position `json:"positions"`
	// LeftOut counts the accounts of securities seen at the balance level only; 0 for one account.
	LeftOut int `json:"left_out"`
}

// StoredPrice is one given by hand or by a file.
type StoredPrice struct {
	Day    terms.Date `json:"day"`
	Price  string     `json:"price"`
	Source string     `json:"source"`
}

// Priced is a stored price or a quote, with its currency.
type Priced struct {
	StoredPrice
	currency string
}

// HoldingDetail is a position with its movements and prices, newest first.
type HoldingDetail struct {
	Position
	Trades []Trade       `json:"trades"`
	Prices []StoredPrice `json:"prices"`
	// Curve is the price of one unit held today, day by day, oldest first, in the currency of Price.
	Curve []CurvePoint `json:"curve"`

	said   []invest.Trade
	priced []invest.Price
}

// CurvePoint is the price of a day.
type CurvePoint struct {
	Day   terms.Date `json:"day"`
	Price string     `json:"price"`
}

// rounded is r in currency, nil when no amount can hold it.
func rounded(r *big.Rat, currency string) *money.Money {
	m, err := invest.Round(r, currency)
	if err != nil {
		return nil
	}
	return &m
}

// StoredPricesTx reads those the caller reads that match condition, per holding, newest first: those given by
// hand or by a file, and the quotes of the other days. It filters by what the caller reads itself. condition
// is SQL of the program, never of a request, joined by AND: an OR in it must be inside parentheses.
func (s *Service) StoredPricesTx(ctx context.Context, tx pgx.Tx, condition string, of any) (map[uuid.UUID][]Priced, error) {
	where := " p WHERE p.space_id = " + base.CurSpace + s.db.Readable("p") + " AND " + condition
	rows, err := tx.Query(ctx, "SELECT p.holding_id, p.day::text AS day, trim_scale(p.price)::text, p.source, p.currency FROM price"+where+
		" UNION ALL SELECT p.holding_id, p.day::text, trim_scale(p.price)::text, 'quote', p.currency FROM quote"+where+
		" AND NOT EXISTS (SELECT FROM price x WHERE x.space_id = p.space_id AND x.holding_id = p.holding_id AND x.day = p.day)"+
		" ORDER BY day DESC", of)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID][]Priced{}
	var holding uuid.UUID
	var row Priced
	_, err = pgx.ForEachRow(rows, []any{&holding, &row.Day, &row.Price, &row.Source, &row.currency}, func() error {
		out[holding] = append(out[holding], row)
		return nil
	})
	return out, err
}

// DetailOf computes one holding from its movements, in the order of entry, and its prices; day is the last
// day that counts, today that of the space.
func DetailOf(h Holding, trades []Trade, stored []Priced, announced []SplitFact, day, today terms.Date) (out HoldingDetail, err error) {
	out = HoldingDetail{Position: Position{Holding: h}, Trades: append([]Trade{}, trades...), Prices: []StoredPrice{}}
	var prices []invest.Price
	for _, p := range stored {
		quoted := p.Source == "quote"
		if !quoted {
			out.Prices = append(out.Prices, p.StoredPrice)
		}
		if r, ok := new(big.Rat).SetString(p.Price); ok {
			x := invest.Price{Day: string(p.Day), Price: r, Quoted: quoted}
			if p.currency != h.Currency {
				x.Currency = p.currency
			}
			prices = append(prices, x)
		}
	}
	list := Movements(out.Trades)
	for _, t := range out.Trades {
		if t.Kind == "split" && !t.Cancelled && t.Day <= day {
			out.SplitDay = max(out.SplitDay, t.Day)
		}
	}
	slices.Reverse(out.Trades)
	p, err := invest.Compute(list, prices)
	if err != nil {
		return out, err
	}
	out.Quantity, out.UnpricedReward = invest.Text(p.Quantity), p.UnpricedReward
	if p.Quantity.Sign() != 0 {
		out.Average = invest.Text(mustRat(p.Average().FloatString(invest.PriceDecimals)))
	}
	out.Cost, out.Realised = rounded(p.Cost, h.Currency), rounded(p.Realised, h.Currency)
	out.Dividends, out.Rewards = rounded(p.Dividends, h.Currency), rounded(p.Rewards, h.Currency)
	out.Withheld = rounded(p.Withheld, h.Currency)
	// The prices are brought back on the day of the source, where it announced the split that was entered.
	said := Movements(AsSource(trades, announced))
	out.said, out.priced = said, prices
	out.Announced = pending(list, announced, string(today))
	price, ok := invest.Latest(said, prices, string(day))
	if ok {
		out.Price, out.PriceDay = invest.Text(price.Price), terms.Date(price.Day)
		out.Quoted, out.PriceCurrency = price.Quoted, price.Currency
		out.Old = p.Quantity.Sign() != 0 && invest.Old(price.Day, string(today), h.Nature == "crypto")
	}
	// An announced split that is not entered would show a false fall.
	if p.Quantity.Sign() != 0 && out.Announced == nil {
		if last, before, ok := invest.Moved(said, prices, string(day), string(today), h.Nature == "crypto"); ok {
			change, was, ratio, ok := invest.Gain(p.Quantity, last.Price, before.Price, cmp.Or(last.Currency, h.Currency))
			if ok {
				out.Move = &Move{change, was, ratio, terms.Date(last.Day)}
			}
		}
	}
	switch {
	case p.Quantity.Sign() == 0:
		out.Value = rounded(new(big.Rat), h.Currency)
	case ok:
		out.Value = rounded(new(big.Rat).Mul(p.Quantity, price.Price), cmp.Or(price.Currency, h.Currency))
	}
	if out.Value != nil && out.Cost != nil {
		if gain, err := out.Value.Add(out.Cost.Neg()); err == nil {
			out.Unrealised = &gain
		}
	}
	return out, nil
}

func mustRat(s string) *big.Rat {
	r, _ := new(big.Rat).SetString(s)
	return r
}

// days are the last day that counts, tomorrow as for the operations, and today in the space.
func (s *Service) valueDays(ctx context.Context, tx pgx.Tx) (day, today terms.Date, err error) {
	now, err := s.db.Today(ctx, tx)
	if err != nil {
		return "", "", err
	}
	day, err = s.entries.LatestTx(ctx, tx)
	return day, terms.Date(now.Format(time.DateOnly)), err
}

// Portfolio is for who reads the account; without one, the positions still held in every open account
// that the caller reads, in the total or not.
func (s *Service) Portfolio(ctx context.Context, who store.Who, account *uuid.UUID) (out Portfolio, err error) {
	out.Positions = []Position{}
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		var accounts []uuid.UUID
		if account != nil {
			if err := s.db.Require(ctx, tx, *account, terms.LevelRead); err != nil {
				return err
			}
			// The database answers whether the account is there at all.
			if _, err := base.AccountCurrency(ctx, tx, *account); err != nil {
				return err
			}
			accounts = []uuid.UUID{*account}
		}
		day, today, err := s.valueDays(ctx, tx)
		if err != nil {
			return err
		}
		if account == nil {
			rows, err := tx.Query(ctx, "SELECT a.id, x.level"+base.Counted+" WHERE a.space_id = "+base.CurSpace+
				" AND a.type = 'invest' AND a.closed_at IS NULL")
			if err != nil {
				return err
			}
			var id uuid.UUID
			var level int
			if _, err := pgx.ForEachRow(rows, []any{&id, &level}, func() error {
				if level == terms.LevelBalance && !s.db.SkipAccessChecks() {
					out.LeftOut++
				} else {
					accounts = append(accounts, id)
				}
				return nil
			}); err != nil {
				return err
			}
		}
		list, err := s.HoldingsTx(ctx, tx, "h.account_id = ANY($1)", accounts)
		if err != nil {
			return err
		}
		// All at once: a query per holding would not stay quick.
		trades, err := s.TradesTx(ctx, tx, "t.account_id = ANY($1)", accounts)
		if err != nil {
			return err
		}
		of := map[uuid.UUID][]Trade{}
		for _, t := range trades {
			of[t.Holding] = append(of[t.Holding], t)
		}
		prices, err := s.StoredPricesTx(ctx, tx, "p.account_id = ANY($1)", accounts)
		if err != nil {
			return err
		}
		splits, err := s.SplitFactsTx(ctx, tx, "p.account_id = ANY($1)", accounts)
		if err != nil {
			return err
		}
		for _, h := range list {
			p, err := DetailOf(h, of[h.ID], prices[h.ID], splits[h.ID], day, today)
			if err != nil {
				return err
			}
			if account == nil && p.Quantity == "0" {
				continue
			}
			p.QuotesOn = s.Quotes != nil
			out.Positions = append(out.Positions, p.Position)
		}
		return nil
	})
	return out, err
}

// HoldingDetail is for who reads its account.
func (s *Service) HoldingDetail(ctx context.Context, who store.Who, id uuid.UUID) (out HoldingDetail, err error) {
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		h, err := s.holding(ctx, tx, id, terms.LevelRead)
		if err != nil {
			return err
		}
		day, today, err := s.valueDays(ctx, tx)
		if err != nil {
			return err
		}
		trades, err := s.TradesTx(ctx, tx, "t.holding_id = $1", id)
		if err != nil {
			return err
		}
		prices, err := s.StoredPricesTx(ctx, tx, "p.holding_id = $1", id)
		if err != nil {
			return err
		}
		splits, err := s.SplitFactsTx(ctx, tx, "p.holding_id = $1", id)
		if err != nil {
			return err
		}
		out, err = DetailOf(h, trades, prices[id], splits[id], day, today)
		out.QuotesOn = s.Quotes != nil
		out.Curve = []CurvePoint{}
		for _, p := range invest.Curve(out.said, out.priced, string(day)) {
			out.Curve = append(out.Curve, CurvePoint{terms.Date(p.Day), invest.Text(p.Price)})
		}
		return err
	})
	return out, err
}
