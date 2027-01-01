// Package tax holds the tax file of a year and what was paid into the pillar 3a.
package tax

import (
	"github.com/fjacquet/talent/internal/ledger/claims"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/loans"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/reconcile"
	"github.com/fjacquet/talent/internal/ledger/reports"
	"github.com/fjacquet/talent/internal/ledger/securities"
)

// Service reads the tax file and the contributions, always on behalf of someone.
type Service struct {
	db      *base.DB
	names   *names.Service
	entries *entries.Service
	claims  *claims.Service
	loans   *loans.Service
	sec     *securities.Service
	reports *reports.Service
	// reconcile says which transfers are still to tie.
	reconcile *reconcile.Service
}

// New returns the service on db; the domains give what the file of a year reads of each.
func New(db *base.DB, n *names.Service, e *entries.Service, c *claims.Service, l *loans.Service, sec *securities.Service,
	r *reports.Service, rec *reconcile.Service,
) *Service {
	return &Service{db: db, names: n, entries: e, claims: c, loans: l, sec: sec, reports: r, reconcile: rec}
}
