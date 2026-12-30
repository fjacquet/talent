// Package ledger holds the books of a space: accounts, rights, categories and their history.
package ledger

import (
	"context"
	"io"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/auth"
	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/budgets"
	"github.com/fjacquet/talent/internal/ledger/claims"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/export"
	"github.com/fjacquet/talent/internal/ledger/imports"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/loans"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/plan"
	"github.com/fjacquet/talent/internal/ledger/reports"
	"github.com/fjacquet/talent/internal/ledger/securities"
	"github.com/fjacquet/talent/internal/ledger/tax"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// The services of the domains are embedded under private names of their own, until the façade leaves.
type (
	accountsService   = accounts.Service
	namesService      = names.Service
	entriesService    = entries.Service
	claimsService     = claims.Service
	loansService      = loans.Service
	budgetsService    = budgets.Service
	securitiesService = securities.Service
	reportsService    = reports.Service
	planService       = plan.Service
	taxService        = tax.Service
	importsService    = imports.Service
	exportService     = export.Service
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
	*securitiesService
	*reportsService
	*planService
	*taxService
	*importsService
	*exportService
	db *base.DB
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
	if s.securitiesService, err = securities.New(books, s.accountsService, s.namesService, s.entriesService); err != nil {
		panic(err) // the same
	}
	s.reportsService = reports.New(books, s.entriesService, s.securitiesService)
	s.planService = plan.New(books, s.namesService, s.entriesService, s.budgetsService)
	s.taxService = tax.New(books, s.namesService, s.entriesService, s.claimsService, s.loansService, s.securitiesService, s.reportsService)
	s.importsService = imports.New(books, s.accountsService, s.namesService, s.entriesService, s.securitiesService, s.planService)
	s.exportService = export.New(books, s.accountsService, s.namesService, s.entriesService, s.loansService, s.budgetsService,
		s.securitiesService, s.reportsService, s.planService)
	return s
}

// ImportExport makes a new family from the export in r, and returns the link by which the person of
// the export, its administrator, gets their keys. The other members have a name and no key.
func ImportExport(ctx context.Context, signer *auth.Service, book *Service, r io.ReaderAt, size int64) (link string, err error) {
	return export.ImportExport(ctx, signer, book.exportService, r, size)
}

// positions gives the accounts what the securities know. It reads the service late: securities are built on
// the accounts, so the accounts cannot have them when they are built.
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

// occurrences gives the entries what the series know: the series are built after the entries, which they
// write through, so the entries cannot be given them at construction.
type occurrences struct{ s *Service }

func (o occurrences) DecorateSeries(ctx context.Context, tx pgx.Tx, ops []*entries.Operation) error {
	return o.s.DecorateSeriesTx(ctx, tx, ops)
}
