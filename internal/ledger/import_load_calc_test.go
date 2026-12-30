package ledger

import (
	"testing"
	"uuid"

	"github.com/fjacquet/talent/statement"
)

func TestKeysAndRowsOfAPreview(t *testing.T) {
	chf, eur := uuid.NewV7(), uuid.NewV7()
	d := &importDraft{format: "camt053", categories: map[uuid.UUID]Category{},
		editable: map[uuid.UUID]editableAccount{chf: {currency: "CHF"}, eur: {currency: "EUR"}}}
	used := map[string]bool{}
	// The account stored no longer takes the currency: the one chosen last is taken instead.
	d.addAccount(importAccount{key: "x", currency: "CHF", account: &eur}, "10", "", used,
		map[[2]string]uuid.UUID{{"x", "CHF"}: chf})
	a := d.accounts[0]
	if a.account == nil || *a.account != chf || a.opening == nil || a.closing != nil {
		t.Fatalf("account: %+v", a)
	}

	d.addRow(&importRow{data: storedRow{Key: "x", Currency: "CHF", Name: "Main", Row: &statement.Row{}}})
	d.addRow(&importRow{data: storedRow{Key: "x", Currency: "XXX", Row: &statement.Row{}}})
	if d.rows[0].account != chf || a.name != "Main" {
		t.Errorf("row of the key: %v %q", d.rows[0].account, a.name)
	}
	if d.rows[1].acct != nil || d.rows[1].data.Rejected != "currency" {
		t.Errorf("row of no key: %+v", d.rows[1].data)
	}

	first, second := uuid.NewV7(), uuid.NewV7()
	d.setCategories([]Category{{ID: first, Icon: "receipt"}, {ID: second, Icon: "receipt"}})
	if d.fees != first || len(d.categories) != 2 {
		t.Errorf("fees: %v of %d", d.fees, len(d.categories))
	}
}

func TestClosedAccountsAndSpares(t *testing.T) {
	shut := uuid.NewV7()
	d := &importDraft{editable: map[uuid.UUID]editableAccount{shut: {closed: true}}, rows: []*importRow{
		{account: shut, decision: "new"},
		{account: shut, decision: "known", reason: "unlinked", spare: "s"},
		{decision: "known", reason: "unlinked", spare: "t", given: &Choice{New: true}},
		{decision: "known", spare: "u"},
	}}
	d.closedTakeNothing()
	d.addSpares()
	for i, want := range []struct{ decision, reason, fingerprint string }{
		{"rejected", "account_closed", ""}, {"known", "", ""}, {"new", "unlinked", "t"}, {"known", "", ""},
	} {
		r := d.rows[i]
		if r.decision != want.decision || r.reason != want.reason || r.fingerprint != want.fingerprint {
			t.Errorf("row %d: %q %q %q", i, r.decision, r.reason, r.fingerprint)
		}
	}
}

func TestCountMerchants(t *testing.T) {
	if got := countMerchants([]asked{{merchant: "a"}, {merchant: "b"}, {merchant: "a"}}); got != 2 {
		t.Errorf("%d", got)
	}
}
