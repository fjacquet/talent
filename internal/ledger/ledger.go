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
	"github.com/fjacquet/talent/internal/ledger/budgets"
	"github.com/fjacquet/talent/internal/ledger/claims"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/loans"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/quotes"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// The services of the domains are embedded under private names of their own, until the façade leaves.
type (
	accountsService = accounts.Service
	namesService    = names.Service
	entriesService  = entries.Service
	claimsService   = claims.Service
	loansService    = loans.Service
	budgetsService  = budgets.Service
)

// Service writes and reads on the talent_app pool, always on behalf of someone.
type Service struct {
	*base.Settings
	*accountsService
	*namesService
	*entriesService
	*claimsService
	*loansService
	*budgetsService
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

	markets MarketState
	indices []Index

	db *base.DB
	// Suggests says that an AI service is set: previews then say how many merchants it could be asked about.
	Suggests bool
}

// New returns the service on the talent_app pool.
func New(db *store.Store, now func() time.Time) *Service {
	set := &base.Settings{}
	books := base.New(db, now, set)
	s := &Service{Settings: set, db: books}
	s.accountsService = accounts.New(books, positions{s})
	var err error
	if s.namesService, err = names.New(books); err != nil {
		panic(err) // the files are part of the program, and a test reads them
	}
	s.entriesService = entries.New(books, budgetLines{s}, occurrences{s})
	s.claimsService = claims.New(books, s.entriesService)
	s.loansService = loans.New(books, s.accountsService, s.entriesService)
	s.budgetsService = budgets.New(books, s.entriesService)
	if s.indices, err = ReadIndices(DefaultIndices); err != nil {
		panic(err) // the same
	}
	return s
}

// positions gives the accounts what the securities know, until those have a package of their own.
type positions struct{ s *Service }

func (p positions) AddValues(ctx context.Context, tx pgx.Tx, list []accounts.Account) error {
	return p.s.AddValues(ctx, tx, list)
}

func (p positions) HoldsPositions(ctx context.Context, tx pgx.Tx, account uuid.UUID) (bool, error) {
	return p.s.HoldsPositions(ctx, tx, account)
}

// budgetLines gives the entries what the budgets count: the budgets are built after the entries, which they
// read, so the entries cannot be given them at construction.
type budgetLines struct{ s *Service }

func (b budgetLines) CountedSplits(ctx context.Context, tx pgx.Tx, budget uuid.UUID, line *uuid.UUID, date terms.Date,
	state string,
) ([]uuid.UUID, error) {
	return b.s.CountedSplitsTx(ctx, tx, budget, line, date, state)
}

// occurrences gives the entries what the series know, until those have a package of their own.
type occurrences struct{ s *Service }

func (o occurrences) DecorateSeries(ctx context.Context, tx pgx.Tx, ops []*entries.Operation) error {
	return o.s.DecorateSeriesTx(ctx, tx, ops)
}
