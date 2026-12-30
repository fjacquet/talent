package httpapi

import "net/http"

func (a *api) yearReport(w http.ResponseWriter, r *http.Request) {
	out, err := a.ledger.Reports.Year(r.Context(), membership(r).who, queryYear(r))
	a.reply(w, http.StatusOK, out, err)
}
