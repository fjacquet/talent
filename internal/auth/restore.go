package auth

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"uuid"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Making a family from an export. Only the operator calls these.

// ErrExists: the family, or one of its people, is already on this server.
var ErrExists = errors.New("this family, or one of its people, is already on this server")

var errOtherPeople = errors.New("a first try made this family with other people or other roles: run it again with " +
	"that file, or drop what it left with `talent drop-restoring <that file>`")

// Person is one of the people of a restored family; a former member has no role and only signs old history.
type Person struct {
	ID         uuid.UUID
	Name, Role string
}

// BeginRestore creates the space, marked as being restored, and its people, who have no key.
func (s *Service) BeginRestore(ctx context.Context, space uuid.UUID, name, timezone string, members, former []Person) error {
	name, timezone, err := cleanSpace(name, timezone)
	if err != nil {
		return err
	}
	for i := range members {
		if members[i].Name, err = cleanName(members[i].Name, "name"); err != nil {
			return err
		}
	}
	for i := range former {
		if former[i].Name, err = cleanName(former[i].Name, "name"); err != nil {
			return err
		}
	}
	err = s.write(ctx, func(tx pgx.Tx) error {
		// A try that failed left the family and its people, with nothing in its books: it goes on from there.
		var begun bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM space WHERE id = $1 AND restoring)", space).Scan(&begun); err != nil {
			return err
		}
		if begun {
			return samePeople(ctx, tx, space, members, former)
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
		for _, p := range former {
			if _, err := tx.Exec(ctx, "INSERT INTO app_user (id, name) VALUES ($1, $2)", p.ID, p.Name); err != nil {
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

// samePeople checks that the family a first try made holds these members, with these names and roles,
// and these former people.
func samePeople(ctx context.Context, tx pgx.Tx, space uuid.UUID, members, former []Person) error {
	rows, err := tx.Query(ctx, `SELECT u.id, u.name, m.role FROM membership m JOIN app_user u ON u.id = m.user_id
		WHERE m.space_id = $1`, space)
	if err != nil {
		return err
	}
	there, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Person])
	if err != nil {
		return err
	}
	ids := make([]uuid.UUID, len(former))
	for i, p := range former {
		ids[i] = p.ID
	}
	var gone int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM app_user u WHERE u.id = ANY($1)
		AND NOT EXISTS (SELECT FROM membership m WHERE m.user_id = u.id)`, ids).Scan(&gone); err != nil {
		return err
	}
	if len(there) != len(members) || gone != len(former) ||
		slices.ContainsFunc(members, func(p Person) bool { return !slices.Contains(there, p) }) {
		return errOtherPeople
	}
	return nil
}

// DropRestore removes a family that is still marked as being restored and has nothing in its books,
// with those of people who belong to no other.
func (s *Service) DropRestore(ctx context.Context, space uuid.UUID, people []uuid.UUID) error {
	var found bool
	err := s.write(ctx, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT drop_restoring($1, $2)", space, people).Scan(&found)
	})
	var pg *pgconn.PgError
	switch {
	case errors.As(err, &pg) && pg.Code == "23503":
		return errors.New("its books are written: run `talent import-export` again with the same file")
	case err == nil && !found:
		return errors.New("no family of this export is waiting to be restored")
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
		return "", fmt.Errorf("the books are written; run the command again with the same file: %w", err)
	}
	link, err := s.InviteRecovery(ctx, admin)
	if err != nil {
		return "", fmt.Errorf("the family is restored; for the link, run `talent invite-recovery %s`: %w", admin, err)
	}
	return link, nil
}
