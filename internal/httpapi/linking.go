package httpapi

import (
	"context"
	"net/http"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/store"
)

// Linking bank lines by hand, and merging categories and payees.

func (a *api) bankLines(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r, "id"); ok {
		list, err := a.ledger.BankLines(r.Context(), membership(r).who, id)
		a.reply(w, http.StatusOK, map[string]any{"lines": list}, err)
	}
}

func (a *api) bankLine(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r, "id"); ok {
		view, err := a.ledger.BankLine(r.Context(), membership(r).who, id)
		a.reply(w, http.StatusOK, view, err)
	}
}

func (a *api) match(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		Operations []ledger.LineLink `json:"operations"`
	}
	if !decode(w, r, &body) {
		return
	}
	result, err := a.ledger.Match(r.Context(), membership(r).who, id, body.Operations)
	a.reply(w, http.StatusOK, result, err)
}

func (a *api) operationFromLine(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body ledger.FromLineInput
	if !decode(w, r, &body) {
		return
	}
	o, err := a.ledger.OperationFromLine(r.Context(), membership(r).who, id, body)
	a.reply(w, http.StatusCreated, o, err)
}

func (a *api) detach(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		Version int `json:"version"`
	}
	if !decode(w, r, &body) {
		return
	}
	o, err := a.ledger.Detach(r.Context(), membership(r).who, id, body.Version)
	a.reply(w, http.StatusOK, o, err)
}

func (a *api) splitOperation(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		Version int         `json:"version"`
		Lines   []uuid.UUID `json:"line_ids"`
	}
	if !decode(w, r, &body) {
		return
	}
	parts, err := a.ledger.SplitOperation(r.Context(), membership(r).who, id, body.Version, body.Lines)
	a.reply(w, http.StatusOK, map[string]any{"operations": parts}, err)
}

type mergePreview func(context.Context, store.Who, uuid.UUID, uuid.UUID) (ledger.MergePreview, error)

func (a *api) previewMerge(of mergePreview) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r, "id")
		if !ok {
			return
		}
		into, err := uuid.Parse(r.URL.Query().Get("into"))
		if err != nil {
			WriteProblem(w, http.StatusBadRequest, "invalid_request", "into")
			return
		}
		p, err := of(r.Context(), membership(r).who, id, into)
		a.reply(w, http.StatusOK, p, err)
	}
}

func (a *api) merge(do func(context.Context, store.Who, uuid.UUID, uuid.UUID) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := pathID(w, r, "id")
		if !ok {
			return
		}
		var body struct {
			Into uuid.UUID `json:"into"`
		}
		if !decode(w, r, &body) {
			return
		}
		a.reply(w, 0, nil, do(r.Context(), membership(r).who, id, body.Into))
	}
}

func (a *api) payeeList(w http.ResponseWriter, r *http.Request) {
	list, err := a.ledger.PayeeList(r.Context(), membership(r).who)
	a.reply(w, http.StatusOK, map[string]any{"payees": list}, err)
}

func (a *api) renamePayee(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	if !decode(w, r, &body) {
		return
	}
	a.reply(w, 0, nil, a.ledger.RenamePayee(r.Context(), membership(r).who, id, body.Name))
}
