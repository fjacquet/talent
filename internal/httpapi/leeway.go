package httpapi

import "net/http"

func (a *api) leeway(w http.ResponseWriter, r *http.Request) {
	out, err := a.ledger.Plan.Leeway(r.Context(), membership(r).who)
	a.reply(w, http.StatusOK, out, err)
}
