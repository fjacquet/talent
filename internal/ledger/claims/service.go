// Package claims holds what is expected back of expenses, and the money entries that paid it.
package claims

import (
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
)

// Service follows what is expected back of expenses.
type Service struct {
	db      *base.DB
	entries *entries.Service
}

// New returns the claims of the books db, whose operations e reads and writes.
func New(db *base.DB, e *entries.Service) *Service { return &Service{db: db, entries: e} }
