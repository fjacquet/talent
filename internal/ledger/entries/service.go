// Package entries holds what is written in the accounts: operations, transfers, statuses, lists, bank
// links, statements and projects, and what every undo shares.
package entries

import (
	"context"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/jackc/pgx/v5"
)

// BudgetLines finds the splits that a line of a budget counts.
type BudgetLines interface {
	CountedSplits(ctx context.Context, tx pgx.Tx, budget uuid.UUID, line *uuid.UUID, date terms.Date, state string) ([]uuid.UUID, error)
}

// Occurrences says which occurrence of a series each operation is, and whether it was set apart.
type Occurrences interface {
	DecorateSeries(ctx context.Context, tx pgx.Tx, ops []*Operation) error
}

// Service writes and reads the entries of the accounts, always on behalf of someone.
type Service struct {
	db          *base.DB
	accounts    *accounts.Service
	names       *names.Service
	budgets     BudgetLines
	occurrences Occurrences
}

// New returns the service on db. It panics without b or o: a list would not keep to the line of a budget,
// or an operation would not show its series.
func New(db *base.DB, a *accounts.Service, n *names.Service, b BudgetLines, o Occurrences) *Service {
	if b == nil || o == nil {
		panic("entries: New without BudgetLines or Occurrences")
	}
	return &Service{db: db, accounts: a, names: n, budgets: b, occurrences: o}
}
