package ledger

import (
	"context"
	"uuid"

	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// CloseAccount freezes an account that is empty of money and of plans.
func (s *Service) CloseAccount(ctx context.Context, who store.Who, id uuid.UUID) error {
	return s.write(ctx, who, func(tx pgx.Tx, seq int64) error {
		if err := s.require(ctx, tx, id, LevelHolder); err != nil {
			return err
		}
		// Close first: the trigger locks the account, so that nothing is written between the checks and the end.
		tag, err := tx.Exec(ctx, "UPDATE account SET closed_at = $2 WHERE space_id = "+curSpace+
			" AND id = $1 AND closed_at IS NULL", id, s.now())
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return conflict("account_closed")
		}
		if held, err := s.holdsPositions(ctx, tx, id); err != nil {
			return err
		} else if held {
			return conflict("has_positions")
		}
		var planned, money bool
		err = tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM operation WHERE space_id = "+curSpace+
			" AND account_id = $1 AND state = 'planned'), balance_today($1) <> 0", id).Scan(&planned, &money)
		switch {
		case err != nil:
			return err
		// Once closed they could be neither cancelled nor deleted.
		case planned:
			return conflict("has_planned_operations")
		case money:
			return conflict("balance_not_zero")
		}
		return record(ctx, tx, seq, Change{Object: "account", ID: id, Account: id, Action: "close",
			Before: map[string]any{"closed": false}, After: map[string]any{"closed": true}})
	})
}

// ReopenAccount undoes CloseAccount.
func (s *Service) ReopenAccount(ctx context.Context, who store.Who, id uuid.UUID) error {
	return s.write(ctx, who, func(tx pgx.Tx, seq int64) error {
		if err := s.require(ctx, tx, id, LevelHolder); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, "UPDATE account SET closed_at = NULL WHERE space_id = "+curSpace+
			" AND id = $1 AND closed_at IS NOT NULL", id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return conflict("account_open")
		}
		return record(ctx, tx, seq, Change{Object: "account", ID: id, Account: id, Action: "reopen",
			Before: map[string]any{"closed": true}, After: map[string]any{"closed": false}})
	})
}

// DeleteAccount removes an account that has no operation.
func (s *Service) DeleteAccount(ctx context.Context, who store.Who, id uuid.UUID) error {
	return s.write(ctx, who, func(tx pgx.Tx, seq int64) error {
		if err := s.require(ctx, tx, id, LevelHolder); err != nil {
			return err
		}
		before, err := s.account(ctx, tx, id)
		if err != nil {
			return err
		}
		// Recorded first: once the account is gone, nobody may write about it.
		err = record(ctx, tx, seq, Change{Object: "account", ID: id, Account: id, Action: "delete", Before: snapshot(before)})
		if err != nil {
			return err
		}
		// A draft goes with the account; a validated statement holds it.
		if _, err := tx.Exec(ctx, "DELETE FROM statement WHERE space_id = "+curSpace+
			" AND account_id = $1 AND state = 'draft'", id); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, "DELETE FROM account WHERE space_id = "+curSpace+" AND id = $1", id)
		if hasOperations(err) {
			return conflict("account_in_use")
		}
		if err == nil && tag.RowsAffected() != 1 {
			return ErrNotFound
		}
		return err
	})
}
