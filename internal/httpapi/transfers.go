package httpapi

import (
	"net/http"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
)

func (a *api) createTransfer(w http.ResponseWriter, r *http.Request) {
	var body ledger.TransferInput
	if !decode(w, r, &body) {
		return
	}
	t, err := a.ledger.CreateTransfer(r.Context(), membership(r).who, body)
	status := http.StatusCreated
	if t.Replayed() {
		status = http.StatusOK
	}
	a.reply(w, status, t, err)
}

func (a *api) updateTransfer(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	var body struct {
		OutVersion int `json:"out_version"`
		InVersion  int `json:"in_version"`
		ledger.TransferPatch
	}
	if !ok || !decode(w, r, &body) {
		return
	}
	for field, v := range map[string]int{"out_version": body.OutVersion, "in_version": body.InVersion} {
		if v < 1 {
			WriteProblem(w, http.StatusBadRequest, "invalid_request", field)
			return
		}
	}
	t, err := a.ledger.UpdateTransfer(r.Context(), membership(r).who, id, [2]int{body.OutVersion, body.InVersion}, body.TransferPatch)
	a.reply(w, http.StatusOK, t, err)
}

func (a *api) linkTransfer(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Operations []uuid.UUID `json:"operation_ids"`
	}
	if !decode(w, r, &body) {
		return
	}
	if len(body.Operations) != 2 {
		WriteProblem(w, http.StatusBadRequest, "invalid_request", "operation_ids")
		return
	}
	t, err := a.ledger.LinkTransfer(r.Context(), membership(r).who, body.Operations[0], body.Operations[1])
	a.reply(w, http.StatusOK, t, err)
}

func (a *api) unlinkTransfer(w http.ResponseWriter, r *http.Request) {
	if id, v, ok := versioned(w, r); ok {
		op, err := a.ledger.UnlinkTransfer(r.Context(), membership(r).who, id, v)
		a.reply(w, http.StatusOK, op, err)
	}
}

func (a *api) deletion(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r, "id"); ok {
		ids, err := a.ledger.Deletion(r.Context(), membership(r).who, id)
		a.reply(w, http.StatusOK, map[string]any{"ids": ids}, err)
	}
}
