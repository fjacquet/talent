package entries

import (
	"context"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/jackc/pgx/v5"
)

// What the undos of every domain share.

// Reversal brings one operation from what it is to what it will be, nil when it will be gone.
type Reversal struct {
	// Current and Target are the operation as it is and as it will be.
	Current, Target *Operation
}

// ClearedForGoodTx reports that a statement has cleared an operation of the action seq, or of a later one
// still standing, so that the action can never be undone. A statement marks without a new version: the mark
// shows between what one standing action left and what the next one found, or what is there now. No undo goes
// back across that gap, and unmarking by hand is undone to the mark again. It looks only at the operations of
// an action that the caller wrote: there is nothing to check first. It answers false for an action the caller
// did not write, so it is no check of who may undo.
func ClearedForGoodTx(ctx context.Context, tx pgx.Tx, seq int64) (yes bool, err error) {
	err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM (
		  SELECT c.after, lead(c.seq) OVER w AS later, lead(c.before->>'cleared_by') OVER w AS found, o.cleared_by
		  FROM change_log c LEFT JOIN operation o ON o.space_id = c.space_id AND o.id = c.object_id
		  WHERE c.space_id = `+base.CurSpace+` AND c.object = 'operation' AND c.seq >= $1 AND c.undoes IS NULL
		    AND c.object_id IN (SELECT object_id FROM change_log WHERE space_id = `+base.CurSpace+`
		      AND seq = $1 AND author = `+base.CurUser+` AND object = 'operation')
		    AND NOT EXISTS (SELECT FROM change_log u WHERE u.space_id = c.space_id AND u.undoes = c.seq AND u.author = c.author)
		  WINDOW w AS (PARTITION BY c.object_id ORDER BY c.seq, c.version, c.after IS NULL DESC)) x
		WHERE x.after IS NOT NULL AND x.after->>'cleared_by' IS NULL
		  AND CASE WHEN x.later IS NULL THEN x.cleared_by IS NOT NULL ELSE x.found IS NOT NULL END)`, seq).Scan(&yes)
	return yes, err
}

// ClearedSince reports a mark that the action did not leave: a statement clears without a new
// version, and what it cleared is not taken back.
func ClearedSince(current, left *Operation) bool {
	return current.ClearedBy != nil && (left == nil || left.ClearedBy == nil)
}

// UnchangedSinceTx reports that an object of version current still says what an action left as version left:
// changed and changed back counts as not changed. It checks no right: the object must be one that an action of
// the caller wrote.
func UnchangedSinceTx(ctx context.Context, tx pgx.Tx, object string, id uuid.UUID, current, left int) (bool, error) {
	if current == left {
		return true, nil
	}
	effective, err := effectiveVersion(ctx, tx, object, id, current)
	return err == nil && effective == left, err
}

// effectiveVersion follows the undos back: what an undo left is what the action it undid had found, so
// an operation that was changed and changed back counts as not changed. 0 when the history is out of sight.
func effectiveVersion(ctx context.Context, tx pgx.Tx, object string, id uuid.UUID, version int) (int, error) {
	rows, err := tx.Query(ctx, `SELECT seq, version, coalesce(undoes, 0), coalesce((before->>'version')::int, 0)
		FROM change_log WHERE space_id = `+base.CurSpace+` AND object = $2 AND object_id = $1`, id, object)
	if err != nil {
		return 0, err
	}
	undid, found := map[int]int64{}, map[int64]int{}
	var seq, undoes int64
	var v, was int
	_, err = pgx.ForEachRow(rows, []any{&seq, &v, &undoes, &was}, func() error {
		undid[v] = undoes
		if was > 0 {
			found[seq] = was
		}
		return nil
	})
	// Each step goes to an older version.
	for err == nil && undid[version] != 0 {
		was, ok := found[undid[version]]
		if !ok || was >= version {
			return 0, nil
		}
		version = was
	}
	return version, err
}
