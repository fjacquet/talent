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

// moveOperations makes transfers with one account of several operations.
func (a *api) moveOperations(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Operations []uuid.UUID `json:"operation_ids"`
		Account    uuid.UUID   `json:"account_id"`
	}
	if decode(w, r, &body) {
		a.reply(w, 0, nil, a.ledger.Reconcile.Move(r.Context(), membership(r).who, body.Operations, body.Account))
	}
}

// refuseTransfer keeps two operations from being proposed to the caller again, or takes that back.
func (a *api) refuseTransfer(refused bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		one, ok := pathID(w, r, "one")
		if !ok {
			return
		}
		if two, ok := pathID(w, r, "two"); ok {
			a.reply(w, 0, nil, a.ledger.Reconcile.Refuse(r.Context(), membership(r).who, one, two, refused))
		}
	}
}
