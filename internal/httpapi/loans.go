package httpapi

import (
	"net/http"

	"github.com/fjacquet/talent/internal/ledger/loans"
)

func (a *api) loan(w http.ResponseWriter, r *http.Request) {
	if id, ok := pathID(w, r, "id"); ok {
		out, err := a.ledger.Loans.Loan(r.Context(), membership(r).who, id)
		a.reply(w, http.StatusOK, out, err)
	}
}

func (a *api) setLoan(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	var body loans.LoanInput
	if !ok || !decode(w, r, &body) {
		return
	}
	a.reply(w, 0, nil, a.ledger.Loans.SetLoan(r.Context(), membership(r).who, id, body))
}

func (a *api) recordInstalment(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	var body loans.InstalmentInput
	if !ok || !decode(w, r, &body) {
		return
	}
	out, err := a.ledger.Loans.RecordInstalment(r.Context(), membership(r).who, id, body)
	status := http.StatusCreated
	if out.Replayed() {
		status = http.StatusOK
	}
	a.reply(w, status, out, err)
}
