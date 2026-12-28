package store_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/store"
	"github.com/fjacquet/talent/internal/testdb"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/pressly/goose/v3/lock"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func exec(t *testing.T, conn *pgx.Conn, sql string) {
	t.Helper()
	_, err := conn.Exec(context.Background(), sql)
	must(t, err)
}

func open(t *testing.T, url string) *store.Store {
	t.Helper()
	s, err := store.Open(context.Background(), url)
	must(t, err)
	t.Cleanup(s.Close)
	return s
}

func assertOneRowPerVersion(t *testing.T, url string) {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, url)
	must(t, err)
	defer conn.Close(ctx)
	var rows, versions int
	must(t, conn.QueryRow(ctx, "SELECT count(*), count(DISTINCT version_id) FROM public.goose_db_version").Scan(&rows, &versions))
	if rows != versions || rows < 2 {
		t.Fatalf("%d rows for %d versions", rows, versions)
	}
}

func TestMigrateTwice(t *testing.T) {
	url := testdb.Empty(t)
	for range 2 {
		must(t, store.Migrate(context.Background(), url))
	}
	assertOneRowPerVersion(t, url)
}

func TestMigrateConcurrent(t *testing.T) {
	url := testdb.Empty(t)
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Go(func() { errs[i] = store.Migrate(context.Background(), url) })
	}
	wg.Wait()
	must(t, errors.Join(errs...))
	assertOneRowPerVersion(t, url)
}

// While another one migrates, nothing is touched, not even the table of goose.
func TestMigrateWaitsBeforeAnything(t *testing.T) {
	url := testdb.Empty(t)
	ctx := context.Background()
	other, err := pgx.Connect(ctx, url)
	must(t, err)
	defer other.Close(ctx)
	_, err = other.Exec(ctx, "SELECT pg_advisory_lock($1)", lock.DefaultLockID)
	must(t, err)
	done := make(chan error, 1)
	go func() { done <- store.Migrate(ctx, url) }()
	limit := time.Now().Add(10 * time.Second)
	for waiting := false; !waiting && time.Now().Before(limit); time.Sleep(10 * time.Millisecond) {
		must(t, other.QueryRow(ctx, `SELECT EXISTS (SELECT FROM pg_locks l JOIN pg_database d ON d.oid = l.database
			WHERE d.datname = current_database() AND l.locktype = 'advisory' AND NOT l.granted)`).Scan(&waiting))
	}
	var touched bool
	must(t, other.QueryRow(ctx, "SELECT to_regclass('public.goose_db_version') IS NOT NULL").Scan(&touched))
	if touched {
		t.Error("the table of goose was created before the lock")
	}
	_, err = other.Exec(ctx, "SELECT pg_advisory_unlock_all()")
	must(t, err)
	must(t, <-done)
	assertOneRowPerVersion(t, url)
}

func TestRolesScriptTwice(t *testing.T) {
	testdb.RunRoles(t)
	testdb.RunRoles(t)
}

// Database privileges are not copied by CREATE DATABASE ... TEMPLATE, so this looks at "talent" itself.
func TestOnlyTalentRolesConnect(t *testing.T) {
	db := testdb.New(t)
	ctx := context.Background()
	var public bool
	must(t, db.Super.QueryRow(ctx, `SELECT EXISTS (
		SELECT FROM pg_database d, aclexplode(coalesce(d.datacl, acldefault('d', d.datdba))) a
		WHERE d.datname = 'talent' AND a.grantee = 0 AND a.privilege_type = 'CONNECT')`).Scan(&public))
	if public {
		t.Error("PUBLIC can connect to talent")
	}
	var owner string
	must(t, db.Super.QueryRow(ctx, "SELECT pg_get_userbyid(datdba) FROM pg_database WHERE datname = 'talent'").Scan(&owner))
	if owner != "talent_owner" {
		t.Errorf("owner = %s", owner)
	}
	for _, role := range []string{"talent_owner", "talent_app", "talent_auth", "talent_backup"} {
		var can bool
		must(t, db.Super.QueryRow(ctx, "SELECT has_database_privilege($1, 'talent', 'CONNECT')", role).Scan(&can))
		if !can {
			t.Errorf("%s cannot connect", role)
		}
	}
}

