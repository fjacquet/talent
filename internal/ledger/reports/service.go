// Package reports holds what is read off the books: spending and net worth, saved reports, the year and the
// change since a month.
package reports

import (
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/securities"
	"github.com/fjacquet/talent/internal/rates"
)

// Service reads the reports and writes the saved ones, always on behalf of someone.
type Service struct {
	db      *base.DB
	entries *entries.Service
	sec     *securities.Service
	// Rates are those of the reference rates; nil asks for none.
	Rates *rates.Source
}

// New returns the service on db; e selects and sums the operations, sec values the positions.
func New(db *base.DB, e *entries.Service, sec *securities.Service) *Service {
	return &Service{db: db, entries: e, sec: sec}
}
