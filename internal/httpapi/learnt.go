package httpapi

import (
	"net/http"

	"github.com/fjacquet/talent/internal/ledger/learnt"
)

// learntNames answers what of the known names is to settle.
func (a *api) learntNames(w http.ResponseWriter, r *http.Request) {
	doubts, missing, err := a.ledger.Learnt.Pending(r.Context(), membership(r).who)
	a.reply(w, http.StatusOK, map[string]any{"doubts": doubts, "missing": missing}, err)
}

// settleNames takes the decisions on them.
func (a *api) settleNames(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Decisions []learnt.Decision `json:"decisions"`
	}
	if !decode(w, r, &body) {
		return
	}
	changed, err := a.ledger.Learnt.Settle(r.Context(), membership(r).who, body.Decisions)
	a.reply(w, http.StatusOK, map[string]any{"changed": changed}, err)
}

func (a *api) addMissingNames(w http.ResponseWriter, r *http.Request) {
	added, err := a.ledger.Learnt.AddMissing(r.Context(), membership(r).who)
	a.reply(w, http.StatusOK, map[string]any{"added": added}, err)
}
