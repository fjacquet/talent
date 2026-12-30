package httpapi

import (
	"context"
	"net/http"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/imports"
)

// Import rules, and the categories that an AI service suggests for a preview.

const (
	// Questions of one family to the service, which the host pays for.
	suggestions      = 20
	suggestionWindow = 24 * time.Hour
)

type ruleBody struct {
	Rule  imports.ImportRule `json:"rule"`
	Apply bool               `json:"apply"`
	// ID names the rule that a preview changes.
	ID uuid.UUID `json:"id,omitzero"`
}

func (a *api) importRules(w http.ResponseWriter, r *http.Request) {
	list, err := a.ledger.Imports.ImportRules(r.Context(), membership(r).who)
	a.reply(w, http.StatusOK, map[string]any{"rules": list}, err)
}

func (a *api) previewImportRule(w http.ResponseWriter, r *http.Request) {
	var body ruleBody
	if !decode(w, r, &body) {
		return
	}
	out, err := a.ledger.Imports.PreviewImportRule(r.Context(), membership(r).who, body.ID, body.Rule)
	a.reply(w, http.StatusOK, out, err)
}

func (a *api) createImportRule(w http.ResponseWriter, r *http.Request) {
	a.saveImportRule(w, r, uuid.Nil())
}

func (a *api) changeImportRule(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r, "id"); ok {
		a.saveImportRule(w, r, id)
	}
}

func (a *api) saveImportRule(w http.ResponseWriter, r *http.Request, id uuid.UUID) {
	var body ruleBody
	if !decode(w, r, &body) {
		return
	}
	out, err := a.ledger.Imports.SaveImportRule(r.Context(), membership(r).who, id, body.Rule, body.Apply)
	a.reply(w, http.StatusOK, out, err)
}

func (a *api) deleteImportRule(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r, "id"); ok {
		a.reply(w, 0, nil, a.ledger.Imports.DeleteImportRule(r.Context(), membership(r).who, id))
	}
}

// suggestCategories asks the service about the rows of the caller's preview that have no category.
// Nothing is stored: the screen holds the answer until the person accepts.
func (a *api) suggestCategories(w http.ResponseWriter, r *http.Request) {
	who := membership(r).who
	if a.suggest == nil {
		WriteProblem(w, http.StatusNotFound, "not_found", "")
		return
	}
	q, err := a.ledger.Imports.Question(r.Context(), who)
	if err != nil {
		a.fail(w, err)
		return
	}
	said := map[int]string{}
	if len(q.Merchants) > 0 && len(q.Categories) > 0 {
		if a.suggested.OnLimit(w, r, who.Space.String()) {
			WriteProblem(w, http.StatusTooManyRequests, "rate_limited", "")
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), time.Minute)
		defer cancel()
		if said, err = a.suggest(ctx, q.Categories, q.Merchants); err != nil {
			// The error holds nothing of what was sent or answered.
			a.log.Warn("category suggestions failed", "error", err)
			WriteProblem(w, http.StatusBadGateway, "ai_failed", "")
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"suggestions": q.Answer(said)})
}
