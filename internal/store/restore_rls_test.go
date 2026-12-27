package store_test

import (
	"context"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/testdb"
	"github.com/jackc/pgx/v5"
)

// talent_app cannot open a space to restoring, and while one is open it writes history about what it
// may edit and under its own name as owner, no more.
func TestRestoreRights(t *testing.T) {
	db := testdb.New(t)
	f := testdb.Seed(t, db)
	ctx := context.Background()
	write := func(sql string, args ...any) error {
		return db.App.Write(ctx, f.Bruno, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, sql, args...)
			return err
		})
	}
	if err := write("UPDATE space SET restoring = true WHERE id = $1", f.Bruno.Space); err == nil {
		t.Fatal("talent_app marks a space as restored")
	}
	if _, err := db.Super.Exec(ctx, "UPDATE talent.space SET restoring = true WHERE id = $1", f.Bruno.Space); err != nil {
		t.Fatal(err)
	}
	history := func(account, owner *uuid.UUID) error {
		return write(`INSERT INTO change_log (space_id, seq, object, object_id, account_id, owner_id, action, author, at)
			VALUES ($1, 7, 'operation', $2, $3, $4, 'create', $5, '2020-01-01')`,
			f.Bruno.Space, uuid.NewV7(), account, owner, f.Alice.User)
	}
	if err := history(&f.Joint, nil); err != nil {
		t.Errorf("an account that they edit: %v", err)
	}
	if err := history(&f.Private, nil); err == nil {
		t.Error("history written about the private account of another")
	}
	if err := history(nil, &f.Alice.User); err == nil {
		t.Error("history written as the personal one of another")
	}
}
