package httpapi

import (
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"uuid"

	"github.com/fjacquet/talent/internal/auth"
	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/store"
	"github.com/go-chi/httprate"
	"github.com/jackc/pgx/v5/pgconn"
)

const (
	sessionCookie  = "__Host-talent"
	ceremonyCookie = "__Host-talent-ceremony"
)

type api struct {
	auth    *auth.Service
	app     *store.Store
	ledger  *ledger.Service
	log     *slog.Logger
	limiter *httprate.RateLimiter
	// searches and uploads count the logo searches and images of each person.
	searches, uploads *httprate.RateLimiter
	// quoting counts what a person makes the server ask the source of quotes.
	quoting *httprate.RateLimiter
	// puts holds one place for each change of logo being handled.
	puts chan struct{}
	// imports counts the files of each person; reading holds one place for each being read.
	imports *httprate.RateLimiter
	// suggest asks the AI service, nil without one; suggested counts the questions of each family.
	suggest   func(context.Context, []string, []string) (map[int]string, error)
	suggested *httprate.RateLimiter
	reading   chan struct{}
	find      func(context.Context, string) ([]byte, error)
	visit     func(context.Context, string) ([]byte, []string, error)
	// runs are the searches for the sites of many names, one per space.
	runs logoRuns
	// exporting holds one place for each export being sent, exporters who has one.
	exporting chan struct{}
	exporters sync.Map
	// mcpOn serves the personal tokens and /mcp; asked counts the requests of each address there.
	mcpOn  bool
	origin string
	asked  *httprate.RateLimiter
	// questions counts those of each person. It writes no header: a tool has no response of its own.
	questions *httprate.RateLimiter
}

type route struct {
	pattern string
	handler http.HandlerFunc
}

