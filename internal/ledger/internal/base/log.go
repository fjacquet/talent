package base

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
	// Version is the one the action left; Undoes, on an undo, the number of the action it undid.
	Version int
	Undoes  int64
}

// Record writes c under the number that Write got from next_seq in the same transaction.
func Record(ctx context.Context, tx pgx.Tx, seq int64, c Change) error {
	_, err := tx.Exec(ctx, `INSERT INTO change_log
		(space_id, seq, object, object_id, account_id, owner_id, action, author, before, after, version, undoes)
		VALUES (`+CurSpace+`, $1, $2, $3, $4, $5, $6, `+CurUser+`, $7, $8, nullif($9, 0), nullif($10::bigint, 0))`,
		seq, c.Object, c.ID, Optional(c.Account), Optional(c.Owner), c.Action, c.Before, c.After, c.Version, c.Undoes)
	return err
}

// Optional is id as a parameter of a statement: a nil UUID becomes SQL NULL.
func Optional(id uuid.UUID) any {
	if id == uuid.Nil() {
		return nil
	}
	return id
}
