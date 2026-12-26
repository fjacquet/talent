package httpapi

// The access matrix: every route, crossed with every kind of person, with and without the Go checks.
//
// To add a route, add one line to `matrix`: the request the holder of the target account would make,
// then the status each person gets. What it needs in the database goes in newStage (matrix_stage_test.go).

import (
	"net/http"
	"strings"
	"testing"
)

// The people, in the order of the columns. Their rights are on the accounts joint, empty and closed.
const (
	holder     = iota // Alice, holder, administrator of the space
	editor            // Bruno
	reader            // Chloe
	balance           // Dana: balance only
	none              // Erin: member of the space, no right
	admin             // Frank: administrator of the space, no right
	ownSpace          // David, asking in his own space for the ids of the first one
	otherSpace        // David, asking in the first space
	former            // Gina: removed from the space, session still open
	anonymous         // no session
	people
)

var personNames = [people]string{"holder", "edit", "read", "balance", "no right", "admin no right", "own space", "other space", "former member", "anonymous"}

// empty added to a refusal: without the Go checks the database answers this person with a success
// that holds nothing of others. The comment above the row says what. Every other refusal is a 4xx
// in both modes.
const empty = 1000

type row struct {
	route string
	// {…} in the path and the body are replaced by stage.values.
	path, body string
	want       [people]int
}