// routes is the whole API; api/openapi.yaml describes exactly these.
func (a *api) routes() []route {
	return []route{
		{"POST /api/v1/invitations/inspect", a.limit(a.inspect)},
		{"POST /api/v1/invitations/accept/begin", a.limit(a.acceptBegin)},
		{"POST /api/v1/invitations/accept/finish", a.limit(a.acceptFinish)},
		{"POST /api/v1/invitations/join", a.requireUser(a.join)},
		{"POST /api/v1/auth/login/begin", a.limit(a.loginBegin)},
		{"POST /api/v1/auth/login/finish", a.limit(a.loginFinish)},
		{"POST /api/v1/auth/recovery", a.limit(a.recover)},
		{"GET /api/v1/auth/demo", a.demoPeople},
		{"POST /api/v1/auth/demo", a.limit(a.demoEnter)},
		{"POST /api/v1/auth/reauth/begin", a.requireUser(a.reauthBegin)},
		{"POST /api/v1/auth/reauth/finish", a.requireUser(a.reauthFinish)},
		{"POST /api/v1/auth/logout", a.requireSession(a.logout)},
		{"GET /api/v1/me", a.requireSession(a.me)},
		{"PATCH /api/v1/me", a.requireUser(a.updateProfile)},
		{"DELETE /api/v1/me", a.requireUser(a.requireRecent(a.deleteProfile))},
		{"GET /api/v1/me/sessions", a.requireUser(a.sessions)},
		{"DELETE /api/v1/me/sessions/{id}", a.requireUser(a.revoke)},
		{"GET /api/v1/me/tokens", a.ifMCP(a.requireUser(a.tokens))},
		{"POST /api/v1/me/tokens", a.ifMCP(a.requireUser(a.requireRecent(a.createToken)))},
		{"DELETE /api/v1/me/tokens/{id}", a.ifMCP(a.requireUser(a.revokeToken))},
		{"GET /api/v1/me/credentials", a.requireUser(a.keys)},
		{"DELETE /api/v1/me/credentials/{id}", a.requireUser(a.requireRecent(a.deleteKey))},
		{"POST /api/v1/me/credentials/begin", a.requireSession(a.requireRecent(a.credentialBegin))},
		{"POST /api/v1/me/credentials/finish", a.requireSession(a.requireRecent(a.credentialFinish))},
		{"POST /api/v1/me/recovery-codes", a.requireUser(a.requireRecent(a.recoveryCodes))},
		{"GET /api/v1/spaces", a.requireUser(a.spaces)},
		{"GET /api/v1/spaces/{space}", a.requireSpace(a.space)},
		{"DELETE /api/v1/spaces/{space}", a.requireSpace(a.requireAdmin(a.requireRecent(a.deleteSpace)))},
		{"POST /api/v1/spaces/{space}/invitations", a.requireSpace(a.requireAdmin(a.requireRecent(a.inviteMember)))},
		{"GET /api/v1/spaces/{space}/members", a.requireSpace(a.members)},
		{"PATCH /api/v1/spaces/{space}/members/{user}", a.requireSpace(a.requireAdmin(a.requireRecent(a.setRole)))},
		{"DELETE /api/v1/spaces/{space}/members/{user}", a.requireSpace(a.requireRecent(a.removeMember))},
		{"GET /api/v1/spaces/{space}/invitations", a.requireSpace(a.requireAdmin(a.invitations))},
		{"DELETE /api/v1/spaces/{space}/invitations/{id}", a.requireSpace(a.requireAdmin(a.withdrawInvitation))},
		{"GET /api/v1/spaces/{space}/accounts", a.requireSpace(a.accounts)},
		{"POST /api/v1/spaces/{space}/accounts", a.requireSpace(a.createAccount)},
		{"PATCH /api/v1/spaces/{space}/accounts/{id}", a.requireSpace(a.updateAccount)},
		{"DELETE /api/v1/spaces/{space}/accounts/{id}", a.requireSpace(a.deleteAccount)},
		{"POST /api/v1/spaces/{space}/accounts/{id}/close", a.requireSpace(a.closeAccount)},
		{"POST /api/v1/spaces/{space}/accounts/{id}/reopen", a.requireSpace(a.reopenAccount)},
		{"GET /api/v1/spaces/{space}/accounts/{id}/access", a.requireSpace(a.access)},
		{"GET /api/v1/spaces/{space}/accounts/{id}/access/preview", a.requireSpace(a.sharePreview)},
		{"PUT /api/v1/spaces/{space}/accounts/{id}/access/{user}", a.requireSpace(a.requireRecent(a.setAccess))},
		{"PUT /api/v1/spaces/{space}/accounts/view", a.requireSpace(a.setView)},
		{"PUT /api/v1/spaces/{space}/accounts/{id}/minimum", a.requireSpace(a.setMinimum)},
		{"GET /api/v1/spaces/{space}/schedules", a.requireSpace(a.schedules)},
		{"POST /api/v1/spaces/{space}/schedules", a.requireSpace(a.createSchedule)},
		{"PATCH /api/v1/spaces/{space}/schedules/{id}", a.requireSpace(a.updateSchedule)},
		{"DELETE /api/v1/spaces/{space}/schedules/{id}", a.requireSpace(a.deleteSchedule)},
		{"GET /api/v1/spaces/{space}/categories", a.requireSpace(a.categories)},
		{"POST /api/v1/spaces/{space}/categories", a.requireSpace(a.createCategory)},
		{"POST /api/v1/spaces/{space}/categories/defaults", a.requireSpace(a.defaultCategories)},
		{"POST /api/v1/spaces/{space}/categories/known", a.requireSpace(a.importKnown)},
		{"GET /api/v1/spaces/{space}/known-labels", a.requireSpace(a.knownLabels)},
		{"PUT /api/v1/spaces/{space}/known-labels", a.requireSpace(a.setKnownLabel)},
		{"DELETE /api/v1/spaces/{space}/known-labels", a.requireSpace(a.deleteKnownLabel)},
		{"GET /api/v1/spaces/{space}/known-labels/{file}", a.requireSpace(a.exportKnown)},
		{"PATCH /api/v1/spaces/{space}/categories/{id}", a.requireSpace(a.updateCategory)},
		{"DELETE /api/v1/spaces/{space}/categories/{id}", a.requireSpace(a.deleteCategory)},
		{"GET /api/v1/spaces/{space}/operations", a.requireSpace(a.operations)},
		{"POST /api/v1/spaces/{space}/operations", a.requireSpace(a.createOperation)},
		{"GET /api/v1/spaces/{space}/operations/{id}", a.requireSpace(a.operation)},
		{"PATCH /api/v1/spaces/{space}/operations/{id}", a.requireSpace(a.updateOperation)},
		{"DELETE /api/v1/spaces/{space}/operations/{id}", a.requireSpace(a.deleteOperation)},
		{"POST /api/v1/spaces/{space}/operations/{id}/{action}", a.requireSpace(a.transition)},
		{"GET /api/v1/spaces/{space}/operations/{id}/history", a.requireSpace(a.history)},
		{"GET /api/v1/spaces/{space}/operations/{id}/deletion", a.requireSpace(a.deletion)},
		{"POST /api/v1/spaces/{space}/operations/{id}/unlink", a.requireSpace(a.unlinkTransfer)},
		{"GET /api/v1/spaces/{space}/accounts/{id}/loan", a.requireSpace(a.loan)},
		{"PUT /api/v1/spaces/{space}/accounts/{id}/loan", a.requireSpace(a.setLoan)},
		{"POST /api/v1/spaces/{space}/accounts/{id}/loan/instalments", a.requireSpace(a.recordInstalment)},
		{"POST /api/v1/spaces/{space}/transfers", a.requireSpace(a.createTransfer)},
		{"POST /api/v1/spaces/{space}/transfers/link", a.requireSpace(a.linkTransfer)},
		{"PATCH /api/v1/spaces/{space}/transfers/{id}", a.requireSpace(a.updateTransfer)},
		{"GET /api/v1/spaces/{space}/payees", a.requireSpace(a.payees)},
		{"PUT /api/v1/spaces/{space}/accounts/{id}/logo", a.requireSpace(a.putLogo(ledger.AccountLogo))},
		{"DELETE /api/v1/spaces/{space}/accounts/{id}/logo", a.requireSpace(a.deleteLogo(ledger.AccountLogo))},
		{"PUT /api/v1/spaces/{space}/payees/{id}/logo", a.requireSpace(a.putLogo(ledger.PayeeLogo))},
		{"DELETE /api/v1/spaces/{space}/payees/{id}/logo", a.requireSpace(a.deleteLogo(ledger.PayeeLogo))},
		{"GET /api/v1/spaces/{space}/logos/{logo}", a.requireSpace(a.logo)},
		{"GET /api/v1/spaces/{space}/copy", a.requireSpace(a.copy)},
		{"POST /api/v1/spaces/{space}/logos/search", a.requireSpace(a.startLogoSearch)},
		{"GET /api/v1/spaces/{space}/logos/search", a.requireSpace(a.logoSearch)},
		{"DELETE /api/v1/spaces/{space}/logos/search", a.requireSpace(a.stopLogoSearch)},
		{"PUT /api/v1/spaces/{space}/logos/search/{item}", a.requireSpace(a.changeProposal)},
		{"GET /api/v1/spaces/{space}/logos/search/{item}/image", a.requireSpace(a.proposalImage)},
		{"POST /api/v1/spaces/{space}/logos/search/apply", a.requireSpace(a.chooseLogos)},
		{"GET /api/v1/spaces/{space}/summary", a.requireSpace(a.summary)},
		{"GET /api/v1/spaces/{space}/reports/spending", a.requireSpace(a.spending)},
		{"GET /api/v1/spaces/{space}/reports/net-worth", a.requireSpace(a.netWorth)},
		{"GET /api/v1/spaces/{space}/reports/forecast", a.requireSpace(a.forecast)},
		{"GET /api/v1/spaces/{space}/reports/running", a.requireSpace(a.runningTotal)},
		{"GET /api/v1/spaces/{space}/reports/situation", a.requireSpace(a.situation)},
		{"GET /api/v1/spaces/{space}/todo", a.requireSpace(a.todo)},
		{"GET /api/v1/spaces/{space}/portfolio", a.requireSpace(a.allPositions)},
		{"GET /api/v1/spaces/{space}/reports/saved", a.requireSpace(a.savedReports)},
		{"POST /api/v1/spaces/{space}/reports/saved", a.requireSpace(a.saveReport)},
		{"PATCH /api/v1/spaces/{space}/reports/saved/{id}", a.requireSpace(a.renameReport)},
		{"DELETE /api/v1/spaces/{space}/reports/saved/{id}", a.requireSpace(a.deleteReport)},
		{"GET /api/v1/spaces/{space}/history", a.requireSpace(a.historyCheck)},
		{"POST /api/v1/spaces/{space}/imports", a.requireSpace(a.previewImport)},
		{"GET /api/v1/spaces/{space}/imports", a.requireSpace(a.pastImports)},
		{"GET /api/v1/spaces/{space}/imports/preview", a.requireSpace(a.importPreview)},
		{"GET /api/v1/spaces/{space}/imports/preview/rows", a.requireSpace(a.importRows)},
		{"PATCH /api/v1/spaces/{space}/imports/preview", a.requireSpace(a.chooseImport)},
		{"POST /api/v1/spaces/{space}/imports/preview/commit", a.requireSpace(a.commitImport)},
		{"DELETE /api/v1/spaces/{space}/imports/preview", a.requireSpace(a.dropPreview)},
		{"DELETE /api/v1/spaces/{space}/imports/{id}", a.requireSpace(a.undoImport)},
		{"POST /api/v1/spaces/{space}/imports/preview/suggestions", a.requireSpace(a.suggestCategories)},
		{"GET /api/v1/spaces/{space}/import-rules", a.requireSpace(a.importRules)},
		{"POST /api/v1/spaces/{space}/import-rules", a.requireSpace(a.createImportRule)},
		{"POST /api/v1/spaces/{space}/import-rules/preview", a.requireSpace(a.previewImportRule)},
		{"PUT /api/v1/spaces/{space}/import-rules/{id}", a.requireSpace(a.changeImportRule)},
		{"DELETE /api/v1/spaces/{space}/import-rules/{id}", a.requireSpace(a.deleteImportRule)},
		{"GET /api/v1/spaces/{space}/accounts/{id}/statements", a.requireSpace(a.statements)},
		{"POST /api/v1/spaces/{space}/accounts/{id}/statements", a.requireSpace(a.openStatement)},
		{"GET /api/v1/spaces/{space}/statements/{id}", a.requireSpace(a.statement)},
		{"DELETE /api/v1/spaces/{space}/statements/{id}", a.requireSpace(a.dropStatement)},
		{"PUT /api/v1/spaces/{space}/statements/{id}/ticks", a.requireSpace(a.tickStatement)},
		{"POST /api/v1/spaces/{space}/statements/{id}/close", a.requireSpace(a.closeStatement)},
		{"POST /api/v1/spaces/{space}/statements/{id}/unlock", a.requireSpace(a.unlockStatement)},
		{"POST /api/v1/spaces/{space}/statements/{id}/adjust", a.requireSpace(a.adjustStatement)},
		{"GET /api/v1/spaces/{space}/accounts/{id}/bank-lines", a.requireSpace(a.bankLines)},
		{"GET /api/v1/spaces/{space}/bank-lines/{id}", a.requireSpace(a.bankLine)},
		{"POST /api/v1/spaces/{space}/bank-lines/{id}/link", a.requireSpace(a.match)},
		{"POST /api/v1/spaces/{space}/bank-lines/{id}/operation", a.requireSpace(a.operationFromLine)},
		{"POST /api/v1/spaces/{space}/operations/{id}/detach", a.requireSpace(a.detach)},
		{"POST /api/v1/spaces/{space}/operations/{id}/split", a.requireSpace(a.splitOperation)},
		{"GET /api/v1/spaces/{space}/categories/{id}/merge", a.requireSpace(a.previewMerge(a.ledger.PreviewCategoryMerge))},
		{"POST /api/v1/spaces/{space}/categories/{id}/merge", a.requireSpace(a.merge(a.ledger.MergeCategory))},
		{"GET /api/v1/spaces/{space}/payees/all", a.requireSpace(a.payeeList)},
		{"PATCH /api/v1/spaces/{space}/payees/{id}", a.requireSpace(a.renamePayee)},
		{"GET /api/v1/spaces/{space}/payees/{id}/merge", a.requireSpace(a.previewMerge(a.ledger.PreviewPayeeMerge))},
		{"POST /api/v1/spaces/{space}/payees/{id}/merge", a.requireSpace(a.merge(a.ledger.MergePayee))},
		{"POST /api/v1/spaces/{space}/export", a.requireSpace(a.requireRecent(a.export))},
		{"GET /api/v1/spaces/{space}/budgets", a.requireSpace(a.budgets)},
		{"POST /api/v1/spaces/{space}/budgets", a.requireSpace(a.createBudget)},
		{"GET /api/v1/spaces/{space}/budgets/proposal", a.requireSpace(a.proposeBudget)},
		{"PATCH /api/v1/spaces/{space}/budgets/{id}", a.requireSpace(a.updateBudget)},
		{"DELETE /api/v1/spaces/{space}/budgets/{id}", a.requireSpace(a.deleteBudget)},
		{"POST /api/v1/spaces/{space}/budgets/{id}/lines", a.requireSpace(a.addBudgetLine)},
		{"PATCH /api/v1/spaces/{space}/budgets/{id}/lines/{line}", a.requireSpace(a.updateBudgetLine)},
		{"DELETE /api/v1/spaces/{space}/budgets/{id}/lines/{line}", a.requireSpace(a.deleteBudgetLine)},
		{"PUT /api/v1/spaces/{space}/budgets/{id}/shares", a.requireSpace(a.shareBudget)},
		{"GET /api/v1/spaces/{space}/goals", a.requireSpace(a.goals)},
		{"POST /api/v1/spaces/{space}/goals", a.requireSpace(a.createGoal)},
		{"PATCH /api/v1/spaces/{space}/goals/{id}", a.requireSpace(a.updateGoal)},
		{"DELETE /api/v1/spaces/{space}/goals/{id}", a.requireSpace(a.deleteGoal)},
		{"POST /api/v1/spaces/{space}/goals/{id}/set-aside", a.requireSpace(a.setGoalAside)},
		{"POST /api/v1/spaces/{space}/goals/{id}/paid", a.requireSpace(a.payGoal)},
		{"POST /api/v1/spaces/{space}/goals/{id}/undo", a.requireSpace(a.undoGoal)},
		{"GET /api/v1/spaces/{space}/undo", a.requireSpace(a.nextUndo)},
		{"POST /api/v1/spaces/{space}/undo", a.requireSpace(a.undo)},
		{"GET /api/v1/spaces/{space}/accounts/{id}/portfolio", a.requireSpace(a.portfolio)},
		{"POST /api/v1/spaces/{space}/accounts/{id}/quote-search", a.requireSpace(a.findListings)},
		{"POST /api/v1/spaces/{space}/holdings", a.requireSpace(a.createHolding)},
		{"GET /api/v1/spaces/{space}/holdings/{id}", a.requireSpace(a.holding)},
		{"PATCH /api/v1/spaces/{space}/holdings/{id}", a.requireSpace(a.updateHolding)},
		{"DELETE /api/v1/spaces/{space}/holdings/{id}", a.requireSpace(a.deleteHolding)},
		{"POST /api/v1/spaces/{space}/holdings/{id}/quote-search", a.requireSpace(a.searchQuotes)},
		{"PUT /api/v1/spaces/{space}/holdings/{id}/prices", a.requireSpace(a.setPrice)},
		{"DELETE /api/v1/spaces/{space}/holdings/{id}/prices", a.requireSpace(a.deletePrice)},
		{"POST /api/v1/spaces/{space}/prices", a.requireSpace(a.importPrices)},
		{"POST /api/v1/spaces/{space}/trades", a.requireSpace(a.createTrade)},
		{"PUT /api/v1/spaces/{space}/trades/{id}", a.requireSpace(a.updateTrade)},
		{"DELETE /api/v1/spaces/{space}/trades/{id}", a.requireSpace(a.deleteTrade)},
		{"POST /api/v1/spaces/{space}/trades/{id}/{action}", a.requireSpace(a.transitionTrade)},
	}
}

