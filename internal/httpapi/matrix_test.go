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
	{"GET /api/v1/auth/demo", "", "", [people]int{200, 200, 200, 200, 200, 200, 200, 200, 200, 200}},
	{"POST /api/v1/auth/demo", "", `{"person":"01900000-0000-7000-8000-000000000011"}`, [people]int{404, 404, 404, 404, 404, 404, 404, 404, 404, 404}},
	{"POST /api/v1/auth/reauth/begin", "", "", [people]int{200, 200, 200, 200, 200, 200, 200, 200, 200, 401}},
	{"POST /api/v1/auth/reauth/finish", "", `{"credential":{}}`, [people]int{401, 401, 401, 401, 401, 401, 401, 401, 401, 401}},
	{"POST /api/v1/auth/logout", "", "", [people]int{204, 204, 204, 204, 204, 204, 204, 204, 204, 401}},
	{"GET /api/v1/me", "", "", [people]int{200, 200, 200, 200, 200, 200, 200, 200, 200, 401}},
	{"PATCH /api/v1/me", "", `{"color":"blue"}`, [people]int{204, 204, 204, 204, 204, 204, 204, 204, 204, 401}},
	// Only {former} belongs to no family.
	{"DELETE /api/v1/me", "", "", [people]int{409, 409, 409, 409, 409, 409, 409, 409, 204, 401}},
	{"GET /api/v1/me/sessions", "", "", [people]int{200, 200, 200, 200, 200, 200, 200, 200, 200, 401}},
	{"DELETE /api/v1/me/sessions/{id}", "/me/sessions/{aliceSession}", "", [people]int{204, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"GET /api/v1/me/credentials", "", "", [people]int{200, 200, 200, 200, 200, 200, 200, 200, 200, 401}},
	{"DELETE /api/v1/me/credentials/{id}", "/me/credentials/{aliceKey}", "", [people]int{204, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/me/credentials/begin", "", "", [people]int{200, 200, 200, 200, 200, 200, 200, 200, 200, 401}},
	{"POST /api/v1/me/credentials/finish", "", `{"credential":{}}`, [people]int{401, 401, 401, 401, 401, 401, 401, 401, 401, 401}},
	{"POST /api/v1/me/recovery-codes", "", "", [people]int{200, 200, 200, 200, 200, 200, 200, 200, 200, 401}},
	{"GET /api/v1/spaces", "", "", [people]int{200, 200, 200, 200, 200, 200, 200, 200, 200, 401}},
	// For who administers a space, whichever it is.
	{"POST /api/v1/spaces", "", `{"name":"Second","timezone":"Europe/Zurich","language":"fr"}`, [people]int{201, 403, 403, 403, 403, 201, 201, 201, 403, 401}},
	{"GET /api/v1/spaces/{space}", "/spaces/{space}", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404, 404, 401}},
	// The name of the first space; David types it for the second too.
	{"DELETE /api/v1/spaces/{space}", "/spaces/{space}", `{"name":"Hidden-space"}`, [people]int{204, 403, 403, 403, 403, 204, 422, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/invitations", "/spaces/{space}/invitations", "", [people]int{201, 403, 403, 403, 403, 201, 201, 404, 404, 401}},
	// Database only: an outsider gets an empty list.
	{"GET /api/v1/spaces/{space}/members", "/spaces/{space}/members", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404 + empty, 404 + empty, 401}},

	// {chloe} reads: her own column is her leaving.
	{"DELETE /api/v1/spaces/{space}/members/{user}", "/spaces/{space}/members/{chloe}", "", [people]int{204, 403, 204, 403, 403, 204, 404, 404, 404, 401}},
	{"PATCH /api/v1/spaces/{space}/members/{user}", "/spaces/{space}/members/{chloe}", `{"role":"admin"}`, [people]int{204, 403, 403, 403, 403, 204, 404, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/invitations", "/spaces/{space}/invitations", "", [people]int{200, 403, 403, 403, 403, 200, 200, 404, 404, 401}},
	{"DELETE /api/v1/spaces/{space}/invitations/{id}", "/spaces/{space}/invitations/{memberInvitation}", "", [people]int{204, 403, 403, 403, 403, 204, 404, 404, 404, 401}},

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
	{"POST /api/v1/spaces/{space}/categories/known", "/spaces/{space}/categories/known", `{"debtors":"some shop: Food"}`, [people]int{200, 200, 200, 200, 200, 200, 200, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/known-labels", "/spaces/{space}/known-labels", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404 + empty, 404 + empty, 401}},
	{"PUT /api/v1/spaces/{space}/known-labels", "/spaces/{space}/known-labels", `{"kind":"name","sense":"expense","label":"some shop","category_id":"{food}"}`, [people]int{204, 204, 204, 204, 204, 204, 404, 404, 404, 401}},
	{"DELETE /api/v1/spaces/{space}/known-labels", "/spaces/{space}/known-labels", `{"kind":"name","sense":"expense","label":"some shop"}`, [people]int{204, 204, 204, 204, 204, 204, 204, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/known-labels/batch", "/spaces/{space}/known-labels/batch", `{"labels":[{"kind":"name","sense":"expense","label":"kept shop"}],"category_id":"{food}"}`, [people]int{200, 200, 200, 200, 200, 200, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/known-labels/batch", "/spaces/{space}/known-labels/batch", `{"labels":[{"kind":"name","sense":"expense","label":"kept shop"}],"category_id":"{food}","past":true}`, [people]int{200, 200, 200, 200, 200, 200, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/known-labels/batch", "/spaces/{space}/known-labels/batch", `{"labels":[{"kind":"name","sense":"expense","label":"kept shop"}],"category_id":null}`, [people]int{200, 200, 200, 200, 200, 200, 404, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/known-labels/{file}", "/spaces/{space}/known-labels/debtors.yaml", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404 + empty, 404 + empty, 401}},
	// Each reads the doubts of their own accounts, and settles a payee of an account that they edit: hidden,
	// it answers like one that is not there. No name is known in the stage: who may settle is refused as stale.
	// {sharedPayee} is on the shared account, {privatePayee} on Alice's private one. Database only: an
	// outsider gets an empty list.
	{"GET /api/v1/spaces/{space}/learnt-names", "/spaces/{space}/learnt-names", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404 + empty, 404 + empty, 401}},
	{"POST /api/v1/spaces/{space}/learnt-names", "/spaces/{space}/learnt-names", `{"decisions":[{"payee_id":"{sharedPayee}","sense":"expense","category_id":"{food}","known_category_id":"{food}","once":false,"past":true}]}`, [people]int{409, 409, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/learnt-names", "/spaces/{space}/learnt-names", `{"decisions":[{"payee_id":"{privatePayee}","sense":"expense","category_id":"{food}","known_category_id":"{food}","once":true,"past":false}]}`, [people]int{409, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/learnt-names/missing", "/spaces/{space}/learnt-names/missing", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404, 404, 401}},
	{"PATCH /api/v1/spaces/{space}/categories/{id}", "/spaces/{space}/categories/{food}", `{"name":"Meals"}`, [people]int{200, 200, 200, 200, 200, 200, 404, 404, 404, 401}},
	{"DELETE /api/v1/spaces/{space}/categories/{id}", "/spaces/{space}/categories/{food}", `{"replacement":"{fees}"}`, [people]int{204, 204, 204, 204, 204, 204, 404, 404, 404, 401}},

	// {jointOp} is on the shared account, {privateOp} on Alice's private one. Outsiders without the Go checks
	// get an empty selection, sum, list or preview.
	{"GET /api/v1/spaces/{space}/operations", "/spaces/{space}/operations", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404 + empty, 404 + empty, 401}},
	// A filter on an account out of sight selects nothing, like one on an account that does not exist.
	{"GET /api/v1/spaces/{space}/operations", "/spaces/{space}/operations?account={private}&text=payee", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404 + empty, 404 + empty, 401}},
	{"GET /api/v1/spaces/{space}/operations", "/spaces/{space}/operations?alias={alias}", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404 + empty, 404 + empty, 401}},
	{"GET /api/v1/spaces/{space}/operations", "/spaces/{space}/operations?text=1&or_amount=1&amount_gte=0&amount_gt=0&amount_lte=9&amount_lt=9&amount_currency=CHF", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404 + empty, 404 + empty, 401}},
	{"POST /api/v1/spaces/{space}/operations", "/spaces/{space}/operations", `{"id":"{newOp}","account_id":"{joint}","amount":{"amount":"-1.00","currency":"CHF"},"operated_on":"2026-02-01","payee":"Bakery"}`, [people]int{201, 201, 403, 403, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/operations", "/spaces/{space}/operations", `{"id":"{newOp}","account_id":"{private}","amount":{"amount":"-1.00","currency":"CHF"},"operated_on":"2026-02-01"}`, [people]int{201, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/operations/{id}", "/spaces/{space}/operations/{jointOp}", "", [people]int{200, 200, 200, 404, 404, 404, 404, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/operations/{id}", "/spaces/{space}/operations/{privateOp}", "", [people]int{200, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"PATCH /api/v1/spaces/{space}/operations/{id}", "/spaces/{space}/operations/{jointOp}", `{"version":1,"note":"n"}`, [people]int{200, 200, 403, 404, 404, 404, 404, 404, 404, 401}},
	{"PATCH /api/v1/spaces/{space}/operations/{id}", "/spaces/{space}/operations/{privateOp}", `{"version":1,"account_id":"{joint}"}`, [people]int{200, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"DELETE /api/v1/spaces/{space}/operations/{id}", "/spaces/{space}/operations/{jointOp}", `{"version":1}`, [people]int{200, 200, 403, 404, 404, 404, 404, 404, 404, 401}},
	{"DELETE /api/v1/spaces/{space}/operations/{id}", "/spaces/{space}/operations/{privateOp}", `{"version":1}`, [people]int{200, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/operations/{id}/{action}", "/spaces/{space}/operations/{jointOp}/clear", `{"version":1}`, [people]int{200, 200, 403, 404, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/operations/{id}/{action}", "/spaces/{space}/operations/{privateOp}/cancel", `{"version":1}`, [people]int{200, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/operations/{id}/history", "/spaces/{space}/operations/{jointOp}/history", "", [people]int{200, 200, 200, 404, 404, 404, 404, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/operations/{id}/history", "/spaces/{space}/operations/{privateOp}/history", "", [people]int{200, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/payees", "/spaces/{space}/payees?prefix=hidden", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404 + empty, 404 + empty, 401}},
	{"GET /api/v1/spaces/{space}/summary", "/spaces/{space}/summary?from=2026-01-01", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404 + empty, 404 + empty, 401}},
	{"GET /api/v1/spaces/{space}/reports/spending", "/spaces/{space}/reports/spending?by=category", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404 + empty, 404 + empty, 401}},
	{"GET /api/v1/spaces/{space}/reports/spending", "/spaces/{space}/reports/spending?by=payee&account={private}", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404 + empty, 404 + empty, 401}},
	{"GET /api/v1/spaces/{space}/reports/spending", "/spaces/{space}/reports/spending?by=account", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404 + empty, 404 + empty, 401}},
	{"GET /api/v1/spaces/{space}/reports/net-worth", "/spaces/{space}/reports/net-worth?step=month&from=2026-01-01", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404 + empty, 404 + empty, 401}},
	{"GET /api/v1/spaces/{space}/reports/net-worth", "/spaces/{space}/reports/net-worth?step=month&from=2026-01-01&securities=true", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404 + empty, 404 + empty, 401}},
	// One account: its balance level misses it like an account out of sight or one that does not exist.
	{"GET /api/v1/spaces/{space}/reports/net-worth", "/spaces/{space}/reports/net-worth?step=auto&account={joint}", "", [people]int{200, 200, 200, 404, 404, 404, 404, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/reports/net-worth", "/spaces/{space}/reports/net-worth?step=auto&account={private}", "", [people]int{200, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/reports/net-worth", "/spaces/{space}/reports/net-worth?step=auto&account={newOp}", "", [people]int{404, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/reports/situation", "/spaces/{space}/reports/situation", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404 + empty, 404 + empty, 401}},
	{"GET /api/v1/spaces/{space}/reports/situation/converted", "/spaces/{space}/reports/situation/converted?currency=CHF", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404 + empty, 404 + empty, 401}},
	{"GET /api/v1/spaces/{space}/pension", "/spaces/{space}/pension?year=2026", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404 + empty, 404 + empty, 401}},
	// The tax file of the current year, which anybody of the family may ask: it holds what one reads.
	{"GET /api/v1/spaces/{space}/reports/tax", "/spaces/{space}/reports/tax", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/reports/year", "/spaces/{space}/reports/year", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/reports/tax/csv", "/spaces/{space}/reports/tax/csv?language=en", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/todo", "/spaces/{space}/todo", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/markets", "/spaces/{space}/markets", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/portfolio", "/spaces/{space}/portfolio", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404 + empty, 404 + empty, 401}},
	{"GET /api/v1/spaces/{space}/reports/forecast", "/spaces/{space}/reports/forecast?months=12", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404 + empty, 404 + empty, 401}},
	{"GET /api/v1/spaces/{space}/reports/leeway", "/spaces/{space}/reports/leeway", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404 + empty, 404 + empty, 401}},
	{"GET /api/v1/spaces/{space}/reports/rhythm", "/spaces/{space}/reports/rhythm", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404 + empty, 404 + empty, 401}},
	// So is an alias; the payees it takes are those one sees.
	{"GET /api/v1/spaces/{space}/payee-aliases", "/spaces/{space}/payee-aliases", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404 + empty, 404 + empty, 401}},
	{"POST /api/v1/spaces/{space}/payee-aliases", "/spaces/{space}/payee-aliases", `{"name":"New","starts":["new shop"]}`, [people]int{201, 201, 201, 201, 201, 201, 201, 404, 404, 401}},
	{"PUT /api/v1/spaces/{space}/payee-aliases/{id}", "/spaces/{space}/payee-aliases/{alias}", `{"name":"Modele","starts":["modele"]}`, [people]int{204, 204, 204, 204, 204, 204, 404, 404, 404, 401}},
	{"DELETE /api/v1/spaces/{space}/payee-aliases/{id}", "/spaces/{space}/payee-aliases/{alias}", "", [people]int{204, 204, 204, 204, 204, 204, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/payee-aliases/refused", "/spaces/{space}/payee-aliases/refused", `{"start":"new"}`, [people]int{204, 204, 204, 204, 204, 204, 204, 404, 404, 401}},
	// A project is the family's, as a category is; its sums are of what one reads.
	{"GET /api/v1/spaces/{space}/projects", "/spaces/{space}/projects", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404 + empty, 404 + empty, 401}},
	{"POST /api/v1/spaces/{space}/projects", "/spaces/{space}/projects", `{"name":"New","amount":{"amount":"100","currency":"CHF"}}`, [people]int{201, 201, 201, 201, 201, 201, 201, 404, 404, 401}},
	{"PATCH /api/v1/spaces/{space}/projects/{id}", "/spaces/{space}/projects/{project}", `{"closed":true}`, [people]int{204, 204, 204, 204, 204, 204, 404, 404, 404, 401}},
	{"DELETE /api/v1/spaces/{space}/projects/{id}", "/spaces/{space}/projects/{project}", "", [people]int{204, 204, 204, 204, 204, 204, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/operations/file", "/spaces/{space}/operations/file", `{"operation_ids":["{jointOp}"],"category_id":null}`, [people]int{200, 200, 403, 404, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/operations/move", "/spaces/{space}/operations/move", `{"operation_ids":["{privateSpent}"],"account_id":"{joint}"}`, [people]int{204, 404, 403, 403, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/operations/file", "/spaces/{space}/operations/file", `{"operation_ids":["{jointOp}","{privateOp}"],"project_id":"{project}"}`, [people]int{200, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/operations/file/preview", "/spaces/{space}/operations/file/preview", `{"operation_ids":["{jointOp}"],"known_names":true}`, [people]int{200, 200, 403 + empty, 404, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/operations/file/preview", "/spaces/{space}/operations/file/preview", `{"operation_ids":["{jointOp}","{privateOp}"],"known_names":true}`, [people]int{200, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	// A category is the family's, so anybody of it asks; the amounts are of what one reads. A budget line is
	// for who sees the budget, and a line that is not of it is missing.
	{"GET /api/v1/spaces/{space}/reports/running", "/spaces/{space}/reports/running?category={fees}&side=spent&currency=CHF", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/reports/running", "/spaces/{space}/reports/running?budget={budget}&line={budgetLine}", "", [people]int{200, 200, 200, 404, 404, 404, 404, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/reports/running", "/spaces/{space}/reports/running?budget={budget}&line={newOp}", "", [people]int{404, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	// Everyone exports what they see, in their own space too.
	{"POST /api/v1/spaces/{space}/export", "/spaces/{space}/export", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/undo", "/spaces/{space}/undo", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404 + empty, 404 + empty, 401}},
	// {actionRef} is Alice's last action: to anyone else it is not theirs to undo.
	{"POST /api/v1/spaces/{space}/undo", "/spaces/{space}/undo", `{"action_ref":"{actionRef}"}`, [people]int{200, 409, 409, 409, 409, 409, 409, 404, 404, 401}},

	// {transferIn} is the arrival, on the shared account, of a transfer from {transferOut}, on an
	// account of Alice alone: whoever reads the arrival learns nothing of the departure.
	{"GET /api/v1/spaces/{space}/operations/{id}", "/spaces/{space}/operations/{transferIn}", "", [people]int{200, 200, 200, 404, 404, 404, 404, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/operations/{id}", "/spaces/{space}/operations/{transferOut}", "", [people]int{200, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/operations/{id}/history", "/spaces/{space}/operations/{transferIn}/history", "", [people]int{200, 200, 200, 404, 404, 404, 404, 404, 404, 401}},
	{"PATCH /api/v1/spaces/{space}/operations/{id}", "/spaces/{space}/operations/{transferIn}", `{"version":1,"amount":{"amount":"1.00","currency":"CHF"}}`, [people]int{409, 409, 403, 404, 404, 404, 404, 404, 404, 401}},
	// Database only: the dry run of a reader names the operation that they read, and no other.
	{"GET /api/v1/spaces/{space}/operations/{id}/deletion", "/spaces/{space}/operations/{transferIn}/deletion", "", [people]int{200, 200, 403 + empty, 404, 404, 404, 404, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/operations/{id}/deletion", "/spaces/{space}/operations/{transferOut}/deletion", "", [people]int{200, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"DELETE /api/v1/spaces/{space}/operations/{id}", "/spaces/{space}/operations/{transferIn}", `{"version":1}`, [people]int{200, 200, 403, 404, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/operations/{id}/unlink", "/spaces/{space}/operations/{transferIn}/unlink", `{"version":1}`, [people]int{200, 200, 403, 404, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/operations/{id}/unlink", "/spaces/{space}/operations/{transferOut}/unlink", `{"version":2}`, [people]int{200, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	// Bruno and Chloe have rights on the spare account {empty} too.
	// {loan} is shared like the spare accounts and paid from Alice's private account, which nobody else learns.
	// Database only: the balance level gets the capital, which is its balance, and no terms.
	{"GET /api/v1/spaces/{space}/accounts/{id}/loan", "/spaces/{space}/accounts/{loan}/loan", "", [people]int{200, 200, 200, 403 + empty, 404, 404, 404, 404, 404, 401}},
	{"PUT /api/v1/spaces/{space}/accounts/{id}/loan", "/spaces/{space}/accounts/{loan}/loan", `{"kind":"interest","every_months":3,"first_on":"2026-02-01","insurance":{"amount":"0.00","currency":"CHF"},"rates":[{"from_on":"2026-01-01","rate":"2"}]}`, [people]int{204, 403, 403, 403, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/accounts/{id}/loan/instalments", "/spaces/{space}/accounts/{loan}/loan/instalments", `{"day":"2026-02-01","date":"2026-02-01","paid":{"amount":"101.00","currency":"CHF"},"interest":{"amount":"1.00","currency":"CHF"},"insurance":{"amount":"0.00","currency":"CHF"},"expense_id":"{newExpense}","id":"{newTransfer}","out_id":"{newOut}","in_id":"{newIn}","from":"{joint}"}`, [people]int{201, 201, 403, 403, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/accounts/{id}/loan/instalments", "/spaces/{space}/accounts/{loan}/loan/instalments", `{"day":"2026-02-01","date":"2026-02-01","paid":{"amount":"101.00","currency":"CHF"},"interest":{"amount":"1.00","currency":"CHF"},"insurance":{"amount":"0.00","currency":"CHF"},"expense_id":"{newExpense}","id":"{newTransfer}","out_id":"{newOut}","in_id":"{newIn}","from":"{private}"}`, [people]int{201, 404, 403, 403, 404, 404, 404, 404, 404, 401}},
	// {jointSpent} is claimed, and was partly paid back on Alice's private account, which nobody else learns.
	// Database only: an outsider gets an empty list.
	{"GET /api/v1/spaces/{space}/claims", "/spaces/{space}/claims?all=true", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404 + empty, 404 + empty, 401}},
	{"GET /api/v1/spaces/{space}/operations/{id}/claims", "/spaces/{space}/operations/{jointSpent}/claims", "", [people]int{200, 200, 200, 404, 404, 404, 404, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/operations/{id}/claims", "/spaces/{space}/operations/{jointRefund}/claims", "", [people]int{200, 200, 200, 404, 404, 404, 404, 404, 404, 401}},
	{"PUT /api/v1/spaces/{space}/operations/{id}/claim", "/spaces/{space}/operations/{jointSpent}/claim", `{"amount":{"amount":"4.00","currency":"CHF"}}`, [people]int{204, 204, 403, 404, 404, 404, 404, 404, 404, 401}},
	{"DELETE /api/v1/spaces/{space}/operations/{id}/claim", "/spaces/{space}/operations/{jointSpent}/claim", "", [people]int{204, 204, 403, 404, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/operations/{id}/claim/{action}", "/spaces/{space}/operations/{jointSpent}/claim/close", "", [people]int{204, 204, 403, 404, 404, 404, 404, 404, 404, 401}},
	{"PUT /api/v1/spaces/{space}/operations/{id}/refunds", "/spaces/{space}/operations/{jointRefund}/refunds", `{"links":[{"operation_id":"{jointSpent}","amount":{"amount":"1.00","currency":"CHF"}}]}`, [people]int{204, 204, 403, 404, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/transfers", "/spaces/{space}/transfers", `{"id":"{newOp}","out_id":"{newOut}","in_id":"{newIn}","from":"{joint}","to":"{empty}","sent":{"amount":"3.00","currency":"CHF"},"received":{"amount":"3.00","currency":"CHF"},"date":"2026-02-01"}`, [people]int{201, 201, 403, 403, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/transfers", "/spaces/{space}/transfers", `{"id":"{newOp}","out_id":"{newOut}","in_id":"{newIn}","from":"{private}","to":"{joint}","sent":{"amount":"3.00","currency":"CHF"},"received":{"amount":"3.00","currency":"CHF"},"date":"2026-02-01"}`, [people]int{201, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	// The hidden departure's id answers like any id in use.
	{"POST /api/v1/spaces/{space}/transfers", "/spaces/{space}/transfers", `{"id":"{newOp}","out_id":"{transferOut}","in_id":"{newIn}","from":"{joint}","to":"{empty}","sent":{"amount":"3.00","currency":"CHF"},"received":{"amount":"3.00","currency":"CHF"},"date":"2026-02-01"}`, [people]int{409, 409, 403, 403, 404, 404, 404, 404, 404, 401}},
	{"PATCH /api/v1/spaces/{space}/transfers/{id}", "/spaces/{space}/transfers/{transfer}", `{"out_version":2,"in_version":1,"note":"n"}`, [people]int{200, 409, 403, 404, 404, 404, 404, 404, 404, 401}},

	// Tying takes two accounts that one edits: the hidden departure answers like one that is not there. The two sides of
	// the seed are tied already. Database only: an outsider gets an empty list.
	{"GET /api/v1/spaces/{space}/reconcile", "/spaces/{space}/reconcile", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404 + empty, 404 + empty, 401}},
	{"POST /api/v1/spaces/{space}/reconcile", "/spaces/{space}/reconcile", `{"pairs":[{"left":"{transferOut}","right":"{transferIn}","versions":[2,1]}]}`, [people]int{409, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"PUT /api/v1/spaces/{space}/reconcile/refused/{one}/{two}", "/spaces/{space}/reconcile/refused/{jointOp}/{transferIn}", "", [people]int{204, 204, 403, 404, 404, 404, 404, 404, 404, 401}},
	{"PUT /api/v1/spaces/{space}/reconcile/refused/{one}/{two}", "/spaces/{space}/reconcile/refused/{privateOp}/{jointOp}", "", [people]int{204, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"DELETE /api/v1/spaces/{space}/reconcile/refused/{one}/{two}", "/spaces/{space}/reconcile/refused/{jointOp}/{transferIn}", "", [people]int{204, 204, 204, 404, 404, 404, 404, 404, 404, 401}},

	// What comes back is computed from the accounts that one reads; setting it aside is personal, and
	// {privatePayee} is Alice's: hidden, it answers like one that is not there. Database only: an outsider
	// of the space gets no list at all, and the balance level learns nothing.
	{"GET /api/v1/spaces/{space}/regulars", "/spaces/{space}/regulars", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404, 404, 401}},
	{"PUT /api/v1/spaces/{space}/regulars/ignored/{account}/{payee}", "/spaces/{space}/regulars/ignored/{joint}/{sharedPayee}", "", [people]int{204, 204, 204, 403, 404, 404, 404, 404, 404, 401}},
	{"PUT /api/v1/spaces/{space}/regulars/ignored/{account}/{payee}", "/spaces/{space}/regulars/ignored/{joint}/{privatePayee}", "", [people]int{204, 404, 404, 403, 404, 404, 404, 404, 404, 401}},
	{"PUT /api/v1/spaces/{space}/regulars/ignored/{account}/{payee}", "/spaces/{space}/regulars/ignored/{private}/{privatePayee}", "", [people]int{204, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"DELETE /api/v1/spaces/{space}/regulars/ignored/{account}/{payee}", "/spaces/{space}/regulars/ignored/{joint}/{sharedPayee}", "", [people]int{204, 204, 204, 403, 404, 404, 404, 404, 404, 401}},
	{"DELETE /api/v1/spaces/{space}/regulars/ignored/{account}/{payee}", "/spaces/{space}/regulars/ignored/{private}/{privatePayee}", "", [people]int{204, 404, 404, 404, 404, 404, 404, 404, 404, 401}},

	// {jointSeries} is on the shared account, {privateSeries} on Alice's private one, {transferSeries} goes
	// from the private one to the shared one: whoever reads one side learns nothing of it. Database only:
	// an outsider of the space gets no list at all.
	{"GET /api/v1/spaces/{space}/schedules", "/spaces/{space}/schedules?until=2100-06-01", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/schedules", "/spaces/{space}/schedules", `{"id":"{newOp}","account_id":"{joint}","amount":{"amount":"-1.00","currency":"CHF"},"every":1,"unit":"month","start":"2100-01-01"}`, [people]int{201, 201, 403, 403, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/schedules", "/spaces/{space}/schedules", `{"id":"{newOp}","from_operation":"{privateOp}","every":1,"unit":"month"}`, [people]int{201, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"PATCH /api/v1/spaces/{space}/schedules/{id}", "/spaces/{space}/schedules/{jointSeries}", `{"version":1,"amount":{"amount":"-2.00","currency":"CHF"},"every":1,"unit":"month","start":"2100-01-01"}`, [people]int{200, 200, 403, 404, 404, 404, 404, 404, 404, 401}},
	{"PATCH /api/v1/spaces/{space}/schedules/{id}", "/spaces/{space}/schedules/{privateSeries}", `{"version":1,"amount":{"amount":"-2.00","currency":"CHF"},"every":1,"unit":"month","start":"2100-01-01"}`, [people]int{200, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"PATCH /api/v1/spaces/{space}/schedules/{id}", "/spaces/{space}/schedules/{transferSeries}", `{"version":1,"amount":{"amount":"2.00","currency":"CHF"},"received":{"amount":"2.00","currency":"CHF"},"every":1,"unit":"month","start":"2100-01-01"}`, [people]int{200, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"DELETE /api/v1/spaces/{space}/schedules/{id}", "/spaces/{space}/schedules/{jointSeries}", `{"version":1}`, [people]int{204, 204, 403, 404, 404, 404, 404, 404, 404, 401}},
	{"DELETE /api/v1/spaces/{space}/schedules/{id}", "/spaces/{space}/schedules/{transferSeries}", `{"version":1}`, [people]int{204, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	// A minimum is personal: whoever sees the balance sets one.
	{"PUT /api/v1/spaces/{space}/accounts/{id}/minimum", "/spaces/{space}/accounts/{joint}/minimum", `{"minimum":{"amount":"10.00","currency":"CHF"}}`, [people]int{204, 204, 204, 204, 404, 404, 404, 404, 404, 401}},
	{"PUT /api/v1/spaces/{space}/accounts/{id}/minimum", "/spaces/{space}/accounts/{private}/minimum", `{"minimum":null}`, [people]int{204, 404, 404, 404, 404, 404, 404, 404, 404, 401}},

	// The copy that a device keeps. Database only: an outsider gets an empty one.
	{"GET /api/v1/spaces/{space}/copy", "/spaces/{space}/copy", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404 + empty, 404 + empty, 401}},

	// {jointLogo} and {privateLogo} are those of the two accounts, {payeeLogo} that of the payee of Alice's
	// private account, {sharedLogo} that of the payee of the shared one, which every member sees. No row
	// searches a site: PUT sends an image.
	{"PUT /api/v1/spaces/{space}/accounts/{id}/logo", "/spaces/{space}/accounts/{joint}/logo", `{"image":"{png}"}`, [people]int{200, 403, 403, 403, 404, 404, 404, 404, 404, 401}},
	{"PUT /api/v1/spaces/{space}/accounts/{id}/logo", "/spaces/{space}/accounts/{private}/logo", `{"image":"{png}"}`, [people]int{200, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	// Database only: who sees the account without holding it removes nothing.
	{"DELETE /api/v1/spaces/{space}/accounts/{id}/logo", "/spaces/{space}/accounts/{joint}/logo", "", [people]int{204, 403 + empty, 403 + empty, 403 + empty, 404, 404, 404, 404, 404, 401}},
	{"DELETE /api/v1/spaces/{space}/accounts/{id}/logo", "/spaces/{space}/accounts/{private}/logo", "", [people]int{204, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"PUT /api/v1/spaces/{space}/payees/{id}/logo", "/spaces/{space}/payees/{sharedPayee}/logo", `{"image":"{png}"}`, [people]int{200, 200, 200, 200, 200, 200, 404, 404, 404, 401}},
	{"PUT /api/v1/spaces/{space}/payees/{id}/logo", "/spaces/{space}/payees/{privatePayee}/logo", `{"image":"{png}"}`, [people]int{200, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"DELETE /api/v1/spaces/{space}/payees/{id}/logo", "/spaces/{space}/payees/{sharedPayee}/logo", "", [people]int{204, 204, 204, 204, 204, 204, 404, 404, 404, 401}},
	{"DELETE /api/v1/spaces/{space}/payees/{id}/logo", "/spaces/{space}/payees/{privatePayee}/logo", "", [people]int{204, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/logos/{logo}", "/spaces/{space}/logos/{jointLogo}", "", [people]int{200, 200, 200, 200, 404, 404, 404, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/logos/{logo}", "/spaces/{space}/logos/{privateLogo}", "", [people]int{200, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/logos/{logo}", "/spaces/{space}/logos/{payeeLogo}", "", [people]int{200, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/logos/{logo}", "/spaces/{space}/logos/{sharedLogo}", "", [people]int{200, 200, 200, 200, 200, 200, 404, 404, 404, 401}},

	// A search of sites is its starter's alone; none runs in the stage, so no one has an item.
	// Database only: an outsider reads and stops nothing.
	{"POST /api/v1/spaces/{space}/logos/search", "/spaces/{space}/logos/search", "", [people]int{202, 202, 202, 202, 202, 202, 202, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/logos/search", "/spaces/{space}/logos/search", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404 + empty, 404 + empty, 401}},
	{"DELETE /api/v1/spaces/{space}/logos/search", "/spaces/{space}/logos/search", "", [people]int{204, 204, 204, 204, 204, 204, 204, 404 + empty, 404 + empty, 401}},
	{"PUT /api/v1/spaces/{space}/logos/search/{item}", "/spaces/{space}/logos/search/{newOp}", `{"site":"found.example.org"}`, [people]int{404, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/logos/search/{item}/image", "/spaces/{space}/logos/search/{newOp}/image", "", [people]int{404, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/logos/search/apply", "/spaces/{space}/logos/search/apply", `{"apply":["{newOp}"],"refuse":[]}`, [people]int{200, 200, 200, 200, 200, 200, 200, 404, 404, 401}},

	// Imports are their author's alone: the preview {digest} and the import {done} are Alice's. Every member
	// sends files of their own; {camt} names the IBAN of Alice's private account, which matches for her only.
	{"GET /api/v1/spaces/{space}/history", "/spaces/{space}/history", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404 + empty, 404 + empty, 401}},
	{"POST /api/v1/spaces/{space}/imports", "/spaces/{space}/imports", `{"name":"own.xml","data":"{camt}"}`, [people]int{200, 200, 200, 200, 200, 200, 200, 404, 404, 401}},
	// Database only: an outsider gets an empty list, and drops nothing.
	{"GET /api/v1/spaces/{space}/imports", "/spaces/{space}/imports", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404 + empty, 404 + empty, 401}},
	{"DELETE /api/v1/spaces/{space}/imports/preview", "/spaces/{space}/imports/preview", "", [people]int{204, 204, 204, 204, 204, 204, 204, 404 + empty, 404 + empty, 401}},
	{"GET /api/v1/spaces/{space}/imports/preview", "/spaces/{space}/imports/preview", "", [people]int{200, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/imports/preview/rows", "/spaces/{space}/imports/preview/rows", "", [people]int{200, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"PATCH /api/v1/spaces/{space}/imports/preview", "/spaces/{space}/imports/preview", `{"rows":[{"position":1,"choice":{"ignore":true}}]}`, [people]int{200, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/imports/preview/commit", "/spaces/{space}/imports/preview/commit", `{"digest":"{digest}"}`, [people]int{200, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"DELETE /api/v1/spaces/{space}/imports/{id}", "/spaces/{space}/imports/{done}", "", [people]int{204, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/imports/preview/suggestions", "/spaces/{space}/imports/preview/suggestions", "", [people]int{200, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	// Rules are their author's alone: the one of the stage is Alice's.
	{"GET /api/v1/spaces/{space}/import-rules", "/spaces/{space}/import-rules", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404 + empty, 404 + empty, 401}},
	{"POST /api/v1/spaces/{space}/import-rules", "/spaces/{space}/import-rules", `{"rule":{"text":"shop","sense":"expense","category_id":"{food}"},"apply":true}`, [people]int{200, 200, 200, 200, 200, 200, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/import-rules/preview", "/spaces/{space}/import-rules/preview", `{"rule":{"text":"shop","sense":"expense","category_id":"{food}"},"apply":true}`, [people]int{200, 200, 200, 200, 200, 200, 404, 404, 404, 401}},
	{"PUT /api/v1/spaces/{space}/import-rules/{id}", "/spaces/{space}/import-rules/{rule}", `{"rule":{"text":"shop","sense":"expense","category_id":"{food}"},"apply":true}`, [people]int{200, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"DELETE /api/v1/spaces/{space}/import-rules/{id}", "/spaces/{space}/import-rules/{rule}", "", [people]int{204, 404, 404, 404, 404, 404, 404, 404, 404, 401}},

	// The shared account has a validated statement {jointDone}, then a draft {jointDraft}; the spare one a
	// draft {emptyDraft}; Alice's savings, of which Dana sees the balance, a validated one {savingsDone}.
	{"GET /api/v1/spaces/{space}/accounts/{id}/statements", "/spaces/{space}/accounts/{joint}/statements", "", [people]int{200, 200, 200, 403, 404, 404, 404, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/accounts/{id}/statements", "/spaces/{space}/accounts/{private}/statements", "", [people]int{200, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/accounts/{id}/statements", "/spaces/{space}/accounts/{euros}/statements", `{"to_on":"2026-02-28","closing":{"amount":"1.00","currency":"EUR"}}`, [people]int{201, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/accounts/{id}/statements", "/spaces/{space}/accounts/{closed}/statements", `{"to_on":"2026-02-28","closing":{"amount":"0","currency":"CHF"}}`, [people]int{409, 409, 403, 403, 404, 404, 404, 404, 404, 401}},
	// {private} and {joint} are accounts of securities: no new statement, for who could have made one.
	{"POST /api/v1/spaces/{space}/accounts/{id}/statements", "/spaces/{space}/accounts/{private}/statements", `{"to_on":"2026-02-28","closing":{"amount":"1.00","currency":"CHF"}}`, [people]int{422, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/accounts/{id}/statements", "/spaces/{space}/accounts/{joint}/statements", `{"to_on":"2026-03-31","closing":{"amount":"1.00","currency":"CHF"}}`, [people]int{422, 422, 403, 403, 404, 404, 404, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/statements/{id}", "/spaces/{space}/statements/{jointDraft}", "", [people]int{200, 200, 200, 404, 404, 404, 404, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/statements/{id}", "/spaces/{space}/statements/{savingsDone}", "", [people]int{200, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"PUT /api/v1/spaces/{space}/statements/{id}/ticks", "/spaces/{space}/statements/{jointDraft}/ticks", `{"operation_ids":["{jointOp}"],"ticked":true}`, [people]int{200, 200, 403, 404, 404, 404, 404, 404, 404, 401}},
	// An operation of an account out of sight answers like one that does not exist.
	{"PUT /api/v1/spaces/{space}/statements/{id}/ticks", "/spaces/{space}/statements/{jointDraft}/ticks", `{"operation_ids":["{privateOp}"],"ticked":true}`, [people]int{404, 404, 403, 404, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/statements/{id}/close", "/spaces/{space}/statements/{emptyDraft}/close", "", [people]int{200, 200, 403, 404, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/statements/{id}/adjust", "/spaces/{space}/statements/{loanDraft}/adjust", `{"amount":{"amount":"5.00","currency":"CHF"}}`, [people]int{200, 200, 403, 404, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/statements/{id}/adjust", "/spaces/{space}/statements/{jointDraft}/adjust", `{"amount":{"amount":"5.00","currency":"CHF"}}`, [people]int{422, 422, 403, 404, 404, 404, 404, 404, 404, 401}},
	{"DELETE /api/v1/spaces/{space}/statements/{id}", "/spaces/{space}/statements/{jointDraft}", "", [people]int{204, 204, 403, 404, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/statements/{id}/unlock", "/spaces/{space}/statements/{savingsDone}/unlock", "", [people]int{200, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	// Its account has a draft: the holder drops it first.
	{"POST /api/v1/spaces/{space}/statements/{id}/unlock", "/spaces/{space}/statements/{jointDone}/unlock", "", [people]int{409, 403, 403, 404, 404, 404, 404, 404, 404, 401}},

	// {line} is a bank line of the shared account that nothing is linked to; {linkedOp} has one.
	{"GET /api/v1/spaces/{space}/accounts/{id}/bank-lines", "/spaces/{space}/accounts/{joint}/bank-lines", "", [people]int{200, 200, 200, 403, 404, 404, 404, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/accounts/{id}/bank-lines", "/spaces/{space}/accounts/{private}/bank-lines", "", [people]int{200, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/bank-lines/{id}", "/spaces/{space}/bank-lines/{line}", "", [people]int{200, 200, 200, 404, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/bank-lines/{id}/link", "/spaces/{space}/bank-lines/{line}/link", `{"operations":[{"id":"{jointOp}","version":1,"amount":{"amount":"-4.00","currency":"CHF"}}]}`, [people]int{200, 200, 403, 404, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/bank-lines/{id}/operation", "/spaces/{space}/bank-lines/{line}/operation", `{"payee":"Shop"}`, [people]int{201, 201, 403, 404, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/operations/{id}/detach", "/spaces/{space}/operations/{linkedOp}/detach", `{"version":1}`, [people]int{200, 200, 403, 404, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/operations/{id}/split", "/spaces/{space}/operations/{linkedOp}/split", `{"version":1,"line_ids":["{splitLine}"]}`, [people]int{200, 200, 403, 404, 404, 404, 404, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/categories/{id}/merge", "/spaces/{space}/categories/{food}/merge?into={fees}", "", [people]int{200, 200, 200, 200, 200, 200, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/categories/{id}/merge", "/spaces/{space}/categories/{food}/merge", `{"into":"{fees}"}`, [people]int{204, 204, 204, 204, 204, 204, 404, 404, 404, 401}},
	// Database only: an outsider gets an empty list.
	{"GET /api/v1/spaces/{space}/payees/all", "/spaces/{space}/payees/all", "", [people]int{200, 200, 200, 200, 200, 200, 200, 404 + empty, 404 + empty, 401}},
	{"PATCH /api/v1/spaces/{space}/payees/{id}", "/spaces/{space}/payees/{sharedPayee}", `{"name":"Renamed"}`, [people]int{204, 204, 204, 204, 204, 204, 404, 404, 404, 401}},
	{"PATCH /api/v1/spaces/{space}/payees/{id}", "/spaces/{space}/payees/{privatePayee}", `{"name":"Renamed"}`, [people]int{204, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/payees/{id}/merge", "/spaces/{space}/payees/{privatePayee}/merge?into={sharedPayee}", "", [people]int{200, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/payees/{id}/merge", "/spaces/{space}/payees/{privatePayee}/merge", `{"into":"{sharedPayee}"}`, [people]int{204, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	// Budgets: seen by who it is shared with while they read its accounts, written by the owner. Goals are
	// their owner's alone. Without the Go checks a proposal holds no operation that one does not read.
	{"GET /api/v1/spaces/{space}/budgets", "/spaces/{space}/budgets", ``, [people]int{200, 200, 200, 200, 200, 200, 200, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/budgets", "/spaces/{space}/budgets", `{"name":"New","currency":"CHF","account_ids":["{joint}"]}`, [people]int{201, 201, 201, 403, 404, 404, 404, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/budgets/proposal", "/spaces/{space}/budgets/proposal?currency=CHF&account={joint}", ``, [people]int{200, 200, 200, 403 + empty, 404 + empty, 404 + empty, 404 + empty, 404, 404, 401}},
	{"PATCH /api/v1/spaces/{space}/budgets/{id}", "/spaces/{space}/budgets/{budget}", `{"name":"Other"}`, [people]int{204, 403, 403, 404, 404, 404, 404, 404, 404, 401}},
	{"DELETE /api/v1/spaces/{space}/budgets/{id}", "/spaces/{space}/budgets/{budget}", ``, [people]int{204, 403, 403, 404, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/budgets/{id}/lines", "/spaces/{space}/budgets/{budget}/lines", `{"category_id":"{fees}","side":"spent","amount":{"amount":"100.00","currency":"CHF"},"every":1,"unit":"month","starts_on":"2026-01-01"}`, [people]int{204, 403, 403, 404, 404, 404, 404, 404, 404, 401}},
	{"PATCH /api/v1/spaces/{space}/budgets/{id}/lines/{line}", "/spaces/{space}/budgets/{budget}/lines/{budgetLine}", `{"amount":{"amount":"100.00","currency":"CHF"}}`, [people]int{204, 403, 403, 404, 404, 404, 404, 404, 404, 401}},
	{"DELETE /api/v1/spaces/{space}/budgets/{id}/lines/{line}", "/spaces/{space}/budgets/{budget}/lines/{budgetLine}", ``, [people]int{204, 403, 403, 404, 404, 404, 404, 404, 404, 401}},
	{"PUT /api/v1/spaces/{space}/budgets/{id}/shares", "/spaces/{space}/budgets/{budget}/shares", `{"user_ids":["{chloe}"]}`, [people]int{204, 403, 403, 404, 404, 404, 404, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/operations", "/spaces/{space}/operations?budget={budget}&line={budgetLine}", ``, [people]int{200, 200, 200, 404, 404, 404, 404, 404, 404, 401}},
	// Saved reports are their author's alone.
	{"GET /api/v1/spaces/{space}/reports/saved", "/spaces/{space}/reports/saved", ``, [people]int{200, 200, 200, 200, 200, 200, 200, 404 + empty, 404 + empty, 401}},
	{"POST /api/v1/spaces/{space}/reports/saved", "/spaces/{space}/reports/saved", `{"name":"New","period":"month","back":1,"side":"spent","by":"category","account_ids":["{joint}"]}`, [people]int{201, 201, 201, 403, 404, 404, 404, 404, 404, 401}},
	{"PATCH /api/v1/spaces/{space}/reports/saved/{id}", "/spaces/{space}/reports/saved/{savedReport}", `{"name":"Other"}`, [people]int{204, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"DELETE /api/v1/spaces/{space}/reports/saved/{id}", "/spaces/{space}/reports/saved/{savedReport}", ``, [people]int{204, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/goals", "/spaces/{space}/goals", ``, [people]int{200, 200, 200, 200, 200, 200, 200, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/goals", "/spaces/{space}/goals", `{"name":"New","account_id":"{joint}","target":{"amount":"100.00","currency":"CHF"},"set_aside":{"amount":"10.00","currency":"CHF"}}`, [people]int{201, 201, 201, 403, 404, 404, 404, 404, 404, 401}},
	{"PATCH /api/v1/spaces/{space}/goals/{id}", "/spaces/{space}/goals/{goal}", `{"name":"Other","account_id":"{joint}","target":{"amount":"100.00","currency":"CHF"},"set_aside":null,"every_months":null}`, [people]int{204, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"DELETE /api/v1/spaces/{space}/goals/{id}", "/spaces/{space}/goals/{goal}", ``, [people]int{204, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/goals/{id}/set-aside", "/spaces/{space}/goals/{goal}/set-aside", `{"version":2}`, [people]int{204, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/goals/{id}/paid", "/spaces/{space}/goals/{goal}/paid", `{"version":2,"amount":{"amount":"10.00","currency":"CHF"}}`, [people]int{204, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/goals/{id}/undo", "/spaces/{space}/goals/{goal}/undo", `{"version":2}`, [people]int{204, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"GET /api/v1/me/tokens", "", "", [people]int{200, 200, 200, 200, 200, 200, 200, 200, 200, 401}},
	// A token is for a family of one's own.
	{"POST /api/v1/me/tokens", "", `{"name":"assistant","space_id":"{space}"}`, [people]int{201, 201, 201, 201, 201, 201, 201, 404, 404, 401}},
	{"DELETE /api/v1/me/tokens/{id}", "/me/tokens/{aliceToken}", "", [people]int{204, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	// {jointHolding} is a position of the shared account, {privateHolding} one of Alice's private one;
	// {jointTrade} and {privateTrade} are their movements. Below the read level there is no position.
	{"GET /api/v1/spaces/{space}/accounts/{id}/portfolio", "/spaces/{space}/accounts/{joint}/portfolio", "", [people]int{200, 200, 200, 403 + empty, 404, 404, 404, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/accounts/{id}/portfolio", "/spaces/{space}/accounts/{private}/portfolio", "", [people]int{200, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/holdings", "/spaces/{space}/holdings", `{"id":"{newHolding}","account_id":"{joint}","name":"New","symbol":"NEW","nature":"crypto","currency":"CHF"}`, [people]int{201, 201, 403, 403, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/holdings", "/spaces/{space}/holdings", `{"id":"{newHolding}","account_id":"{private}","name":"New","symbol":"NEW","nature":"crypto","currency":"CHF"}`, [people]int{201, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/holdings/{id}", "/spaces/{space}/holdings/{jointHolding}", "", [people]int{200, 200, 200, 404, 404, 404, 404, 404, 404, 401}},
	{"GET /api/v1/spaces/{space}/holdings/{id}", "/spaces/{space}/holdings/{privateHolding}", "", [people]int{200, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"PATCH /api/v1/spaces/{space}/holdings/{id}", "/spaces/{space}/holdings/{jointHolding}", `{"name":"Renamed"}`, [people]int{200, 200, 403, 404, 404, 404, 404, 404, 404, 401}},
	{"DELETE /api/v1/spaces/{space}/holdings/{id}", "/spaces/{space}/holdings/{emptyHolding}", "", [people]int{204, 204, 403, 404, 404, 404, 404, 404, 404, 401}},
	// The source of the stage finds nothing.
	{"POST /api/v1/spaces/{space}/holdings/{id}/quote-search", "/spaces/{space}/holdings/{jointHolding}/quote-search", `{}`, [people]int{200, 200, 403, 404, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/holdings/{id}/quote-search", "/spaces/{space}/holdings/{privateHolding}/quote-search", `{}`, [people]int{200, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/accounts/{id}/quote-search", "/spaces/{space}/accounts/{joint}/quote-search", `{"query":"BTC"}`, [people]int{200, 200, 403, 403, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/accounts/{id}/quote-search", "/spaces/{space}/accounts/{private}/quote-search", `{"query":"BTC"}`, [people]int{200, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"PUT /api/v1/spaces/{space}/holdings/{id}/prices", "/spaces/{space}/holdings/{jointHolding}/prices", `{"day":"2026-02-02","price":"4.5"}`, [people]int{204, 204, 403, 404, 404, 404, 404, 404, 404, 401}},
	{"PUT /api/v1/spaces/{space}/holdings/{id}/prices", "/spaces/{space}/holdings/{privateHolding}/prices", `{"day":"2026-02-02","price":"4.5"}`, [people]int{204, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"DELETE /api/v1/spaces/{space}/holdings/{id}/prices", "/spaces/{space}/holdings/{emptyHolding}/prices", `{"day":"2026-02-02"}`, [people]int{204, 204, 403, 404, 404, 404, 404, 404, 404, 401}},
	// A line of a holding that one may not change is one of no holding.
	{"POST /api/v1/spaces/{space}/prices", "/spaces/{space}/prices", `{"data":"symbol;day;price;currency\nHID1;2026-02-02;1;CHF\n"}`, [people]int{200, 200, 200, 200, 200, 200, 200, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/trades", "/spaces/{space}/trades", `{"id":"{newTrade}","holding_id":"{jointHolding}","day":"2026-02-02","kind":"buy","quantity":"1","amount":{"amount":"2.00","currency":"CHF"}}`, [people]int{201, 201, 403, 404, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/trades", "/spaces/{space}/trades", `{"id":"{newTrade}","holding_id":"{privateHolding}","day":"2026-02-02","kind":"buy","quantity":"1","amount":{"amount":"2.00","currency":"CHF"}}`, [people]int{201, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	// With the opening moved in the same write: for the holder alone.
	{"POST /api/v1/spaces/{space}/trades", "/spaces/{space}/trades", `{"id":"{newTrade}","holding_id":"{jointHolding}","day":"2025-12-02","kind":"buy","quantity":"1","amount":{"amount":"2.00","currency":"CHF"},"opening":{"date":"2025-12-01","balance":{"amount":"82000.13","currency":"CHF"},"was_date":"2026-01-01","was_balance":{"amount":"82000.13","currency":"CHF"}}}`, [people]int{201, 403, 403, 404, 404, 404, 404, 404, 404, 401}},
	{"PUT /api/v1/spaces/{space}/trades/{id}", "/spaces/{space}/trades/{jointTrade}", `{"version":1,"holding_id":"{jointHolding}","day":"2026-02-02","kind":"in","quantity":"2","amount":{"amount":"2.00","currency":"CHF"}}`, [people]int{200, 200, 403, 404, 404, 404, 404, 404, 404, 401}},
	{"DELETE /api/v1/spaces/{space}/trades/{id}", "/spaces/{space}/trades/{jointTrade}", `{"version":1}`, [people]int{204, 204, 403, 404, 404, 404, 404, 404, 404, 401}},
	{"DELETE /api/v1/spaces/{space}/trades/{id}", "/spaces/{space}/trades/{privateTrade}", `{"version":1}`, [people]int{204, 404, 404, 404, 404, 404, 404, 404, 404, 401}},
	{"POST /api/v1/spaces/{space}/trades/{id}/{action}", "/spaces/{space}/trades/{jointTrade}/cancel", `{"version":1}`, [people]int{200, 200, 403, 404, 404, 404, 404, 404, 404, 401}},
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
	first := newStage(t, skipChecks)
	for _, r := range matrix {
		t.Run(r.route, func(t *testing.T) {
			t.Parallel()
			var s *stage
			for person := range people {
				if s == nil {
					s = first.copy(t)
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
