// Package export writes what one person sees of a space as a ZIP, makes a new family again from such a
// file, and reads the copy that a device keeps to go without network.
package export

import (
	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/budgets"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/loans"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/plan"
	"github.com/fjacquet/talent/internal/ledger/reports"
	"github.com/fjacquet/talent/internal/ledger/securities"
)

// Service exports, restores and copies the books, always on behalf of someone.
type Service struct {
	db         *base.DB
	accounts   *accounts.Service
	names      *names.Service
	entries    *entries.Service
	loans      *loans.Service
	budgets    *budgets.Service
	securities *securities.Service
	reports    *reports.Service
	plan       *plan.Service

	// CopyLimit is the most operations in a copy; 0 means 20 000. Smaller in tests.
	CopyLimit int
}

// New returns the service on db: what an export holds of each domain is read through its service.
func New(db *base.DB, a *accounts.Service, n *names.Service, e *entries.Service, l *loans.Service, b *budgets.Service,
	sec *securities.Service, r *reports.Service, p *plan.Service,
) *Service {
	return &Service{db: db, accounts: a, names: n, entries: e, loans: l, budgets: b, securities: sec, reports: r, plan: p}
}
