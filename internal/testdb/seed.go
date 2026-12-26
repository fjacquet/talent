package testdb

import (
	"context"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// Opening is the opening date of every seeded account.
const Opening = "2026-01-01"

// Family is the cast of the access tests. Alice administers the first space, David the other one.
type Family struct {
	Alice, Bruno, Chloe, David store.Who

	// Private: Alice alone. Joint: Bruno edits, Chloe reads. Savings: Bruno sees the balance.
	Private, Joint, Savings, Euros, Dollars uuid.UUID
	// Other is David's, in his own space.
	Other uuid.UUID

	// Categories of the first space.
	Food, Fees uuid.UUID
}

// Seed fills db with two spaces. Accounts, rights and categories go through talent_app,
// as the application would do.
func Seed(t *testing.T, db *DB) Family {
	t.Helper()
	ctx := context.Background()
	space, other := uuid.NewV7(), uuid.NewV7()
	f := Family{
		Alice:   store.Who{User: uuid.NewV7(), Space: space},
		Bruno:   store.Who{User: uuid.NewV7(), Space: space},
		Chloe:   store.Who{User: uuid.NewV7(), Space: space},
		David:   store.Who{User: uuid.NewV7(), Space: other},
		Private: uuid.NewV7(), Joint: uuid.NewV7(), Savings: uuid.NewV7(), Euros: uuid.NewV7(), Dollars: uuid.NewV7(),
		Other: uuid.NewV7(), Food: uuid.NewV7(), Fees: uuid.NewV7(),
	}
	run := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	super := func(sql string, args ...any) {
		t.Helper()
		_, err := db.Super.Exec(ctx, sql, args...)
		run(err)
	}
	for _, s := range []uuid.UUID{space, other} {
		super("INSERT INTO talent.space (id, name, timezone) VALUES ($1, 'Home', 'Europe/Zurich')", s)
	}
	for _, m := range []struct {
		who        store.Who
		name, role string
	}{{f.Alice, "Alice", "admin"}, {f.Bruno, "Bruno", "member"}, {f.Chloe, "Chloe", "member"}, {f.David, "David", "admin"}} {
		super("INSERT INTO talent.app_user (id, name) VALUES ($1, $2)", m.who.User, m.name)
		super("INSERT INTO talent.membership (space_id, user_id, role) VALUES ($1, $2, $3)", m.who.Space, m.who.User, m.role)
	}

	account := func(tx pgx.Tx, id uuid.UUID, name, currency, opening string) error {
		_, err := tx.Exec(ctx, "SELECT create_account($1, $2, 'current', $3, 'IBAN-' || $2, NULL, $4::text::numeric, $5::text::date)",
			id, name, currency, opening, Opening)
		return err
	}
	run(db.App.Write(ctx, f.Alice, func(tx pgx.Tx) error {
		for _, a := range []struct {
			id                      uuid.UUID
			name, currency, opening string
		}{{f.Private, "Private", "CHF", "1000.00"}, {f.Joint, "Joint", "CHF", "500.00"},
			{f.Savings, "Savings", "CHF", "2000.00"}, {f.Euros, "Euros", "EUR", "3000.00"}, {f.Dollars, "Dollars", "USD", "0"}} {
			if err := account(tx, a.id, a.name, a.currency, a.opening); err != nil {
				return err
			}
		}
		for _, g := range []struct {
			account uuid.UUID
			who     store.Who
			level   int
		}{{f.Joint, f.Bruno, 3}, {f.Joint, f.Chloe, 2}, {f.Savings, f.Bruno, 1}} {
			if _, err := tx.Exec(ctx, "INSERT INTO account_access (space_id, account_id, user_id, level) VALUES ($1, $2, $3, $4)",
				space, g.account, g.who.User, g.level); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `INSERT INTO category (space_id, id, name, sense)
			VALUES ($1, $2, 'Food', 'expense'), ($1, $3, 'Fees', 'expense')`, space, f.Food, f.Fees)
		return err
	}))
	run(db.App.Write(ctx, f.David, func(tx pgx.Tx) error { return account(tx, f.Other, "Other", "CHF", "0") }))
	return f
}
