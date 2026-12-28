package auth

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/testdb"
	"github.com/jackc/pgx/v5"
)

// A session revoked between its reading and its renewal is not written again by the store.
func TestRenewalNeverBringsASessionBack(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	s, err := New(db.Auth, "https://talent.example.org", time.Now)
	if err != nil {
		t.Fatal(err)
	}
	user := uuid.NewV7()
	if _, err := db.Super.Exec(ctx, "INSERT INTO talent.app_user (id, name) VALUES ($1, 'Ann')", user); err != nil {
		t.Fatal(err)
	}
	err = s.write(ctx, func(tx pgx.Tx) error {
		token, err := s.createSession(ctx, tx, user, "", false, nil)
		if err != nil {
			return err
		}
		read, err := s.sessions.Load(withTx(ctx, tx), token)
		if err != nil || s.sessions.Token(read) == "" {
			t.Fatalf("not found: %v", err)
		}
		if _, err := tx.Exec(ctx, "DELETE FROM session"); err != nil {
			return err
		}
		if _, _, err := s.sessions.Commit(read); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, "SELECT count(*) FROM session").Scan(&n); err != nil || n != 0 {
			t.Fatalf("%d sessions, %v", n, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
