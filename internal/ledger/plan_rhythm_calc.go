package ledger

import (
	"cmp"
	"errors"
	"maps"
	"slices"
	"time"
	"uuid"

	"github.com/cockroachdb/apd/v3"
	"github.com/fjacquet/talent/internal/ledger/budgets"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/money"
)

// The average month, from sums already read: nothing here reads the database or the clock.

// rhythmReport gives the average month before month of each currency at hand. first is the first whole
// month of each, as MonthNumber gives it.
func rhythmReport(month time.Time, flows []*flow, first map[string]int, sums []monthSum, categories []names.Category,
	fixed map[uuid.UUID]bool) (out RhythmReport, err error) {
	out.Currencies = []Rhythm{}
	hand := map[string]*apd.Decimal{}
	for _, f := range flows {
		if f.inTotal && slices.Contains(everyday, f.kind) {
			base.AddTo(hand, f.currency, &f.today)
		}
	}
	for _, currency := range slices.Sorted(maps.Keys(hand)) {
		months := 0
		if start, ok := first[currency]; ok {
			months = max(min(budgets.MonthNumber(month)-start, rhythmMonths), 0)
		}
		r, err := rhythm(currency, months, budgets.MonthNumber(month), hand[currency], sums, categories, fixed)
		if errors.Is(err, money.ErrAmount) {
			out.OutOfRange = append(out.OutOfRange, currency)
			continue
		}
		if err != nil {
			return out, err
		}
		out.Currencies = append(out.Currencies, r)
	}
	return out, nil
}

// rhythm averages the months whole months before the month end, a month being a number as MonthNumber gives.
func rhythm(currency string, months, end int, hand *apd.Decimal, sums []monthSum, categories []names.Category, fixed map[uuid.UUID]bool) (out Rhythm, err error) {
	out = Rhythm{Currency: currency, Months: months, Rising: []Rise{}}
	if out.AtHand, err = money.Round(*hand, currency); err != nil || months < fewest {
		return out, err
	}
	top := map[uuid.UUID]uuid.UUID{}
	for _, c := range categories {
		top[c.ID] = c.ID
		if c.Parent != nil {
			top[c.ID] = *c.Parent
		}
	}
	var hard, soft, loans apd.Decimal
	add := func(to, v *apd.Decimal) { _, _ = base.Sum.Add(to, to, v) }
	// addTo fills both.
	// nosemgrep: trailofbits.go.iterate-over-empty-map.iterate-over-empty-map
	before, now := map[uuid.UUID]*apd.Decimal{}, map[uuid.UUID]*apd.Decimal{}
	for _, x := range sums {
		switch {
		case x.currency != currency || x.month < end-months:
		case x.loan:
			add(&loans, &x.total)
		case x.category != nil && fixed[*x.category]:
			add(&hard, &x.total)
		default:
			add(&soft, &x.total)
			if x.category == nil {
				continue
			}
			if x.month >= end-fewest {
				base.AddTo(now, top[*x.category], &x.total)
			} else {
				base.AddTo(before, top[*x.category], &x.total)
			}
		}
	}
	for _, x := range []struct {
		total *apd.Decimal
		to    **money.Money
	}{{&hard, &out.Fixed}, {&soft, &out.Adjustable}, {&loans, &out.Loans}} {
		m, err := average(x.total, months, currency)
		if err != nil {
			return out, err
		}
		*x.to = &m
	}
	if months < 2*fewest {
		return out, nil
	}
	out.Rising, err = rising(before, now, months, currency)
	return out, err
}

// rising are the categories that cost more a month over the last fewest months, in now, than over the
// others of the months, in before: the most first.
func rising(before, now map[uuid.UUID]*apd.Decimal, months int, currency string) (_ []Rise, err error) {
	out := []Rise{}
	for id := range now {
		old, latest := base.ValueOf(before, id), base.ValueOf(now, id)
		r := Rise{Category: id}
		if r.Before, err = average(&old, months-fewest, currency); err != nil {
			return nil, err
		}
		if r.Now, err = average(&latest, fewest, currency); err != nil {
			return nil, err
		}
		if rises(r) {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b Rise) int {
		x, y := a.by(), b.by()
		return cmp.Or(y.Cmp(&x), a.Category.Compare(b.Category))
	})
	return out[:min(len(out), risen)], nil
}

func average(total *apd.Decimal, months int, currency string) (money.Money, error) {
	var each apd.Decimal
	if _, err := base.Sum.Quo(&each, total, apd.New(int64(months), 0)); err != nil {
		return money.Money{}, err
	}
	return money.Round(each, currency)
}

func (r Rise) by() (out apd.Decimal) {
	_, _ = base.Sum.Sub(&out, &r.Now.Amount, &r.Before.Amount)
	return out
}

// rises: by a tenth at least, and by an amount worth a look.
func rises(r Rise) bool {
	by := r.by()
	var tenfold apd.Decimal
	_, _ = base.Sum.Mul(&tenfold, &by, apd.New(10, 0))
	return by.Cmp(apd.New(leastRise, 0)) >= 0 && tenfold.Cmp(&r.Before.Amount) >= 0
}
