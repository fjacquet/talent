package httpapi

import (
	"net/http"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/terms"
)

// pathID reads an id from the path. What is not one names nothing.
func pathID(w http.ResponseWriter, r *http.Request, name string) (uuid.UUID, bool) {
	id, err := uuid.Parse(r.PathValue(name))
	if err != nil || id == uuid.Nil() {
		WriteProblem(w, http.StatusNotFound, "not_found", "")
		return uuid.Nil(), false
	}
	return id, true
}

// reply answers with v, or with no content when v is nil.
func (a *api) reply(w http.ResponseWriter, status int, v any, err error) {
	switch {
	case err != nil:
		a.fail(w, err)
	case v == nil:
		w.WriteHeader(http.StatusNoContent)
	default:
		writeJSON(w, status, v)
	}
}

func (a *api) spaces(w http.ResponseWriter, r *http.Request) {
	profile, err := a.auth.Me(r.Context(), session(r).User)
	a.reply(w, http.StatusOK, map[string]any{"spaces": profile.Spaces}, err)
}

func (a *api) members(w http.ResponseWriter, r *http.Request) {
	list, err := a.ledger.Accounts.Members(r.Context(), membership(r).who)
	a.reply(w, http.StatusOK, map[string]any{"members": list}, err)
}

func (a *api) accounts(w http.ResponseWriter, r *http.Request) {
	list, err := a.ledger.Accounts.ListAccounts(r.Context(), membership(r).who)
	a.reply(w, http.StatusOK, list, err)
	a.quotesDue(err)
}

func (a *api) createAccount(w http.ResponseWriter, r *http.Request) {
	var body accounts.AccountInput
	if !decode(w, r, &body) {
		return
	}
	account, err := a.ledger.Accounts.CreateAccount(r.Context(), membership(r).who, body)
	a.reply(w, http.StatusCreated, account, err)
}

func (a *api) updateAccount(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	var body accounts.AccountPatch
	if !ok || !decode(w, r, &body) {
		return
	}
	account, err := a.ledger.Accounts.UpdateAccount(r.Context(), membership(r).who, id, body)
	a.reply(w, http.StatusOK, account, err)
}

func (a *api) deleteAccount(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r, "id"); ok {
		a.reply(w, 0, nil, a.ledger.Accounts.DeleteAccount(r.Context(), membership(r).who, id, r.URL.Query().Get("force") == "true"))
	}
}

func (a *api) closeAccount(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r, "id"); ok {
		a.reply(w, 0, nil, a.ledger.Accounts.CloseAccount(r.Context(), membership(r).who, id))
	}
}

func (a *api) reopenAccount(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r, "id"); ok {
		a.reply(w, 0, nil, a.ledger.Accounts.ReopenAccount(r.Context(), membership(r).who, id))
	}
}

func (a *api) access(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	list, err := a.ledger.Accounts.Access(r.Context(), membership(r).who, id)
	a.reply(w, http.StatusOK, map[string]any{"access": list}, err)
}

func (a *api) sharePreview(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	payees, err := a.ledger.Accounts.SharePreview(r.Context(), membership(r).who, id)
	a.reply(w, http.StatusOK, map[string]any{"payees": payees}, err)
}

func (a *api) setAccess(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	user, ok := pathID(w, r, "user")
	if !ok {
		return
	}
	var body struct {
		Level string `json:"level"`
	}
	if !decode(w, r, &body) {
		return
	}
	level, known := terms.ParseLevel(body.Level)
	if !known {
		WriteProblem(w, http.StatusBadRequest, "invalid_request", "level")
		return
	}
	a.reply(w, 0, nil, a.ledger.Accounts.SetAccess(r.Context(), membership(r).who, id, user, level))
}

func (a *api) setRole(w http.ResponseWriter, r *http.Request) {
	user, ok := pathID(w, r, "user")
	var body struct {
		Role string `json:"role"`
	}
	if !ok || !decode(w, r, &body) {
		return
	}
	a.reply(w, 0, nil, a.ledger.Accounts.SetRole(r.Context(), membership(r).who, user, body.Role))
}

func (a *api) removeMember(w http.ResponseWriter, r *http.Request) {
	user, ok := pathID(w, r, "user")
	if !ok {
		return
	}
	a.reply(w, 0, nil, a.ledger.Accounts.RemoveMember(r.Context(), membership(r).who, user))
}

func (a *api) setView(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Accounts []accounts.View `json:"accounts"`
	}
	if !decode(w, r, &body) {
		return
	}
	a.reply(w, 0, nil, a.ledger.Accounts.SetView(r.Context(), membership(r).who, body.Accounts))
}
