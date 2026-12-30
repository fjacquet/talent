// Package loans holds the loan accounts: their terms, their table and the instalments recorded.
package loans

import (
	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
)

// Service writes and reads the loans, always on behalf of someone.
type Service struct {
	db       *base.DB
	accounts *accounts.Service
	entries  *entries.Service
}

// New returns the service on db.
func New(db *base.DB, a *accounts.Service, e *entries.Service) *Service {
	return &Service{db: db, accounts: a, entries: e}
}
