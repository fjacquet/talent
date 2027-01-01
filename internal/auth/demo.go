package auth

import (
	"context"
	"errors"
	"uuid"

	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// The demonstration family. Its ids are fixed, so that a demonstration never opens the session of a
// person who registered on the same server.
var (
	demoSpace = uuid.MustParse("01900000-0000-7000-8000-000000000001")
	demoCast  = []DemoPerson{
		{uuid.MustParse("01900000-0000-7000-8000-000000000011"), "Alix", roleAdmin},
		{uuid.MustParse("01900000-0000-7000-8000-000000000012"), "Sacha", roleMember},
	}
)

// DemoPerson is someone anybody may enter as while Service.Demo is set.
type DemoPerson struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
	Role string    `json:"role"`
}

// DemoPeople is empty unless this server is a demonstration.
func (s *Service) DemoPeople() []DemoPerson {
	if !s.Demo {
		return []DemoPerson{}
	}
	return demoCast
}

// Visitor reports someone who came in by the demonstration of a server that others reach too: a stranger,
// who changes the books of the fictitious family and nothing else.
func (s *Service) Visitor(user uuid.UUID) bool { return s.isDemo(user) && !s.Local() }

// ExpireDemo ends the demonstration family: AddDemoFamily then erases it and makes it again.
func (s *Service) ExpireDemo(ctx context.Context) error {
	return s.write(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "SELECT expire_demo()")
		return err
	})
}

func (s *Service) isDemo(user uuid.UUID) bool {
	for _, p := range s.DemoPeople() {
		if p.ID == user {
			return true
		}
	}
	return false
}

// AddDemoFamily creates the people and the space of the demonstration, unless they are there, and
// names each of them in the order of DemoPeople. One that somebody deleted comes back whole: restored
// while its 30 days last, made again once it is erased.
func (s *Service) AddDemoFamily(ctx context.Context) (family []store.Who, err error) {
	if _, err := s.Purge(ctx); err != nil {
		return nil, err
	}
	if err := s.RestoreSpace(ctx, demoSpace); err != nil && !errors.Is(err, ErrNotRestorable) {
		return nil, err
	}
	err = s.write(ctx, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "INSERT INTO space (id, name, timezone) VALUES ($1, 'Famille Exemple', 'Europe/Zurich') ON CONFLICT DO NOTHING", demoSpace)
		if err != nil {
			return err
		}
		for _, p := range s.DemoPeople() {
			if _, err := tx.Exec(ctx, "INSERT INTO app_user (id, name) VALUES ($1, $2) ON CONFLICT DO NOTHING", p.ID, p.Name); err != nil {
				return err
			}
			if _, err := addMember(ctx, tx, demoSpace, p.ID, p.Role); err != nil {
				return err
			}
			family = append(family, store.Who{User: p.ID, Space: demoSpace})
		}
		return nil
	})
	return family, err
}

// OpenDemo opens a session as one of DemoPeople, with no key. Anyone else does not exist here.
func (s *Service) OpenDemo(ctx context.Context, user uuid.UUID, userAgent string) (session string, err error) {
	if !s.isDemo(user) {
		return "", ErrNotFound
	}
	err = s.write(ctx, func(tx pgx.Tx) error {
		// Gone with an erased family, until the next start makes them again.
		var there bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM app_user WHERE id = $1)", user).Scan(&there); err != nil {
			return err
		}
		if !there {
			return ErrNotFound
		}
		session, err = s.createSession(ctx, tx, user, userAgent, false, nil)
		return err
	})
	return session, err
}
