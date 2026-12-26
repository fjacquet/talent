package ledger

import (
	"context"
	"uuid"

	"github.com/jackc/pgx/v5"
)

// Change is one line of history. Account ties it to the rights of an account, Owner to one person;
// with neither, every member reads it. Before and After are stored as JSON, which nothing filters.
type Change struct {
	Object         string
	ID             uuid.UUID
	Account, Owner uuid.UUID
	Action         string
	Before, After  any
}

// record writes c under the number that write got from next_seq in the same transaction.
func record(ctx context.Context, tx pgx.Tx, seq int64, c Change) error {
	_, err := tx.Exec(ctx, `INSERT INTO change_log
		(space_id, seq, object, object_id, account_id, owner_id, action, author, before, after)
		VALUES (`+curSpace+`, $1, $2, $3, $4, $5, $6, `+curUser+`, $7, $8)`,
		seq, c.Object, c.ID, optional(c.Account), optional(c.Owner), c.Action, c.Before, c.After)
	return err
}

func optional(id uuid.UUID) any {
	if id == uuid.Nil() {
		return nil
	}
	return id
}
