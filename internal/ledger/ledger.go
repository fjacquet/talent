// Package ledger holds the books of a space: accounts, rights, categories and their history.
package ledger

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/quotes"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// The services of the domains are embedded under private names of their own, until the façade leaves.
type accountsService = accounts.Service

// Service writes and reads on the talent_app pool, always on behalf of someone.
type Service struct {
	*base.Settings
	*accountsService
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

	db        *base.DB
	starting  []startingCategory
	merchants []merchant
	// Suggests says that an AI service is set: previews then say how many merchants it could be asked about.
	Suggests bool
}

// New returns the service on the talent_app pool.
func New(db *store.Store, now func() time.Time) *Service {
	set := &base.Settings{}
	books := base.New(db, now, set)
	s := &Service{Settings: set, db: books, accountsService: accounts.New(books)}
	s.UsePositions(positions{s})
	if err := s.UseCategories(defaultCategories); err != nil {
		panic(err) // the file is part of the program, and a test reads it
	}
	if err := s.UseMerchants(defaultMerchants); err != nil {
		panic(err) // the same
	}
	var err error
	if s.indices, err = readIndices(defaultIndices); err != nil {
		panic(err) // the same
	}
	return s
}

// positions gives the accounts what the securities know, until those have a package of their own.
type positions struct{ s *Service }

func (p positions) AddValues(ctx context.Context, tx pgx.Tx, list []accounts.Account) error {
	return p.s.addValues(ctx, tx, list)
}

func (p positions) HoldsPositions(ctx context.Context, tx pgx.Tx, account uuid.UUID) (bool, error) {
	return p.s.holdsPositions(ctx, tx, account)
}
