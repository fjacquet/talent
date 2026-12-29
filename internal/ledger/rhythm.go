package ledger

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"time"
	"uuid"

	"github.com/cockroachdb/apd/v3"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// What a month usually costs: the part hard to change and the rest, how long the money at hand would last
// without any income, and what is rising (version 0.12). Computed at each reading, never stored.

const (
	rhythmMonths = 12
	// fewest is how many whole months an average needs; what rises needs as many again to compare with.
	fewest = 3
	// risen names the categories that rise the most, and leastRise is the least it takes, a month.
	risen     = 3
	leastRise = 20
)

// Rhythm is the average month of one currency, over Months whole months. Without enough of them only
// Months and AtHand are given.
type Rhythm struct {
	Currency string `json:"currency"`
	Months   int    `json:"months"`
	// AtHand is on the current, savings and cash accounts of the total, less what the cards owe.
	AtHand money.Money `json:"at_hand"`
	// Fixed and Adjustable are spent, by the mark of the category; Loans is paid back by transfer.
	Fixed      *money.Money `json:"fixed,omitempty"`
	Adjustable *money.Money `json:"adjustable,omitempty"`
	Loans      *money.Money `json:"loans,omitempty"`
	Rising     []Rise       `json:"rising"`
}

// Rise is a category that is not fixed and costs more a month: Now over the last three, Before over the others.
type Rise struct {
	Category uuid.UUID   `json:"category_id"`
	Before   money.Money `json:"before"`
	Now      money.Money `json:"now"`
}

// RhythmReport is per currency; one with a figure that no amount can hold is only named.
type RhythmReport struct {
	Currencies []Rhythm `json:"currencies"`
	OutOfRange []string `json:"out_of_range,omitempty"`
}

// monthSum is what a category, or the loans, took in one month.
type monthSum struct {
	currency string
	month    int
	category *uuid.UUID
	loan     bool
	total    apd.Decimal
}

// everyday are the kinds of account that one lives on: neither what is invested nor what is owned.
var everyday = []string{"current", "savings", "cash", "card"}

// Rhythm reads the average month of the everyday accounts that the caller reads and counts in their total.
func (s *Service) Rhythm(ctx context.Context, who store.Who) (out RhythmReport, err error) {
	out.Currencies = []Rhythm{}
	err = s.read(ctx, who, func(tx pgx.Tx) error {
		today, err := s.today(ctx, tx)
		if err != nil {
			return err
		}
		flows, err := s.flows(ctx, tx)
		if err != nil {
			return err
		}
		hand := map[string]*apd.Decimal{}
		for _, f := range flows {
			if f.inTotal && slices.Contains(everyday, f.kind) {
				addTo(hand, f.currency, &f.today)
			}
		}
		rows, err := tx.Query(ctx, selectCategories)
		if err != nil {
			return err
		}
		categories, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Category])
		if err != nil {
			return err
		}
		month := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)
		first, sums, err := s.monthSums(ctx, tx, month)
		if err != nil {
			return err
		}
		fixed := s.fixed(categories)
		for _, currency := range slices.Sorted(maps.Keys(hand)) {
			months := 0
			if start, ok := first[currency]; ok {
				months = max(min(monthNumber(month)-start, rhythmMonths), 0)
			}
			r, err := rhythm(currency, months, monthNumber(month), hand[currency], sums, categories, fixed)
			if errors.Is(err, money.ErrAmount) {
				out.OutOfRange = append(out.OutOfRange, currency)
				continue
			}
			if err != nil {
				return err
			}
			out.Currencies = append(out.Currencies, r)
		}
		return nil
	})
	return out, err
}

