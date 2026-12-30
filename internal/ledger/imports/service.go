// Package imports reads the files of banks and brokers, and the history of another application, into a preview
// that one person answers, writes it in one action and takes it back; and keeps the rules of filing.
package imports

import (
	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/plan"
	"github.com/fjacquet/talent/internal/ledger/securities"
)

// Service reads files into the books, always on behalf of someone.
type Service struct {
	db         *base.DB
	accounts   *accounts.Service
	names      *names.Service
	entries    *entries.Service
	securities *securities.Service
	plan       *plan.Service

	// Suggests says that an AI service is set: previews then say how many merchants it could be asked about.
	Suggests bool
}

// New returns the service on db: an import opens accounts through a, names through n, writes operations
// through e and movements through sec, and p says which action is next to undo.
func New(db *base.DB, a *accounts.Service, n *names.Service, e *entries.Service, sec *securities.Service,
	p *plan.Service,
) *Service {
	return &Service{db: db, accounts: a, names: n, entries: e, securities: sec, plan: p}
}
