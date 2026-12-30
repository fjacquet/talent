// Package ledgertest holds what the external tests of the ledger share, one file per domain.
package ledgertest

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/fjacquet/talent/internal/testdb"
	"github.com/jackc/pgx/v5"
)

// ctx is the context of the helpers; each package of tests has its own.
var ctx = context.Background()

type Book struct {
	T  *testing.T
	DB *testdb.DB
	*ledger.Service
	testdb.Family
}

func New(t *testing.T) Book {
	db := testdb.New(t)
	return Book{t, db, ledger.New(db.App, time.Now), testdb.Seed(t, db)}
}

func (b Book) Must(err error) {
	b.T.Helper()
	if err != nil {
		b.T.Fatal(err)
	}
}

func (b Book) Exec(who store.Who, sql string, args ...any) {
	b.T.Helper()
	b.Must(b.DB.App.Write(ctx, who, func(tx pgx.Tx) error { _, err := tx.Exec(ctx, sql, args...); return err }))
}

// Code checks a refusal of the service.
func Code(t *testing.T, err error, want string) {
	t.Helper()
	var rule *terms.ErrRule
	var conflict *terms.ErrConflict
	got := ""
	switch {
	case errors.As(err, &rule):
		got = rule.Code
	case errors.As(err, &conflict):
		got = conflict.Code
	case err != nil:
		got = err.Error()
	}
	if got != want {
		t.Fatalf("refusal = %q, want %q", got, want)
	}
}

func Amount(currency, a string) money.Money {
	m, err := money.Parse(a, currency)
	if err != nil {
		panic(err)
	}
	return m
}

func Date(d string) *terms.Date { x := terms.Date(d); return &x }

func (b Book) At(instant string) Book {
	now, err := time.Parse(time.RFC3339, instant)
	b.Must(err)
	b.Service = ledger.New(b.DB.App, func() time.Time { return now })
	return b
}