// unavailable tells that the database cannot be reached or will not serve: no fault of the request.
func unavailable(err error) bool {
	var connect *pgconn.ConnectError
	var database *pgconn.PgError
	if errors.As(err, &connect) {
		return true
	}
	if !errors.As(err, &database) {
		return false
	}
	// Classes 08 (connection) and 53 (resources); 57P01 to 57P03, the server stopping or starting.
	return strings.HasPrefix(database.Code, "08") || strings.HasPrefix(database.Code, "53") ||
		database.Code == "57P01" || database.Code == "57P02" || database.Code == "57P03"
}

func (a *api) fail(w http.ResponseWriter, err error) {
	var refusal *auth.Error
	var rule *ledger.ErrRule
	var conflict *ledger.ErrConflict
	var database *pgconn.PgError
	switch {
	case errors.As(err, &refusal):
		WriteProblem(w, refusal.Status, refusal.Code, refusal.Field)
	case errors.Is(err, ledger.ErrNotFound):
		WriteProblem(w, http.StatusNotFound, "not_found", "")
	case errors.Is(err, ledger.ErrForbidden):
		WriteProblem(w, http.StatusForbidden, "forbidden", "")
	case errors.Is(err, ledger.ErrNotAdmin):
		a.fail(w, auth.ErrNotAdmin)
	case errors.Is(err, ledger.ErrGone):
		WriteProblem(w, http.StatusGone, "gone", "")
	case errors.As(err, &conflict):
		writeProblem(w, http.StatusConflict, conflict.Code, "", conflict.Current)
	case errors.As(err, &rule):
		// A badly formed input is a bad request; a value the books refuse cannot be processed.
		status := http.StatusUnprocessableEntity
		if rule.Code == "invalid_request" {
			status = http.StatusBadRequest
		}
		WriteProblem(w, status, rule.Code, rule.Field)
	// A statement cut for its time: nearly always a write that waited for a large import of the family.
	case errors.As(err, &database) && database.Code == "57014":
		a.log.Warn("request timed out in the database")
		WriteProblem(w, http.StatusServiceUnavailable, "busy", "")
	case unavailable(err):
		a.log.Warn("database unavailable", "error", err)
		WriteProblem(w, http.StatusServiceUnavailable, "unavailable", "")
	default:
		a.log.Error("request failed", "error", err)
		WriteProblem(w, http.StatusInternalServerError, "internal", "")
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v) // the client may be gone
}

