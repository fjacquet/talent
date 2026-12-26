package store_test

import (
	"context"
	"slices"
	"testing"

	"github.com/fjacquet/talent/internal/testdb"
	"github.com/jackc/pgx/v5"
)

// Tables shared by every space, readable without row-level security.
var unprotected = []string{"currency"}

const unforcedRelations = `SELECT relname::text FROM pg_class
	WHERE relnamespace = 'talent'::regnamespace
	  AND relkind IN ('r', 'p', 'v', 'm', 'f')
	  AND NOT (relrowsecurity AND relforcerowsecurity)
	  AND relname <> ALL ($1)
	ORDER BY 1`

const unpinnedDefiners = `SELECT proname::text FROM pg_proc
	WHERE pronamespace = 'talent'::regnamespace
	  AND prosecdef
	  AND NOT coalesce('search_path=talent, pg_temp' = ANY (proconfig), false)
	ORDER BY 1`

func names(t *testing.T, conn *pgx.Conn, sql string, args ...any) []string {
	t.Helper()
	rows, err := conn.Query(context.Background(), sql, args...)
	must(t, err)
	got, err := pgx.CollectRows(rows, pgx.RowTo[string])
	must(t, err)
	return got
}

func TestAppRoleIsUnprivileged(t *testing.T) {
	db := testdb.New(t)
	// Membership counts too: SET ROLE would hand over the other role's attributes.
	got := names(t, db.Super, `SELECT rolname::text FROM pg_roles r
		WHERE rolname IN ('talent_app', 'talent_auth')
		  AND NOT (rolsuper OR rolbypassrls OR rolcreaterole OR rolcreatedb)
		  AND NOT EXISTS (SELECT FROM pg_auth_members WHERE member = r.oid)
		ORDER BY 1`)
	if want := []string{"talent_app", "talent_auth"}; !slices.Equal(got, want) {
		t.Fatalf("unprivileged roles = %v, want %v", got, want)
	}
}

func TestEveryTableForcesRLS(t *testing.T) {
	db := testdb.New(t)
	if got := names(t, db.Super, unforcedRelations, unprotected); len(got) != 0 {
		t.Fatalf("without forced row-level security: %v", got)
	}
	exec(t, db.Super, `CREATE TABLE talent.enabled_only (n int);
		ALTER TABLE talent.enabled_only ENABLE ROW LEVEL SECURITY;
		CREATE TABLE talent.forced (n int);
		ALTER TABLE talent.forced ENABLE ROW LEVEL SECURITY, FORCE ROW LEVEL SECURITY`)
	if got := names(t, db.Super, unforcedRelations, unprotected); !slices.Equal(got, []string{"enabled_only"}) {
		t.Fatalf("offenders = %v, want [enabled_only]", got)
	}
}

func TestEveryDefinerFunctionPinsSearchPath(t *testing.T) {
	db := testdb.New(t)
	if got := names(t, db.Super, unpinnedDefiners); len(got) != 0 {
		t.Fatalf("SECURITY DEFINER without pinned search_path: %v", got)
	}
	exec(t, db.Super, `CREATE FUNCTION talent.loose() RETURNS int LANGUAGE sql SECURITY DEFINER AS 'SELECT 1';
		CREATE FUNCTION talent.pinned() RETURNS int LANGUAGE sql SECURITY DEFINER SET search_path = talent, pg_temp AS 'SELECT 1'`)
	if got := names(t, db.Super, unpinnedDefiners); !slices.Equal(got, []string{"loose"}) {
		t.Fatalf("offenders = %v, want [loose]", got)
	}
}
