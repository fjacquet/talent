// Package invest computes positions, their cost and their value from their movements. It knows no
// database, and nothing it answers is stored.
package invest

import (
	"cmp"
	"encoding/csv"
	"errors"
	"math/big"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/cockroachdb/apd/v3"
	"github.com/fjacquet/talent/internal/money"
)

const (
	QuantityDecimals = 18
	PriceDecimals    = 12
	costDecimals     = 40
)

// ErrOversold: at some date the movements take more than what is held.
var ErrOversold = errors.New("oversold")

// Trade is one movement of a position. Kind is buy, sell, dividend, split, in, out, reward or fee. A
// split turns Per old units into Quantity new ones. Amount and Fee are in the quote currency; the
// amount of a buy or a sale is before its fee.
type Trade struct {
	ID                         string
	Day, Kind                  string
	Quantity, Per, Amount, Fee *big.Rat
	Entered                    time.Time
}

// Price is the price of one unit on a day.
type Price struct {
	Day   string
	Price *big.Rat
	// Currency is set on a quote of another currency than the holding's: it values the position in that
	// one, and says nothing of what was paid. Quoted marks those of the source of quotes.
	Currency string
	Quoted   bool
}

// Position is what the movements add up to. All exact: round only to show.
type Position struct {
	Quantity, Cost, Realised, Rewards *big.Rat
	// Dividends are gross; Withheld is the tax taken from them.
	Dividends, Withheld *big.Rat
	// UnpricedReward: a reward entered at no cost, for want of a price of its day.
	UnpricedReward bool
}

// Average is the cost of one unit held, zero when nothing is.
func (p Position) Average() *big.Rat {
	if p.Quantity.Sign() == 0 {
		return new(big.Rat)
	}
	return new(big.Rat).Quo(p.Cost, p.Quantity)
}

// A split takes effect before the day's trading; then what comes in, then what goes out.
func rank(kind string) int {
	switch kind {
	case "split":
		return 0
	case "sell", "out", "fee":
		return 2
	}
	return 1
}

func order(trades []Trade) []Trade {
	sorted := slices.Clone(trades)
	slices.SortStableFunc(sorted, func(a, b Trade) int {
		return cmp.Or(cmp.Compare(a.Day, b.Day), rank(a.Kind)-rank(b.Kind), a.Entered.Compare(b.Entered), cmp.Compare(a.ID, b.ID))
	})
	return sorted
}

// Oversold gives the sales of asked, by their index, that would take at some date more than what is
// held. held is what the books have; what else asked brings or takes counts too. The sales of asked are
// served in the order of their days, then in the order given. One walk back gives the room that each
// moment leaves, one walk forward takes the sales: computing the history again for each sale does not
// end in time on a long holding.
func Oversold(held, asked []Trade) (over []int) {
	type step struct {
		Trade
		sale int // index in asked, -1 for what is not a sale of it
	}
	var steps []step
	for _, t := range held {
		steps = append(steps, step{t, -1})
	}
	for i, t := range asked {
		if t.Kind != "sell" {
			i = -1
		}
		steps = append(steps, step{t, i})
	}
	slices.SortStableFunc(steps, func(a, b step) int {
		return cmp.Or(cmp.Compare(a.Day, b.Day), rank(a.Kind)-rank(b.Kind))
	})
	// left is what is held after each step without the sales asked.
	left, q := make([]*big.Rat, len(steps)), new(big.Rat)
	for i, m := range steps {
		switch {
		case m.sale >= 0:
		case m.Kind == "split":
			q.Mul(q, m.Quantity).Quo(q, m.Per)
		case rank(m.Kind) == 2:
			q.Sub(q, m.Quantity)
		case m.Kind != "dividend":
			q.Add(q, m.Quantity)
		}
		left[i] = new(big.Rat).Set(q)
	}
	// room is what may be taken at a step: the least held from there on, in the units of that step.
	room := make([]*big.Rat, len(steps))
	var least *big.Rat
	for i := len(steps) - 1; i >= 0; i-- {
		if least == nil || left[i].Cmp(least) < 0 {
			least = left[i]
		}
		room[i] = least
		if m := steps[i]; m.Kind == "split" {
			least = new(big.Rat).Quo(new(big.Rat).Mul(least, m.Per), m.Quantity)
		}
	}
	taken := new(big.Rat)
	for i, m := range steps {
		switch {
		case m.Kind == "split":
			taken.Mul(taken, m.Quantity).Quo(taken, m.Per)
		case m.sale < 0:
		case new(big.Rat).Add(taken, m.Quantity).Cmp(room[i]) > 0:
			over = append(over, m.sale)
		default:
			taken.Add(taken, m.Quantity)
		}
	}
	slices.Sort(over)
	return over
}

