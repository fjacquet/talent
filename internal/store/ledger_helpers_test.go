package store_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/store"
	"github.com/fjacquet/talent/internal/testdb"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type ledger struct {
	t  *testing.T
	db *testdb.DB
	testdb.Family
}

func newLedger(t *testing.T) ledger {
	t.Helper()
	db := testdb.New(t)
	return ledger{t, db, testdb.Seed(t, db)}
}

// line is a category line, unless it names a transfer or says it adjusts.
type line struct {
	Amount             string
	Category, Transfer uuid.UUID
	Adjustment         bool
}

// entry is an operation; by default posted on 2026-02-01, in CHF.
type entry struct {
	ID, Account, Payee                        uuid.UUID
	Currency, Amount, Operated, Booked, State string
	Lines                                     []line
}

func opt(id uuid.UUID) any {
	if id == uuid.Nil() {
		return nil
	}
	return id
}

const (
	curSpace = "current_setting('app.space_id')::uuid"
	curUser  = "current_setting('app.user_id')::uuid"
)

func addOp(tx pgx.Tx, e entry) error {
	if e.Currency == "" {
		e.Currency = "CHF"
	}
	if e.State == "" {
		e.State = "posted"
	}
	if e.Operated == "" && e.Booked == "" {
		e.Operated = "2026-02-01"
	}
	_, err := tx.Exec(context.Background(), `INSERT INTO operation
		(space_id, id, account_id, currency, amount, operated_on, booked_on, state, payee_id, created_by)
		VALUES (`+curSpace+`, $1, $2, $3, $4::text::numeric, nullif($5, '')::date, nullif($6, '')::date, $7, $8, `+curUser+`)`,
		e.ID, e.Account, e.Currency, e.Amount, e.Operated, e.Booked, e.State, opt(e.Payee))
	if err != nil {
		return err
	}
	for i, l := range e.Lines {
		if err := addLine(tx, e, i, l); err != nil {
			return err
		}
	}
	return nil
}

func addLine(tx pgx.Tx, e entry, position int, l line) error {
	kind := "category"
	switch {
	case l.Transfer != uuid.Nil():
		kind = "transfer"
	case l.Adjustment:
		kind = "adjustment"
	}
	if e.Currency == "" {
		e.Currency = "CHF"
	}
	_, err := tx.Exec(context.Background(), `INSERT INTO split
		(space_id, id, operation_id, account_id, currency, amount, kind, category_id, transfer_id, position)
		VALUES (`+curSpace+`, $1, $2, $3, $4, $5::text::numeric, $6, $7, $8, $9)`,
		uuid.NewV7(), e.ID, e.Account, e.Currency, l.Amount, kind, opt(l.Category), opt(l.Transfer), position)
	return err
}

// simple is an operation in CHF with one uncategorised line.
func simple(account uuid.UUID, amount string) entry {
	return entry{ID: uuid.NewV7(), Account: account, Amount: amount, Lines: []line{{Amount: amount}}}
}

// side is one side of a transfer, in CHF.
func side(account uuid.UUID, amount string, transfer uuid.UUID) entry {
	return entry{ID: uuid.NewV7(), Account: account, Amount: amount, Lines: []line{{Amount: amount, Transfer: transfer}}}
}

func (l ledger) write(who store.Who, fn func(pgx.Tx) error) error {
	return l.db.App.Write(context.Background(), who, fn)
}

func (l ledger) add(who store.Who, entries ...entry) error {
	return l.write(who, func(tx pgx.Tx) error {
		for _, e := range entries {
			if err := addOp(tx, e); err != nil {
				return err
			}
		}
		return nil
	})
}

func (l ledger) run(who store.Who, sql string, args ...any) error {
	return l.write(who, func(tx pgx.Tx) error {
		_, err := tx.Exec(context.Background(), sql, args...)
		return err
	})
}

// affected is run for a statement that row-level security may leave without any row.
func (l ledger) affected(who store.Who, sql string, args ...any) (n int64) {
	l.t.Helper()
	must(l.t, l.write(who, func(tx pgx.Tx) error {
		tag, err := tx.Exec(context.Background(), sql, args...)
		n = tag.RowsAffected()
		return err
	}))
	return n
}

// get reads one value as who.
func get[T any](l ledger, who store.Who, sql string, args ...any) (v T) {
	l.t.Helper()
	must(l.t, l.db.App.Read(context.Background(), who, func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), sql, args...).Scan(&v)
	}))
	return v
}

func pgError(t *testing.T, err error) *pgconn.PgError {
	t.Helper()
	var e *pgconn.PgError
	if !errors.As(err, &e) {
		t.Fatalf("err = %v, want a PostgreSQL error", err)
	}
	return e
}

// refused checks the stable message of a refusal.
func refused(t *testing.T, err error, message string) {
	t.Helper()
	if e := pgError(t, err); e.Message != message {
		t.Fatalf("refusal = %q (%s), want %q", e.Message, e.Code, message)
	}
}

// code checks the SQLSTATE of a refusal that PostgreSQL words itself: 42501 for a missing right,
// 23503 for a foreign key, 23505 for a duplicate, 23514 for a check.
func code(t *testing.T, err error, want string) {
	t.Helper()
	if e := pgError(t, err); e.Code != want {
		t.Fatalf("code = %s %q, want %s", e.Code, e.Message, want)
	}
}

// together runs both writes, each committing only once the two have made their changes.
func (l ledger) together(who store.Who, a, b func(pgx.Tx) error) (errs [2]error) {
	var ready, done sync.WaitGroup
	ready.Add(2)
	for i, fn := range []func(pgx.Tx) error{a, b} {
		done.Go(func() {
			errs[i] = l.write(who, func(tx pgx.Tx) error {
				err := fn(tx)
				ready.Done()
				ready.Wait()
				return err
			})
		})
	}
	done.Wait()
	return errs
}
