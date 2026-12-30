package httpapi

import (
	"net/http"
	"strconv"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/budgets"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/reports"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
)

// queryID reads an optional id of the query; false answers the request.
func queryID(w http.ResponseWriter, r *http.Request, name string) (*uuid.UUID, bool) {
	text := r.URL.Query().Get(name)
	if text == "" {
		return nil, true
	}
	id, err := uuid.Parse(text)
	if err != nil {
		WriteProblem(w, http.StatusBadRequest, "invalid_request", name)
		return nil, false
	}
	return &id, true
}

// queryIDs reads a parameter given once per id.
func queryIDs(w http.ResponseWriter, r *http.Request, name string) (ids []uuid.UUID, ok bool) {
	for _, text := range r.URL.Query()[name] {
		id, err := uuid.Parse(text)
		if err != nil {
			WriteProblem(w, http.StatusBadRequest, "invalid_request", name)
			return nil, false
		}
		ids = append(ids, id)
	}
	return ids, true
}

// queryIDOrNone is queryID for a filter that can also ask for what has none.
func queryIDOrNone(w http.ResponseWriter, r *http.Request, name string) (*uuid.UUID, bool, bool) {
	if r.URL.Query().Get(name) == "none" {
		return nil, true, true
	}
	id, ok := queryID(w, r, name)
	return id, false, ok
}

func (a *api) operations(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := entries.ListFilter{From: terms.Date(q.Get("from")), To: terms.Date(q.Get("to")), State: q.Get("state"),
		Text: q.Get("text"), Only: q.Get("only"), Cursor: q.Get("cursor"), Side: q.Get("side"), Currency: q.Get("currency"),
		Subcategories: q.Get("subcategories") == "true",
		AmountGt:      q.Get("amount_gt"), AmountGte: q.Get("amount_gte"), AmountLt: q.Get("amount_lt"), AmountLte: q.Get("amount_lte"),
		OrAmount: q.Get("or_amount"), AmountCurrency: q.Get("amount_currency")}
	var ok bool
	if f.Account, ok = queryID(w, r, "account"); !ok {
		return
	}
	if f.Among, ok = queryIDs(w, r, "among"); !ok {
		return
	}
	if f.Budget, ok = queryID(w, r, "budget"); !ok {
		return
	}
	if f.Project, ok = queryID(w, r, "project"); !ok {
		return
	}
	if f.Alias, ok = queryID(w, r, "alias"); !ok {
		return
	}
	var outside bool
	if f.Line, outside, ok = queryIDOrNone(w, r, "line"); !ok {
		return
	}
	// A line of a budget, or "none" for what no line takes: never a budget alone.
	if (f.Budget != nil) != (f.Line != nil || outside) {
		WriteProblem(w, http.StatusBadRequest, "invalid_request", "line")
		return
	}
	f.Date = terms.Date(q.Get("date"))
	if f.Category, f.Uncategorized, ok = queryIDOrNone(w, r, "category"); !ok {
		return
	}
	if f.Payee, f.NoPayee, ok = queryIDOrNone(w, r, "payee"); !ok {
		return
	}
	if text := q.Get("limit"); text != "" {
		n, err := strconv.Atoi(text)
		if err != nil || n < 1 {
			WriteProblem(w, http.StatusBadRequest, "invalid_request", "limit")
			return
		}
		f.Limit = n
	}
	page, err := a.ledger.Entries.ListOperations(r.Context(), membership(r).who, f)
	a.reply(w, http.StatusOK, page, err)
}

func (a *api) createOperation(w http.ResponseWriter, r *http.Request) {
	var body entries.OperationInput
	if !decode(w, r, &body) {
		return
	}
	op, err := a.ledger.Entries.CreateOperation(r.Context(), membership(r).who, body)
	status := http.StatusCreated
	if op.Replayed() {
		status = http.StatusOK
	}
	a.reply(w, status, op, err)
}

func (a *api) operation(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r, "id"); ok {
		op, err := a.ledger.Entries.GetOperation(r.Context(), membership(r).who, id)
		a.reply(w, http.StatusOK, op, err)
	}
}

// version is what the body of a route that acts on what the caller saw begins with.
type version struct {
	Version int `json:"version"`
}

func (v version) seen() int { return v.Version }

// decodeVersioned reads the id and the body of such a route, and refuses a body without a version.
func decodeVersioned(w http.ResponseWriter, r *http.Request, body interface{ seen() int }) (uuid.UUID, bool) {
	id, ok := pathID(w, r, "id")
	if !ok || !decode(w, r, body) {
		return id, false
	}
	if body.seen() < 1 {
		WriteProblem(w, http.StatusBadRequest, "invalid_request", "version")
		return id, false
	}
	return id, true
}

// queryYear is the year asked for: 0 when absent, and the ledger chooses; -1 when it is no year, and the
// ledger refuses it as any year out of the books.
func queryYear(r *http.Request) int {
	text := r.URL.Query().Get("year")
	if text == "" {
		return 0
	}
	if year, err := strconv.Atoi(text); err == nil && year != 0 {
		return year
	}
	return -1
}

func (a *api) updateOperation(w http.ResponseWriter, r *http.Request) {
	var body struct {
		version
		entries.OperationPatch
	}
	id, ok := decodeVersioned(w, r, &body)
	if !ok {
		return
	}
	op, err := a.ledger.Entries.UpdateOperation(r.Context(), membership(r).who, id, body.Version, body.OperationPatch)
	a.reply(w, http.StatusOK, op, err)
}