// monthSums reads, per currency, the first whole month of the everyday accounts, and what each category and the
// loans took from them in each of the last twelve before month. Closed accounts count: the money was spent.
func (s *Service) monthSums(ctx context.Context, tx pgx.Tx, month time.Time) (first map[string]int, sums []monthSum, err error) {
	among := ` FROM operation o WHERE o.space_id = ` + curSpace + s.readable("o") + ` AND o.state = 'posted' AND o.op_date < $1::date
		AND o.account_id IN (SELECT a.id` + counted + ` WHERE a.space_id = ` + curSpace + s.atRead() + ` AND ` + inTotal + ` AND a.type = ANY($2))`
	rows, err := tx.Query(ctx, "SELECT o.currency, min(o.op_date)"+among+" GROUP BY o.currency", month, everyday)
	if err != nil {
		return nil, nil, err
	}
	first = map[string]int{}
	var currency string
	var day time.Time
	if _, err := pgx.ForEachRow(rows, []any{&currency, &day}, func() error {
		// A month entered part of the way would lower every average.
		first[currency] = monthNumber(day)
		if day.Day() > 1 {
			first[currency]++
		}
		return nil
	}); err != nil {
		return nil, nil, err
	}
	rows, err = tx.Query(ctx, `WITH o AS (SELECT o.space_id, o.id, o.currency, o.project_id,
		  (extract(year FROM o.op_date) * 12 + extract(month FROM o.op_date) - 1)::int AS month`+among+` AND o.op_date >= $3::date)
		SELECT o.currency, o.month, s.category_id, false, (-sum(s.amount))::text
		FROM o JOIN split s ON s.space_id = o.space_id AND s.operation_id = o.id AND s.kind = 'category' AND NOT s.excluded
		LEFT JOIN category c ON c.space_id = s.space_id AND c.id = s.category_id
		WHERE o.project_id IS NULL AND `+spentSide+` GROUP BY 1, 2, 3
		UNION ALL
		SELECT o.currency, o.month, NULL, true, (-sum(s.amount))::text
		FROM o JOIN split s ON s.space_id = o.space_id AND s.operation_id = o.id AND s.kind = 'transfer'
		JOIN split t ON t.space_id = s.space_id AND t.transfer_id = s.transfer_id AND t.operation_id <> s.operation_id
		JOIN account l ON l.space_id = t.space_id AND l.id = t.account_id AND l.type = 'loan'
		GROUP BY 1, 2`, month, everyday, month.AddDate(0, -rhythmMonths, 0))
	if err != nil {
		return nil, nil, err
	}
	var x monthSum
	var total string
	_, err = pgx.ForEachRow(rows, []any{&x.currency, &x.month, &x.category, &x.loan, &total}, func() error {
		one := monthSum{currency: x.currency, month: x.month, category: clone(x.category), loan: x.loan}
		if _, _, err := exact.SetString(&one.total, total); err != nil {
			return err
		}
		sums = append(sums, one)
		return nil
	})
	return first, sums, err
}

// rhythm averages the months whole months before the month end, a month being a number as monthNumber gives.
func rhythm(currency string, months, end int, hand *apd.Decimal, sums []monthSum, categories []Category, fixed map[uuid.UUID]bool) (out Rhythm, err error) {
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
	add := func(to, v *apd.Decimal) { _, _ = sum.Add(to, to, v) }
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
				addTo(now, top[*x.category], &x.total)
			} else {
				addTo(before, top[*x.category], &x.total)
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
	for id := range now {
		old, latest := valueOf(before, id), valueOf(now, id)
		r := Rise{Category: id}
		if r.Before, err = average(&old, months-fewest, currency); err != nil {
			return out, err
		}
		if r.Now, err = average(&latest, fewest, currency); err != nil {
			return out, err
		}
		if rises(r) {
			out.Rising = append(out.Rising, r)
		}
	}
	slices.SortFunc(out.Rising, func(a, b Rise) int {
		x, y := a.by(), b.by()
		return cmp.Or(y.Cmp(&x), a.Category.Compare(b.Category))
	})
	out.Rising = out.Rising[:min(len(out.Rising), risen)]
	return out, nil
}

func average(total *apd.Decimal, months int, currency string) (money.Money, error) {
	var each apd.Decimal
	if _, err := sum.Quo(&each, total, apd.New(int64(months), 0)); err != nil {
		return money.Money{}, err
	}
	return money.Round(each, currency)
}

func (r Rise) by() (out apd.Decimal) {
	_, _ = sum.Sub(&out, &r.Now.Amount, &r.Before.Amount)
	return out
}

// rises: by a tenth at least, and by an amount worth a look.
func rises(r Rise) bool {
	by := r.by()
	var tenfold apd.Decimal
	_, _ = sum.Mul(&tenfold, &by, apd.New(10, 0))
	return by.Cmp(apd.New(leastRise, 0)) >= 0 && tenfold.Cmp(&r.Before.Amount) >= 0
}