func TestPolicyAndBackupRoles(t *testing.T) {
	db := testdb.New(t)
	var ok bool
	must(t, db.Super.QueryRow(context.Background(), `SELECT
		(SELECT NOT rolcanlogin AND rolbypassrls FROM pg_roles WHERE rolname = 'talent_policy')
		AND (SELECT rolcanlogin AND rolbypassrls FROM pg_roles WHERE rolname = 'talent_backup')
		AND NOT EXISTS (SELECT FROM pg_auth_members WHERE member = 'talent_backup'::regrole)
		AND pg_has_role('talent_owner', 'talent_policy', 'SET')
		AND has_schema_privilege('talent_policy', 'talent', 'USAGE')
		AND has_schema_privilege('talent_policy', 'talent', 'CREATE')`).Scan(&ok))
	if !ok {
		t.Fatal("talent_policy or talent_backup is not set up")
	}
}

func TestBackupRoleCanDump(t *testing.T) {
	db := testdb.New(t)
	// Created by talent_owner after the migrations, so only default privileges can open it to the backup.
	exec(t, db.Super, `SET ROLE talent_owner;
		CREATE TABLE talent.later (id int GENERATED ALWAYS AS IDENTITY, note text);
		ALTER TABLE talent.later ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY;
		RESET ROLE;
		INSERT INTO talent.later (note) VALUES ('row-to-back-up')`)
	if out := db.Dump(t); !strings.Contains(out, "row-to-back-up") {
		t.Fatalf("row missing from the dump:\n%s", out)
	}
}

// The instance is shared. The backup password can still connect elsewhere through PUBLIC,
// but it must read nothing there that is not granted to PUBLIC.
func TestBackupRoleCannotReadOtherDatabases(t *testing.T) {
	ctx := context.Background()
	cfg, err := pgx.ParseConfig(testdb.Empty(t))
	must(t, err)
	connect := func(user string) *pgx.Conn {
		c := cfg.Copy()
		c.User = user
		conn, err := pgx.ConnectConfig(ctx, c)
		must(t, err)
		t.Cleanup(func() { conn.Close(ctx) })
		return conn
	}
	exec(t, connect("postgres"), `DO $$ BEGIN CREATE ROLE other_app; EXCEPTION WHEN duplicate_object THEN NULL; END $$;
		CREATE TABLE public.foreign_data (n int);
		ALTER TABLE public.foreign_data OWNER TO other_app`)

	_, err = connect("talent_backup").Exec(ctx, "SELECT * FROM public.foreign_data")
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "42501" {
		t.Fatalf("err = %v, want permission denied", err)
	}
}

func TestCurrencies(t *testing.T) {
	db := testdb.New(t)
	for name, s := range map[string]*store.Store{"app": db.App, "auth": db.Auth} {
		must(t, s.Read(context.Background(), store.Who{}, func(tx pgx.Tx) error {
			for code, want := range map[string]int{"CHF": 2, "EUR": 2, "JPY": 0, "KWD": 3, "ISK": 0, "UGX": 0} {
				var got int
				if err := tx.QueryRow(context.Background(), "SELECT decimals FROM currency WHERE code = $1", code).Scan(&got); err != nil {
					return err
				}
				if got != want {
					t.Errorf("%s: %s has %d decimals, want %d", name, code, got, want)
				}
			}
			var n, excluded int
			if err := tx.QueryRow(context.Background(), `SELECT count(*),
				count(*) FILTER (WHERE code IN ('XAU', 'XDR', 'XTS', 'XXX', 'CLF', 'CHW', 'USN')) FROM currency`).Scan(&n, &excluded); err != nil {
				return err
			}
			if n != 155 || excluded != 0 {
				t.Errorf("%s: %d currencies, %d of them funds or without minor unit", name, n, excluded)
			}
			return nil
		}))
	}
}

