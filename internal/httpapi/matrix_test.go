package httpapi

// The access matrix: every route, crossed with every kind of person, with and without the Go checks.
//
// To add a route, add one line to `matrix`: the request the holder of the target account would make,
// then the status each person gets. What it needs in the database goes in newStage.

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/store"
	"github.com/fjacquet/talent/internal/testdb"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/jackc/pgx/v5"
)

// The people, in the order of the columns. Their rights are on the accounts joint, empty and closed.
const (
	holder     = iota // Alice, holder, administrator of the space
	editor            // Bruno
	reader            // Chloe
	balance           // Dana: balance only
	none              // Erin: member of the space, no right
	ownSpace          // David, asking in his own space for the ids of the first one
	otherSpace        // David, asking in the first space
	anonymous         // no session
	people
)

var personNames = [people]string{"holder", "edit", "read", "balance", "no right", "own space", "other space", "anonymous"}

type row struct {
	route string
	// {…} in the path and the body are replaced by stage.values.
	path, body string
	want       [people]int
}

var matrix = []row{
	//                                                              holder edit read bal  none own  other anon
	{"POST /api/v1/invitations/inspect", "", `{"token":"{invitation}"}`, [people]int{200, 200, 200, 200, 200, 200, 200, 200}},
	{"POST /api/v1/invitations/accept/begin", "", `{"token":"{invitation}","name":"New","space_name":"New","timezone":"Europe/Zurich"}`, [people]int{200, 200, 200, 200, 200, 200, 200, 200}},
	{"POST /api/v1/invitations/accept/finish", "", `{"credential":{}}`, [people]int{401, 401, 401, 401, 401, 401, 401, 401}},
	{"POST /api/v1/invitations/join", "", `{"token":"{invitation}","space_name":"Second","timezone":"Europe/Zurich","language":"fr"}`, [people]int{200, 200, 200, 200, 200, 200, 200, 401}},
	{"POST /api/v1/auth/login/begin", "", "", [people]int{200, 200, 200, 200, 200, 200, 200, 200}},
	{"POST /api/v1/auth/login/finish", "", `{"credential":{}}`, [people]int{401, 401, 401, 401, 401, 401, 401, 401}},
	{"POST /api/v1/auth/recovery", "", `{"code":"0000-0000-0000-0000"}`, [people]int{401, 401, 401, 401, 401, 401, 401, 401}},
	{"POST /api/v1/auth/reauth/begin", "", "", [people]int{200, 200, 200, 200, 200, 200, 200, 401}},
	{"POST /api/v1/auth/reauth/finish", "", `{"credential":{}}`, [people]int{401, 401, 401, 401, 401, 401, 401, 401}},
	{"POST /api/v1/auth/logout", "", "", [people]int{204, 204, 204, 204, 204, 204, 204, 401}},
	{"GET /api/v1/me", "", "", [people]int{200, 200, 200, 200, 200, 200, 200, 401}},
	{"GET /api/v1/me/sessions", "", "", [people]int{200, 200, 200, 200, 200, 200, 200, 401}},
	{"DELETE /api/v1/me/sessions/{id}", "/me/sessions/{aliceSession}", "", [people]int{204, 404, 404, 404, 404, 404, 404, 401}},
	{"GET /api/v1/me/credentials", "", "", [people]int{200, 200, 200, 200, 200, 200, 200, 401}},
	{"DELETE /api/v1/me/credentials/{id}", "/me/credentials/{aliceKey}", "", [people]int{204, 404, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/me/credentials/begin", "", "", [people]int{200, 200, 200, 200, 200, 200, 200, 401}},
	{"POST /api/v1/me/credentials/finish", "", `{"credential":{}}`, [people]int{401, 401, 401, 401, 401, 401, 401, 401}},
	{"POST /api/v1/me/recovery-codes", "", "", [people]int{200, 200, 200, 200, 200, 200, 200, 401}},
	{"GET /api/v1/spaces", "", "", [people]int{200, 200, 200, 200, 200, 200, 200, 401}},
	{"GET /api/v1/spaces/{space}", "/spaces/{space}", "", [people]int{200, 200, 200, 200, 200, 200, 404, 401}},
	{"POST /api/v1/spaces/{space}/invitations", "/spaces/{space}/invitations", "", [people]int{201, 403, 403, 403, 403, 201, 404, 401}},
	{"GET /api/v1/spaces/{space}/members", "/spaces/{space}/members", "", [people]int{200, 200, 200, 200, 200, 200, 404, 401}},

	{"GET /api/v1/spaces/{space}/accounts", "/spaces/{space}/accounts", "", [people]int{200, 200, 200, 200, 200, 200, 404, 401}},
	{"POST /api/v1/spaces/{space}/accounts", "/spaces/{space}/accounts", `{"name":"New","type":"cash","currency":"CHF","iban":"CH5604835012345678009","opening_balance":{"amount":"0","currency":"CHF"},"opening_date":"2026-01-01"}`, [people]int{201, 201, 201, 201, 201, 201, 404, 401}},
	{"PATCH /api/v1/spaces/{space}/accounts/{id}", "/spaces/{space}/accounts/{joint}", `{"name":"Renamed","note":"n"}`, [people]int{200, 403, 403, 403, 404, 404, 404, 401}},
	{"DELETE /api/v1/spaces/{space}/accounts/{id}", "/spaces/{space}/accounts/{empty}", "", [people]int{204, 403, 403, 403, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/accounts/{id}/close", "/spaces/{space}/accounts/{empty}/close", "", [people]int{204, 403, 403, 403, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/accounts/{id}/reopen", "/spaces/{space}/accounts/{closed}/reopen", "", [people]int{204, 403, 403, 403, 404, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/accounts/{id}/access", "/spaces/{space}/accounts/{joint}/access", "", [people]int{200, 403, 403, 403, 404, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/accounts/{id}/access/preview", "/spaces/{space}/accounts/{joint}/access/preview", "", [people]int{200, 403, 403, 403, 404, 404, 404, 401}},
	{"PUT /api/v1/spaces/{space}/accounts/{id}/access/{user}", "/spaces/{space}/accounts/{joint}/access/{chloe}", `{"level":"edit"}`, [people]int{204, 403, 403, 403, 404, 404, 404, 401}},
	{"PUT /api/v1/spaces/{space}/accounts/view", "/spaces/{space}/accounts/view", `{"accounts":[{"account_id":"{joint}","group":"g","position":1,"hidden":true,"in_total":false}]}`, [people]int{204, 204, 204, 204, 404, 404, 404, 401}},

	{"GET /api/v1/spaces/{space}/categories", "/spaces/{space}/categories", "", [people]int{200, 200, 200, 200, 200, 200, 404, 401}},
	{"POST /api/v1/spaces/{space}/categories", "/spaces/{space}/categories", `{"name":"New","sense":"expense"}`, [people]int{201, 201, 201, 201, 201, 201, 404, 401}},
	{"POST /api/v1/spaces/{space}/categories/defaults", "/spaces/{space}/categories/defaults", `{"language":"en"}`, [people]int{204, 204, 204, 204, 204, 204, 404, 401}},
	{"PATCH /api/v1/spaces/{space}/categories/{id}", "/spaces/{space}/categories/{food}", `{"name":"Meals"}`, [people]int{200, 200, 200, 200, 200, 404, 404, 401}},
	{"DELETE /api/v1/spaces/{space}/categories/{id}", "/spaces/{space}/categories/{food}", `{"replacement":"{fees}"}`, [people]int{204, 204, 204, 204, 204, 404, 404, 401}},
}

// secret is what one account holds, each with a text found nowhere else.
type secret struct {
	id, name, iban, note, payee, opening, amount string
	levels                                       [people]int
}

type stage struct {
	*world
	clients [people]*client
	values  map[string]string
	spaces  [people]string
	secrets []secret
}

func newStage(t *testing.T, skipChecks bool) *stage {
	t.Helper()
	w := newWorld(t)
	w.ledger.SkipAccessChecks = skipChecks
	f := testdb.Seed(t, w.db)
	ctx := context.Background()
	space := f.Alice.Space
	super := func(sql string, args ...any) {
		t.Helper()
		if _, err := w.db.Super.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	dana, erin := store.Who{User: uuid.NewV7(), Space: space}, store.Who{User: uuid.NewV7(), Space: space}
	for name, who := range map[string]store.Who{"Dana": dana, "Erin": erin} {
		super("INSERT INTO talent.app_user (id, name) VALUES ($1, $2)", who.User, name)
		super("INSERT INTO talent.membership (space_id, user_id, role) VALUES ($1, $2, 'member')", space, who.User)
	}

	s := &stage{world: w}
	empty, closed := uuid.NewV7(), uuid.NewV7()
	err := w.db.App.Write(ctx, f.Alice, func(tx pgx.Tx) error {
		exec := func(sql string, args ...any) {
			t.Helper()
			if _, err := tx.Exec(ctx, sql, args...); err != nil {
				t.Fatal(err)
			}
		}
		for _, id := range []uuid.UUID{empty, closed} {
			exec("SELECT create_account($1, 'Spare', 'current', 'CHF', NULL, NULL, 0, '2026-01-01')", id)
			for user, level := range map[uuid.UUID]int{f.Bruno.User: 3, f.Chloe.User: 2} {
				exec("INSERT INTO account_access (space_id, account_id, user_id, level) VALUES ($1, $2, $3, $4)", space, id, user, level)
			}
		}
		for _, id := range []uuid.UUID{f.Joint, empty, closed} {
			exec("INSERT INTO account_access (space_id, account_id, user_id, level) VALUES ($1, $2, $3, 1)", space, id, dana.User)
		}
		exec("UPDATE account SET closed_at = now() WHERE id = $1", closed)

		// One account per degree of secrecy: what a person must not see has its own text.
		for i, a := range []struct {
			id     uuid.UUID
			iban   string
			levels [people]int
		}{
			{f.Private, "CH9300762011623852957", [people]int{4, 0, 0, 0, 0, 0, 0, 0}},
			{f.Joint, "DE89370400440532013000", [people]int{4, 3, 2, 1, 0, 0, 0, 0}},
			{f.Savings, "GB82WEST12345698765432", [people]int{4, 1, 0, 0, 0, 0, 0, 0}},
		} {
			n := string(rune('1' + i))
			x := secret{id: a.id.String(), name: "Hidden-name-" + n, iban: a.iban, note: "hidden-note-" + n,
				payee: "Hidden-payee-" + n, opening: "7100" + n + ".13", amount: "-4" + n + ".57", levels: a.levels}
			payee, op := uuid.NewV7(), uuid.NewV7()
			exec("UPDATE account SET name = $2 WHERE id = $1", a.id, x.name)
			exec("UPDATE account_private SET iban = $2, note = $3, opening_balance = $4::text::numeric WHERE account_id = $1", a.id, x.iban, x.note, x.opening)
			exec("INSERT INTO payee (space_id, id, name, owner_id) VALUES ($1, $2, $3, $4)", space, payee, x.payee, f.Alice.User)
			exec(`INSERT INTO operation (space_id, id, account_id, currency, amount, operated_on, state, payee_id, created_by)
				VALUES ($1, $2, $3, 'CHF', $4::text::numeric, '2026-02-01', 'posted', $5, $6)`, space, op, a.id, x.amount, payee, f.Alice.User)
			exec(`INSERT INTO split (space_id, id, operation_id, account_id, currency, amount, kind, category_id)
				VALUES ($1, $2, $3, $4, 'CHF', $5::text::numeric, 'category', $6)`, space, uuid.NewV7(), op, a.id, x.amount, f.Food)
			s.secrets = append(s.secrets, x)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	link, err := w.svc.InviteSpace(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s.values = map[string]string{"invitation": tokenOf(link), "joint": f.Joint.String(), "empty": empty.String(),
		"closed": closed.String(), "food": f.Food.String(), "fees": f.Fees.String(), "chloe": f.Chloe.User.String()}

	users := [people]uuid.UUID{f.Alice.User, f.Bruno.User, f.Chloe.User, dana.User, erin.User, f.David.User, f.David.User}
	for i := range people {
		c := w.client()
		s.clients[i] = c
		s.spaces[i] = space.String()
		if i == ownSpace {
			s.spaces[i] = f.David.Space.String()
		}
		if i == anonymous {
			continue
		}
		token, session := "token-"+personNames[i], uuid.NewV7()
		hash := sha256.Sum256([]byte(token))
		super(`INSERT INTO talent.session (id, token_hash, user_id, device, limited, created_at, used_at, verified_at, expires_at)
			VALUES ($1, $2, $3, '', false, $4, $4, $4, $4::timestamptz + interval '1 day')`, session, hash[:], users[i], w.now)
		c.cookies[sessionCookie] = &http.Cookie{Name: sessionCookie, Value: token}
		keys := []string{"key-" + personNames[i]}
		if i == holder {
			// A second key, so that removing one is allowed.
			keys = append(keys, "second")
			s.values["aliceSession"] = session.String()
			s.values["aliceKey"] = "c2Vjb25k" // "second" in base64url
		}
		// David has two columns and one set of keys.
		if i == otherSpace {
			keys = nil
		}
		for _, key := range keys {
			data, err := json.Marshal(webauthn.Credential{ID: []byte(key)})
			if err != nil {
				t.Fatal(err)
			}
			super(`INSERT INTO talent.credential (id, user_id, data, device, created_at, last_used_at)
				VALUES ($1, $2, $3, '', $4, $4)`, []byte(key), users[i], data, w.now)
		}
	}
	return s
}

func (s *stage) fill(text string, person int) string {
	text = strings.ReplaceAll(text, "{space}", s.spaces[person])
	for k, v := range s.values {
		text = strings.ReplaceAll(text, "{"+k+"}", v)
	}
	return text
}

// ledgerState is everything a refused request must leave as it was.
func (s *stage) ledgerState(t *testing.T) (state string) {
	t.Helper()
	for _, table := range []string{"account", "account_private", "account_access", "account_view", "category",
		"payee", "operation", "split", "change_log"} {
		var rows string
		err := s.db.Super.QueryRow(context.Background(),
			"SELECT coalesce(string_agg(x::text, ';' ORDER BY x::text), '') FROM talent."+table+" x").Scan(&rows)
		if err != nil {
			t.Fatal(err)
		}
		state += table + ":" + rows + "\n"
	}
	return state
}

// leaks checks an answer against what person may not know.
func (s *stage) leaks(t *testing.T, person int, body string) {
	t.Helper()
	for _, x := range s.secrets {
		// Never a whole number, even to the holder.
		hidden := []string{x.iban, x.iban[4:14]}
		if level := x.levels[person]; level < 2 {
			hidden = append(hidden, x.note, x.payee, x.opening, x.amount, `"`+x.iban[len(x.iban)-4:]+`"`)
			if level == 0 {
				hidden = append(hidden, x.id, x.name)
			}
		}
		for _, h := range hidden {
			if strings.Contains(body, h) {
				t.Errorf("the answer holds %q: %s", h, body)
			}
		}
	}
}

func TestEveryRouteIsInMatrix(t *testing.T) {
	listed := map[string]bool{}
	for _, r := range matrix {
		listed[r.route] = true
	}
	for _, r := range (&api{}).routes() {
		if !listed[r.pattern] {
			t.Errorf("%q has no access test: add a row to matrix in matrix_test.go, with the status for each of %q", r.pattern, personNames)
		}
		delete(listed, r.pattern)
	}
	for route := range listed {
		t.Errorf("%q is in the matrix but not served", route)
	}
}

func TestAccessMatrix(t *testing.T)                { runMatrix(t, false) }
func TestAccessMatrixWithoutGoChecks(t *testing.T) { runMatrix(t, true) }

// runMatrix sends every request as every person. Without the Go checks the database alone must
// refuse: the status is free for who is refused, but nothing changes and nothing shows.
func runMatrix(t *testing.T, skipChecks bool) {
	for _, r := range matrix {
		t.Run(r.route, func(t *testing.T) {
			var s *stage
			for person := range people {
				if s == nil {
					s = newStage(t, skipChecks)
				}
				method, path, _ := strings.Cut(r.route, " ")
				path = strings.TrimPrefix(path, "/api/v1")
				if r.path != "" {
					path = r.path
				}
				status := 0
				t.Run(personNames[person], func(t *testing.T) {
					s.t = t
					before := s.ledgerState(t)
					res := s.clients[person].do(method, s.fill(path, person), s.fill(r.body, person))
					status = res.Code
					if (!skipChecks || person == holder) && res.Code != r.want[person] {
						t.Errorf("status = %d %s, want %d", res.Code, res.Body, r.want[person])
					}
					s.leaks(t, person, res.Body.String())
					if r.want[person] >= 400 && s.ledgerState(t) != before {
						t.Errorf("a refused request changed the ledger (status %d %s)", res.Code, res.Body)
					}
				})
				// What succeeded may have changed the stage.
				if method != http.MethodGet && status < 400 {
					s = nil
				}
			}
		})
	}
}
