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
// currency of its holding and rounded there; nothing is converted.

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

// facts reads what the values of accounts are computed from. The database gives them from the balance
// level up, without any name below the read level.
func (s *Service) facts(ctx context.Context, tx pgx.Tx, accounts []uuid.UUID) (map[uuid.UUID][]*held, error) {
	rows, err := tx.Query(ctx, `SELECT a, f.pos, coalesce(f.name, ''), f.currency, f.day::text, f.entered,
		coalesce(f.trade::text, ''), coalesce(f.kind, ''), f.quantity::text, f.per::text, f.amount::text, f.price::text
		FROM unnest($1::uuid[]) a CROSS JOIN LATERAL valuation_facts(a) f ORDER BY a, f.pos, f.day, f.entered, f.trade`, accounts)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID][]*held{}
	var account uuid.UUID
	var pos, last int64
	var name, currency, day, id, kind string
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
		&price}, func() error {
		if len(out[account]) == 0 || pos != last {
			h = &held{name: name, currency: currency}
			out[account], last = append(out[account], h), pos
		}
		if kind == "" {
			h.prices = append(h.prices, invest.Price{Day: day, Price: number(price)})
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
		v := new(big.Rat)
		if q.Sign() != 0 {
			p, ok := invest.Latest(h.trades, h.prices, days[i])
			if !ok {
				continue
			}
			v.Mul(q, p.Price)
		}
		values[i] = rounded(v, h.currency)
	}
	return values, known
}

// addValues gives each account of securities the value of its positions, per currency.
func (s *Service) addValues(ctx context.Context, tx pgx.Tx, list []Account) error {
	var ids []uuid.UUID
	for _, a := range list {
		if a.Type == "invest" {
			ids = append(ids, a.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	day, err := s.latest(ctx, tx)
	if err != nil {
		return err
	}
	of, err := s.facts(ctx, tx, ids)
	if err != nil {
		return err
	}
	for i := range list {
		a := &list[i]
		sums := map[string]*apdSum{}
		for _, h := range of[a.ID] {
			values, known := h.worth([]string{string(day)})
			if !known[0] {
				continue
			}
			if values[0] == nil {
				a.unpriced(h)
				continue
			}
			sum := sums[h.currency]
			if sum == nil {
				sum = &apdSum{}
				sums[h.currency] = sum
			}
			sum.add(*values[0])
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