// cookieName is name as this server writes it. Browsers want TLS for the __Host- prefix and for Secure;
// on http://localhost some make an exception and Safari does not.
func (a *api) cookieName(name string) string {
	if a.auth.Local() {
		return strings.TrimPrefix(name, "__Host-")
	}
	return name
}

func (a *api) setCookie(w http.ResponseWriter, name, value string, maxAge int) {
	// Secure everywhere but on http://localhost.
	// nosemgrep: go.lang.security.audit.net.cookie-missing-secure.cookie-missing-secure
	http.SetCookie(w, &http.Cookie{Name: a.cookieName(name), Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: !a.auth.Local(), SameSite: http.SameSiteLaxMode})
}

func (a *api) cookie(r *http.Request, name string) string {
	c, err := r.Cookie(a.cookieName(name))
	if err != nil {
		return ""
	}
	return c.Value
}

// begun sends the options of a ceremony and binds it to this browser.
func (a *api) begun(w http.ResponseWriter, options any, token string, err error) {
	if err != nil {
		a.fail(w, err)
		return
	}
	a.setCookie(w, ceremonyCookie, token, int(auth.CeremonyTTL.Seconds()))
	writeJSON(w, http.StatusOK, options)
}

// answer reads the body of a finish step: the response of the authenticator, and the ceremony it answers.
func (a *api) answer(w http.ResponseWriter, r *http.Request) (token string, response []byte, ok bool) {
	var body struct {
		Credential jsontext.Value `json:"credential"`
	}
	if !decode(w, r, &body) {
		return "", nil, false
	}
	a.setCookie(w, ceremonyCookie, "", -1)
	return a.cookie(r, ceremonyCookie), body.Credential, true
}