// cut keeps the decimals a quantity may have, toward zero.
func cut(r *big.Rat) *big.Rat {
	scale := new(big.Int).Exp(big.NewInt(10), big.NewInt(QuantityDecimals), nil)
	n := new(big.Int).Quo(new(big.Int).Mul(r.Num(), scale), r.Denom())
	return new(big.Rat).SetFrac(n, scale)
}

// Compute adds up the movements in their order. prices are those given by hand or by a file.
func Compute(trades []Trade, prices []Price) (Position, error) {
	p := Position{Quantity: new(big.Rat), Cost: new(big.Rat), Realised: new(big.Rat), Dividends: new(big.Rat), Withheld: new(big.Rat), Rewards: new(big.Rat)}
	// removed takes q units out, and their share of the cost.
	removed := func(q *big.Rat) (*big.Rat, error) {
		if q.Cmp(p.Quantity) > 0 {
			return nil, ErrOversold
		}
		cost := new(big.Rat)
		if q.Sign() != 0 {
			cost.Mul(p.Average(), q)
			// Kept to 40 decimals: an exact fraction grows with every exit, for good.
			cost.SetString(cost.FloatString(costDecimals))
		}
		p.Quantity.Sub(p.Quantity, q)
		p.Cost.Sub(p.Cost, cost)
		return cost, nil
	}
	sorted := order(trades)
	// The price of each day that has one, for the rewards: looked up once.
	of := map[string]*big.Rat{}
	for _, t := range sorted {
		if price, says := unit(t); says {
			of[t.Day] = price
		}
	}
	for _, price := range prices {
		if price.Currency != "" {
			continue
		}
		of[price.Day] = price.Price
	}
	for _, t := range sorted {
		switch t.Kind {
		case "buy":
			p.Quantity.Add(p.Quantity, t.Quantity)
			p.Cost.Add(p.Cost, t.Amount).Add(p.Cost, t.Fee)
		case "in":
			p.Quantity.Add(p.Quantity, t.Quantity)
			p.Cost.Add(p.Cost, t.Amount)
		case "reward":
			p.Quantity.Add(p.Quantity, t.Quantity)
			if price := of[t.Day]; price != nil {
				value := new(big.Rat).Mul(price, t.Quantity)
				p.Cost.Add(p.Cost, value)
				p.Rewards.Add(p.Rewards, value)
			} else {
				p.UnpricedReward = true
			}
		case "sell":
			cost, err := removed(t.Quantity)
			if err != nil {
				return p, err
			}
			p.Realised.Add(p.Realised, t.Amount).Sub(p.Realised, t.Fee).Sub(p.Realised, cost)
		case "out", "fee":
			cost, err := removed(t.Quantity)
			if err != nil {
				return p, err
			}
			if t.Kind == "fee" {
				p.Realised.Sub(p.Realised, cost)
			}
		case "dividend":
			p.Dividends.Add(p.Dividends, t.Amount)
			p.Withheld.Add(p.Withheld, t.Fee)
		case "split":
			p.Quantity = cut(new(big.Rat).Quo(new(big.Rat).Mul(p.Quantity, t.Quantity), t.Per))
		default:
			return p, errors.New("unknown movement " + t.Kind)
		}
	}
	return p, nil
}

// Quantities is the quantity held at the end of each of days, which are in order. It does not look for
// oversales: what was written has been checked.
func Quantities(trades []Trade, days []string) []*big.Rat {
	sorted, out := order(trades), make([]*big.Rat, len(days))
	q, i := new(big.Rat), 0
	for k, day := range days {
		for ; i < len(sorted) && sorted[i].Day <= day; i++ {
			switch t := sorted[i]; t.Kind {
			case "buy", "in", "reward":
				q.Add(q, t.Quantity)
			case "sell", "out", "fee":
				q.Sub(q, t.Quantity)
			case "split":
				q = cut(new(big.Rat).Quo(new(big.Rat).Mul(q, t.Quantity), t.Per))
			}
		}
		out[k] = new(big.Rat).Set(q)
	}
	return out
}

// unit is the price a buy or a sale says.
func unit(t Trade) (*big.Rat, bool) {
	if t.Kind != "buy" && t.Kind != "sell" || t.Quantity.Sign() == 0 {
		return nil, false
	}
	out := places(new(big.Rat).Quo(t.Amount, t.Quantity))
	return out, out.Sign() > 0
}

// places rounds a price to the decimals it may have, half away from zero.
func places(r *big.Rat) *big.Rat {
	out, _ := new(big.Rat).SetString(r.FloatString(PriceDecimals))
	return out
}

