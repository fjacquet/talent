// Package learnt settles, together, the names that a person files otherwise than the list of the family says.
package learnt

import (
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
)

// Service reads what is to settle, and settles it.
type Service struct {
	db      *base.DB
	entries *entries.Service
}

// New returns the service.
func New(db *base.DB, e *entries.Service) *Service { return &Service{db, e} }
