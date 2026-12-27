package httpapi

import (
	"context"
	"net/http"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
)

func (a *api) statements(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r, "id"); ok {
		list, err := a.ledger.Statements(r.Context(), membership(r).who, id)
		a.reply(w, http.StatusOK, list, err)
	}
}

func (a *api) openStatement(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	var body ledger.StatementInput
	if !decode(w, r, &body) {
		return
	}
	view, err := a.ledger.OpenStatement(r.Context(), membership(r).who, id, body)
	a.reply(w, http.StatusCreated, view, err)
}

// onStatement serves what answers the statement as it stands after it.
func (a *api) onStatement(w http.ResponseWriter, r *http.Request,
	do func(context.Context, store.Who, uuid.UUID) (ledger.StatementView, error)) {
	if id, ok := pathID(w, r, "id"); ok {
		view, err := do(r.Context(), membership(r).who, id)
		a.reply(w, http.StatusOK, view, err)
	}
}

func (a *api) statement(w http.ResponseWriter, r *http.Request) {
	a.onStatement(w, r, a.ledger.GetStatement)
}

func (a *api) closeStatement(w http.ResponseWriter, r *http.Request) {
	a.onStatement(w, r, a.ledger.CloseStatement)
}

func (a *api) unlockStatement(w http.ResponseWriter, r *http.Request) {
	a.onStatement(w, r, a.ledger.UnlockStatement)
}

func (a *api) tickStatement(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Operations []uuid.UUID `json:"operation_ids"`
		Ticked     bool        `json:"ticked"`
	}
	if !decode(w, r, &body) {
		return
	}
	a.onStatement(w, r, func(ctx context.Context, who store.Who, id uuid.UUID) (ledger.StatementView, error) {
		return a.ledger.Tick(ctx, who, id, body.Operations, body.Ticked)
	})
}

func (a *api) adjustStatement(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Amount money.Money `json:"amount"`
	}
	if !decode(w, r, &body) {
		return
	}
	a.onStatement(w, r, func(ctx context.Context, who store.Who, id uuid.UUID) (ledger.StatementView, error) {
		return a.ledger.AdjustStatement(ctx, who, id, body.Amount)
	})
}

func (a *api) dropStatement(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r, "id"); ok {
		a.reply(w, 0, nil, a.ledger.DropStatement(r.Context(), membership(r).who, id))
	}
}
