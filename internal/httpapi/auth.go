package httpapi

import (
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"uuid"

	"github.com/fjacquet/talent/internal/auth"
	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/terms"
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
	// query names the parameters the route reads; the server refuses any other.
	query []string
}

// routes is the whole API; api/openapi.yaml describes exactly these.
func (a *api) routes() []route {
	return []route{
		{"POST /api/v1/invitations/inspect", a.limit(a.inspect), nil},
		{"POST /api/v1/invitations/accept/begin", a.limit(a.acceptBegin), nil},
		{"POST /api/v1/invitations/accept/finish", a.limit(a.acceptFinish), nil},
		{"POST /api/v1/invitations/join", a.requireUser(a.notVisitor(a.join)), nil},
		{"POST /api/v1/auth/login/begin", a.limit(a.loginBegin), nil},
		{"POST /api/v1/auth/login/finish", a.limit(a.loginFinish), nil},
		{"POST /api/v1/auth/recovery", a.limit(a.recover), nil},
		{"GET /api/v1/auth/demo", a.demoPeople, nil},
		{"POST /api/v1/auth/demo", a.limit(a.demoEnter), nil},
		{"POST /api/v1/auth/reauth/begin", a.requireUser(a.reauthBegin), nil},
		{"POST /api/v1/auth/reauth/finish", a.requireUser(a.reauthFinish), nil},
		{"POST /api/v1/auth/logout", a.requireSession(a.logout), nil},
		{"GET /api/v1/me", a.requireSession(a.me), nil},
		{"PATCH /api/v1/me", a.requireUser(a.updateProfile), nil},
		{"DELETE /api/v1/me", a.requireUser(a.requireRecent(a.deleteProfile)), nil},
		{"GET /api/v1/me/sessions", a.requireUser(a.sessions), nil},
		{"DELETE /api/v1/me/sessions/{id}", a.requireUser(a.revoke), nil},
		{"GET /api/v1/me/tokens", a.ifMCP(a.requireUser(a.tokens)), nil},
		{"POST /api/v1/me/tokens", a.ifMCP(a.requireUser(a.requireRecent(a.createToken))), nil},
		{"DELETE /api/v1/me/tokens/{id}", a.ifMCP(a.requireUser(a.revokeToken)), nil},
		{"GET /api/v1/me/credentials", a.requireUser(a.keys), nil},
		{"DELETE /api/v1/me/credentials/{id}", a.requireUser(a.requireRecent(a.deleteKey)), nil},
		{"POST /api/v1/me/credentials/begin", a.requireSession(a.requireRecent(a.credentialBegin)), nil},
		{"POST /api/v1/me/credentials/finish", a.requireSession(a.requireRecent(a.credentialFinish)), nil},
		{"POST /api/v1/me/recovery-codes", a.requireUser(a.requireRecent(a.recoveryCodes)), nil},
		{"GET /api/v1/spaces", a.requireUser(a.spaces), nil},
		{"POST /api/v1/spaces", a.requireUser(a.requireRecent(a.createSpace)), nil},
		{"GET /api/v1/spaces/{space}", a.requireSpace(a.space), nil},
		{"DELETE /api/v1/spaces/{space}", a.requireSpace(a.requireAdmin(a.requireRecent(a.deleteSpace))), nil},
		{"POST /api/v1/spaces/{space}/invitations", a.requireSpace(a.requireAdmin(a.requireRecent(a.inviteMember))), nil},
		{"GET /api/v1/spaces/{space}/members", a.requireSpace(a.members), nil},
		{"PATCH /api/v1/spaces/{space}/members/{user}", a.requireSpace(a.requireAdmin(a.requireRecent(a.setRole))), nil},
		{"DELETE /api/v1/spaces/{space}/members/{user}", a.requireSpace(a.requireRecent(a.removeMember)), nil},
		{"GET /api/v1/spaces/{space}/invitations", a.requireSpace(a.requireAdmin(a.invitations)), nil},
		{"DELETE /api/v1/spaces/{space}/invitations/{id}", a.requireSpace(a.requireAdmin(a.withdrawInvitation)), nil},
		{"GET /api/v1/spaces/{space}/accounts", a.requireSpace(a.accounts), nil},
		{"POST /api/v1/spaces/{space}/accounts", a.requireSpace(a.createAccount), nil},
		{"PATCH /api/v1/spaces/{space}/accounts/{id}", a.requireSpace(a.updateAccount), nil},
		{"DELETE /api/v1/spaces/{space}/accounts/{id}", a.requireSpace(a.deleteAccount), []string{"force"}},
		{"POST /api/v1/spaces/{space}/accounts/{id}/close", a.requireSpace(a.closeAccount), nil},
		{"POST /api/v1/spaces/{space}/accounts/{id}/reopen", a.requireSpace(a.reopenAccount), nil},
		{"GET /api/v1/spaces/{space}/accounts/{id}/access", a.requireSpace(a.access), nil},
		{"GET /api/v1/spaces/{space}/accounts/{id}/access/preview", a.requireSpace(a.sharePreview), nil},
		{"PUT /api/v1/spaces/{space}/accounts/{id}/access/{user}", a.requireSpace(a.requireRecentOrVisitor(a.setAccess)), nil},
		{"PUT /api/v1/spaces/{space}/accounts/view", a.requireSpace(a.setView), nil},
		{"PUT /api/v1/spaces/{space}/accounts/{id}/minimum", a.requireSpace(a.setMinimum), nil},
		{"GET /api/v1/spaces/{space}/schedules", a.requireSpace(a.schedules), []string{"until"}},
		{"POST /api/v1/spaces/{space}/schedules", a.requireSpace(a.createSchedule), nil},
		{"PATCH /api/v1/spaces/{space}/schedules/{id}", a.requireSpace(a.updateSchedule), nil},
		{"DELETE /api/v1/spaces/{space}/schedules/{id}", a.requireSpace(a.deleteSchedule), nil},
		{"GET /api/v1/spaces/{space}/reconcile", a.requireSpace(a.proposedTransfers), nil},
		{"POST /api/v1/spaces/{space}/reconcile", a.requireSpace(a.tieTransfers), nil},
		{"PUT /api/v1/spaces/{space}/reconcile/refused/{one}/{two}", a.requireSpace(a.refuseTransfer(true)), nil},
		{"DELETE /api/v1/spaces/{space}/reconcile/refused/{one}/{two}", a.requireSpace(a.refuseTransfer(false)), nil},
		{"GET /api/v1/spaces/{space}/regulars", a.requireSpace(a.regulars), nil},
		{"PUT /api/v1/spaces/{space}/regulars/ignored/{account}/{payee}", a.requireSpace(a.ignoreRegular(true)), nil},
		{"DELETE /api/v1/spaces/{space}/regulars/ignored/{account}/{payee}", a.requireSpace(a.ignoreRegular(false)), nil},
		{"GET /api/v1/spaces/{space}/categories", a.requireSpace(a.categories), nil},
		{"POST /api/v1/spaces/{space}/categories", a.requireSpace(a.createCategory), nil},
		{"POST /api/v1/spaces/{space}/categories/defaults", a.requireSpace(a.defaultCategories), nil},
		{"POST /api/v1/spaces/{space}/categories/known", a.requireSpace(a.importKnown), nil},
		{"GET /api/v1/spaces/{space}/known-labels", a.requireSpace(a.knownLabels), []string{"search", "all"}},
		{"PUT /api/v1/spaces/{space}/known-labels", a.requireSpace(a.setKnownLabel), nil},
		{"DELETE /api/v1/spaces/{space}/known-labels", a.requireSpace(a.deleteKnownLabel), nil},
		{"POST /api/v1/spaces/{space}/known-labels/batch", a.requireSpace(a.setKnownLabels), nil},
		{"GET /api/v1/spaces/{space}/known-labels/{file}", a.requireSpace(a.exportKnown), nil},
		{"GET /api/v1/spaces/{space}/learnt-names", a.requireSpace(a.learntNames), nil},
		{"POST /api/v1/spaces/{space}/learnt-names", a.requireSpace(a.settleNames), nil},
		{"POST /api/v1/spaces/{space}/learnt-names/missing", a.requireSpace(a.addMissingNames), nil},
		{"PATCH /api/v1/spaces/{space}/categories/{id}", a.requireSpace(a.updateCategory), nil},
		{"DELETE /api/v1/spaces/{space}/categories/{id}", a.requireSpace(a.deleteCategory), nil},
		{"GET /api/v1/spaces/{space}/operations", a.requireSpace(a.operations), []string{"account", "alias", "among", "amount_currency", "amount_gt", "amount_gte", "amount_lt", "amount_lte", "budget", "category", "currency", "cursor", "date", "from", "limit", "line", "only", "or_amount", "payee", "project", "side", "state", "subcategories", "text", "to"}},
		{"POST /api/v1/spaces/{space}/operations", a.requireSpace(a.createOperation), nil},
		{"POST /api/v1/spaces/{space}/operations/file", a.requireSpace(a.fileOperations), nil},
		{"POST /api/v1/spaces/{space}/operations/file/preview", a.requireSpace(a.previewFilings), nil},
		{"POST /api/v1/spaces/{space}/operations/move", a.requireSpace(a.moveOperations), nil},
		{"GET /api/v1/spaces/{space}/operations/{id}", a.requireSpace(a.operation), nil},
		{"PATCH /api/v1/spaces/{space}/operations/{id}", a.requireSpace(a.updateOperation), nil},
		{"DELETE /api/v1/spaces/{space}/operations/{id}", a.requireSpace(a.deleteOperation), nil},
		{"POST /api/v1/spaces/{space}/operations/{id}/{action}", a.requireSpace(a.transition), nil},
		{"GET /api/v1/spaces/{space}/operations/{id}/history", a.requireSpace(a.history), nil},
		{"GET /api/v1/spaces/{space}/operations/{id}/deletion", a.requireSpace(a.deletion), nil},
		{"POST /api/v1/spaces/{space}/operations/{id}/unlink", a.requireSpace(a.unlinkTransfer), nil},
		{"GET /api/v1/spaces/{space}/claims", a.requireSpace(a.claims), []string{"all"}},
		{"GET /api/v1/spaces/{space}/operations/{id}/claims", a.requireSpace(a.operationClaims), nil},
		{"PUT /api/v1/spaces/{space}/operations/{id}/claim", a.requireSpace(a.setClaim), nil},
		{"DELETE /api/v1/spaces/{space}/operations/{id}/claim", a.requireSpace(a.deleteClaim), nil},
		{"POST /api/v1/spaces/{space}/operations/{id}/claim/{action}", a.requireSpace(a.closeClaim), nil},
		{"PUT /api/v1/spaces/{space}/operations/{id}/refunds", a.requireSpace(a.setRefunds), nil},
		{"GET /api/v1/spaces/{space}/accounts/{id}/loan", a.requireSpace(a.loan), nil},
		{"PUT /api/v1/spaces/{space}/accounts/{id}/loan", a.requireSpace(a.setLoan), nil},
		{"POST /api/v1/spaces/{space}/accounts/{id}/loan/instalments", a.requireSpace(a.recordInstalment), nil},
		{"POST /api/v1/spaces/{space}/transfers", a.requireSpace(a.createTransfer), nil},
		{"PATCH /api/v1/spaces/{space}/transfers/{id}", a.requireSpace(a.updateTransfer), nil},
		{"GET /api/v1/spaces/{space}/payees", a.requireSpace(a.payees), []string{"prefix"}},
		{"PUT /api/v1/spaces/{space}/accounts/{id}/logo", a.requireSpace(a.notVisitor(a.putLogo(entries.AccountLogo))), nil},
		{"DELETE /api/v1/spaces/{space}/accounts/{id}/logo", a.requireSpace(a.deleteLogo(entries.AccountLogo)), nil},
		{"PUT /api/v1/spaces/{space}/payees/{id}/logo", a.requireSpace(a.notVisitor(a.putLogo(entries.PayeeLogo))), nil},
		{"DELETE /api/v1/spaces/{space}/payees/{id}/logo", a.requireSpace(a.deleteLogo(entries.PayeeLogo)), nil},
		{"GET /api/v1/spaces/{space}/logos/{logo}", a.requireSpace(a.logo), nil},
		{"GET /api/v1/spaces/{space}/copy", a.requireSpace(a.copy), nil},
		{"POST /api/v1/spaces/{space}/logos/search", a.requireSpace(a.notVisitor(a.startLogoSearch)), nil},
		{"GET /api/v1/spaces/{space}/logos/search", a.requireSpace(a.logoSearch), nil},
		{"DELETE /api/v1/spaces/{space}/logos/search", a.requireSpace(a.stopLogoSearch), nil},
		{"PUT /api/v1/spaces/{space}/logos/search/{item}", a.requireSpace(a.changeProposal), nil},
		{"GET /api/v1/spaces/{space}/logos/search/{item}/image", a.requireSpace(a.proposalImage), []string{"site"}},
		{"POST /api/v1/spaces/{space}/logos/search/apply", a.requireSpace(a.chooseLogos), nil},
		{"GET /api/v1/spaces/{space}/summary", a.requireSpace(a.summary), []string{"from", "to"}},
		{"GET /api/v1/spaces/{space}/reports/spending", a.requireSpace(a.spending), []string{"account", "among", "by", "category", "from", "to"}},
		{"GET /api/v1/spaces/{space}/reports/net-worth", a.requireSpace(a.netWorth), []string{"account", "from", "securities", "step", "to"}},
		{"GET /api/v1/spaces/{space}/reports/forecast", a.requireSpace(a.forecast), []string{"months"}},
		{"GET /api/v1/spaces/{space}/reports/leeway", a.requireSpace(a.leeway), nil},
		{"GET /api/v1/spaces/{space}/reports/rhythm", a.requireSpace(a.rhythm), nil},
		{"GET /api/v1/spaces/{space}/projects", a.requireSpace(a.projects), nil},
		{"POST /api/v1/spaces/{space}/projects", a.requireSpace(a.createProject), nil},
		{"PATCH /api/v1/spaces/{space}/projects/{id}", a.requireSpace(a.updateProject), nil},
		{"DELETE /api/v1/spaces/{space}/projects/{id}", a.requireSpace(a.deleteProject), nil},
		{"GET /api/v1/spaces/{space}/payee-aliases", a.requireSpace(a.payeeAliases), nil},
		{"POST /api/v1/spaces/{space}/payee-aliases", a.requireSpace(a.createPayeeAlias), nil},
		{"PUT /api/v1/spaces/{space}/payee-aliases/{id}", a.requireSpace(a.updatePayeeAlias), nil},
		{"DELETE /api/v1/spaces/{space}/payee-aliases/{id}", a.requireSpace(a.deletePayeeAlias), nil},
		{"POST /api/v1/spaces/{space}/payee-aliases/refused", a.requireSpace(a.refusePayeeAlias), nil},
		{"GET /api/v1/spaces/{space}/reports/year", a.requireSpace(a.yearReport), []string{"year"}},
		{"GET /api/v1/spaces/{space}/reports/running", a.requireSpace(a.runningTotal), []string{"among", "budget", "category", "currency", "date", "from", "line", "side", "subcategories", "to"}},
		{"GET /api/v1/spaces/{space}/reports/situation", a.requireSpace(a.situation), nil},
		{"GET /api/v1/spaces/{space}/reports/situation/converted", a.requireSpace(a.convertedSituation), []string{"currency"}},
		{"GET /api/v1/spaces/{space}/pension", a.requireSpace(a.pension), []string{"year"}},
		{"GET /api/v1/spaces/{space}/reports/tax", a.requireSpace(a.tax), []string{"year"}},
		{"GET /api/v1/spaces/{space}/reports/tax/csv", a.requireSpace(a.taxCSV), []string{"language", "year"}},
		{"GET /api/v1/spaces/{space}/todo", a.requireSpace(a.todo), nil},
		{"GET /api/v1/spaces/{space}/portfolio", a.requireSpace(a.allPositions), nil},
		{"GET /api/v1/spaces/{space}/markets", a.requireSpace(a.markets), nil},
		{"GET /api/v1/spaces/{space}/reports/saved", a.requireSpace(a.savedReports), nil},
		{"POST /api/v1/spaces/{space}/reports/saved", a.requireSpace(a.saveReport), nil},
		{"PATCH /api/v1/spaces/{space}/reports/saved/{id}", a.requireSpace(a.renameReport), nil},
		{"DELETE /api/v1/spaces/{space}/reports/saved/{id}", a.requireSpace(a.deleteReport), nil},
		{"GET /api/v1/spaces/{space}/history", a.requireSpace(a.historyCheck), nil},
		{"POST /api/v1/spaces/{space}/imports", a.requireSpace(a.previewImport), nil},
		{"GET /api/v1/spaces/{space}/imports", a.requireSpace(a.pastImports), nil},
		{"GET /api/v1/spaces/{space}/imports/preview", a.requireSpace(a.importPreview), nil},
		{"GET /api/v1/spaces/{space}/imports/preview/rows", a.requireSpace(a.importRows), []string{"cursor", "decision", "order"}},
		{"PATCH /api/v1/spaces/{space}/imports/preview", a.requireSpace(a.chooseImport), nil},
		{"POST /api/v1/spaces/{space}/imports/preview/commit", a.requireSpace(a.commitImport), nil},
		{"DELETE /api/v1/spaces/{space}/imports/preview", a.requireSpace(a.dropPreview), nil},
		{"DELETE /api/v1/spaces/{space}/imports/{id}", a.requireSpace(a.undoImport), nil},
		{"POST /api/v1/spaces/{space}/imports/preview/suggestions", a.requireSpace(a.notVisitor(a.suggestCategories)), nil},
		{"GET /api/v1/spaces/{space}/import-rules", a.requireSpace(a.importRules), nil},
		{"POST /api/v1/spaces/{space}/import-rules", a.requireSpace(a.createImportRule), nil},
		{"POST /api/v1/spaces/{space}/import-rules/preview", a.requireSpace(a.previewImportRule), nil},
		{"PUT /api/v1/spaces/{space}/import-rules/{id}", a.requireSpace(a.changeImportRule), nil},
		{"DELETE /api/v1/spaces/{space}/import-rules/{id}", a.requireSpace(a.deleteImportRule), nil},
		{"GET /api/v1/spaces/{space}/accounts/{id}/statements", a.requireSpace(a.statements), nil},
		{"POST /api/v1/spaces/{space}/accounts/{id}/statements", a.requireSpace(a.openStatement), nil},
		{"GET /api/v1/spaces/{space}/statements/{id}", a.requireSpace(a.statement), nil},
		{"DELETE /api/v1/spaces/{space}/statements/{id}", a.requireSpace(a.dropStatement), nil},
		{"PUT /api/v1/spaces/{space}/statements/{id}/ticks", a.requireSpace(a.tickStatement), nil},
		{"POST /api/v1/spaces/{space}/statements/{id}/close", a.requireSpace(a.closeStatement), nil},
		{"POST /api/v1/spaces/{space}/statements/{id}/unlock", a.requireSpace(a.unlockStatement), nil},
		{"POST /api/v1/spaces/{space}/statements/{id}/adjust", a.requireSpace(a.adjustStatement), nil},
		{"GET /api/v1/spaces/{space}/accounts/{id}/bank-lines", a.requireSpace(a.bankLines), nil},
		{"GET /api/v1/spaces/{space}/bank-lines/{id}", a.requireSpace(a.bankLine), nil},
		{"POST /api/v1/spaces/{space}/bank-lines/{id}/link", a.requireSpace(a.match), nil},
		{"POST /api/v1/spaces/{space}/bank-lines/{id}/operation", a.requireSpace(a.operationFromLine), nil},
		{"POST /api/v1/spaces/{space}/operations/{id}/detach", a.requireSpace(a.detach), nil},
		{"POST /api/v1/spaces/{space}/operations/{id}/split", a.requireSpace(a.splitOperation), nil},
		{"GET /api/v1/spaces/{space}/categories/{id}/merge", a.requireSpace(a.previewMerge(a.ledger.PreviewCategoryMerge)), []string{"into"}},
		{"POST /api/v1/spaces/{space}/categories/{id}/merge", a.requireSpace(a.merge(a.ledger.MergeCategory)), nil},
		{"GET /api/v1/spaces/{space}/payees/all", a.requireSpace(a.payeeList), nil},
		{"PATCH /api/v1/spaces/{space}/payees/{id}", a.requireSpace(a.renamePayee), nil},
		{"GET /api/v1/spaces/{space}/payees/{id}/merge", a.requireSpace(a.previewMerge(a.ledger.PreviewPayeeMerge)), []string{"into"}},
		{"POST /api/v1/spaces/{space}/payees/{id}/merge", a.requireSpace(a.merge(a.ledger.MergePayee)), nil},
		{"POST /api/v1/spaces/{space}/export", a.requireSpace(a.requireRecentOrVisitor(a.export)), []string{"language"}},
		{"GET /api/v1/spaces/{space}/budgets", a.requireSpace(a.budgets), []string{"date"}},
		{"POST /api/v1/spaces/{space}/budgets", a.requireSpace(a.createBudget), nil},
		{"GET /api/v1/spaces/{space}/budgets/proposal", a.requireSpace(a.proposeBudget), []string{"account", "currency"}},
		{"PATCH /api/v1/spaces/{space}/budgets/{id}", a.requireSpace(a.updateBudget), nil},
		{"DELETE /api/v1/spaces/{space}/budgets/{id}", a.requireSpace(a.deleteBudget), nil},
		{"POST /api/v1/spaces/{space}/budgets/{id}/lines", a.requireSpace(a.addBudgetLine), nil},
		{"PATCH /api/v1/spaces/{space}/budgets/{id}/lines/{line}", a.requireSpace(a.updateBudgetLine), nil},
		{"DELETE /api/v1/spaces/{space}/budgets/{id}/lines/{line}", a.requireSpace(a.deleteBudgetLine), nil},
		{"PUT /api/v1/spaces/{space}/budgets/{id}/shares", a.requireSpace(a.shareBudget), nil},
		{"GET /api/v1/spaces/{space}/goals", a.requireSpace(a.goals), nil},
		{"POST /api/v1/spaces/{space}/goals", a.requireSpace(a.createGoal), nil},
		{"PATCH /api/v1/spaces/{space}/goals/{id}", a.requireSpace(a.updateGoal), nil},
		{"DELETE /api/v1/spaces/{space}/goals/{id}", a.requireSpace(a.deleteGoal), nil},
		{"POST /api/v1/spaces/{space}/goals/{id}/set-aside", a.requireSpace(a.setGoalAside), nil},
		{"POST /api/v1/spaces/{space}/goals/{id}/paid", a.requireSpace(a.payGoal), nil},
		{"POST /api/v1/spaces/{space}/goals/{id}/undo", a.requireSpace(a.undoGoal), nil},
		{"GET /api/v1/spaces/{space}/undo", a.requireSpace(a.nextUndo), nil},
		{"POST /api/v1/spaces/{space}/undo", a.requireSpace(a.undo), nil},
		{"GET /api/v1/spaces/{space}/accounts/{id}/portfolio", a.requireSpace(a.portfolio), nil},
		{"POST /api/v1/spaces/{space}/accounts/{id}/quote-search", a.requireSpace(a.notVisitor(a.findListings)), nil},
		{"POST /api/v1/spaces/{space}/holdings", a.requireSpace(a.createHolding), nil},
		{"GET /api/v1/spaces/{space}/holdings/{id}", a.requireSpace(a.holding), nil},
		{"PATCH /api/v1/spaces/{space}/holdings/{id}", a.requireSpace(a.updateHolding), nil},
		{"DELETE /api/v1/spaces/{space}/holdings/{id}", a.requireSpace(a.deleteHolding), nil},
		{"POST /api/v1/spaces/{space}/holdings/{id}/quote-search", a.requireSpace(a.notVisitor(a.searchQuotes)), nil},
		{"PUT /api/v1/spaces/{space}/holdings/{id}/prices", a.requireSpace(a.setPrice), nil},
		{"DELETE /api/v1/spaces/{space}/holdings/{id}/prices", a.requireSpace(a.deletePrice), nil},
		{"POST /api/v1/spaces/{space}/prices", a.requireSpace(a.importPrices), nil},
		{"POST /api/v1/spaces/{space}/trades", a.requireSpace(a.createTrade), nil},
		{"PUT /api/v1/spaces/{space}/trades/{id}", a.requireSpace(a.updateTrade), nil},
		{"DELETE /api/v1/spaces/{space}/trades/{id}", a.requireSpace(a.deleteTrade), nil},
		{"POST /api/v1/spaces/{space}/trades/{id}/{action}", a.requireSpace(a.transitionTrade), nil},
	}
}

