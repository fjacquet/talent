// Package budgets holds what is planned over what is entered: budgets and their periods, savings goals,
// provisions and running totals.
package budgets

import (
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
)

// Service writes and reads budgets and goals, always on behalf of someone.
type Service struct {
	db      *base.DB
	entries *entries.Service
}

// New returns the service on db; e selects what a running total adds up.
func New(db *base.DB, e *entries.Service) *Service {
	return &Service{db: db, entries: e}
}