func (a *api) inspect(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Token string `json:"token"`
	}
	if !decode(w, r, &body) {
		return
	}
	announcement, err := a.auth.Inspect(r.Context(), body.Token)
	if err != nil {
		a.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, announcement)
}

func (a *api) acceptBegin(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Token     string `json:"token"`
		Name      string `json:"name"`
		SpaceName string `json:"space_name"`
		Timezone  string `json:"timezone"`
	}
	if !decode(w, r, &body) {
		return
	}
	options, token, err := a.auth.BeginAccept(r.Context(), body.Token, body.Name, body.SpaceName, body.Timezone)
	a.begun(w, options, token, err)
}

func (a *api) acceptFinish(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Credential jsontext.Value `json:"credential"`
		Language   string         `json:"language"`
	}
	if !decode(w, r, &body) {
		return
	}
	// Checked before the ceremony is used up.
	lang, known := language(body.Language)
	if !known {
		WriteProblem(w, http.StatusBadRequest, "invalid_request", "language")
		return
	}
	a.setCookie(w, ceremonyCookie, "", -1)
	token, codes, created, err := a.auth.FinishAccept(r.Context(), a.cookie(r, ceremonyCookie), body.Credential, r.UserAgent())
	if err != nil {
		a.fail(w, err)
		return
	}
	if created != (store.Who{}) {
		a.seed(r.Context(), created, lang)
	}
	a.auth.SetCookie(w, token)
	writeJSON(w, http.StatusCreated, map[string]any{"recovery_codes": codes})
}

