package httpapi

import (
	"net/http"
	"strconv"

	"github.com/fjacquet/talent/internal/ledger/tax"
)

// taxReport reads the file of the year asked for; absent, the server chooses.
func (a *api) taxReport(r *http.Request) (tax.TaxReport, error) {
	return a.ledger.Tax.Tax(r.Context(), membership(r).who, queryYear(r))
}

func (a *api) tax(w http.ResponseWriter, r *http.Request) {
	out, err := a.taxReport(r)
	a.reply(w, http.StatusOK, out, err)
}

func (a *api) taxCSV(w http.ResponseWriter, r *http.Request) {
	lang, known := language(r.URL.Query().Get("language"))
	if !known {
		WriteProblem(w, http.StatusBadRequest, "invalid_request", "")
		return
	}
	out, err := a.taxReport(r)
	if err != nil {
		a.fail(w, err)
		return
	}
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="talent-tax-`+strconv.Itoa(out.Year)+`.csv"`)
	// A download that the browser gives up has nobody to tell. It is a CSV, with nosniff: never a page.
	// nosemgrep: go.net.xss.no-direct-write-to-responsewriter-taint.no-direct-write-to-responsewriter-taint
	_, _ = w.Write(out.CSV(lang))
}