// Latest is the last price known at the end of day. A buy or a sale says the price of its day, which
// one given by hand or by a file replaces. A price is that of one unit of its day: every split after
// it changes what it says of one unit held. A price of nothing is none.
func Latest(trades []Trade, prices []Price, day string) (best Price, ok bool) {
	sorted := order(trades)
	for _, t := range slices.Backward(sorted) {
		if t.Day > day {
			continue
		}
		if price, says := unit(t); says {
			best, ok = Price{Day: t.Day, Price: price}, true
			break
		}
	}
	for _, p := range prices {
		if p.Day <= day && p.Day >= best.Day {
			best, ok = p, true
		}
	}
	for _, t := range sorted {
		if ok && t.Kind == "split" && t.Day > best.Day && t.Day <= day {
			best.Price = places(new(big.Rat).Quo(new(big.Rat).Mul(best.Price, t.Per), t.Quantity))
		}
	}
	return best, ok && best.Price.Sign() > 0
}

// Curve is what one unit held today was worth on each day with a price up to day, oldest first, in the
// currency of the last price: the same prices as Latest, day by day, the splits since taken in.
func Curve(trades []Trade, prices []Price, day string) (out []Price) {
	last, ok := Latest(trades, prices, day)
	if !ok {
		return nil
	}
	sorted := order(trades)
	of := map[string]Price{}
	for _, t := range sorted {
		if price, says := unit(t); says {
			of[t.Day] = Price{Day: t.Day, Price: price}
		}
	}
	for _, p := range prices {
		of[p.Day] = p
	}
	for _, p := range of {
		if p.Day <= day && p.Currency == last.Currency && p.Price.Sign() > 0 {
			out = append(out, p)
		}
	}
	slices.SortFunc(out, func(a, b Price) int { return cmp.Compare(b.Day, a.Day) })
	// From the last day back, each split met changes all that came before it.
	factor, next := big.NewRat(1, 1), len(sorted)-1
	for i := range out {
		for ; next >= 0 && sorted[next].Day > out[i].Day; next-- {
			if t := sorted[next]; t.Kind == "split" && t.Day <= day {
				factor = new(big.Rat).Quo(new(big.Rat).Mul(factor, t.Per), t.Quantity)
			}
		}
		out[i].Price = places(new(big.Rat).Mul(out[i].Price, factor))
	}
	slices.Reverse(out)
	return out
}

// Old says that a price is to be flagged: more than five working days for a security, three days for
// a crypto, which is quoted every day.
func Old(day, today string, crypto bool) bool {
	from, err1 := time.Parse(time.DateOnly, day)
	to, err2 := time.Parse(time.DateOnly, today)
	if err1 != nil || err2 != nil {
		return true
	}
	if crypto {
		return to.Sub(from) > 3*24*time.Hour
	}
	if to.Sub(from) > 30*24*time.Hour {
		return true
	}
	n := 0
	for d := from.AddDate(0, 0, 1); !d.After(to); d = d.AddDate(0, 0, 1) {
		if d.Weekday() != time.Saturday && d.Weekday() != time.Sunday {
			n++
		}
	}
	return n > 5
}

// Moved is the last two prices of one currency up to day, brought to one unit held today. A purchase or a
// sale is no price here: of the trades only the splits count. Not ok without two, or when one is too old.
func Moved(trades []Trade, prices []Price, day, today string, crypto bool) (last, before Price, ok bool) {
	splits := slices.DeleteFunc(slices.Clone(trades), func(t Trade) bool { return t.Kind != "split" })
	curve := Curve(splits, prices, day)
	if len(curve) < 2 {
		return Price{}, Price{}, false
	}
	last, before = curve[len(curve)-1], curve[len(curve)-2]
	if Old(last.Day, today, crypto) || Old(before.Day, last.Day, crypto) {
		return Price{}, Price{}, false
	}
	return last, before, true
}

// Gain is what quantity won from before to last, what it was worth before, and the move of the price as a
// ratio of six decimals. Not ok when no amount can hold one of the two.
func Gain(quantity, last, before *big.Rat, currency string) (change, was money.Money, ratio string, ok bool) {
	change, err1 := Round(new(big.Rat).Mul(quantity, new(big.Rat).Sub(last, before)), currency)
	was, err2 := Round(new(big.Rat).Mul(quantity, before), currency)
	if err1 != nil || err2 != nil {
		return money.Money{}, money.Money{}, "", false
	}
	ratio = new(big.Rat).Sub(new(big.Rat).Quo(last, before), big.NewRat(1, 1)).FloatString(6)
	return change, was, ratio, true
}