func (a *api) join(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Token     string `json:"token"`
		SpaceName string `json:"space_name"`
		Timezone  string `json:"timezone"`
		Language  string `json:"language"`
	}
	if !decode(w, r, &body) {
		return
	}
	lang, known := language(body.Language)
	if !known {
		WriteProblem(w, http.StatusBadRequest, "invalid_request", "language")
		return
	}
	space, created, err := a.auth.Join(r.Context(), session(r), body.Token, body.SpaceName, body.Timezone)
	if err != nil {
		a.fail(w, err)
		return
	}
	if created {
		a.seed(r.Context(), store.Who{User: session(r).User, Space: space}, lang)
	}
	writeJSON(w, http.StatusOK, map[string]any{"space_id": space})
}

func (a *api) loginBegin(w http.ResponseWriter, r *http.Request) {
	options, token, err := a.auth.BeginLogin(r.Context())
	a.begun(w, options, token, err)
}

// opened answers a successful sign-in.
func (a *api) opened(w http.ResponseWriter, token string, err error) {
	if err != nil {
		a.fail(w, err)
		return
	}
	a.auth.SetCookie(w, token)
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) loginFinish(w http.ResponseWriter, r *http.Request) {
	ceremony, response, ok := a.answer(w, r)
	if !ok {
		return
	}
	token, err := a.auth.FinishLogin(r.Context(), ceremony, response, r.UserAgent())
	a.opened(w, token, err)
}

