package plan

import (
	"context"
	"time"
	"uuid"

	"github.com/cockroachdb/apd/v3"
	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/budgets"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/names"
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
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		today, err := s.db.Today(ctx, tx)
		if err != nil {
			return err
		}
		flows, err := s.flows(ctx, tx)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, names.SelectCategories)
		if err != nil {
			return err
		}
		categories, err := pgx.CollectRows(rows, pgx.RowToStructByPos[names.Category])
		if err != nil {
			return err
		}
		month := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)
		first, sums, err := s.monthSums(ctx, tx, month)
		if err != nil {
			return err
		}
		out, err = rhythmReport(month, flows, first, sums, categories, s.names.Fixed(categories))
		return err
	})
	return out, err
}

// monthSums reads, per currency, the first whole month of the everyday accounts, and what each category and the
// loans took from them, what was borrowed left out, in each of the last twelve before month. Closed accounts count: the money was spent.
func (s *Service) monthSums(ctx context.Context, tx pgx.Tx, month time.Time) (first map[string]int, sums []monthSum, err error) {
	among := ` FROM operation o WHERE o.space_id = ` + base.CurSpace + s.db.Readable("o") + ` AND o.state = 'posted' AND o.op_date < $1::date
		AND o.account_id IN (SELECT a.id` + base.Counted + ` WHERE a.space_id = ` + base.CurSpace + s.db.AtRead() + ` AND ` + accounts.InTotal + ` AND a.type = ANY($2))`
	rows, err := tx.Query(ctx, "SELECT o.currency, min(o.op_date)"+among+" GROUP BY o.currency", month, everyday)
	if err != nil {
		return nil, nil, err
	}
	first = map[string]int{}
	var currency string
	var day time.Time
	if _, err := pgx.ForEachRow(rows, []any{&currency, &day}, func() error {
		// A month entered part of the way would lower every average.
		first[currency] = budgets.MonthNumber(day)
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
		WHERE o.project_id IS NULL AND `+entries.SpentSide+` GROUP BY 1, 2, 3
		UNION ALL
		SELECT o.currency, o.month, NULL, true, (-sum(s.amount))::text
		FROM o JOIN split s ON s.space_id = o.space_id AND s.operation_id = o.id AND s.kind = 'transfer'
		JOIN split t ON t.space_id = s.space_id AND t.transfer_id = s.transfer_id AND t.operation_id <> s.operation_id
		JOIN account l ON l.space_id = t.space_id AND l.id = t.account_id AND l.type = 'loan'
		WHERE s.amount < 0 GROUP BY 1, 2`, month, everyday, month.AddDate(0, -rhythmMonths, 0))
	if err != nil {
		return nil, nil, err
	}
	var x monthSum
	var total string
	_, err = pgx.ForEachRow(rows, []any{&x.currency, &x.month, &x.category, &x.loan, &total}, func() error {
		one := monthSum{currency: x.currency, month: x.month, category: base.Clone(x.category), loan: x.loan}
		if _, _, err := base.Exact.SetString(&one.total, total); err != nil {
			return err
		}
		sums = append(sums, one)
		return nil
	})
	return first, sums, err
}
