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

// Level 5 is deployed: level 6 has to take a database that holds accounts and operations.
func TestMigrationFrom5(t *testing.T) {
	ctx := context.Background()
	owner := testdb.Empty(t)
	cfg, err := pgx.ParseConfig(owner)
	must(t, err)
	db := stdlib.OpenDB(*cfg)
	defer db.Close()
	provider, err := goose.NewProvider(goose.DialectPostgres, db, migrations.FS, goose.WithTableName("public.goose_db_version"))
	must(t, err)
	_, err = provider.UpTo(ctx, 5)
	must(t, err)

	u, err := url.Parse(owner)
	must(t, err)
	password, _ := u.User.Password()
	u.User = url.UserPassword("postgres", password)
	super, err := pgx.Connect(ctx, u.String())
	must(t, err)
	defer super.Close(ctx)
	exec(t, super, `SET search_path = talent;
		INSERT INTO app_user (id, name) VALUES (uuidv7(), 'A');
		INSERT INTO space (id, name, timezone) VALUES (uuidv7(), 'Home', 'Europe/Zurich');
		INSERT INTO account (space_id, id, name, type, currency) SELECT id, uuidv7(), 'Joint', 'current', 'CHF' FROM space;
		BEGIN;
		INSERT INTO operation (space_id, id, account_id, currency, amount, operated_on, state, created_by)
			SELECT a.space_id, uuidv7(), a.id, 'CHF', -12.50, '2026-02-01', 'posted', u.id FROM account a, app_user u;
		INSERT INTO split (space_id, id, operation_id, account_id, currency, amount, kind)
			SELECT space_id, uuidv7(), id, account_id, currency, amount, 'category' FROM operation;
		COMMIT`)

	must(t, store.Migrate(ctx, owner))
	// The new checks are in force on what was there.
	exec(t, super, "UPDATE operation SET amount = -12.50")
	var n int
	must(t, super.QueryRow(ctx, "SELECT count(*) FROM operation WHERE NOT EXISTS (SELECT FROM allocation)").Scan(&n))
	if n != 1 {
		t.Fatalf("%d operations, want 1", n)
	}
}

// Families that exist get the marks of their categories once, by name, in French or in English.
func TestMigrationMarksCategories(t *testing.T) {
	ctx := context.Background()
	owner := testdb.Empty(t)
	cfg, err := pgx.ParseConfig(owner)
	must(t, err)
	db := stdlib.OpenDB(*cfg)
	defer db.Close()
	provider, err := goose.NewProvider(goose.DialectPostgres, db, migrations.FS, goose.WithTableName("public.goose_db_version"))
	must(t, err)
	_, err = provider.UpTo(ctx, 7)
	must(t, err)

	u, err := url.Parse(owner)
	must(t, err)
	password, _ := u.User.Password()
	u.User = url.UserPassword("postgres", password)
	super, err := pgx.Connect(ctx, u.String())
	must(t, err)
	defer super.Close(ctx)
	exec(t, super, `SET search_path = talent;
		INSERT INTO space (id, name, timezone) VALUES (uuidv7(), 'Home', 'Europe/Zurich');
		INSERT INTO category (space_id, id, name, sense)
			SELECT id, uuidv7(), n, 'expense' FROM space, unnest(ARRAY['Courses', 'Groceries', 'Famille', 'Salary', 'Santé', 'Jardin']) n`)

	must(t, store.Migrate(ctx, owner))
	var got string
	must(t, super.QueryRow(ctx, `SELECT string_agg(name || CASE WHEN shops THEN ' shops' WHEN people THEN ' people' ELSE '' END,
		', ' ORDER BY name COLLATE "C") FROM category`).Scan(&got))
	if want := "Courses shops, Famille people, Groceries shops, Jardin, Salary people, Santé"; got != want {
		t.Fatalf("%q, want %q", got, want)
	}
}
