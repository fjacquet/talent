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
	"github.com/fjacquet/talent/internal/ledger/learnt"
	"github.com/fjacquet/talent/internal/ledger/loans"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/plan"
	"github.com/fjacquet/talent/internal/ledger/reconcile"
	"github.com/fjacquet/talent/internal/ledger/reports"
	"github.com/fjacquet/talent/internal/ledger/securities"
	"github.com/fjacquet/talent/internal/ledger/tax"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// Service is the services of the domains on one database, one field each, and what crosses them.
type Service struct {
	Accounts   *accounts.Service
	Names      *names.Service
	Entries    *entries.Service
	Claims     *claims.Service
	Loans      *loans.Service
	Securities *securities.Service
	Budgets    *budgets.Service
	Plan       *plan.Service
	Reports    *reports.Service
	Imports    *imports.Service
	Reconcile  *reconcile.Service
	Tax        *tax.Service
	Export     *export.Service
	Learnt     *learnt.Service

	settings *base.Settings
	db       *base.DB
}

// SkipAccessChecks says whether the checks of rights in Go are off. Tests only.
func (s *Service) SkipAccessChecks() bool { return s.settings.SkipAccessChecks }

// SetSkipAccessChecks leaves privacy to PostgreSQL alone, in every domain. Tests only.
func (s *Service) SetSkipAccessChecks(skip bool) { s.settings.SkipAccessChecks = skip }

// New returns the service on the talent_app pool.
func New(db *store.Store, now func() time.Time) *Service {
	set := &base.Settings{}
	books := base.New(db, now, set)
	s := &Service{settings: set, db: books}
	s.Accounts = accounts.New(books, positions{s})
	var err error
	if s.Names, err = names.New(books); err != nil {
		panic(err) // the files are part of the program, and a test reads them
	}
	s.Entries = entries.New(books, budgetLines{s}, occurrences{s})
	s.Learnt = learnt.New(books, s.Entries)
	s.Claims = claims.New(books, s.Entries)
	s.Loans = loans.New(books, s.Accounts, s.Entries)
	s.Budgets = budgets.New(books, s.Entries)
	if s.Securities, err = securities.New(books, s.Accounts, s.Names, s.Entries); err != nil {
		panic(err) // the same
	}
	s.Reports = reports.New(books, s.Accounts, s.Entries, s.Securities)
	s.Plan = plan.New(books, s.Names, s.Entries, s.Budgets)
	s.Reconcile = reconcile.New(books, s.Entries, s.Securities)
	s.Tax = tax.New(books, s.Names, s.Entries, s.Claims, s.Loans, s.Securities, s.Reports, s.Reconcile)
	s.Imports = imports.New(books, s.Accounts, s.Names, s.Entries, s.Securities, s.Plan)
	s.Export = export.New(books, s.Accounts, s.Names, s.Entries, s.Loans, s.Budgets,
		s.Securities, s.Reports, s.Plan)
	return s
}

// ImportExport makes a new family from the export in r, and returns the link by which the person of
// the export, its administrator, gets their keys. The other members have a name and no key.
func ImportExport(ctx context.Context, signer *auth.Service, book *Service, r io.ReaderAt, size int64) (link string, err error) {
	return export.ImportExport(ctx, signer, book.Export, r, size)
}

// positions gives the accounts what the securities know. It reads the service late: securities are built on
// the accounts, so the accounts cannot have them when they are built.
type positions struct{ s *Service }

func (p positions) AddValues(ctx context.Context, tx pgx.Tx, list []accounts.Account) error {
	return p.s.Securities.AddValues(ctx, tx, list)
}

func (p positions) HoldsPositions(ctx context.Context, tx pgx.Tx, account uuid.UUID) (bool, error) {
	return p.s.Securities.HoldsPositions(ctx, tx, account)
}

// budgetLines gives the entries what the budgets count: the budgets are built after the entries, which they
// read, so the entries cannot be given them at construction.
type budgetLines struct{ s *Service }

func (b budgetLines) CountedSplits(ctx context.Context, tx pgx.Tx, budget uuid.UUID, line *uuid.UUID, date terms.Date,
	state string,
) ([]uuid.UUID, error) {
	return b.s.Budgets.CountedSplitsTx(ctx, tx, budget, line, date, state)
}

// occurrences gives the entries what the series know: the series are built after the entries, which they
// write through, so the entries cannot be given them at construction.
type occurrences struct{ s *Service }

func (o occurrences) DecorateSeries(ctx context.Context, tx pgx.Tx, ops []*entries.Operation) error {
	return o.s.Plan.DecorateSeriesTx(ctx, tx, ops)
}
