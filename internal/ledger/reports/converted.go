package reports

import (
	"context"
	"slices"
	"time"

	"github.com/cockroachdb/apd/v3"
	"github.com/fjacquet/talent/internal/ledger/budgets"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/rates"
	"github.com/fjacquet/talent/internal/store"
)

// The one place where currencies are added up: one's own situation, for who asks for it in one currency (ADR-034).
// It is computed on reading, each figure at the rate of its day, and never stored.

// Converted is the net worth in Currency, its last year, and its change since a month.
type Converted struct {
	Currency string `json:"currency"`
	// Ready says that there are rates; without them nothing else is told. Pending: they are being asked for.
	Ready   bool `json:"ready"`
	Pending bool `json:"pending"`
	// Total is the last point. Change compares two totals, each at the rate of its day.
	Total  *money.Money            `json:"total,omitempty"`
	Change *money.Money            `json:"change,omitempty"`
	Since  terms.Date              `json:"since,omitempty"`
	Points []budgets.NetWorthPoint `json:"points"`
	// RatesOn is the day of the rates of Total, empty when it took none.
	RatesOn string `json:"rates_on,omitempty"`
	// WithoutRate are the currencies left out, Unpriced the holdings that Total lacks.
	WithoutRate []string `json:"without_rate,omitempty"`
	Unpriced    []string `json:"unpriced,omitempty"`
	LeftOut     int      `json:"left_out"`
}

// Converted reads the situation of who in currency. Without a source of rates, or before its first answer, it is
// not Ready.
func (s *Service) Converted(ctx context.Context, who store.Who, currency string) (out Converted, err error) {
	table, pending := s.Rates.Table(s.db.Now())
	if table != nil && !table.Known(currency) {
		return out, base.Invalid("currency")
	}
	// Read first, whatever the rates: a stranger to the family is refused either way.
	since, err := s.Situation(ctx, who)
	if err != nil {
		return out, err
	}
	today := s.db.Now()
	worth, err := s.NetWorth(ctx, who, NetWorthQuery{Step: "auto", From: terms.Date(base.AddMonths(today, -12).Format(time.DateOnly))})
	if err != nil {
		return out, err
	}
	out = convert(since, worth, table, currency, today.Format(time.DateOnly))
	out.Pending = pending
	return out, nil
}

// convert puts what the two readings say per currency into one.
func convert(since Situation, worth NetWorthReport, table *rates.Table, currency, today string) Converted {
	out := Converted{Currency: currency, Since: since.Since, Points: []budgets.NetWorthPoint{}, LeftOut: worth.LeftOut}
	if table == nil {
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
	if len(left) > 0 {
		for from := range left {
			out.WithoutRate = append(out.WithoutRate, from)
		}
		slices.Sort(out.WithoutRate)
	}

	type sum struct {
		of       apd.Decimal
		known    bool
		on       string
		unpriced []string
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
			d.unpriced = append(d.unpriced, p.Unpriced...)
			if p.Balance == nil {
				continue
			}
			v, on, _ := table.Convert(&p.Balance.Amount, l.Currency, currency, string(p.Date))
			_, _ = base.Sum.Add(&d.of, &d.of, &v)
			d.known = true
			if on != "" && (d.on == "" || on < d.on) {
				d.on = on
			}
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
	if len(keys) > 0 {
		last := days[keys[len(keys)-1]]
		out.Total, out.RatesOn, out.Unpriced = out.Points[len(out.Points)-1].Balance, last.on, last.unpriced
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

// rounded is d to the decimals of currency, nil when no amount can hold it.
func rounded(d *apd.Decimal, currency string) *money.Money {
	m, err := money.Round(*d, currency)
	if err != nil {
		return nil
	}
	return &m
}
