package httpapi

import (
	"context"
	"net/http"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
)

func (a *api) statements(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r, "id"); ok {
		list, err := a.ledger.Entries.Statements(r.Context(), membership(r).who, id)
		a.reply(w, http.StatusOK, list, err)
	}
}

func (a *api) openStatement(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body entries.StatementInput
	if !decode(w, r, &body) {
		return
	}
	view, err := a.ledger.Entries.OpenStatement(r.Context(), membership(r).who, id, body)
	a.reply(w, http.StatusCreated, view, err)
}

// onStatement serves what answers the statement as it stands after it.
func (a *api) onStatement(w http.ResponseWriter, r *http.Request,
	do func(context.Context, store.Who, uuid.UUID) (entries.StatementView, error)) {
	if id, ok := pathID(w, r, "id"); ok {
		view, err := do(r.Context(), membership(r).who, id)
		a.reply(w, http.StatusOK, view, err)
	}
}

func (a *api) statement(w http.ResponseWriter, r *http.Request) {
	a.onStatement(w, r, a.ledger.Entries.GetStatement)
}

func (a *api) closeStatement(w http.ResponseWriter, r *http.Request) {
	a.onStatement(w, r, a.ledger.Entries.CloseStatement)
}

func (a *api) unlockStatement(w http.ResponseWriter, r *http.Request) {
	a.onStatement(w, r, a.ledger.Entries.UnlockStatement)
}

func (a *api) tickStatement(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Operations []uuid.UUID `json:"operation_ids"`
		Ticked     bool        `json:"ticked"`
	}
	if !decode(w, r, &body) {
		return
	}
	a.onStatement(w, r, func(ctx context.Context, who store.Who, id uuid.UUID) (entries.StatementView, error) {
		return a.ledger.Entries.Tick(ctx, who, id, body.Operations, body.Ticked)
	})
}

func (a *api) adjustStatement(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Amount money.Money `json:"amount"`
	}
	if !decode(w, r, &body) {
		return
	}
	a.onStatement(w, r, func(ctx context.Context, who store.Who, id uuid.UUID) (entries.StatementView, error) {
		return a.ledger.Entries.AdjustStatement(ctx, who, id, body.Amount)
	})
}

func (a *api) dropStatement(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r, "id"); ok {
		a.reply(w, 0, nil, a.ledger.Entries.DropStatement(r.Context(), membership(r).who, id))
	}
}
