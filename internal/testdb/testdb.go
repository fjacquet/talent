// Package testdb gives each test a database of its own, on one PostgreSQL container per test binary.
// The container is removed by testcontainers when the binary exits.
package testdb

import (
	"context"
	"fmt"
	"io"
	"net/url"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
	"github.com/testcontainers/testcontainers-go"
	tcexec "github.com/testcontainers/testcontainers-go/exec"
	"github.com/testcontainers/testcontainers-go/wait"
)

// DB is a migrated database, with a store for each application role and a superuser connection.
type DB struct {
	closed    sync.Once
	App, Auth *store.Store
	Super     *pgx.Conn
	AppURL    string

	server *server
	name   string
}

// Quotes, spaces and a backslash check that roles.sql quotes what it receives.
const password = `a 'quoted' "pass\word`

type server struct {
	container *testcontainers.DockerContainer
	host      string
}

var (
	start = sync.OnceValues(run)
	count atomic.Int32
)

var parallel sync.Map // the tests that said so already

// New returns a copy of the migrated database.
func New(t *testing.T) *DB {
	t.Helper()
	// Each test has its own database: they run side by side. A test may ask for several.
	if _, again := parallel.LoadOrStore(t, true); !again {
		t.Parallel()
	}
	return open(t, started(t), "talent")
}

// Copy closes db and returns a new database with the same content, much sooner than filling one again.
// db itself stays as it is, for the next copy.
func (db *DB) Copy(t *testing.T) *DB {
	t.Helper()
	db.closed.Do(func() {
		db.App.Close()
		db.Auth.Close()
		db.Super.Close(context.Background())
	})
	return open(t, db.server, db.name)
}

func open(t *testing.T, srv *server, template string) *DB {
	t.Helper()
	name := srv.create(t, template)
	ctx := context.Background()

	db := &DB{AppURL: srv.url("talent_app", name), server: srv, name: name}
	var err error
	if db.App, err = store.Open(ctx, db.AppURL); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.App.Close)
	if db.Auth, err = store.Open(ctx, srv.url("talent_auth", name)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Auth.Close)
	if db.Super, err = pgx.Connect(ctx, srv.url("postgres", name)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Super.Close(ctx) })
	return db
}

