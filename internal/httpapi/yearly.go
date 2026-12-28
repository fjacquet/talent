package httpapi

import (
	"net/http"
	"strconv"
)

func (a *api) yearReport(w http.ResponseWriter, r *http.Request) {
	year := 0 // absent, the server chooses
	if text := r.URL.Query().Get("year"); text != "" {
		var err error
		if year, err = strconv.Atoi(text); err != nil || year == 0 {
			year = -1 // refused as any year out of the books
		}
	}
	out, err := a.ledger.Year(r.Context(), membership(r).who, year)
	a.reply(w, http.StatusOK, out, err)
}
