package httpapi

import (
	"net/http"

	"github.com/fjacquet/talent/internal/ledger/entries"
)

func (a *api) createTransfer(w http.ResponseWriter, r *http.Request) {
	var body entries.TransferInput
	if !decode(w, r, &body) {
		return
	}
	t, err := a.ledger.Entries.CreateTransfer(r.Context(), membership(r).who, body)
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
		entries.TransferPatch
	}
	if !ok || !decode(w, r, &body) {
		return
	}
	for _, given := range []struct {
		field   string
		version int
	}{{"out_version", body.OutVersion}, {"in_version", body.InVersion}} {
		if given.version < 1 {
			WriteProblem(w, http.StatusBadRequest, "invalid_request", given.field)
			return
		}
	}
	t, err := a.ledger.Entries.UpdateTransfer(r.Context(), membership(r).who, id, [2]int{body.OutVersion, body.InVersion}, body.TransferPatch)
	a.reply(w, http.StatusOK, t, err)
}

func (a *api) unlinkTransfer(w http.ResponseWriter, r *http.Request) {
	if id, v, ok := versioned(w, r); ok {
		op, err := a.ledger.Entries.UnlinkTransfer(r.Context(), membership(r).who, id, v)
		a.reply(w, http.StatusOK, op, err)
	}
}

func (a *api) deletion(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r, "id"); ok {
		ids, err := a.ledger.Entries.Deletion(r.Context(), membership(r).who, id)
		a.reply(w, http.StatusOK, map[string]any{"ids": ids}, err)
	}
}
