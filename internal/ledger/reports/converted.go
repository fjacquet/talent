package reports

import (
	"context"
	"slices"
	"time"

	"github.com/cockroachdb/apd/v3"
	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/budgets"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/rates"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// The one place where currencies are added up: one's own situation, for who asks for it in one currency (ADR-034).
// It is computed on reading, each figure at the rate of its day, and never stored.

// Converted is what is held today in Currency, the net worth of the last year, and its change since a month.
type Converted struct {
	Currency string `json:"currency"`
	// Ready says that there are the rates it takes; without them nothing else is told. Pending: they are being asked
	// for.
	Ready   bool `json:"ready"`
	Pending bool `json:"pending"`
	// Total is that of the accounts of today, those of which one sees the balance alone too: they have no history, so
	// the curve lacks them. It is absent when nothing is held, or a sum that no amount can hold.
	Total *money.Money `json:"total,omitempty"`
	// Change compares two totals, each at the rate of its day.
	Change *money.Money            `json:"change,omitempty"`
	Since  terms.Date              `json:"since"`
	Points []budgets.NetWorthPoint `json:"points"`
	// RatesOn is the day of the rates of Total, empty when it took none.
	RatesOn string `json:"rates_on,omitempty"`
	// WithoutRate is what is held in the currencies left out.
	WithoutRate []money.Money `json:"without_rate,omitempty"`
	// What Change leaves aside, as in Situation, over all currencies; Unpriced are missing in Total too.
	AddedAccounts int `json:"added_accounts"`
	AddedHoldings int `json:"added_holdings"`
	Unpriced      int `json:"unpriced"`
	// LeftOut counts the accounts of which one sees the balance alone.
	LeftOut int `json:"left_out"`
}

// Converted reads the situation of who in currency. Without the rates it takes, it is not Ready.
func (s *Service) Converted(ctx context.Context, who store.Who, currency string) (out Converted, err error) {
	table, pending := s.Rates.Table(s.db.Now())
	if table != nil && !table.Known(currency) {
		return out, base.Invalid("currency")
	}
	since, err := s.Situation(ctx, who)
	if err != nil {
		return out, err
	}
	held, err := s.accounts.ListAccounts(ctx, who)
	if err != nil {
		return out, err
	}
	var today time.Time
	if err := s.db.Read(ctx, who, func(tx pgx.Tx) error {
		today, err = s.db.Today(ctx, tx)
		return err
	}); err != nil {
		return out, err
	}
	worth, err := s.NetWorth(ctx, who, NetWorthQuery{Step: "auto", From: terms.Date(base.AddMonths(today, -12).Format(time.DateOnly))})
	if err != nil {
		return out, err
	}
	out = convert(since, worth, held, table, currency, today.Format(time.DateOnly))
	out.Pending = pending && !out.Ready
	return out, nil
}

// convert puts what the three readings say per currency into one.
func convert(since Situation, worth NetWorthReport, held accounts.Accounts, table *rates.Table, currency, today string) Converted {
	out := Converted{Currency: currency, Since: since.Since, Points: []budgets.NetWorthPoint{}, LeftOut: since.LeftOut, Unpriced: len(held.Unpriced)}
	unpriced := 0
	for _, l := range since.Currencies {
		out.AddedAccounts += l.AddedAccounts
		out.AddedHoldings += l.AddedHoldings
		unpriced += l.Unpriced
	}
	out.Unpriced = max(out.Unpriced, unpriced)
	if table == nil && !alone(since, worth, held, currency) {
		return out
	}
	out.Ready = true
	// A currency whose rate lacks on one day only is left out of all, or the curve would fall and rise by it.
	left := map[string]bool{}
	check := func(from, day string) {
		if _, _, ok := table.Convert(apd.New(1, 0), from, currency, day); !ok {
			left[from] = true
		}
	}
	for _, l := range worth.Currencies {
		for _, p := range l.Points {
			check(l.Currency, string(p.Date))
		}
	}
	for _, l := range since.Currencies {
		check(l.Currency, string(since.Since))
		check(l.Currency, today)
	}
	for _, m := range held.Totals {
		check(m.Currency, today)
	}
	out.totalOf(held, table, left, today)

	type sum struct {
		of    apd.Decimal
		known bool
	}
	days := map[string]*sum{}
	for _, l := range worth.Currencies {
		if left[l.Currency] {
			continue
		}
		for _, p := range l.Points {
			d := days[string(p.Date)]
			if d == nil {
				d = &sum{}
				days[string(p.Date)] = d
			}
			if p.Balance == nil {
				continue
			}
			v, _, _ := table.Convert(&p.Balance.Amount, l.Currency, currency, string(p.Date))
			_, _ = base.Sum.Add(&d.of, &d.of, &v)
			d.known = true
		}
	}
	keys := make([]string, 0, len(days))
	for day := range days {
		keys = append(keys, day)
	}
	slices.Sort(keys)
	for _, day := range keys {
		p := budgets.NetWorthPoint{Date: terms.Date(day)}
		if d := days[day]; d.known {
			p.Balance = rounded(&d.of, currency)
		}
		out.Points = append(out.Points, p)
	}

	var moved apd.Decimal
	var compared bool
	for _, l := range since.Currencies {
		if left[l.Currency] || l.is == nil && l.was == nil {
			continue
		}
		compared = true
		for _, x := range []struct {
			amount *apd.Decimal
			day    string
			into   func(d, x, y *apd.Decimal) (apd.Condition, error)
		}{{l.is, today, base.Sum.Add}, {l.was, string(since.Since), base.Sum.Sub}} {
			if x.amount != nil {
				v, _, _ := table.Convert(x.amount, l.Currency, currency, x.day)
				_, _ = x.into(&moved, &moved, &v)
			}
		}
	}
	if compared {
		out.Change = rounded(&moved, currency)
	}
	return out
}

// alone reports that nothing is in another currency than the one asked for.
func alone(since Situation, worth NetWorthReport, held accounts.Accounts, currency string) bool {
	return !slices.ContainsFunc(since.Currencies, func(l SituationLine) bool { return l.Currency != currency }) &&
		!slices.ContainsFunc(worth.Currencies, func(l NetWorthLine) bool { return l.Currency != currency }) &&
		!slices.ContainsFunc(held.Totals, func(m money.Money) bool { return m.Currency != currency })
}

// totalOf adds up what is held today, but for the currencies in left, which it names with their amount.
func (c *Converted) totalOf(held accounts.Accounts, table *rates.Table, left map[string]bool, today string) {
	var sum apd.Decimal
	var known bool
	for _, m := range held.Totals {
		if left[m.Currency] {
			c.WithoutRate = append(c.WithoutRate, m)
			continue
		}
		v, on, _ := table.Convert(&m.Amount, m.Currency, c.Currency, today)
		_, _ = base.Sum.Add(&sum, &sum, &v)
		known = true
		if on != "" && (c.RatesOn == "" || on < c.RatesOn) {
			c.RatesOn = on
		}
	}
	if known && len(held.TotalsOutOfRange) == 0 {
		c.Total = rounded(&sum, c.Currency)
	}
}

// rounded is d to the decimals of currency, nil when no amount can hold it.
func rounded(d *apd.Decimal, currency string) *money.Money {
	m, err := money.Round(*d, currency)
	if err != nil {
		return nil
	}
	return &m
}