func (a *api) recover(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Code string `json:"code"`
	}
	if !decode(w, r, &body) {
		return
	}
	token, err := a.auth.Recover(r.Context(), body.Code, r.UserAgent())
	a.opened(w, token, err)
}

func (a *api) demoPeople(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"people": a.auth.DemoPeople()})
}

func (a *api) demoEnter(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Person uuid.UUID `json:"person"`
	}
	if !decode(w, r, &body) {
		return
	}
	token, err := a.auth.OpenDemo(r.Context(), body.Person, r.UserAgent())
	a.opened(w, token, err)
}

func (a *api) reauthBegin(w http.ResponseWriter, r *http.Request) {
	options, token, err := a.auth.BeginReauth(r.Context(), session(r))
	a.begun(w, options, token, err)
}

func (a *api) reauthFinish(w http.ResponseWriter, r *http.Request) {
	ceremony, response, ok := a.answer(w, r)
	if !ok {
		return
	}
	a.done(w, a.auth.FinishReauth(r.Context(), session(r), ceremony, response))
}

func (a *api) credentialBegin(w http.ResponseWriter, r *http.Request) {
	options, token, err := a.auth.BeginCredential(r.Context(), session(r))
	a.begun(w, options, token, err)
}

func (a *api) credentialFinish(w http.ResponseWriter, r *http.Request) {
	ceremony, response, ok := a.answer(w, r)
	if !ok {
		return
	}
	a.done(w, a.auth.FinishCredential(r.Context(), session(r), ceremony, response, r.UserAgent()))
}

