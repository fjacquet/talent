package auth_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/auth"
	"github.com/fjacquet/talent/internal/store"
	"github.com/fjacquet/talent/internal/testdb"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

const origin = "https://talent.example.org"

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func service(t *testing.T, db *testdb.DB) *auth.Service {
	t.Helper()
	s, err := auth.New(db.Auth, origin, time.Now)
	must(t, err)
	s.Operator, s.Country = "Alex", "Switzerland"
	return s
}

func TestInviteSpaceNeedsTheAnnouncement(t *testing.T) {
	db := testdb.New(t)
	for _, host := range [][2]string{{"", ""}, {"Alex", ""}, {"", "Switzerland"}} {
		s := service(t, db)
		s.Operator, s.Country = host[0], host[1]
		_, err := s.InviteSpace(context.Background())
		var e *auth.Error
		if !errors.As(err, &e) || e.Code != "host_not_configured" || !strings.Contains(err.Error(), "TALENT_OPERATOR") {
			t.Errorf("%q: err = %v", host, err)
		}
	}
}

// The token is in the fragment, which a browser never sends; the base keeps only its hash.
func TestInviteSpaceURL(t *testing.T) {
	db := testdb.New(t)
	url, err := service(t, db).InviteSpace(context.Background())
	must(t, err)
	token, found := strings.CutPrefix(url, origin+"/invitation#")
	if !found || len(token) != 43 {
		t.Fatalf("url = %s", url)
	}
	var stored []byte
	must(t, db.Super.QueryRow(context.Background(), "SELECT token_hash FROM talent.invitation").Scan(&stored))
	if want := sha256.Sum256([]byte(token)); string(stored) != string(want[:]) {
		t.Fatal("the stored value is not the SHA-256 of the token")
	}
}

func TestInviteRecoveryUnknownUser(t *testing.T) {
	db := testdb.New(t)
	if _, err := service(t, db).InviteRecovery(context.Background(), uuid.NewV7()); !errors.Is(err, auth.ErrNoUser) {
		t.Fatalf("err = %v", err)
	}
}

func TestAppRoleCannotReadAuthTables(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	for _, table := range []string{"credential", "recovery_code", "session", "ceremony", "invitation"} {
		err := db.App.Read(ctx, store.Who{}, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, "SELECT 1 FROM "+table)
			return err
		})
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.Code != "42501" {
			t.Errorf("%s: err = %v, want permission denied", table, err)
		}
	}
}

// Row-level security alone: the queries below carry no condition of their own.
func TestAppRoleSeesOnlyItsSpace(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	ann, ben, cleo := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	ours, theirs := uuid.NewV7(), uuid.NewV7()
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{"INSERT INTO talent.app_user (id, name) VALUES ($1, 'Ann'), ($2, 'Ben'), ($3, 'Cleo')", []any{ann, ben, cleo}},
		{"INSERT INTO talent.space (id, name, timezone) VALUES ($1, 'Ours', 'UTC'), ($2, 'Theirs', 'UTC')", []any{ours, theirs}},
		{"INSERT INTO talent.membership (space_id, user_id, role) VALUES ($1, $2, 'admin'), ($1, $3, 'member'), ($4, $5, 'admin')", []any{ours, ann, ben, theirs, cleo}},
	} {
		_, err := db.Super.Exec(ctx, q.sql, q.args...)
		must(t, err)
	}
	seen := func(who store.Who) (got string) {
		t.Helper()
		must(t, db.App.Read(ctx, who, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT
				coalesce((SELECT string_agg(name, ',' ORDER BY name) FROM space), '') || '|' ||
				coalesce((SELECT string_agg(name, ',' ORDER BY name) FROM app_user), '') || '|' ||
				(SELECT count(*) FROM membership)`).Scan(&got)
		}))
		return got
	}
	for who, want := range map[store.Who]string{
		{User: ann, Space: ours}:   "Ours|Ann,Ben|2",
		{User: cleo, Space: ours}:  "||0",
		{User: ann, Space: theirs}: "||0",
		{User: ann}:                "||0",
		{}:                         "||0",
	} {
		if got := seen(who); got != want {
			t.Errorf("%v: %q, want %q", who, got, want)
		}
	}
	err := db.App.Write(ctx, store.Who{User: ann, Space: ours}, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "UPDATE space SET last_seq = 1")
		return err
	})
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || pg.Code != "42501" {
		t.Errorf("update space: err = %v, want permission denied", err)
	}
}

// A session revoked after it was checked, by a recovery under way, writes nothing that outlives it.
func TestRevokedSessionLeavesNothingBehind(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	s := service(t, db)
	user, space := uuid.NewV7(), uuid.NewV7()
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{"INSERT INTO talent.app_user (id, name) VALUES ($1, 'Ann')", []any{user}},
		{"INSERT INTO talent.space (id, name, timezone) VALUES ($1, 'Ours', 'UTC')", []any{space}},
		{"INSERT INTO talent.membership (space_id, user_id, role) VALUES ($1, $2, 'admin')", []any{space, user}},
	} {
		_, err := db.Super.Exec(ctx, q.sql, q.args...)
		must(t, err)
	}
	revoked := auth.Session{ID: uuid.NewV7(), User: user}
	if _, err := s.RegenerateCodes(ctx, revoked); !errors.Is(err, auth.ErrNoSession) {
		t.Errorf("codes: err = %v", err)
	}
	if _, _, err := s.InviteMember(ctx, space, revoked); !errors.Is(err, auth.ErrNoSession) {
		t.Errorf("invitation: err = %v", err)
	}
}
