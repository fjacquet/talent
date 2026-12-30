// Package ledger holds the books of a space: accounts, rights, categories and their history.
package ledger

import (
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/quotes"
	"github.com/fjacquet/talent/internal/store"
)

// The services of the domains, under names of their own: each is a type called Service.
type namesService = names.Service

// Service writes and reads on the talent_app pool, always on behalf of someone.
type Service struct {
	*base.Settings
	*namesService
	// CopyLimit is the most operations in a copy; 0 means 20 000. Smaller in tests.
	CopyLimit int
	// Quotes is where the closes of what is held come from; nil asks nothing outside. Log gets what fails
	// in the background, never a symbol.
	Quotes quotes.Source
	Log    *slog.Logger

	quoting atomic.Bool
	asking  sync.WaitGroup
	// choosing holds who has a run of ChooseQuotes; tried, the day a holding was last searched.
	choosing, tried sync.Map

	markets markets
	indices []index

	db *base.DB
	// Suggests says that an AI service is set: previews then say how many merchants it could be asked about.
	Suggests bool
}

// New returns the service on the talent_app pool.
func New(db *store.Store, now func() time.Time) *Service {
	set := &base.Settings{}
	s := &Service{Settings: set, db: base.New(db, now, set)}
	var err error
	if s.namesService, err = names.New(s.db); err != nil {
		panic(err) // the files are part of the program, and a test reads them
	}
	if s.indices, err = readIndices(defaultIndices); err != nil {
		panic(err) // the same
	}
	return s
}
