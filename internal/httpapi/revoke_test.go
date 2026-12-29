package httpapi

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"
)

// Each write below is parked by a trigger just before it changes anything that would outlive the
// session, and the session is revoked meanwhile. Once the revocation has answered, nothing more
// may appear: either the revocation waits for the write, or the write is refused.
func TestRevocationDuringAWrite(t *testing.T) {
	type write struct {
		table, event, count string
		request             func(t *testing.T, w *world, thief *client, space string) (path, body string)
	}
	for name, tc := range map[string]write{
		"add a key": {"session", "UPDATE", "SELECT count(*) FROM talent.credential",
			func(_ *testing.T, _ *world, thief *client, _ string) (string, string) {
				return "/me/credentials/finish", thief.attest(thief.do("POST", "/me/credentials/begin", nil))
			}},
		"new codes": {"recovery_code", "INSERT", "",
			func(_ *testing.T, _ *world, _ *client, _ string) (string, string) {
				return "/me/recovery-codes", ""
			}},
		"member invitation": {"invitation", "INSERT", "SELECT count(*) FROM talent.invitation",
			func(_ *testing.T, _ *world, _ *client, space string) (string, string) {
				return "/spaces/" + space + "/invitations", ""
			}},
		"new space": {"membership", "INSERT", "SELECT count(*) FROM talent.space",
			func(_ *testing.T, _ *world, _ *client, _ string) (string, string) {
				return "/spaces", `{"name":"Den","timezone":"UTC"}`
			}},
		"join": {"membership", "INSERT", "SELECT count(*) FROM talent.membership",
			func(t *testing.T, w *world, _ *client, _ string) (string, string) {
				return "/invitations/join", `{"token":"` + w.spaceInvitation() + `","space_name":"Den","timezone":"UTC"}`
			}},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			ctx := context.Background()
			victim, space := w.founder("Ann")
			thief := w.client()
			thief.key = victim.key
			thief.want(thief.login(), 204)
			var session string
			for _, s := range victim.sessions() {
				if m := s.(map[string]any); m["current"] == false {
					session = m["id"].(string)
				}
			}
			path, body := tc.request(t, w, thief, space)

			// The codes keep their number: compare which ones exist.
			state := func() (s string) {
				query := tc.count
				if query == "" {
					query = "SELECT string_agg(encode(hash, 'hex'), ',' ORDER BY hash) FROM talent.recovery_code"
				}
				if err := w.db.Super.QueryRow(ctx, "SELECT ("+query+")::text").Scan(&s); err != nil {
					t.Fatal(err)
				}
				return s
			}
			exec := func(sql string) {
				t.Helper()
				if _, err := w.db.Super.Exec(ctx, sql); err != nil {
					t.Fatal(err)
				}
			}
			exec(`CREATE FUNCTION talent.park() RETURNS trigger LANGUAGE plpgsql AS
				'BEGIN PERFORM pg_advisory_xact_lock(42); RETURN NULL; END';
				CREATE TRIGGER park BEFORE ` + tc.event + ` ON talent.` + tc.table + ` EXECUTE FUNCTION talent.park();
				SELECT pg_advisory_lock(42)`)

			send := func(c *client, method, path, body string) <-chan int {
				r, done := c.request(method, path, body), make(chan int, 1)
				go func() {
					res := httptest.NewRecorder()
					w.h.ServeHTTP(res, r)
					done <- res.Code
				}()
				return done
			}
			written := send(thief, "POST", path, body)
			for deadline := time.Now().Add(5 * time.Second); w.count(`SELECT count(*) FROM pg_locks
				WHERE locktype = 'advisory' AND objid = 42 AND NOT granted
				  AND database = (SELECT oid FROM pg_database WHERE datname = current_database())`) == 0; {
				if time.Now().After(deadline) {
					t.Fatalf("the write never parked\n%s", w.log)
				}
				time.Sleep(10 * time.Millisecond)
			}
			revoked := send(victim, "DELETE", "/me/sessions/"+session, "")
			select {
			case code := <-revoked:
				before := state()
				exec("SELECT pg_advisory_unlock(42)")
				status := <-written
				if code != 204 || state() != before {
					t.Fatalf("revoked (%d), then the write answered %d and changed the data", code, status)
				}
			case <-time.After(500 * time.Millisecond):
				exec("SELECT pg_advisory_unlock(42)")
				if status, code := <-written, <-revoked; code != 204 || status >= 300 {
					t.Fatalf("write %d, revocation %d\n%s", status, code, w.log)
				}
			}
			thief.problem(thief.do("GET", "/me", nil), 401, "unauthenticated")
		})
	}
}
