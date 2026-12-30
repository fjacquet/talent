package httpapi

import "net/http"

func (a *api) markets(w http.ResponseWriter, r *http.Request) {
	out, err := a.ledger.Securities.Markets(r.Context(), membership(r).who)
	a.reply(w, http.StatusOK, out, err)
}