// unavailable tells that the database cannot be reached or will not serve: no fault of the request.
func unavailable(err error) bool {
	var connect *pgconn.ConnectError
	var database *pgconn.PgError
	// The last: a connection cut in the middle of a request.
	if errors.As(err, &connect) || errors.Is(err, io.ErrUnexpectedEOF) {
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
	var rule *terms.ErrRule
	var conflict *terms.ErrConflict
	var database *pgconn.PgError
	switch {
	case errors.As(err, &refusal):
		WriteProblem(w, refusal.Status, refusal.Code, refusal.Field)
	case errors.Is(err, terms.ErrNotFound):
		WriteProblem(w, http.StatusNotFound, "not_found", "")
	case errors.Is(err, terms.ErrForbidden):
		WriteProblem(w, http.StatusForbidden, "forbidden", "")
	case errors.Is(err, terms.ErrNotAdmin):
		a.fail(w, auth.ErrNotAdmin)
	case errors.Is(err, terms.ErrGone):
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

func (a *api) createSpace(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name     string `json:"name"`
		Timezone string `json:"timezone"`
		Language string `json:"language"`
	}
	if !decode(w, r, &body) {
		return
	}
	lang, known := language(body.Language)
	if !known {
		WriteProblem(w, http.StatusBadRequest, "invalid_request", "language")
		return
	}
	space, err := a.auth.CreateSpace(r.Context(), session(r), body.Name, body.Timezone)
	if err != nil {
		a.fail(w, err)
		return
	}
	a.seed(r.Context(), store.Who{User: session(r).User, Space: space}, lang)
	writeJSON(w, http.StatusCreated, map[string]any{"space_id": space})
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

// updateProfile changes what a person chooses for themself: the colour, or the one currency of their situation,
// one at a time. An empty currency is each by itself.
func (a *api) updateProfile(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Color             string  `json:"color"`
		SituationCurrency *string `json:"situation_currency"`
	}
	if !decode(w, r, &body) {
		return
	}
	var err error
	switch {
	case body.SituationCurrency != nil && body.Color != "":
		WriteProblem(w, http.StatusBadRequest, "invalid_request", "color")
		return
	case body.SituationCurrency != nil:
		err = a.auth.SetSituationCurrency(r.Context(), session(r).User, *body.SituationCurrency)
	default:
		err = a.auth.SetColor(r.Context(), session(r).User, body.Color)
	}
	if err != nil {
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
	a.done(w, a.ledger.Accounts.DeleteSpace(r.Context(), membership(r).who, body.Name))
}

func (a *api) deleteProfile(w http.ResponseWriter, r *http.Request) {
	if err := a.auth.DeleteAccount(r.Context(), session(r)); err != nil {
		a.fail(w, err)
		return
	}
	a.auth.SetCookie(w, "")
	w.WriteHeader(http.StatusNoContent)
}
