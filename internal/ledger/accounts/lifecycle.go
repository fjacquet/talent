package accounts

import (
	"context"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// CloseAccount freezes an account that is empty of money and of plans.
func (s *Service) CloseAccount(ctx context.Context, who store.Who, id uuid.UUID) error {
	if err := s.needPositions(); err != nil {
		return err
	}
	return s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		if err := s.db.Require(ctx, tx, id, terms.LevelHolder); err != nil {
			return err
		}
		// Close first: the trigger locks the account, so that nothing is written between the checks and the end.
		tag, err := tx.Exec(ctx, "UPDATE account SET closed_at = $2 WHERE space_id = "+base.CurSpace+
			" AND id = $1 AND closed_at IS NULL", id, s.db.Now())
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return base.Conflict("account_closed")
		}
		if held, err := s.positions.HoldsPositions(ctx, tx, id); err != nil {
			return err
		} else if held {
			return base.Conflict("has_positions")
		}
		var planned, money bool
		err = tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM operation WHERE space_id = "+base.CurSpace+
			" AND account_id = $1 AND state = 'planned'), balance_today($1) <> 0", id).Scan(&planned, &money)
		switch {
		case err != nil:
			return err
		// Once closed they could be neither cancelled nor deleted.
		case planned:
			return base.Conflict("has_planned_operations")
		case money:
			return base.Conflict("balance_not_zero")
		}
		return base.Record(ctx, tx, seq, base.Change{Object: "account", ID: id, Account: id, Action: "close",
			Before: map[string]any{"closed": false}, After: map[string]any{"closed": true}})
	})
}

// ReopenAccount undoes CloseAccount.
func (s *Service) ReopenAccount(ctx context.Context, who store.Who, id uuid.UUID) error {
	return s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		if err := s.db.Require(ctx, tx, id, terms.LevelHolder); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, "UPDATE account SET closed_at = NULL WHERE space_id = "+base.CurSpace+
			" AND id = $1 AND closed_at IS NOT NULL", id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return base.Conflict("account_open")
		}
		return base.Record(ctx, tx, seq, base.Change{Object: "account", ID: id, Account: id, Action: "reopen",
			Before: map[string]any{"closed": true}, After: map[string]any{"closed": false}})
	})
}

// emptyAccount removes all that an account holds, in the order that the references and the locks ask for.
// The other side of its transfers stays on its own account, whose balance is as it was.
func emptyAccount(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	const here = " WHERE space_id = " + base.CurSpace + " AND account_id = $1"
	run := func(statements ...string) (changed int64, err error) {
		for _, sql := range statements {
			tag, err := tx.Exec(ctx, sql, id)
			if err != nil {
				return 0, base.Translate(err)
			}
			changed = tag.RowsAffected()
		}
		return changed, nil
	}
	if _, err := run("UPDATE account SET closed_at = NULL WHERE space_id = " + base.CurSpace + " AND id = $1 AND closed_at IS NOT NULL"); err != nil {
		return err
	}
	// The latest statement first, and one draft at a time: its operations leave a draft only.
	for unlocked := int64(1); unlocked > 0; {
		var err error
		if unlocked, err = run("UPDATE operation SET statement_id = NULL"+here+" AND statement_id IN (SELECT id FROM statement"+here+" AND state = 'draft')",
			"DELETE FROM statement"+here+" AND state = 'draft'",
			"UPDATE statement SET state = 'draft', done_at = NULL, author_done = NULL"+here+
				" AND id = (SELECT id FROM statement"+here+" AND state = 'done' ORDER BY to_on DESC LIMIT 1)"); err != nil {
			return err
		}
	}
	_, err := run("DELETE FROM trade"+here, "DELETE FROM price"+here, "DELETE FROM allocation"+here,
		"DELETE FROM bank_line"+here, "DELETE FROM operation"+here)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "SELECT forget_imports($1)", id)
	return err
}

// DeleteAccount removes an account that has no operation, or with force the account and all it holds.
func (s *Service) DeleteAccount(ctx context.Context, who store.Who, id uuid.UUID, force bool) error {
	return s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		if err := s.db.Require(ctx, tx, id, terms.LevelHolder); err != nil {
			return err
		}
		before, err := s.AccountTx(ctx, tx, id)
		if err != nil {
			return err
		}
		// Recorded first: once the account is gone, nobody may write about it.
		err = base.Record(ctx, tx, seq, base.Change{Object: "account", ID: id, Account: id, Action: "delete", Before: snapshot(before)})
		if err != nil {
			return err
		}
		if force {
			if err := emptyAccount(ctx, tx, id); err != nil {
				return err
			}
		}
		// A draft goes with the account; a validated statement holds it.
		if _, err := tx.Exec(ctx, "DELETE FROM statement WHERE space_id = "+base.CurSpace+
			" AND account_id = $1 AND state = 'draft'", id); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, "DELETE FROM account WHERE space_id = "+base.CurSpace+" AND id = $1", id)
		if hasOperations(err) {
			return base.Conflict("account_in_use")
		}
		if err == nil && tag.RowsAffected() != 1 {
			return terms.ErrNotFound
		}
		return err
	})
}
