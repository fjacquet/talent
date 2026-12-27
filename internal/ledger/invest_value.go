package ledger

import (
	"cmp"
	"context"
	"maps"
	"math/big"
	"slices"
	"time"
	"uuid"

	"github.com/cockroachdb/apd/v3"
	"github.com/fjacquet/talent/internal/invest"
	"github.com/fjacquet/talent/internal/money"
	"github.com/jackc/pgx/v5"
)

// What the positions add to the accounts, the totals and the net worth. Each position is valued in the
// currency of its last price and rounded there; nothing is converted.

// Unpriced names what a figure lacks, for want of a price: a holding to who reads its account, else no
// more than the currency.
type Unpriced struct {
	Currency string `json:"currency"`
	Name     string `json:"name,omitempty"`
}

// held is one holding as valuation_facts gives it.
type held struct {
	name, currency string
	trades         []invest.Trade
	prices         []invest.Price
}

// facts reads what the values of accounts are computed from: the database gives it to who reads them.
func (s *Service) facts(ctx context.Context, tx pgx.Tx, accounts []uuid.UUID) (map[uuid.UUID][]*held, error) {
	rows, err := tx.Query(ctx, `SELECT a, f.pos, f.name, f.currency, f.day::text, f.entered,
		coalesce(f.trade::text, ''), coalesce(f.kind, ''), f.quantity::text, f.per::text, f.amount::text, f.price::text,
		coalesce(f.unit, '')
		FROM unnest($1::uuid[]) a CROSS JOIN LATERAL valuation_facts(a) f ORDER BY a, f.pos, f.day, f.entered, f.trade`, accounts)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID][]*held{}
	var account uuid.UUID
	var pos, last int64
	var name, currency, day, id, kind, unit string
	var entered *time.Time
	var quantity, per, amount, price *string
	var h *held
	number := func(s *string) *big.Rat {
		r := new(big.Rat)
		if s != nil {
			r.SetString(*s)
		}
		return r
	}
	_, err = pgx.ForEachRow(rows, []any{&account, &pos, &name, &currency, &day, &entered, &id, &kind, &quantity, &per, &amount,
		&price, &unit}, func() error {
		if len(out[account]) == 0 || pos != last {
			h = &held{name: name, currency: currency}
			out[account], last = append(out[account], h), pos
		}
		if kind == "" {
			p := invest.Price{Day: day, Price: number(price)}
			if unit != h.currency {
				p.Currency = unit
			}
			h.prices = append(h.prices, p)
			return nil
		}
		h.trades = append(h.trades, invest.Trade{ID: id, Day: day, Kind: kind, Quantity: number(quantity), Per: number(per),
			Amount: number(amount), Entered: *entered})
		return nil
	})
	return out, err
}

// worth is the value of one holding at the end of each of days: nil where it is unknown, and known
// false before its first movement.
func (h *held) worth(days []string) (values []*money.Money, known []bool) {
	values, known = make([]*money.Money, len(days)), make([]bool, len(days))
	for i, q := range invest.Quantities(h.trades, days) {
		known[i] = slices.ContainsFunc(h.trades, func(t invest.Trade) bool { return t.Day <= days[i] })
		if !known[i] {
			continue
		}
		v, currency := new(big.Rat), h.currency
		if q.Sign() != 0 {
			p, ok := invest.Latest(h.trades, h.prices, days[i])
			if !ok {
				continue
			}
			v.Mul(q, p.Price)
			currency = cmp.Or(p.Currency, currency)
		}
		values[i] = rounded(v, currency)
	}
	return values, known
}

// addValues gives each account of securities the value of its positions, per currency. Who reads the
// account has it computed here, with the names; who sees its balance alone gets the totals, which the
// database adds up.
func (s *Service) addValues(ctx context.Context, tx pgx.Tx, list []Account) error {
	var read []uuid.UUID
	for _, a := range list {
		if a.Type == "invest" && a.Level != levelNames[LevelBalance] {
			read = append(read, a.ID)
		}
	}
	// Asked only when there is something to value: an outsider's empty list has no space to read a day from.
	if !slices.ContainsFunc(list, func(a Account) bool { return a.Type == "invest" }) {
		return nil
	}
	day, err := s.latest(ctx, tx)
	if err != nil {
		return err
	}
	var of map[uuid.UUID][]*held
	if len(read) > 0 {
		if of, err = s.facts(ctx, tx, read); err != nil {
			return err
		}
	}
	for i := range list {
		a := &list[i]
		if a.Type != "invest" {
			continue
		}
		sums := map[string]*apdSum{}
		add := func(m money.Money) {
			if sums[m.Currency] == nil {
				sums[m.Currency] = &apdSum{}
			}
			sums[m.Currency].add(m)
		}
		if a.Level == levelNames[LevelBalance] {
			rows, err := tx.Query(ctx, "SELECT currency, value::text FROM positions_worth($1, $2::text::date)", a.ID, string(day))
			if err != nil {
				return err
			}
			var currency string
			var value *string
			if _, err := pgx.ForEachRow(rows, []any{&currency, &value}, func() error {
				if value != nil {
					if m, err := money.Parse(*value, currency); err == nil {
						add(m)
						return nil
					}
				}
				a.Unpriced = append(a.Unpriced, Unpriced{Currency: currency})
				return nil
			}); err != nil {
				return err
			}
		}
		for _, h := range of[a.ID] {
			switch values, known := h.worth([]string{string(day)}); {
			case !known[0]:
			case values[0] == nil:
				a.unpriced(h)
			default:
				add(*values[0])
			}
		}
		for _, currency := range sortedKeys(sums) {
			if m, ok := sums[currency].money(currency); ok {
				a.Values = append(a.Values, m)
			} else {
				a.Unpriced = append(a.Unpriced, Unpriced{Currency: currency})
			}
		}
		slices.SortFunc(a.Unpriced, compareUnpriced)
		a.Unpriced = slices.Compact(a.Unpriced)
	}
	return nil
}

func (a *Account) unpriced(h *held) {
	a.Unpriced = append(a.Unpriced, Unpriced{h.currency, h.name})
}

func compareUnpriced(a, b Unpriced) int {
	return cmp.Or(cmp.Compare(a.Currency, b.Currency), cmp.Compare(a.Name, b.Name))
}

// apdSum adds up amounts exactly, so that only the result has to fit.
type apdSum struct{ sum apd.Decimal }

func (x *apdSum) add(m money.Money) {
	// Sums of bounded amounts stay far within the precision.
	_, _ = apd.BaseContext.WithPrecision(38).Add(&x.sum, &x.sum, &m.Amount)
}

func (x *apdSum) money(currency string) (money.Money, bool) {
	m, err := money.Parse(x.sum.Text('f'), currency)
	return m, err == nil
}

func sortedKeys[V any](m map[string]V) []string { return slices.Sorted(maps.Keys(m)) }