var matrix = []row{
	//                                                              holder edit read bal  none admin own other former anon
	{"POST /api/v1/invitations/inspect", "", `{"token":"{invitation}"}`, [people]int{200, 200, 200, 200, 200, 200, 200, 200, 200, 200}},
	{"POST /api/v1/invitations/accept/begin", "", `{"token":"{invitation}","name":"New","space_name":"New","timezone":"Europe/Zurich"}`, [people]int{200, 200, 200, 200, 200, 200, 200, 200, 200, 200}},
	{"POST /api/v1/invitations/accept/finish", "", `{"credential":{}}`, [people]int{401, 401, 401, 401, 401, 401, 401, 401, 401, 401}},
	{"POST /api/v1/invitations/join", "", `{"token":"{invitation}","space_name":"Second","timezone":"Europe/Zurich","language":"fr"}`, [people]int{200, 200, 200, 200, 200, 200, 200, 200, 200, 401}},
	{"POST /api/v1/auth/login/begin", "", "", [people]int{200, 200, 200, 200, 200, 200, 200, 200, 200, 200}},
	{"POST /api/v1/auth/login/finish", "", `{"credential":{}}`, [people]int{401, 401, 401, 401, 401, 401, 401, 401, 401, 401}},
	{"POST /api/v1/auth/recovery", "", `{"code":"0000-0000-0000-0000"}`, [people]int{401, 401, 401, 401, 401, 401, 401, 401, 401, 401}},
	{"POST /api/v1/auth/reauth/begin", "", "", [people]int{200, 200, 200, 200, 200, 200, 200, 200, 200, 401}},
	{"POST /api/v1/auth/reauth/finish", "", `{"credential":{}}`, [people]int{401, 401, 401, 401, 401, 401, 401, 401, 401, 401}},
	{"POST /api/v1/auth/logout", "", "", [people]int{204, 204, 204, 204, 204, 204, 204, 204, 204, 401}},
	{"GET /api/v1/me", "", "", [people]int{200, 200, 200, 200, 200, 200, 200, 200, 200, 401}},
	{"GET /api/v1/me/sessions", "", "", [people]int{200, 200, 200, 200, 200, 200, 200, 200, 200, 401}},
	{"DELETE /api/v1/me/sessions/{id}", "/me/sessions/{aliceSession}", "", [people]int{204, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"GET /api/v1/me/credentials", "", "", [people]int{200, 200, 200, 200, 200, 200, 200, 200, 200, 401}},
	{"DELETE /api/v1/me/credentials/{id}", "/me/credentials/{aliceKey}", "", [people]int{204, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/me/credentials/begin", "", "", [people]int{200, 200, 200, 200, 200, 200, 200, 200, 200, 401}},
	{"POST /api/v1/me/credentials/finish", "", `{"credential":{}}`, [people]int{401, 401, 401, 401, 401, 401, 401, 401, 401, 401}},
	{"POST /api/v1/me/recovery-codes", "", "", [people]int{200, 200, 200, 200, 200, 200, 200, 200, 200, 401}},
	{"GET /api/v1/spaces", "", "", [people]int{200, 200, 200, 200, 200, 200, 200, 200, 200, 401}},
	{"GET /api/v1/spaces/{space}", "/spaces/{space}", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/invitations", "/spaces/{space}/invitations", "", [people]int{201, 403, 403, 403, 403, 201, 201, 404, 404, 401}},
	// Database only: an outsider gets an empty list.
	{"GET /api/v1/spaces/{space}/members", "/spaces/{space}/members", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404 + empty, 404 + empty, 401}},

	// Database only: an outsider gets an empty list.
	{"GET /api/v1/spaces/{space}/accounts", "/spaces/{space}/accounts", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404 + empty, 404 + empty, 401}},
	{"POST /api/v1/spaces/{space}/accounts", "/spaces/{space}/accounts", `{"name":"New","type":"cash","currency":"CHF","iban":"CH5604835012345678009","opening_balance":{"amount":"0","currency":"CHF"},"opening_date":"2026-01-01"}`, [people]int{201, 201, 201, 201, 201, 201, 201, 404, 404, 401}},
	{"PATCH /api/v1/spaces/{space}/accounts/{id}", "/spaces/{space}/accounts/{joint}", `{"name":"Renamed","note":"n"}`, [people]int{200, 403, 403, 403, 404, 404, 404, 404, 404, 401}},
	{"DELETE /api/v1/spaces/{space}/accounts/{id}", "/spaces/{space}/accounts/{empty}", "", [people]int{204, 403, 403, 403, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/accounts/{id}/close", "/spaces/{space}/accounts/{empty}/close", "", [people]int{204, 403, 403, 403, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/accounts/{id}/reopen", "/spaces/{space}/accounts/{closed}/reopen", "", [people]int{204, 403, 403, 403, 404, 404, 404, 404, 404, 401}},
	// Database only: who sees the account reads their own right, and no other.
	{"GET /api/v1/spaces/{space}/accounts/{id}/access", "/spaces/{space}/accounts/{joint}/access", "", [people]int{200, 403 + empty, 403 + empty, 403 + empty, 404, 404, 404, 404, 404, 401}},
	// Database only: who sees the account counts their own private payees, and no other.
	{"GET /api/v1/spaces/{space}/accounts/{id}/access/preview", "/spaces/{space}/accounts/{joint}/access/preview", "", [people]int{200, 403 + empty, 403 + empty, 403 + empty, 404, 404, 404, 404, 404, 401}},
	{"PUT /api/v1/spaces/{space}/accounts/{id}/access/{user}", "/spaces/{space}/accounts/{joint}/access/{chloe}", `{"level":"edit"}`, [people]int{204, 403, 403, 403, 404, 404, 404, 404, 404, 401}},
	{"PUT /api/v1/spaces/{space}/accounts/view", "/spaces/{space}/accounts/view", `{"accounts":[{"account_id":"{joint}","group":"g","position":1,"hidden":true,"in_total":false}]}`, [people]int{204, 204, 204, 204, 404, 404, 404, 404, 404, 401}},

	// Database only: an outsider gets an empty list.
	{"GET /api/v1/spaces/{space}/categories", "/spaces/{space}/categories", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404 + empty, 404 + empty, 401}},
	{"POST /api/v1/spaces/{space}/categories", "/spaces/{space}/categories", `{"name":"New","sense":"expense"}`, [people]int{201, 201, 201, 201, 201, 201, 201, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/categories/defaults", "/spaces/{space}/categories/defaults", `{"language":"en"}`, [people]int{204, 204, 204, 204, 204, 204, 204, 404, 404, 401}},
	{"PATCH /api/v1/spaces/{space}/categories/{id}", "/spaces/{space}/categories/{food}", `{"name":"Meals"}`, [people]int{200, 200, 200, 200, 200, 200, 404, 404, 404, 401}},
	{"DELETE /api/v1/spaces/{space}/categories/{id}", "/spaces/{space}/categories/{food}", `{"replacement":"{fees}"}`, [people]int{204, 204, 204, 204, 204, 204, 404, 404, 404, 401}},

	// {jointOp} is on the shared account, {privateOp} on Alice's private one. Outsiders without the Go checks
	// get an empty selection, sum, list or preview.
	{"GET /api/v1/spaces/{space}/operations", "/spaces/{space}/operations", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404 + empty, 404 + empty, 401}},
	// A filter on an account out of sight selects nothing, like one on an account that does not exist.
	{"GET /api/v1/spaces/{space}/operations", "/spaces/{space}/operations?account={private}&text=payee", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404 + empty, 404 + empty, 401}},
	{"POST /api/v1/spaces/{space}/operations", "/spaces/{space}/operations", `{"id":"{newOp}","account_id":"{joint}","amount":{"amount":"-1.00","currency":"CHF"},"operated_on":"2026-02-01","payee":"Bakery"}`, [people]int{201, 201, 403, 403, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/operations", "/spaces/{space}/operations", `{"id":"{newOp}","account_id":"{private}","amount":{"amount":"-1.00","currency":"CHF"},"operated_on":"2026-02-01"}`, [people]int{201, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/operations/{id}", "/spaces/{space}/operations/{jointOp}", "", [people]int{200, 200, 200, 404, 404, 404, 404, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/operations/{id}", "/spaces/{space}/operations/{privateOp}", "", [people]int{200, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"PATCH /api/v1/spaces/{space}/operations/{id}", "/spaces/{space}/operations/{jointOp}", `{"version":1,"note":"n"}`, [people]int{200, 200, 403, 404, 404, 404, 404, 404, 404, 401}},
	{"PATCH /api/v1/spaces/{space}/operations/{id}", "/spaces/{space}/operations/{privateOp}", `{"version":1,"account_id":"{joint}"}`, [people]int{200, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"DELETE /api/v1/spaces/{space}/operations/{id}", "/spaces/{space}/operations/{jointOp}", `{"version":1}`, [people]int{204, 204, 403, 404, 404, 404, 404, 404, 404, 401}},
	{"DELETE /api/v1/spaces/{space}/operations/{id}", "/spaces/{space}/operations/{privateOp}", `{"version":1}`, [people]int{204, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/operations/{id}/{action}", "/spaces/{space}/operations/{jointOp}/clear", `{"version":1}`, [people]int{200, 200, 403, 404, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/operations/{id}/{action}", "/spaces/{space}/operations/{privateOp}/cancel", `{"version":1}`, [people]int{200, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/operations/{id}/history", "/spaces/{space}/operations/{jointOp}/history", "", [people]int{200, 200, 200, 404, 404, 404, 404, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/operations/{id}/history", "/spaces/{space}/operations/{privateOp}/history", "", [people]int{200, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/payees", "/spaces/{space}/payees?prefix=hidden", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404 + empty, 404 + empty, 401}},
	{"GET /api/v1/spaces/{space}/summary", "/spaces/{space}/summary?from=2026-01-01", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404 + empty, 404 + empty, 401}},
	{"GET /api/v1/spaces/{space}/undo", "/spaces/{space}/undo", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404 + empty, 404 + empty, 401}},
	// {seq} is Alice's last action: to anyone else it is not theirs to undo.
	{"POST /api/v1/spaces/{space}/undo", "/spaces/{space}/undo", `{"seq":{seq}}`, [people]int{200, 409, 409, 409, 409, 409, 409, 404, 404, 401}},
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
// refuse, if not always with the same 4xx. A 500 is a failure, never a refusal.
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
					want, mayBeEmpty := r.want[person]%empty, r.want[person] >= empty
					switch {
					case !skipChecks || person == holder || want < 400:
						if res.Code != want {
							t.Errorf("status = %d %s, want %d", res.Code, res.Body, want)
						}
					case (res.Code < 400 && !mayBeEmpty) || res.Code >= 500:
						t.Errorf("status = %d %s, want a refusal", res.Code, res.Body)
					}
					s.leaks(t, person, res.Body.String())
					if r.route == "GET /api/v1/spaces/{space}/accounts" && res.Code == http.StatusOK {
						s.exactAccounts(t, person, res.Body.Bytes())
					}
					if want >= 400 && s.ledgerState(t) != before {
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
