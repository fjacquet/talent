package httpapi

import (
	"context"
	"encoding/json/jsontext"
	"net/http"
	"slices"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/store"
)

// optionalID reads a member that is a uuid or null. ok is false for anything else, absence included.
func optionalID(raw jsontext.Value) (*uuid.UUID, bool) {
	if raw.Kind() == 'n' {
		return nil, true
	}
	if raw.Kind() != '"' {
		return nil, false
	}
	text, err := jsontext.AppendUnquote(nil, raw)
	if err != nil {
		return nil, false
	}
	id, err := uuid.Parse(string(text))
	return &id, err == nil
}

func (a *api) categories(w http.ResponseWriter, r *http.Request) {
	list, err := a.ledger.Names.Categories(r.Context(), membership(r).who)
	a.reply(w, http.StatusOK, map[string]any{"categories": list}, err)
}

func (a *api) createCategory(w http.ResponseWriter, r *http.Request) {
	var body names.CategoryInput
	if !decode(w, r, &body) {
		return
	}
	category, err := a.ledger.Names.CreateCategory(r.Context(), membership(r).who, body)
	a.reply(w, http.StatusCreated, category, err)
}

func (a *api) updateCategory(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		Name   *string        `json:"name"`
		Sense  *string        `json:"sense"`
		Icon   *string        `json:"icon"`
		Color  *string        `json:"color"`
		Tax    *string        `json:"tax"`
		Fixed  *bool          `json:"fixed"`
		Parent jsontext.Value `json:"parent_id"`
	}
	if !decode(w, r, &body) {
		return
	}
	patch := names.CategoryPatch{Name: body.Name, Sense: body.Sense, Icon: body.Icon, Color: body.Color, Tax: body.Tax, Fixed: body.Fixed, Move: len(body.Parent) > 0}
	if patch.Move {
		if patch.Parent, ok = optionalID(body.Parent); !ok {
			WriteProblem(w, http.StatusBadRequest, "invalid_request", "parent_id")
			return
		}
	}
	category, err := a.ledger.Names.UpdateCategory(r.Context(), membership(r).who, id, patch)
	a.reply(w, http.StatusOK, category, err)
}

func (a *api) deleteCategory(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		Replacement jsontext.Value `json:"replacement"`
	}
	if !decode(w, r, &body) {
		return
	}
	// Said explicitly, null included: nothing is moved by omission.
	replacement, ok := optionalID(body.Replacement)
	if !ok {
		WriteProblem(w, http.StatusBadRequest, "invalid_request", "replacement")
		return
	}
	a.reply(w, 0, nil, a.ledger.Names.DeleteCategory(r.Context(), membership(r).who, id, replacement))
}

func (a *api) defaultCategories(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Language string `json:"language"`
	}
	if !decode(w, r, &body) {
		return
	}
	lang, known := language(body.Language)
	if !known {
		WriteProblem(w, http.StatusBadRequest, "invalid_request", "language")
		return
	}
	a.reply(w, 0, nil, a.ledger.Names.SeedCategories(r.Context(), membership(r).who, lang))
}

func (a *api) importKnown(w http.ResponseWriter, r *http.Request) {
	var body names.KnownFiles
	if !decode(w, r, &body) {
		return
	}
	result, err := a.ledger.Names.ImportKnown(r.Context(), membership(r).who, body)
	a.reply(w, http.StatusOK, result, err)
}

func (a *api) knownLabels(w http.ResponseWriter, r *http.Request) {
	list, count, err := a.ledger.Names.KnownLabels(r.Context(), membership(r).who, r.URL.Query().Get("search"), r.URL.Query().Get("all") == "1")
	a.reply(w, http.StatusOK, map[string]any{"labels": list, "count": count}, err)
}

func (a *api) setKnownLabel(w http.ResponseWriter, r *http.Request) {
	var body names.KnownLabel
	if !decode(w, r, &body) {
		return
	}
	a.reply(w, 0, nil, a.ledger.Names.SetKnownLabel(r.Context(), membership(r).who, body))
}

func (a *api) deleteKnownLabel(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Kind  string `json:"kind"`
		Sense string `json:"sense"`
		Label string `json:"label"`
	}
	if !decode(w, r, &body) {
		return
	}
	a.reply(w, 0, nil, a.ledger.Names.DeleteKnownLabel(r.Context(), membership(r).who,
		names.KnownLabel{Kind: body.Kind, Sense: body.Sense, Label: body.Label}))
}

// setKnownLabels changes the category of several labels at once, or forgets them when it is null.
func (a *api) setKnownLabels(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Labels []struct {
			Kind  string `json:"kind"`
			Sense string `json:"sense"`
			Label string `json:"label"`
		} `json:"labels"`
		Category jsontext.Value `json:"category_id"`
		Past     bool           `json:"past"`
	}
	if !decode(w, r, &body) {
		return
	}
	// Said explicitly, null included: nothing is forgotten by omission.
	category, ok := optionalID(body.Category)
	if !ok {
		WriteProblem(w, http.StatusBadRequest, "invalid_request", "category_id")
		return
	}
	list := make([]names.KnownLabel, len(body.Labels))
	for i, l := range body.Labels {
		list[i] = names.KnownLabel{Kind: l.Kind, Sense: l.Sense, Label: l.Label}
	}
	changed, operations, err := a.ledger.Learnt.SetNames(r.Context(), membership(r).who, list, category, body.Past)
	a.reply(w, http.StatusOK, map[string]any{"changed": changed, "operations": operations}, err)
}

func (a *api) exportKnown(w http.ResponseWriter, r *http.Request) {
	file := r.PathValue("file")
	text, err := a.ledger.Names.ExportKnown(r.Context(), membership(r).who, file)
	if err != nil {
		a.fail(w, err)
		return
	}
	// One of three known names by now.
	w.Header().Set("Content-Disposition", "attachment; filename="+file)
	w.Header().Set("Content-Type", "application/yaml")
	w.Write(text)
}

// The languages a space may be created in; absent means French.
func language(l string) (string, bool) {
	if l == "" {
		return "fr", true
	}
	return l, slices.Contains(terms.Languages, l)
}

// seed gives a new space its categories. The person is registered by now: a failure is only logged,
// and POST categories/defaults repairs it.
func (a *api) seed(ctx context.Context, who store.Who, language string) {
	if err := a.ledger.Names.SeedCategories(ctx, who, language); err != nil {
		a.log.Error("seeding categories failed", "error", err)
	}
}
