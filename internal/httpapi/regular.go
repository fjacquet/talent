package httpapi

import "net/http"

func (a *api) regulars(w http.ResponseWriter, r *http.Request) {
	out, err := a.ledger.Plan.Regulars(r.Context(), membership(r).who)
	a.reply(w, http.StatusOK, out, err)
}

// ignoreRegular sets a payment that comes back aside for the caller, or takes that back.
func (a *api) ignoreRegular(ignored bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		account, ok := pathID(w, r, "account")
		if !ok {
			return
		}
		if payee, ok := pathID(w, r, "payee"); ok {
			a.reply(w, 0, nil, a.ledger.Plan.IgnoreRegular(r.Context(), membership(r).who, account, payee, ignored))
		}
	}
}