// Dump runs the container's pg_dump on the database as talent_backup and returns its output.
func (db *DB) Dump(t *testing.T) string {
	t.Helper()
	out, err := db.server.exec(context.Background(), "pg_dump", "-U", "talent_backup", "-d", db.name)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// Empty creates a database without any migration and returns its URL for talent_owner.
func Empty(t *testing.T) string {
	t.Helper()
	srv := started(t)
	return srv.url("talent_owner", srv.create(t, "template1"))
}

// RunRoles applies deploy/sql/roles.sql again.
func RunRoles(t *testing.T) {
	t.Helper()
	if err := started(t).roles(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func started(t *testing.T) *server {
	t.Helper()
	srv, err := start()
	if err != nil {
		t.Fatal(err)
	}
	return srv
}

// run starts the container, applies roles.sql and migrates "talent", the template of every test database.
func run() (*server, error) {
	ctx := context.Background()
	_, file, _, _ := runtime.Caller(0)
	container, err := testcontainers.Run(ctx, "pgvector/pgvector:pg18",
		testcontainers.WithEnv(map[string]string{"POSTGRES_PASSWORD": password}),
		// Nothing here outlives the tests: no safety on disk, and no vacuum of so many short-lived databases.
		testcontainers.WithCmd("postgres", "-c", "fsync=off", "-c", "synchronous_commit=off", "-c", "full_page_writes=off",
			"-c", "autovacuum=off", "-c", "max_wal_size=256MB",
			// Thousands of connections: the cost of a password is not what is tested.
			"-c", "scram_iterations=1",
			// Every parallel test holds two pools on the one server.
			"-c", "max_connections=500"),
		testcontainers.WithExposedPorts("5432/tcp"),
		testcontainers.WithFiles(testcontainers.ContainerFile{
			HostFilePath:      filepath.Join(filepath.Dir(file), "..", "..", "deploy", "sql", "roles.sql"),
			ContainerFilePath: "/roles.sql",
			FileMode:          0o644,
		}),
		// The first start is the initialisation one, on the local socket only.
		testcontainers.WithWaitStrategyAndDeadline(2*time.Minute,
			wait.ForLog("database system is ready to accept connections").WithOccurrence(2),
			wait.ForListeningPort("5432/tcp")))
	if err != nil {
		return nil, fmt.Errorf("start PostgreSQL: %w", err)
	}
	host, err := container.PortEndpoint(ctx, "5432/tcp", "")
	if err != nil {
		return nil, err
	}
	srv := &server{container, host}
	if err := srv.roles(ctx); err != nil {
		return nil, err
	}
	if err := store.Migrate(ctx, srv.url("talent_owner", "talent")); err != nil {
		return nil, fmt.Errorf("migrate template: %w", err)
	}
	return srv, nil
}

func (s *server) roles(ctx context.Context) error {
	cmd := []string{"psql", "-U", "postgres"}
	for _, v := range []string{"owner_password", "app_password", "auth_password", "backup_password"} {
		cmd = append(cmd, "-v", v+"="+password)
	}
	_, err := s.exec(ctx, append(cmd, "-f", "/roles.sql")...)
	return err
}

// exec runs a command in the container and returns its combined output.
func (s *server) exec(ctx context.Context, cmd ...string) (string, error) {
	code, out, err := s.container.Exec(ctx, cmd, tcexec.Multiplexed())
	if err != nil {
		return "", fmt.Errorf("%s: %w", cmd[0], err)
	}
	b, err := io.ReadAll(out)
	if err != nil {
		return "", fmt.Errorf("%s: %w", cmd[0], err)
	}
	if code != 0 {
		return "", fmt.Errorf("%s exit %d: %s", cmd[0], code, b)
	}
	return string(b), nil
}

func (s *server) create(t *testing.T, template string) string {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, s.url("postgres", "postgres"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	name := fmt.Sprintf("test_%d", count.Add(1))
	// Names made here.
	// nosemgrep: go.lang.security.audit.sqli.pgx-sqli.pgx-sqli
	if _, err := conn.Exec(ctx, "CREATE DATABASE "+name+" OWNER talent_owner STRATEGY file_copy TEMPLATE "+template); err != nil {
		t.Fatal(err)
	}
	// Runs after the connections of the test are closed. Without it a run leaves hundreds of databases.
	t.Cleanup(func() {
		conn, err := pgx.Connect(ctx, s.url("postgres", "postgres"))
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close(ctx)
		// Names made here.
		// nosemgrep: go.lang.security.audit.sqli.pgx-sqli.pgx-sqli
		if _, err := conn.Exec(ctx, "DROP DATABASE "+name+" WITH (FORCE)"); err != nil {
			t.Error(err)
		}
	})
	return name
}

func (s *server) url(user, database string) string {
	return (&url.URL{Scheme: "postgres", User: url.UserPassword(user, password), Host: s.host, Path: "/" + database}).String()
}

// Lock stamps operations as part of a validated statement of their account, which covers days long
// past and balances nothing: for the tests of what a locked operation refuses.
func (db *DB) Lock(t *testing.T, operations ...uuid.UUID) {
	t.Helper()
	err := pgx.BeginFunc(context.Background(), db.Super, func(tx pgx.Tx) error {
		for _, sql := range []string{
			"SET LOCAL session_replication_role = replica",
			`INSERT INTO talent.statement (space_id, id, account_id, currency, state, from_on, to_on, opening, closing,
				author, done_at, author_done)
			SELECT DISTINCT ON (space_id, account_id) space_id, uuidv7(), account_id, currency, 'done', '1900-01-01', '1900-01-02', 0, 0,
				created_by, now(), created_by FROM talent.operation WHERE id = ANY ($1)`,
			`UPDATE talent.operation o SET statement_id = (SELECT s.id FROM talent.statement s
				WHERE s.space_id = o.space_id AND s.account_id = o.account_id AND s.state = 'done' LIMIT 1) WHERE id = ANY ($1)`,
		} {
			args := []any{operations}
			if sql[0] == 'S' {
				args = nil
			}
			if _, err := tx.Exec(context.Background(), sql, args...); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
