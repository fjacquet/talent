package httpapi

import (
	"net/http"
	"testing"
)

// A loan comes back with its terms, its paying account and the instalments recorded.
func TestRestoredLoan(t *testing.T) {
	s := restorable(t)
	c := s.clients[holder]
	c.want(c.do("POST", s.fill("/spaces/{space}/accounts/{loan}/loan/instalments", holder), s.fill(
		`{"day":"2026-02-01","date":"2026-02-01","paid":{"amount":"101.00","currency":"CHF"},"interest":{"amount":"1.00","currency":"CHF"},"insurance":{"amount":"0.00","currency":"CHF"},"expense_id":"{newExpense}","id":"{newTransfer}","out_id":"{newOut}","in_id":"{newIn}","from":"{joint}"}`,
		holder)), http.StatusCreated)
	other := newWorld(t)
	if _, err := other.restore(s.export(t, holder, "fr")); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"loan", "loan_rate", "loan_payer", "loan_record"} {
		if n := other.count("SELECT count(*) FROM talent." + table); n != 1 {
			t.Errorf("%d rows in %s", n, table)
		}
	}
}