func (a *api) done(w http.ResponseWriter, err error) {
	if err != nil {
		a.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) logout(w http.ResponseWriter, r *http.Request) {
	sess := session(r)
	if _, err := a.auth.Revoke(r.Context(), sess.User, sess.ID); err != nil {
		a.fail(w, err)
		return
	}
	a.auth.SetCookie(w, "")
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) me(w http.ResponseWriter, r *http.Request) {
	profile, err := a.auth.Me(r.Context(), session(r).User)
	if err != nil {
		a.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		auth.Profile
		PasskeyRequired bool `json:"passkey_required"`
	}{profile, session(r).Limited})
}

// updateProfile changes what a person chooses for themself: the colour.
func (a *api) updateProfile(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Color string `json:"color"`
	}
	if !decode(w, r, &body) {
		return
	}
	if err := a.auth.SetColor(r.Context(), session(r).User, body.Color); err != nil {
		a.fail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) sessions(w http.ResponseWriter, r *http.Request) {
	list, err := a.auth.Sessions(r.Context(), session(r))
	if err != nil {
		a.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": list})
}

func (a *api) revoke(w http.ResponseWriter, r *http.Request) {
	sess := session(r)
	found := false
	id, err := uuid.Parse(r.PathValue("id"))
	if err == nil {
		if found, err = a.auth.Revoke(r.Context(), sess.User, id); err != nil {
			a.fail(w, err)
			return
		}
	}
	if !found {
		WriteProblem(w, http.StatusNotFound, "not_found", "")
		return
	}
	if id == sess.ID {
		a.auth.SetCookie(w, "")
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) keys(w http.ResponseWriter, r *http.Request) {
	list, err := a.auth.Keys(r.Context(), session(r))
	if err != nil {
		a.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"credentials": list})
}

func (a *api) deleteKey(w http.ResponseWriter, r *http.Request) {
	a.done(w, a.auth.DeleteKey(r.Context(), session(r), r.PathValue("id")))
}

func (a *api) recoveryCodes(w http.ResponseWriter, r *http.Request) {
	codes, err := a.auth.RegenerateCodes(r.Context(), session(r))
	if err != nil {
		a.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"recovery_codes": codes})
}

func (a *api) space(w http.ResponseWriter, r *http.Request) {
	m := membership(r)
	if m.name == "" { // the database showed no space
		WriteProblem(w, http.StatusNotFound, "not_found", "")
		return
	}
	writeJSON(w, http.StatusOK, auth.Space{ID: m.who.Space, Name: m.name, Role: m.role})
}

func (a *api) inviteMember(w http.ResponseWriter, r *http.Request) {
	m := membership(r)
	link, expires, err := a.auth.InviteMember(r.Context(), m.who.Space, session(r))
	if err != nil {
		a.fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"url": link, "expires_at": expires})
}

func (a *api) invitations(w http.ResponseWriter, r *http.Request) {
	m := membership(r)
	list, err := a.auth.Invitations(r.Context(), m.who.Space, m.who.User)
	if err != nil {
		a.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"invitations": list})
}

func (a *api) withdrawInvitation(w http.ResponseWriter, r *http.Request) {
	a.done(w, a.auth.Withdraw(r.Context(), membership(r).who.Space, session(r), r.PathValue("id")))
}

func (a *api) deleteSpace(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &body) {
		return
	}
	a.done(w, a.ledger.DeleteSpace(r.Context(), membership(r).who, body.Name))
}

func (a *api) deleteProfile(w http.ResponseWriter, r *http.Request) {
	if err := a.auth.DeleteAccount(r.Context(), session(r)); err != nil {
		a.fail(w, err)
		return
	}
	a.auth.SetCookie(w, "")
	w.WriteHeader(http.StatusNoContent)
}
