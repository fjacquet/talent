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

// Level 3 is deployed: level 4 has to take a database that holds categories.
func TestMigrationFrom3(t *testing.T) {
	ctx := context.Background()
	owner := testdb.Empty(t)
	cfg, err := pgx.ParseConfig(owner)
	must(t, err)
	db := stdlib.OpenDB(*cfg)
	defer db.Close()
	provider, err := goose.NewProvider(goose.DialectPostgres, db, migrations.FS, goose.WithTableName("public.goose_db_version"))
	must(t, err)
	_, err = provider.UpTo(ctx, 3)
	must(t, err)

	// Row-level security binds the owner: the rows are entered and read as the superuser.
	u, err := url.Parse(owner)
	must(t, err)
	password, _ := u.User.Password()
	u.User = url.UserPassword("postgres", password)
	super, err := pgx.Connect(ctx, u.String())
	must(t, err)
	defer super.Close(ctx)
	exec(t, super, `INSERT INTO talent.space (id, name, timezone) VALUES (uuidv7(), 'Home', 'Europe/Zurich');
		INSERT INTO talent.category (space_id, id, name, sense) SELECT id, uuidv7(), n, 'expense' FROM talent.space, unnest(ARRAY['a', 'b']) n`)

	must(t, store.Migrate(ctx, owner))
	var n int
	must(t, super.QueryRow(ctx, "SELECT count(*) FROM talent.category WHERE icon = 'tag' AND color = 'slate'").Scan(&n))
	if n != 2 {
		t.Fatalf("%d categories with the defaults, want 2", n)
	}
}
