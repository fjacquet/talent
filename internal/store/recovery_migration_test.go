package store_test

import (
	"context"
	"net/url"
	"testing"

	"github.com/fjacquet/talent/internal/store"
	"github.com/fjacquet/talent/internal/testdb"
	"github.com/fjacquet/talent/migrations"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

// Level 21 is deployed: level 22 has to take a database that holds a family, and write in its history.
func TestMigrationFrom21(t *testing.T) {
	ctx := context.Background()
	owner := testdb.Empty(t)
	cfg, err := pgx.ParseConfig(owner)
	must(t, err)
	db := stdlib.OpenDB(*cfg)
	defer db.Close()
	provider, err := goose.NewProvider(goose.DialectPostgres, db, migrations.FS, goose.WithTableName("public.goose_db_version"))
	must(t, err)
	_, err = provider.UpTo(ctx, 21)
	must(t, err)

	u, err := url.Parse(owner)
	must(t, err)
	password, _ := u.User.Password()
	u.User = url.UserPassword("postgres", password)
	super, err := pgx.Connect(ctx, u.String())
	must(t, err)
	defer super.Close(ctx)
	exec(t, super, `INSERT INTO talent.space (id, name, timezone) VALUES ('0190c000-0000-7000-8000-000000000001', 'Home', 'Europe/Zurich');
		INSERT INTO talent.app_user (id, name) VALUES ('0190c000-0000-7000-8000-000000000002', 'A');
		INSERT INTO talent.membership (space_id, user_id, role)
		VALUES ('0190c000-0000-7000-8000-000000000001', '0190c000-0000-7000-8000-000000000002', 'admin')`)

	must(t, store.Migrate(ctx, owner))
	exec(t, super, "SELECT talent.trace_recovery('0190c000-0000-7000-8000-000000000002')")
	var n int
	must(t, super.QueryRow(ctx, `SELECT count(*) FROM talent.change_log c JOIN talent.space s ON s.id = c.space_id AND s.last_seq = c.seq
		WHERE c.object = 'recovery'`).Scan(&n))
	if n != 1 {
		t.Fatalf("%d lines, want 1", n)
	}
}
