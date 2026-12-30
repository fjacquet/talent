// Package accounts holds the accounts of a space: who has which right on them, the members, opening,
// closing and IBAN.
package accounts

import (
	"context"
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

// New returns the service on db. It panics without p: a list without the values, or a closing that
// does not ask for securities, would be wrong.
func New(db *base.DB, p Positions) *Service {
	if p == nil {
		panic("accounts: New without Positions")
	}
	return &Service{db: db, positions: p}
}
