package accounts

import (
	"context"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/jackc/pgx/v5"
)

// MoveOpeningTx sets the opening of an account, with its history, which undoing an import reads.
func (s *Service) MoveOpeningTx(ctx context.Context, tx pgx.Tx, seq int64, id uuid.UUID, balance money.Money, date string) error {
	before, err := s.AccountTx(ctx, tx, id)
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
	after, err := s.AccountTx(ctx, tx, id)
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

type MovedOpening struct {
	Account       uuid.UUID
	Before, After openingSnapshot
}

// OpeningsOfTx are the openings that the action seq moved.
func OpeningsOfTx(ctx context.Context, tx pgx.Tx, seq int64) (moved []MovedOpening, err error) {
	rows, err := tx.Query(ctx, "SELECT object_id, before, after FROM change_log WHERE space_id = "+base.CurSpace+
		" AND seq = $1 AND object = 'account' AND action = 'update'", seq)
	if err != nil {
		return nil, err
	}
	var m MovedOpening
	_, err = pgx.ForEachRow(rows, []any{&m.Account, &m.Before, &m.After}, func() error {
		moved = append(moved, m)
		return nil
	})
	return moved, err
}

// OpeningStandsTx reports that each opening an action moved is still where it left it, and that the
// caller may move it back.
func (s *Service) OpeningStandsTx(ctx context.Context, tx pgx.Tx, moved []MovedOpening) (bool, error) {
	for _, m := range moved {
		a, err := s.AccountTx(ctx, tx, m.Account)
		if err != nil {
			return false, err
		}
		if a.Level != terms.LevelNames[terms.LevelHolder] || a.OpeningDate != m.After.Date || !base.SameMoney(a.OpeningBalance, &m.After.Balance) {
			return false, nil
		}
	}
	return true, nil
}
