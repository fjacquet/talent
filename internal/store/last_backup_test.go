package store_test

import (
	"context"
	"testing"

	"github.com/fjacquet/talent/internal/store"
	"github.com/fjacquet/talent/internal/testdb"
	"github.com/jackc/pgx/v5"
)

// The backup script writes the time, and only it; sign-in reads it.
func TestOnlyTheBackupRecordsABackup(t *testing.T) {
	db := testdb.New(t)
	ctx := t.Context()
	recorded := func() (n int) {
		t.Helper()
		must(t, db.Auth.Read(ctx, store.Who{}, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, "SELECT count(*) FROM last_backup WHERE at > now() - interval '1 minute'").Scan(&n)
		}))
		return n
	}
	for _, s := range []interface {
		Write(context.Context, store.Who, func(pgx.Tx) error) error
	}{db.App, db.Auth} {
		for _, sql := range []string{"SELECT talent.record_backup()", "INSERT INTO talent.last_backup (at) VALUES (now())"} {
			code(t, s.Write(ctx, store.Who{}, func(tx pgx.Tx) error {
				_, err := tx.Exec(ctx, sql)
				return err
			}), "42501")
		}
	}
	code(t, db.App.Read(ctx, store.Who{}, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "SELECT at FROM talent.last_backup")
		return err
	}), "42501")
	if recorded() != 0 {
		t.Fatal("a backup is recorded before any was made")
	}
	exec(t, db.Super, "SET ROLE talent_backup")
	exec(t, db.Super, "SELECT talent.record_backup()")
	exec(t, db.Super, "RESET ROLE")
	exec(t, db.Super, "UPDATE talent.last_backup SET at = now() - interval '1 day'")
	exec(t, db.Super, "SET ROLE talent_backup; SELECT talent.record_backup(); RESET ROLE")
	if recorded() != 1 {
		t.Fatal("the second backup did not move the one row")
	}
}
