package httpapi

import (
	"net/http"

	"github.com/fjacquet/talent/internal/ledger/entries"
)

func (a *api) projects(w http.ResponseWriter, r *http.Request) {
	list, err := a.ledger.Entries.Projects(r.Context(), membership(r).who)
	a.reply(w, http.StatusOK, map[string]any{"projects": list}, err)
}

func (a *api) createProject(w http.ResponseWriter, r *http.Request) {
	var body entries.ProjectInput
	if !decode(w, r, &body) {
		return
	}
	id, err := a.ledger.Entries.CreateProject(r.Context(), membership(r).who, body)
	a.reply(w, http.StatusCreated, map[string]any{"id": id}, err)
}

func (a *api) updateProject(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	var body entries.ProjectPatch
	if !ok || !decode(w, r, &body) {
		return
	}
	a.reply(w, 0, nil, a.ledger.Entries.UpdateProject(r.Context(), membership(r).who, id, body))
}

func (a *api) deleteProject(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r, "id"); ok {
		a.reply(w, 0, nil, a.ledger.Entries.DeleteProject(r.Context(), membership(r).who, id))
	}
}

// fileOperations sets the category or the project of several operations at once.
func (a *api) fileOperations(w http.ResponseWriter, r *http.Request) {
	var body entries.Filings
	if !decode(w, r, &body) {
		return
	}
	changed, err := a.ledger.Entries.FileOperations(r.Context(), membership(r).who, body)
	a.reply(w, http.StatusOK, map[string]any{"changed": changed}, err)
}

// previewFilings says what filing by the known names would do.
func (a *api) previewFilings(w http.ResponseWriter, r *http.Request) {
	var body entries.Filings
	if !decode(w, r, &body) {
		return
	}
	out, err := a.ledger.Entries.PreviewFilings(r.Context(), membership(r).who, body)
	a.reply(w, http.StatusOK, out, err)
}

func (a *api) rhythm(w http.ResponseWriter, r *http.Request) {
	out, err := a.ledger.Plan.Rhythm(r.Context(), membership(r).who)
	a.reply(w, http.StatusOK, out, err)
}
