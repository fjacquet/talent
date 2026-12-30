package ledger

import (
	"context"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/jackc/pgx/v5"
)

// moveOpening sets the opening of an account, with its history, which undoing an import reads.
func (s *Service) moveOpening(ctx context.Context, tx pgx.Tx, seq int64, id uuid.UUID, balance money.Money, date string) error {
	before, err := s.account(ctx, tx, id)
	if err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE account_private SET opening_balance = $2::text::numeric, opening_date = $3::text::date
		WHERE space_id = `+base.CurSpace+` AND account_id = $1`, id, balance.String(), date)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return terms.ErrNotFound
	}
	after, err := s.account(ctx, tx, id)
	if err != nil {
		return err
	}
	return base.Record(ctx, tx, seq, base.Change{Object: "account", ID: id, Account: id, Action: "update",
		Before: snapshot(before), After: snapshot(after)})
}

type openingSnapshot struct {
	Balance money.Money `json:"opening_balance"`
	Date    string      `json:"opening_date"`
}

type movedOpening struct {
	account       uuid.UUID
	before, after openingSnapshot
}

// openingsOf are the openings that the action seq moved.
func openingsOf(ctx context.Context, tx pgx.Tx, seq int64) (moved []movedOpening, err error) {
	rows, err := tx.Query(ctx, "SELECT object_id, before, after FROM change_log WHERE space_id = "+base.CurSpace+
		" AND seq = $1 AND object = 'account' AND action = 'update'", seq)
	if err != nil {
		return nil, err
	}
	var m movedOpening
	_, err = pgx.ForEachRow(rows, []any{&m.account, &m.before, &m.after}, func() error {
		moved = append(moved, m)
		return nil
	})
	return moved, err
}

// openingStands reports that each opening an action moved is still where it left it, and that the
// caller may move it back.
func (s *Service) openingStands(ctx context.Context, tx pgx.Tx, moved []movedOpening) (bool, error) {
	for _, m := range moved {
		a, err := s.account(ctx, tx, m.account)
		if err != nil {
			return false, err
		}
		if a.Level != terms.LevelNames[terms.LevelHolder] || a.OpeningDate != m.after.Date || !base.SameMoney(a.OpeningBalance, &m.after.Balance) {
			return false, nil
		}
	}
	return true, nil
}
