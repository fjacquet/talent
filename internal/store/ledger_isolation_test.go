package store_test

import (
	"context"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/store"
	"github.com/fjacquet/talent/internal/testdb"
	"github.com/jackc/pgx/v5"
)

// The checks lock and then look again: under a snapshot taken earlier they would see nothing new.
var snapshotLevels = []pgx.TxIsoLevel{pgx.RepeatableRead, pgx.Serializable}

// begin opens a transaction of who at level, as a setting of the instance or of the role might.
// Its snapshot is taken before it returns.
func (l ledger) begin(who store.Who, level pgx.TxIsoLevel) pgx.Tx {
	l.t.Helper()
	tx, err := l.db.App.Pool().BeginTx(l.t.Context(), pgx.TxOptions{IsoLevel: level})
	must(l.t, err)
	l.t.Cleanup(func() { tx.Rollback(l.t.Context()) })
	_, err = tx.Exec(l.t.Context(), "SELECT set_config('app.user_id', $1, true), set_config('app.space_id', $2, true)",
		who.User.String(), who.Space.String())
	must(l.t, err)
	return tx
}

func finish(t *testing.T, tx pgx.Tx, fn func(pgx.Tx) error) error {
	if err := fn(tx); err != nil {
		tx.Rollback(t.Context())
		return err
	}
	return tx.Commit(t.Context())
}

func wantIsolation(t *testing.T, errs ...error) {
	t.Helper()
	for i, err := range errs {
		if err == nil {
			t.Errorf("transaction %d committed", i+1)
			continue
		}
		refused(t, err, "isolation_level")
	}
}

func (l ledger) superCount(sql string, args ...any) (n int) {
	l.t.Helper()
	must(l.t, l.db.Super.QueryRow(l.t.Context(), sql, args...).Scan(&n))
	return n
}

func TestNoThirdSideFromSnapshots(t *testing.T) {
	for _, level := range snapshotLevels {
		t.Run(string(level), func(t *testing.T) {
			l := newLedger(t)
			id := uuid.NewV7()
			must(t, l.add(l.Alice, side(l.Private, "-10.00", id)))
			first, second := l.begin(l.Alice, level), l.begin(l.Alice, level)
			add := func(account uuid.UUID) func(pgx.Tx) error {
				return func(tx pgx.Tx) error { return addOp(tx, side(account, "10.00", id)) }
			}
			errs := []error{finish(t, first, add(l.Joint)), finish(t, second, add(l.Savings))}
			if n := l.superCount("SELECT count(*) FROM talent.split WHERE transfer_id = $1", id); n > 2 {
				t.Errorf("a transfer of %d sides", n)
			}
			wantIsolation(t, errs...)
		})
	}
}

func TestNoHolderlessAccountFromSnapshots(t *testing.T) {
	for _, level := range snapshotLevels {
		t.Run(string(level), func(t *testing.T) {
			l := newLedger(t)
			must(t, l.run(l.Alice, "UPDATE account_access SET level = 4 WHERE account_id = $1 AND user_id = $2", l.Joint, l.Bruno.User))
			first, second := l.begin(l.Alice, level), l.begin(l.Bruno, level)
			leave := func(tx pgx.Tx) error {
				_, err := tx.Exec(t.Context(), "DELETE FROM account_access WHERE account_id = $1 AND user_id = "+curUser, l.Joint)
				return err
			}
			errs := []error{finish(t, first, leave), finish(t, second, leave)}
			if n := l.superCount("SELECT count(*) FROM talent.account_access WHERE account_id = $1 AND level = 4", l.Joint); n == 0 {
				t.Error("an account without a holder")
			}
			wantIsolation(t, errs...)
		})
	}
}

func TestNothingEntersAClosedAccountFromASnapshot(t *testing.T) {
	for _, level := range snapshotLevels {
		t.Run(string(level), func(t *testing.T) {
			l := newLedger(t)
			late := l.begin(l.Alice, level)
			must(t, l.run(l.Alice, "UPDATE account SET closed_at = now() WHERE id = $1", l.Dollars))
			e := simple(l.Dollars, "99.00")
			e.Currency = "USD"
			err := finish(t, late, func(tx pgx.Tx) error { return addOp(tx, e) })
			if got := get[string](l, l.Alice, "SELECT balance_today($1)::text", l.Dollars); got != "0" {
				t.Errorf("a closed account holding %s", got)
			}
			wantIsolation(t, err)
		})
	}
}

// Every function that checks after a lock refuses, not only those of the attacks above.
func TestOtherChecksNeedReadCommitted(t *testing.T) {
	l := newLedger(t)
	for name, sql := range map[string]string{
		"delete_category": "SELECT delete_category('" + l.Food.String() + "', NULL)",
		"check_category": "INSERT INTO category (space_id, id, name, sense, parent_id) VALUES (" + curSpace +
			", uuidv7(), 'c', 'expense', '" + l.Food.String() + "')",
		"share_payees": "INSERT INTO account_access (space_id, account_id, user_id, level) VALUES (" + curSpace +
			", '" + l.Private.String() + "', '" + l.Bruno.User.String() + "', 2)",
	} {
		t.Run(name, func(t *testing.T) {
			wantIsolation(t, finish(t, l.begin(l.Alice, pgx.RepeatableRead), func(tx pgx.Tx) error {
				_, err := tx.Exec(t.Context(), sql)
				return err
			}))
		})
	}
}

// The server does not depend on the default of the instance. A read takes one snapshot, so that its
// statements agree; a write reads what the others committed, which the checks require.
func TestStoreSetsIsolation(t *testing.T) {
	s := open(t, testdb.New(t).AppURL+"?default_transaction_isolation=serializable")
	for name, c := range map[string]struct {
		run  func(context.Context, store.Who, func(pgx.Tx) error) error
		want string
	}{"Read": {s.Read, "repeatable read"}, "Write": {s.Write, "read committed"}} {
		var level string
		must(t, c.run(t.Context(), store.Who{}, func(tx pgx.Tx) error {
			return tx.QueryRow(t.Context(), "SHOW transaction_isolation").Scan(&level)
		}))
		if level != c.want {
			t.Errorf("%s runs %s", name, level)
		}
	}
}
