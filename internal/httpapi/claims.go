package httpapi

import (
	"net/http"

	"github.com/fjacquet/talent/internal/ledger"
)

func (a *api) claims(w http.ResponseWriter, r *http.Request) {
	out, err := a.ledger.Claims(r.Context(), membership(r).who, r.URL.Query().Get("all") == "true")
	a.reply(w, http.StatusOK, out, err)
}

func (a *api) operationClaims(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r, "id"); ok {
		out, err := a.ledger.OperationClaims(r.Context(), membership(r).who, id)
		a.reply(w, http.StatusOK, out, err)
	}
}

func (a *api) setClaim(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	var body ledger.ClaimInput
	if !ok || !decode(w, r, &body) {
		return
	}
	a.reply(w, 0, nil, a.ledger.SetClaim(r.Context(), membership(r).who, id, body))
}

func (a *api) deleteClaim(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r, "id"); ok {
		a.reply(w, 0, nil, a.ledger.DeleteClaim(r.Context(), membership(r).who, id))
	}
}

func (a *api) closeClaim(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	action := r.PathValue("action")
	if action != "close" && action != "reopen" {
		WriteProblem(w, http.StatusNotFound, "not_found", "")
		return
	}
	a.reply(w, 0, nil, a.ledger.CloseClaim(r.Context(), membership(r).who, id, action == "close"))
}

func (a *api) setRefunds(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	var body struct {
		Links []ledger.ClaimLink `json:"links"`
	}
	if !ok || !decode(w, r, &body) {
		return
	}
	a.reply(w, 0, nil, a.ledger.SetRefund(r.Context(), membership(r).who, id, body.Links))
}
