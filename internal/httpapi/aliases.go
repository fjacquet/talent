package httpapi

import (
	"net/http"

	"github.com/fjacquet/talent/internal/ledger/names"
)

func (a *api) payeeAliases(w http.ResponseWriter, r *http.Request) {
	list, proposals, err := a.ledger.Names.Aliases(r.Context(), membership(r).who)
	a.reply(w, http.StatusOK, map[string]any{"aliases": list, "proposals": proposals}, err)
}

func (a *api) createPayeeAlias(w http.ResponseWriter, r *http.Request) {
	var body names.AliasInput
	if !decode(w, r, &body) {
		return
	}
	id, err := a.ledger.Names.CreateAlias(r.Context(), membership(r).who, body)
	a.reply(w, http.StatusCreated, map[string]any{"id": id}, err)
}

func (a *api) updatePayeeAlias(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	var body names.AliasInput
	if !ok || !decode(w, r, &body) {
		return
	}
	a.reply(w, 0, nil, a.ledger.Names.UpdateAlias(r.Context(), membership(r).who, id, body))
}

func (a *api) deletePayeeAlias(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r, "id"); ok {
		a.reply(w, 0, nil, a.ledger.Names.DeleteAlias(r.Context(), membership(r).who, id))
	}
}

func (a *api) refusePayeeAlias(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Start string `json:"start"`
	}
	if decode(w, r, &body) {
		a.reply(w, 0, nil, a.ledger.Names.RefuseAlias(r.Context(), membership(r).who, body.Start))
	}
}
