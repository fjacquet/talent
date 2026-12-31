package httpapi

import (
	"net/http"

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
