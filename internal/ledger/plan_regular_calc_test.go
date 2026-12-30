package ledger

import (
	"fmt"
	"testing"
	"uuid"
)

func TestProposed(t *testing.T) {
	account, payee := uuid.NewV7(), uuid.NewV7()
	key := [2]uuid.UUID{account, payee}
	list := paidOn(t, "2026-01-03", "12.90", "2026-02-03", "12.90", "2026-03-03", "12.90")
	payments, names := map[[2]uuid.UUID][]paid{key: list}, map[uuid.UUID]string{payee: "Paper"}
	series := payment{account: account, payee: &payee}
	series.amount.Set(&list[0].amount.Amount)
	series.amount.Negative = true
	for name, c := range map[string]struct {
		scheduled map[uuid.UUID]bool
		ignored   map[[2]uuid.UUID]bool
		running   []payment
		want      string
	}{
		"proposed":                     {nil, nil, nil, "[Paper 1]"},
		"set aside":                    {nil, map[[2]uuid.UUID]bool{key: true}, nil, "[]"},
		"of a schedule":                {map[uuid.UUID]bool{list[2].id: true}, nil, nil, "[]"},
		"written by a running one":     {nil, nil, []payment{series}, "[]"},
		"an earlier one of a schedule": {map[uuid.UUID]bool{list[0].id: true}, nil, nil, "[Paper 1]"},
	} {
		got, err := proposed(payments, names, c.scheduled, c.ignored, c.running, "2026-03-10")
		if err != nil || got == nil {
			t.Fatal(name, got, err)
		}
		said := []string{}
		for _, r := range got {
			said = append(said, fmt.Sprint(r.Name, " ", r.Every))
		}
		if fmt.Sprint(said) != c.want {
			t.Errorf("%s: got %v, want %s", name, said, c.want)
		}
	}
}

func TestYearly(t *testing.T) {
	of := func(amount, currency, unit string, every int) series {
		return series{Template: Template{Amount: calcMoney(t, amount, currency)},
			Rule: Rule{Every: every, Unit: unit, Start: "2027-01-01"}}
	}
	income, transfer, ended := of("500", "CHF", "month", 1), of("-500", "CHF", "month", 1), of("-500", "CHF", "month", 1)
	transfer.To = new(uuid.NewV7())
	ended.Rule.Count = 1
	got, err := yearly([]Regular{{Yearly: calcMoney(t, "120", "CHF")}},
		[]series{of("-10", "CHF", "month", 1), of("-10", "EUR", "week", 2), income, transfer, ended}, "2027-03-10")
	if err != nil || len(got) != 2 {
		t.Fatal(got, err)
	}
	if said := fmt.Sprint(got[0], got[0].Currency, " ", got[1], got[1].Currency); said != "240.00CHF 260.00EUR" {
		t.Error(said)
	}
	if none, err := yearly(nil, nil, "2027-03-10"); err != nil || none == nil || len(none) != 0 {
		t.Error(none, err)
	}
}