var plain = regexp.MustCompile(`^[0-9]+(\.[0-9]+)?$`)

// Decimal reads an unsigned decimal of at most places decimals, and at most 15 digits before the point.
func Decimal(s string, places int) (*big.Rat, error) {
	whole, frac, _ := strings.Cut(s, ".")
	if len(s) > 64 || !plain.MatchString(s) || len(strings.TrimLeft(whole, "0")) > 15 ||
		len(strings.TrimRight(frac, "0")) > places {
		return nil, errors.New("decimal")
	}
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		return nil, errors.New("decimal")
	}
	return r, nil
}

// Text writes a quantity or a price, without useless zeros.
func Text(r *big.Rat) string {
	s := r.FloatString(QuantityDecimals)
	return strings.TrimSuffix(strings.TrimRight(s, "0"), ".")
}

// Round rounds half to even to the decimals of the currency.
func Round(r *big.Rat, currency string) (money.Money, error) {
	// Far more decimals than a currency has: a tie, which ends, is written exactly.
	d, _, err := apd.BaseContext.WithPrecision(80).NewFromString(r.FloatString(40))
	if err != nil {
		return money.Money{}, err
	}
	return money.Round(*d, currency)
}

// PriceRow is one readable line of a file of prices.
type PriceRow struct {
	Line                               int
	ISIN, Symbol, Day, Price, Currency string
}

// Rejection is a line that was not read, and why: columns, holding, day, price or currency.
type Rejection struct {
	Line   int    `json:"line"`
	Reason string `json:"reason"`
}

var columns = map[string]string{"isin": "isin", "symbol": "symbol", "symbole": "symbol", "day": "day", "date": "day",
	"jour": "day", "price": "price", "cours": "price", "currency": "currency", "devise": "currency"}

// ParsePrices reads a CSV whose first line names its columns: ISIN or symbol, day, price, currency,
// separated by commas or semicolons. It guesses nothing: a line it cannot read is a Rejection.
func ParsePrices(data string) (rows []PriceRow, rejected []Rejection) {
	data = strings.TrimPrefix(data, "\ufeff")
	// One reader for each line: a stray quote spoils its own line and no other.
	lines := strings.Split(data, "\n")
	read := func(line, comma string) ([]string, error) {
		r := csv.NewReader(strings.NewReader(line))
		r.Comma, r.FieldsPerRecord, r.TrimLeadingSpace = rune(comma[0]), -1, true
		return r.Read()
	}
	comma := ","
	if strings.Contains(lines[0], ";") {
		comma = ";"
	}
	header, err := read(lines[0], comma)
	at := map[string]int{}
	for i, name := range header {
		if c, ok := columns[strings.ToLower(strings.TrimSpace(name))]; ok {
			at[c] = i
		}
	}
	_, isin := at["isin"]
	_, symbol := at["symbol"]
	_, day := at["day"]
	_, price := at["price"]
	_, currency := at["currency"]
	if err != nil || !isin && !symbol || !day || !price || !currency {
		return nil, []Rejection{{1, "columns"}}
	}
	for i, text := range lines[1:] {
		if strings.TrimSpace(text) == "" {
			continue
		}
		line := i + 2
		record, err := read(text, comma)
		if err != nil {
			rejected = append(rejected, Rejection{line, "columns"})
			continue
		}
		get := func(name string) string {
			if i, ok := at[name]; ok && i < len(record) {
				return strings.TrimSpace(record[i])
			}
			return ""
		}
		row := PriceRow{Line: line, ISIN: strings.ToUpper(get("isin")), Symbol: strings.ToUpper(get("symbol")),
			Price: get("price"), Currency: strings.ToUpper(get("currency"))}
		// A comma is the decimal mark only where it cannot separate columns.
		if comma == ";" {
			row.Price = strings.Replace(row.Price, ",", ".", 1)
		}
		on, err := time.Parse(time.DateOnly, get("day"))
		if err != nil {
			on, err = time.Parse("02.01.2006", get("day"))
		}
		value, bad := Decimal(row.Price, PriceDecimals)
		_, unknown := money.Parse("0", row.Currency)
		switch {
		case row.ISIN == "" && row.Symbol == "":
			rejected = append(rejected, Rejection{line, "holding"})
		case err != nil || on.Year() < 1900 || on.Year() > 2200:
			rejected = append(rejected, Rejection{line, "day"})
		case bad != nil || value.Sign() == 0:
			rejected = append(rejected, Rejection{line, "price"})
		case unknown != nil:
			rejected = append(rejected, Rejection{line, "currency"})
		default:
			row.Day = on.Format(time.DateOnly)
			rows = append(rows, row)
		}
	}
	return rows, rejected
}
