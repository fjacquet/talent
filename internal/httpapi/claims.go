package httpapi

import (
	"net/http"

	"github.com/fjacquet/talent/internal/ledger/claims"
)

func (a *api) claims(w http.ResponseWriter, r *http.Request) {
	out, err := a.ledger.Claims.Claims(r.Context(), membership(r).who, r.URL.Query().Get("all") == "true")
	a.reply(w, http.StatusOK, out, err)
}

func (a *api) operationClaims(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r, "id"); ok {
		out, err := a.ledger.Claims.OperationClaims(r.Context(), membership(r).who, id)
		a.reply(w, http.StatusOK, out, err)
	}
}

func (a *api) setClaim(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	var body claims.ClaimInput
	if !ok || !decode(w, r, &body) {
		return
	}
	a.reply(w, 0, nil, a.ledger.Claims.SetClaim(r.Context(), membership(r).who, id, body))
}

func (a *api) deleteClaim(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r, "id"); ok {
		a.reply(w, 0, nil, a.ledger.Claims.DeleteClaim(r.Context(), membership(r).who, id))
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
	a.reply(w, 0, nil, a.ledger.Claims.CloseClaim(r.Context(), membership(r).who, id, action == "close"))
}

func (a *api) setRefunds(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	var body struct {
		Links []claims.ClaimLink `json:"links"`
	}
	if !ok || !decode(w, r, &body) {
		return
	}
	a.reply(w, 0, nil, a.ledger.Claims.SetRefund(r.Context(), membership(r).who, id, body.Links))
}
