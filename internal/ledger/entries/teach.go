package entries

import (
	"context"
	"errors"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/jackc/pgx/v5"
)

// chosenLine is the line whose category says what a whole operation is: none for several lines, a transfer
// or the money of securities.
func chosenLine(o *Operation) *Split {
	if len(o.Splits) != 1 || o.Splits[0].Kind != "category" || o.Splits[0].Category == nil {
		return nil
	}
	return &o.Splits[0]
}

// recategorised reports that next files the operation as cur did not.
func recategorised(cur, next *Operation) bool {
	was, is := chosenLine(cur), chosenLine(next)
	return is != nil && (was == nil || *was.Category != *is.Category)
}

// TeachTx keeps the names of the payees of operations whose category a person chose. Only the entry points
// of a person call it: what Talent writes by itself teaches nothing.
func TeachTx(ctx context.Context, tx pgx.Tx, list ...*Operation) error {
	read := map[uuid.UUID]names.Category{}
	var learnt []names.Learnt
	for _, o := range list {
		line := chosenLine(o)
		if line == nil || o.Payee == "" {
			continue
		}
		c, ok := read[*line.Category]
		if !ok {
			var err error
			if c, err = names.CategoryTx(ctx, tx, *line.Category); err != nil && !errors.Is(err, terms.ErrNotFound) {
				return err
			}
			read[*line.Category] = c
		}
		if l, ok := names.Lesson(o.Payee, o.Amount, c); ok {
			learnt = append(learnt, l)
		}
	}
	return names.LearnTx(ctx, tx, learnt)
}
