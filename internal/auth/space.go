package auth

import (
	"context"
	"errors"
	"fmt"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// Deleting families and accounts, after the fact: the purge, the operator's way back, and who is left.
// A family is deleted by its administrator, in the ledger.

// ErrNotRestorable: no deleted family of this id, or its 30 days are over.
var ErrNotRestorable = errors.New("no deleted family of this id can be restored: it is taken back within 30 days of its deletion")

// ErrHasFamily: an account goes once it belongs to no family, a deleted one that may come back included.
var ErrHasFamily = &Error{409, "has_family", ""}

// DeletedSpace is a family of one's own that was deleted and is not erased yet.
type DeletedSpace struct {
	ID      uuid.UUID `json:"id"`
	Name    string    `json:"name"`
	Deleted time.Time `json:"deleted_at"`
	// Until is told to its administrators, who may ask the operator to take it back.
	Until *time.Time `json:"restorable_until,omitempty"`
}

// Deleted reports whether space is a deleted family of user.
func (s *Service) Deleted(ctx context.Context, user, space uuid.UUID) (deleted bool, err error) {
	err = s.read(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM membership m JOIN space s ON s.id = m.space_id
			WHERE m.user_id = $1 AND s.id = $2 AND s.deleted_at IS NOT NULL)`, user, space).Scan(&deleted)
	})
	return deleted, err
}

// RestoreSpace takes a deleted family back. Only the operator calls it.
func (s *Service) RestoreSpace(ctx context.Context, space uuid.UUID) error {
	var found bool
	err := s.write(ctx, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, "SELECT restore_space($1)", space).Scan(&found); err != nil || !found {
			return err
		}
		// A token ended with the family: taking the family back does not wake it.
		_, err := tx.Exec(ctx, "DELETE FROM access_token WHERE space_id = $1", space)
		return err
	})
	if err == nil && !found {
		return ErrNotRestorable
	}
	return err
}

// DeletedFamilies lists those that can still be restored, for the operator.
func (s *Service) DeletedFamilies(ctx context.Context) (list []DeletedSpace, err error) {
	err = s.read(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT id, name, deleted_at, deleted_at + interval '720 hours' FROM space
			WHERE deleted_at > now() - interval '720 hours' ORDER BY deleted_at, id`)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, pgx.RowToStructByPos[DeletedSpace])
		return err
	})
	return list, err
}

// Series is a repeating operation that the daily task goes through, with whom it writes it as.
type Series struct {
	Who store.Who
	ID  uuid.UUID
}

// Series lists those of every family that nothing stopped.
func (s *Service) Series(ctx context.Context) (list []Series, err error) {
	err = s.read(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, "SELECT space_id, schedule_id, author FROM schedules_to_run()")
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (x Series, err error) {
			err = row.Scan(&x.Who.Space, &x.ID, &x.Who.User)
			return x, err
		})
		return err
	})
	return list, err
}

// Purge erases the families deleted 30 days ago or more, one transaction each, and returns how many.
// One that fails stays whole and does not stop the others. Stopped in the middle, it goes on the next time.
func (s *Service) Purge(ctx context.Context) (n int, err error) {
	var due []uuid.UUID
	err = s.read(ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, "SELECT id FROM space WHERE deleted_at <= now() - interval '720 hours' ORDER BY deleted_at, id")
		if err != nil {
			return err
		}
		due, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		return err
	})
	if err != nil {
		return 0, err
	}
	var failed []error
	for _, space := range due {
		var done bool
		err := s.write(ctx, func(tx pgx.Tx) error {
			// The books of years take longer than a request may.
			if _, err := tx.Exec(ctx, "SET LOCAL statement_timeout = 0"); err != nil {
				return err
			}
			return tx.QueryRow(ctx, "SELECT purge_space($1)", space).Scan(&done)
		})
		switch {
		case err != nil:
			// The id alone: a name stays out of the log.
			failed = append(failed, fmt.Errorf("family %s: %w", space, err))
		case done:
			n++
		}
	}
	return n, errors.Join(failed...)
}

// DeleteAccount removes the person of sess, who belongs to no family: keys, sessions, codes and links.
// Their name stays where the history of a family speaks of them. The caller has checked a recent
// verification.
func (s *Service) DeleteAccount(ctx context.Context, sess Session) error {
	return s.write(ctx, func(tx pgx.Tx) error {
		if err := holdSession(ctx, tx, sess); err != nil {
			return err
		}
		var member bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM membership WHERE user_id = $1)", sess.User).Scan(&member); err != nil {
			return err
		}
		if member {
			return ErrHasFamily
		}
		if err := revokeAll(ctx, tx, sess.User); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "DELETE FROM invitation WHERE user_id = $1", sess.User); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, "SELECT forget_person($1)", sess.User)
		return err
	})
}
