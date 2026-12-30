package entries

import (
	"context"
	"slices"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/jackc/pgx/v5"
)

// TradeRef is how an operation shows the movement it is the money of. Computed for who asks and never
// kept in the history.
type TradeRef struct {
	ID      uuid.UUID `json:"id"`
	Holding uuid.UUID `json:"holding_id"`
	Name    string    `json:"name"`
	Kind    string    `json:"kind"`
}

func (s *Service) decorateTrades(ctx context.Context, tx pgx.Tx, ops []*Operation) error {
	ids := make([]uuid.UUID, len(ops))
	for i, o := range ops {
		o.Trade, ids[i] = nil, o.ID
	}
	rows, err := tx.Query(ctx, `SELECT t.operation_id, t.id, t.holding_id, h.name, t.kind FROM trade t
		JOIN holding h ON h.space_id = t.space_id AND h.id = t.holding_id
		WHERE t.space_id = `+base.CurSpace+" AND t.operation_id = ANY($1)"+s.db.Readable("t"), ids)
	if err != nil {
		return err
	}
	of := map[uuid.UUID]*TradeRef{}
	var op uuid.UUID
	var r TradeRef
	if _, err := pgx.ForEachRow(rows, []any{&op, &r.ID, &r.Holding, &r.Name, &r.Kind}, func() error {
		ref := r
		of[op] = &ref
		return nil
	}); err != nil {
		return err
	}
	for _, o := range ops {
		o.Trade = of[o.ID]
	}
	return nil
}

// guardTrade refuses to change, outside its movement, what an operation of a movement says. A bank link,
// a clearing, a statement, a payee and a note act on it as on any other; a link keeps the day of the
// movement, the day of the bank being that of the booking.
func guardTrade(ctx context.Context, tx pgx.Tx, action string, old, next *Operation) error {
	var owned bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM trade WHERE space_id = "+base.CurSpace+" AND operation_id = $1)",
		old.ID).Scan(&owned); err != nil || !owned {
		return err
	}
	if next != nil && action != "update" && action != "undo" {
		next.OperatedOn = old.OperatedOn
	}
	// What each line moves; the categories of a dividend are free.
	moved := func(o *Operation) (out []string) {
		for _, l := range o.Splits {
			out = append(out, l.Kind+" "+l.Amount.String())
		}
		slices.Sort(out)
		return out
	}
	if next == nil || next.Account != old.Account || !base.SameMoney(&next.Amount, &old.Amount) || !Same(next.OperatedOn, old.OperatedOn) ||
		!base.SameMoney(next.Original, old.Original) || (next.State == "cancelled") != (old.State == "cancelled") ||
		!slices.Equal(moved(next), moved(old)) {
		return base.Conflict("operation_of_trade")
	}
	return nil
}
