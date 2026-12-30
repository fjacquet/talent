// Package plan holds what is to come: repeating operations and their undo, the forecast, the payments that
// come back, what is left to spend and the average month.
package plan

import (
	"github.com/fjacquet/talent/internal/ledger/budgets"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/names"
)

// Service writes the series and reads what is to come, always on behalf of someone.
type Service struct {
	db      *base.DB
	names   *names.Service
	entries *entries.Service
	budgets *budgets.Service
}

// New returns the service on db: series write through e, n says which categories are fixed and b reads the
// goals.
func New(db *base.DB, n *names.Service, e *entries.Service, b *budgets.Service) *Service {
	return &Service{db: db, names: n, entries: e, budgets: b}
}
