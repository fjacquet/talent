package auth

import (
	"context"
	"errors"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Making a family from an export. Only the operator calls these.

// ErrExists: the family, or one of its people, is already on this server.
var ErrExists = errors.New("this family, or one of its people, is already on this server")

// Person is one of the people of a restored family. One who is not a member only signs old history.
type Person struct {
	ID         uuid.UUID
	Name, Role string
}

// BeginRestore creates the space, marked as being restored, and its people, who have no key.
func (s *Service) BeginRestore(ctx context.Context, space uuid.UUID, name, timezone string, members []Person, former []uuid.UUID) error {
	name, timezone, err := cleanSpace(name, timezone)
	if err != nil {
		return err
	}
	for i := range members {
		if members[i].Name, err = cleanName(members[i].Name, "name"); err != nil {
			return err
		}
	}
	err = s.write(ctx, func(tx pgx.Tx) error {
		// A try that failed left the family and its people, with nothing in its books: it goes on from there.
		var begun bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM space WHERE id = $1 AND restoring)", space).Scan(&begun); err != nil || begun {
			return err
		}
		if _, err := tx.Exec(ctx, "INSERT INTO space (id, name, timezone) VALUES ($1, $2, $3)", space, name, timezone); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "UPDATE space SET restoring = true WHERE id = $1", space); err != nil {
			return err
		}
		for _, p := range members {
			if _, err := tx.Exec(ctx, "INSERT INTO app_user (id, name) VALUES ($1, $2)", p.ID, p.Name); err != nil {
				return err
			}
			if _, err := addMember(ctx, tx, space, p.ID, p.Role); err != nil {
				return err
			}
		}
		for _, id := range former {
			if _, err := tx.Exec(ctx, "INSERT INTO app_user (id, name) VALUES ($1, '—')", id); err != nil {
				return err
			}
		}
		return nil
	})
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return ErrExists
	}
	return err
}

// EndRestore closes the space to restoring and returns the link by which admin gets their keys.
func (s *Service) EndRestore(ctx context.Context, space, admin uuid.UUID, lastSeq int64) (string, error) {
	err := s.write(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "UPDATE space SET restoring = false, last_seq = $2 WHERE id = $1", space, lastSeq)
		return err
	})
	if err != nil {
		return "", err
	}
	return s.InviteRecovery(ctx, admin)
}
