package ledger

import (
	"fmt"
	"testing"
	"uuid"
)

func TestLeewayAccountsAndReport(t *testing.T) {
	account := func(kind, currency, balance string, total bool) *flow {
		f := &flow{id: uuid.NewV7(), kind: kind, currency: currency, inTotal: total}
		if _, _, err := exact.SetString(&f.today, balance); err != nil {
			t.Fatal(err)
		}
		return f
	}
	flows := []*flow{
		account("current", "CHF", "100", true),
		account("savings", "CHF", "5000", true),
		account("cash", "CHF", "20", false),
		account("card", "EUR", "-3", true),
		account("current", "USD", "1", true),
		account("cash", "USD", "10000000000000000000", true),
	}
	accounts, currencyOf, out, err := leewayAccounts(flows)
	if err != nil || len(currencyOf) != len(flows) || fmt.Sprint(out) != "[USD]" {
		t.Fatal(accounts, currencyOf, out, err)
	}
	report, err := leewayReport(calcDay(t, "2027-03-10"), accounts, nil, nil, nil, nil, nil, out)
	if err != nil {
		t.Fatal(err)
	}
	var said []string
	for _, l := range report.Currencies {
		said = append(said, l.Currency+" "+l.Left.String())
	}
	if got := fmt.Sprint(said, report.OutOfRange); got != "[CHF 100.00 EUR -3.00] [USD]" {
		t.Error(got)
	}
	empty, err := leewayReport(calcDay(t, "2027-03-10"), nil, nil, nil, nil, nil, nil, nil)
	if err != nil || empty.Currencies == nil || empty.OutOfRange != nil {
		t.Error(empty, err)
	}
}

// The days a series has still to write, under the name its payee has now.
func TestSeriesDue(t *testing.T) {
	from, to, payee := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	currencyOf := map[uuid.UUID]string{from: "CHF", to: "CHF"}
	rule := Rule{Every: 1, Unit: "month", Start: "2027-03-15"}
	said := func(se series, names map[uuid.UUID]string) (out []string) {
		got := map[string][]dueEntry{}
		if err := se.due(nil, names, currencyOf, "2027-03-10", "2027-03-31", got); err != nil {
			t.Fatal(err)
		}
		for _, e := range got["CHF"] {
			out = append(out, fmt.Sprintf("%s %s %s %t %t %t", e.name, e.on, e.amount, e.transfer, e.other == from,
				e.stopped != uuid.Nil()))
		}
		return out
	}
	rent := series{Account: from, WriteFrom: "2027-03-01", Rule: rule,
		Template: Template{Amount: calcMoney(t, "-10", "CHF"), Payee: "Old", PayeeID: &payee, Note: "rent"}}
	move := series{ID: uuid.NewV7(), Account: from, To: &to, WriteFrom: "2027-03-01", Rule: rule, Stopped: new(calcDay(t, "2027-03-01")),
		Template: Template{Amount: calcMoney(t, "10", "CHF"), Received: new(calcMoney(t, "10", "CHF")), Note: "move"}}
	for name, c := range map[string]struct {
		got, want []string
	}{
		"the name now":          {said(rent, map[uuid.UUID]string{payee: "New"}), []string{"New 2027-03-15 -10.00 false false false"}},
		"the name it was given": {said(rent, nil), []string{"Old 2027-03-15 -10.00 false false false"}},
		"both sides of a stopped transfer": {said(move, nil), []string{"move 2027-03-15 -10.00 true false true",
			"move 2027-03-15 10.00 true true true"}},
	} {
		if fmt.Sprint(c.got) != fmt.Sprint(c.want) {
			t.Errorf("%s: got %v, want %v", name, c.got, c.want)
		}
	}
}
