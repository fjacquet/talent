package httpapi

import (
	"net/http"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/reconcile"
)

// proposedTransfers lists the transfers whose two sides are in the books and not tied.
func (a *api) proposedTransfers(w http.ResponseWriter, r *http.Request) {
	list, err := a.ledger.Reconcile.Proposals(r.Context(), membership(r).who)
	a.reply(w, http.StatusOK, struct {
		Proposals []reconcile.Proposal `json:"proposals"`
	}{list}, err)
}

func (a *api) tieTransfers(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Pairs []reconcile.Accepted `json:"pairs"`
	}
	if decode(w, r, &body) {
		a.reply(w, 0, nil, a.ledger.Reconcile.Apply(r.Context(), membership(r).who, body.Pairs))
	}
}

func (a *api) refuseTransfer(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Operations [2]uuid.UUID `json:"operation_ids"`
	}
	if decode(w, r, &body) {
		a.reply(w, 0, nil, a.ledger.Reconcile.Refuse(r.Context(), membership(r).who, body.Operations[0], body.Operations[1]))
	}
}
