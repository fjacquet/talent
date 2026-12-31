package httpapi

import (
	"net/http"

	"github.com/fjacquet/talent/internal/ledger/reports"
)

func (a *api) todo(w http.ResponseWriter, r *http.Request) {
	out, err := a.ledger.Todo(r.Context(), membership(r).who)
	a.reply(w, http.StatusOK, out, err)
}

func (a *api) situation(w http.ResponseWriter, r *http.Request) {
	out, err := a.ledger.Reports.Situation(r.Context(), membership(r).who)
	a.reply(w, http.StatusOK, out, err)
}

// convertedSituation is the situation in one currency, the only sum of several there is.
func (a *api) convertedSituation(w http.ResponseWriter, r *http.Request) {
	out, err := a.ledger.Reports.Converted(r.Context(), membership(r).who, r.URL.Query().Get("currency"))
	a.reply(w, http.StatusOK, out, err)
}

func (a *api) savedReports(w http.ResponseWriter, r *http.Request) {
	list, err := a.ledger.Reports.SavedReports(r.Context(), membership(r).who)
	a.reply(w, http.StatusOK, map[string]any{"reports": list}, err)
}

func (a *api) saveReport(w http.ResponseWriter, r *http.Request) {
	var body reports.ReportSettings
	if !decode(w, r, &body) {
		return
	}
	id, err := a.ledger.Reports.SaveReport(r.Context(), membership(r).who, body)
	a.reply(w, http.StatusCreated, map[string]any{"id": id}, err)
}

func (a *api) renameReport(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	var body struct {
		Name string `json:"name"`
	}
	if !ok || !decode(w, r, &body) {
		return
	}
	a.reply(w, 0, nil, a.ledger.Reports.RenameReport(r.Context(), membership(r).who, id, body.Name))
}

func (a *api) deleteReport(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r, "id"); ok {
		a.reply(w, 0, nil, a.ledger.Reports.DeleteReport(r.Context(), membership(r).who, id))
	}
}
