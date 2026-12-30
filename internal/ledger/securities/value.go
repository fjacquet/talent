package securities

import (
	"cmp"
	"context"
	"maps"
	"math/big"
	"slices"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/invest"
	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/jackc/pgx/v5"
)

// What the positions add to the accounts, the totals and the net worth. Each position is valued in the
// currency of its last price and rounded there; nothing is converted.

// Held is one holding as valuation_facts gives it.
type Held struct {
	// Name and Currency are those of the holding.
	Name, Currency string
	// Trades are the movements of the holding.
	Trades []invest.Trade
	prices []invest.Price
}

// FactsTx reads what the values of accounts are computed from: the database gives it to who reads them, so
// there is no right to check first.
func (s *Service) FactsTx(ctx context.Context, tx pgx.Tx, accounts []uuid.UUID) (map[uuid.UUID][]*Held, error) {
	rows, err := tx.Query(ctx, `SELECT a, f.pos, f.name, f.currency, f.day::text, f.entered,
		coalesce(f.trade::text, ''), coalesce(f.kind, ''), f.quantity::text, f.per::text, f.amount::text, f.price::text,
		coalesce(f.unit, '')
		FROM unnest($1::uuid[]) a CROSS JOIN LATERAL valuation_facts(a) f ORDER BY a, f.pos, f.day, f.entered, f.trade`, accounts)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID][]*Held{}
	var account uuid.UUID
	var pos, last int64
	var name, currency, day, id, kind, unit string
	var entered *time.Time
	var quantity, per, amount, price *string
	var h *Held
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
			h = &Held{Name: name, Currency: currency}
			out[account], last = append(out[account], h), pos
		}
		if kind == "" {
			p := invest.Price{Day: day, Price: number(price)}
			if unit != h.Currency {
				p.Currency = unit
			}
			h.prices = append(h.prices, p)
			return nil
		}
		h.Trades = append(h.Trades, invest.Trade{ID: id, Day: day, Kind: kind, Quantity: number(quantity), Per: number(per),
			Amount: number(amount), Entered: *entered})
		return nil
	})
	return out, err
}

// Worth is the value of one holding at the end of each of days: nil where it is unknown, and known
// false before its first movement.
func (h *Held) Worth(days []string) (values []*money.Money, known []bool) {
	values, known = make([]*money.Money, len(days)), make([]bool, len(days))
	for i, q := range invest.Quantities(h.Trades, days) {
		known[i] = slices.ContainsFunc(h.Trades, func(t invest.Trade) bool { return t.Day <= days[i] })
		if !known[i] {
			continue
		}
		v, currency := new(big.Rat), h.Currency
		if q.Sign() != 0 {
			p, ok := invest.Latest(h.Trades, h.prices, days[i])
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

// AddValues gives each account of securities the value of its positions, per currency. Who reads the account
// has it computed here, with the names; who sees its balance alone gets the totals, which the database adds
// up. list must be accounts that the caller sees, with its Level on each.
func (s *Service) AddValues(ctx context.Context, tx pgx.Tx, list []accounts.Account) error {
	var read []uuid.UUID
	for _, a := range list {
		if a.Type == "invest" && a.Level != terms.LevelNames[terms.LevelBalance] {
			read = append(read, a.ID)
		}
	}
	// Asked only when there is something to value: an outsider's empty list has no space to read a day from.
	if !slices.ContainsFunc(list, func(a accounts.Account) bool { return a.Type == "invest" }) {
		return nil
	}
	day, err := s.entries.LatestTx(ctx, tx)
	if err != nil {
		return err
	}
	var of map[uuid.UUID][]*Held
	if len(read) > 0 {
		if of, err = s.FactsTx(ctx, tx, read); err != nil {
			return err
		}
	}
	for i := range list {
		a := &list[i]
		if a.Type != "invest" {
			continue
		}
		sums := map[string]*base.ApdSum{}
		add := func(m money.Money) {
			if sums[m.Currency] == nil {
				sums[m.Currency] = &base.ApdSum{}
			}
			sums[m.Currency].Add(m)
		}
		if a.Level == terms.LevelNames[terms.LevelBalance] {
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
				a.Unpriced = append(a.Unpriced, accounts.Unpriced{Currency: currency})
				return nil
			}); err != nil {
				return err
			}
		}
		for _, h := range of[a.ID] {
			switch values, known := h.Worth([]string{string(day)}); {
			case !known[0]:
			case values[0] == nil:
				unpriced(a, h)
			default:
				add(*values[0])
			}
		}
		for _, currency := range SortedKeys(sums) {
			if m, ok := sums[currency].Money(currency); ok {
				a.Values = append(a.Values, m)
			} else {
				a.Unpriced = append(a.Unpriced, accounts.Unpriced{Currency: currency})
			}
		}
		slices.SortFunc(a.Unpriced, accounts.CompareUnpriced)
		a.Unpriced = slices.Compact(a.Unpriced)
	}
	return nil
}

func unpriced(a *accounts.Account, h *Held) {
	a.Unpriced = append(a.Unpriced, accounts.Unpriced{Currency: h.Currency, Name: h.Name})
}

// SortedKeys are the keys of m in order.
func SortedKeys[V any](m map[string]V) []string { return slices.Sorted(maps.Keys(m)) }
