package httpapi

import (
	"net/http"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
)

func (a *api) budgets(w http.ResponseWriter, r *http.Request) {
	list, err := a.ledger.Budgets(r.Context(), membership(r).who, ledger.Date(r.URL.Query().Get("date")))
	a.reply(w, http.StatusOK, map[string]any{"budgets": list}, err)
}

func (a *api) createBudget(w http.ResponseWriter, r *http.Request) {
	var body ledger.BudgetInput
	if !decode(w, r, &body) {
		return
	}
	id, err := a.ledger.CreateBudget(r.Context(), membership(r).who, body)
	a.reply(w, http.StatusCreated, map[string]any{"id": id}, err)
}

func (a *api) updateBudget(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	var body ledger.BudgetPatch
	if !ok || !decode(w, r, &body) {
		return
	}
	a.reply(w, 0, nil, a.ledger.UpdateBudget(r.Context(), membership(r).who, id, body))
}

func (a *api) deleteBudget(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r, "id"); ok {
		a.reply(w, 0, nil, a.ledger.DeleteBudget(r.Context(), membership(r).who, id))
	}
}

func (a *api) addBudgetLine(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	var body ledger.LineInput
	if !ok || !decode(w, r, &body) {
		return
	}
	a.reply(w, 0, nil, a.ledger.AddBudgetLine(r.Context(), membership(r).who, id, body))
}

func (a *api) updateBudgetLine(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	line, ok := pathID(w, r, "line")
	var body ledger.LinePatch
	if !ok || !decode(w, r, &body) {
		return
	}
	changed, err := a.ledger.UpdateBudgetLine(r.Context(), membership(r).who, id, line, body)
	if changed == nil {
		a.reply(w, 0, nil, err)
		return
	}
	a.reply(w, http.StatusOK, changed, err)
}

func (a *api) deleteBudgetLine(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	if line, ok := pathID(w, r, "line"); ok {
		a.reply(w, 0, nil, a.ledger.DeleteBudgetLine(r.Context(), membership(r).who, id, line))
	}
}

func (a *api) shareBudget(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	var body struct {
		Users []uuid.UUID `json:"user_ids"`
	}
	if !ok || !decode(w, r, &body) {
		return
	}
	a.reply(w, 0, nil, a.ledger.ShareBudget(r.Context(), membership(r).who, id, body.Users))
}

func (a *api) proposeBudget(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	var accounts []uuid.UUID
	for _, text := range q["account"] {
		id, err := uuid.Parse(text)
		if err != nil {
			WriteProblem(w, http.StatusBadRequest, "invalid_request", "account")
			return
		}
		accounts = append(accounts, id)
	}
	out, err := a.ledger.ProposeBudget(r.Context(), membership(r).who, q.Get("currency"), accounts)
	a.reply(w, http.StatusOK, out, err)
}

func (a *api) goals(w http.ResponseWriter, r *http.Request) {
	book, err := a.ledger.GoalBook(r.Context(), membership(r).who)
	a.reply(w, http.StatusOK, book, err)
}

func (a *api) createGoal(w http.ResponseWriter, r *http.Request) {
	var body ledger.GoalInput
	if !decode(w, r, &body) {
		return
	}
	id, err := a.ledger.SetGoal(r.Context(), membership(r).who, uuid.Nil(), body)
	a.reply(w, http.StatusCreated, map[string]any{"id": id}, err)
}

func (a *api) updateGoal(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	var body ledger.GoalInput
	if !ok || !decode(w, r, &body) {
		return
	}
	// The nil id would make a new one.
	if id == uuid.Nil() {
		a.fail(w, ledger.ErrNotFound)
		return
	}
	_, err := a.ledger.SetGoal(r.Context(), membership(r).who, id, body)
	a.reply(w, 0, nil, err)
}

func (a *api) deleteGoal(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r, "id"); ok {
		a.reply(w, 0, nil, a.ledger.DeleteGoal(r.Context(), membership(r).who, id))
	}
}

// The gestures of a provision: each names the version it saw, so that twice never counts twice.
func (a *api) setGoalAside(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	var body struct {
		Version int `json:"version"`
	}
	if !ok || !decode(w, r, &body) {
		return
	}
	a.reply(w, 0, nil, a.ledger.SetAsideMonth(r.Context(), membership(r).who, id, body.Version))
}

func (a *api) payGoal(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	var body ledger.Payment
	if !ok || !decode(w, r, &body) {
		return
	}
	a.reply(w, 0, nil, a.ledger.PayProvision(r.Context(), membership(r).who, id, body))
}

func (a *api) undoGoal(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	var body struct {
		Version int `json:"version"`
	}
	if !ok || !decode(w, r, &body) {
		return
	}
	a.reply(w, 0, nil, a.ledger.UndoProvision(r.Context(), membership(r).who, id, body.Version))
}
