// Package accounts holds the accounts of a space: who has which right on them, the members, opening,
// closing and IBAN.
package accounts

import (
	"context"
	"errors"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/jackc/pgx/v5"
)

// Positions is what an account of securities needs to know of what it holds.
type Positions interface {
	AddValues(ctx context.Context, tx pgx.Tx, list []Account) error
	HoldsPositions(ctx context.Context, tx pgx.Tx, account uuid.UUID) (bool, error)
}

// Service writes and reads the accounts, always on behalf of someone.
type Service struct {
	db        *base.DB
	positions Positions
}

// New returns the service on db. UsePositions must follow.
func New(db *base.DB) *Service {
	return &Service{db: db}
}

// UsePositions says who knows what the accounts of securities hold.
func (s *Service) UsePositions(p Positions) {
	s.positions = p
}

// A list without the values, or a closing that does not ask for securities, would be wrong.
func (s *Service) needPositions() error {
	if s.positions == nil {
		return errors.New("accounts: UsePositions was not called")
	}
	return nil
}