const identity = "SELECT current_setting('app.user_id', true), current_setting('app.space_id', true), pg_backend_pid()"

func TestIdentityIsPerTransaction(t *testing.T) {
	ctx := context.Background()
	s := open(t, testdb.New(t).AppURL+"?pool_max_conns=1")
	a := store.Who{User: uuid.NewV7(), Space: uuid.NewV7()}
	var user, space string
	var first, pid int
	read := func(tx pgx.Tx) error { return tx.QueryRow(ctx, identity).Scan(&user, &space, &pid) }

	must(t, s.Write(ctx, a, read))
	if user != a.User.String() || space != a.Space.String() {
		t.Fatalf("inside Write: user %q space %q", user, space)
	}
	first = pid

	must(t, s.Pool().QueryRow(ctx, identity).Scan(&user, &space, &pid))
	if user != "" || space != "" || pid != first {
		t.Fatalf("after Write: user %q space %q, pid %d then %d", user, space, first, pid)
	}

	must(t, s.Read(ctx, store.Who{}, read))
	if user != "" || space != "" || pid != first {
		t.Fatalf("empty Who: user %q space %q, pid %d then %d", user, space, first, pid)
	}
}

func probe(t *testing.T) *testdb.DB {
	t.Helper()
	db := testdb.New(t)
	exec(t, db.Super, "CREATE TABLE talent.probe (n int); GRANT SELECT, INSERT ON talent.probe TO talent_app")
	return db
}

func insert(tx pgx.Tx) error {
	_, err := tx.Exec(context.Background(), "INSERT INTO probe VALUES (1)")
	return err
}

func count(t *testing.T, db *testdb.DB) (n int) {
	t.Helper()
	must(t, db.Super.QueryRow(context.Background(), "SELECT count(*) FROM talent.probe").Scan(&n))
	return n
}

func TestReadIsReadOnly(t *testing.T) {
	db := probe(t)
	err := db.App.Read(context.Background(), store.Who{}, insert)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "25006" {
		t.Fatalf("err = %v, want code 25006", err)
	}
}

func TestWriteCommits(t *testing.T) {
	db := probe(t)
	must(t, db.App.Write(context.Background(), store.Who{}, insert))
	if n := count(t, db); n != 1 {
		t.Fatalf("%d rows", n)
	}
}

func TestWriteRollsBack(t *testing.T) {
	db := probe(t)
	boom := errors.New("boom")
	err := db.App.Write(context.Background(), store.Who{}, func(tx pgx.Tx) error {
		must(t, insert(tx))
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
	if n := count(t, db); n != 0 {
		t.Fatalf("%d rows left", n)
	}
}

// Nothing listens on port 1.
const down = "postgres://u:hunter2@127.0.0.1:1/db"

func TestOpenIsLazy(t *testing.T) {
	err := open(t, down).Ping(context.Background())
	if err == nil {
		t.Fatal("want error")
	}
	if strings.Contains(err.Error(), "hunter2") {
		t.Fatalf("password leaked: %v", err)
	}
}

func TestPoolSize(t *testing.T) {
	sized, err := store.OpenSized(context.Background(), down, 4)
	must(t, err)
	t.Cleanup(sized.Close)
	explicit, err := store.OpenSized(context.Background(), down+"?pool_max_conns=2", 4)
	must(t, err)
	t.Cleanup(explicit.Close)
	for want, s := range map[int32]*store.Store{8: open(t, down), 4: sized, 2: explicit} {
		if got := s.Pool().Config().MaxConns; got != want {
			t.Errorf("MaxConns = %d, want %d", got, want)
		}
	}
}