// versioned reads the id and the version of a route that takes nothing else.
func versioned(w http.ResponseWriter, r *http.Request) (uuid.UUID, int, bool) {
	var body version
	id, ok := decodeVersioned(w, r, &body)
	return id, body.Version, ok
}

func (a *api) deleteOperation(w http.ResponseWriter, r *http.Request) {
	if id, v, ok := versioned(w, r); ok {
		ids, err := a.ledger.Entries.DeleteOperation(r.Context(), membership(r).who, id, v)
		a.reply(w, http.StatusOK, map[string]any{"deleted": ids}, err)
	}
}

func (a *api) transition(w http.ResponseWriter, r *http.Request) {
	var body struct {
		version
		// Amount is what was really paid, for confirm alone.
		Amount *money.Money `json:"amount"`
	}
	id, ok := decodeVersioned(w, r, &body)
	if !ok {
		return
	}
	action := r.PathValue("action")
	switch {
	case body.Amount == nil:
		op, err := a.ledger.Entries.Transition(r.Context(), membership(r).who, id, body.Version, action)
		a.reply(w, http.StatusOK, op, err)
	case action != "confirm":
		WriteProblem(w, http.StatusBadRequest, "invalid_request", "amount")
	default:
		op, err := a.ledger.Entries.Confirm(r.Context(), membership(r).who, id, body.Version, body.Amount)
		a.reply(w, http.StatusOK, op, err)
	}
}

func (a *api) history(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r, "id"); ok {
		list, err := a.ledger.History(r.Context(), membership(r).who, id)
		a.reply(w, http.StatusOK, map[string]any{"history": list}, err)
	}
}

func (a *api) payees(w http.ResponseWriter, r *http.Request) {
	who, prefix := membership(r).who, r.URL.Query().Get("prefix")
	list, err := a.ledger.Names.SuggestPayees(r.Context(), who, prefix)
	if err != nil {
		a.fail(w, err)
		return
	}
	guess, err := a.ledger.Names.GuessCategory(r.Context(), who, prefix)
	a.reply(w, http.StatusOK, map[string]any{"payees": list, "guess": guess}, err)
}

func (a *api) summary(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	sum, err := a.ledger.Entries.Summary(r.Context(), membership(r).who, terms.Date(q.Get("from")), terms.Date(q.Get("to")))
	a.reply(w, http.StatusOK, sum, err)
}

func (a *api) nextUndo(w http.ResponseWriter, r *http.Request) {
	preview, err := a.ledger.NextUndo(r.Context(), membership(r).who)
	a.reply(w, http.StatusOK, preview, err)
}

func (a *api) undo(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ActionRef uuid.UUID `json:"action_ref"`
	}
	if !decode(w, r, &body) {
		return
	}
	result, err := a.ledger.Undo(r.Context(), membership(r).who, body.ActionRef)
	a.reply(w, http.StatusOK, result, err)
}

func (a *api) spending(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	query := reports.SpendingQuery{From: terms.Date(q.Get("from")), To: terms.Date(q.Get("to")), By: q.Get("by")}
	var ok bool
	if query.Account, ok = queryID(w, r, "account"); !ok {
		return
	}
	if query.Category, ok = queryID(w, r, "category"); !ok {
		return
	}
	if query.Among, ok = queryIDs(w, r, "among"); !ok {
		return
	}
	report, err := a.ledger.Reports.Spending(r.Context(), membership(r).who, query)
	a.reply(w, http.StatusOK, report, err)
}

func (a *api) runningTotal(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	query := budgets.RunningQuery{From: terms.Date(q.Get("from")), To: terms.Date(q.Get("to")), Date: terms.Date(q.Get("date")),
		Side: q.Get("side"), Currency: q.Get("currency"), Subcategories: q.Get("subcategories") == "true"}
	var ok bool
	if query.Category, query.Uncategorized, ok = queryIDOrNone(w, r, "category"); !ok {
		return
	}
	if query.Among, ok = queryIDs(w, r, "among"); !ok {
		return
	}
	if query.Budget, ok = queryID(w, r, "budget"); !ok {
		return
	}
	if query.Line, ok = queryID(w, r, "line"); !ok {
		return
	}
	report, err := a.ledger.Budgets.RunningTotal(r.Context(), membership(r).who, query)
	a.reply(w, http.StatusOK, report, err)
}

func (a *api) netWorth(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	query := reports.NetWorthQuery{From: terms.Date(q.Get("from")), To: terms.Date(q.Get("to")), Step: q.Get("step")}
	var ok bool
	if query.Account, ok = queryID(w, r, "account"); !ok {
		return
	}
	if q.Has("securities") {
		if q.Get("securities") != "true" {
			WriteProblem(w, http.StatusBadRequest, "invalid_request", "securities")
			return
		}
		query.Securities = true
	}
	report, err := a.ledger.Reports.NetWorth(r.Context(), membership(r).who, query)
	a.reply(w, http.StatusOK, report, err)
}

func (a *api) pension(w http.ResponseWriter, r *http.Request) {
	out, err := a.ledger.Tax.Pension(r.Context(), membership(r).who, queryYear(r))
	a.reply(w, http.StatusOK, out, err)
}

func (a *api) forecast(w http.ResponseWriter, r *http.Request) {
	months := 3
	if text := r.URL.Query().Get("months"); text != "" {
		months, _ = strconv.Atoi(text) // refused below when it is no number
	}
	report, err := a.ledger.Plan.Forecast(r.Context(), membership(r).who, months)
	a.reply(w, http.StatusOK, report, err)
}
