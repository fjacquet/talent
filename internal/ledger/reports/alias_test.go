package reports

import (
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/money"
)

func TestReportPutsPayeesUnderTheirAlias(t *testing.T) {
	index := names.ByStart([]names.PayeeAlias{{ID: uuid.NewV7(), Name: "Coop", Starts: []string{"coop"}}})
	rows := map[spendingKey]ReportRow{}
	add := func(currency string, spent bool, name, amount string) {
		id := uuid.NewV7()
		m, err := money.Parse(amount, currency)
		if err != nil {
			t.Fatal(err)
		}
		rows[spendingKey{currency, spent, id}] = ReportRow{ID: &id, Name: name, Total: m, Count: 2}
	}
	add("CHF", true, "Coop Sion", "10.10")
	add("CHF", true, "Coop Pronto", "5.05")
	add("CHF", true, "Kiosk", "1.00")
	add("CHF", false, "Coop Sion", "3.00")
	add("EUR", true, "Coop Annecy", "7.00")
	nobody, _ := money.Parse("2.00", "CHF")
	rows[spendingKey{currency: "CHF", spent: true}] = ReportRow{Total: nobody, Count: 1}

	bad := map[string]bool{}
	parents, children := underAliases(rows, index, bad)
	list, out := spendingSections(parents, children, bad)
	if len(out) != 0 || len(list) != 2 {
		t.Fatalf("%+v %v", list, out)
	}
	chf := list[0]
	if chf.Spent.Total.String() != "18.15" || chf.Received.Total.String() != "3.00" || list[1].Spent.Total.String() != "7.00" {
		t.Errorf("the totals changed: %+v", list)
	}
	first := chf.Spent.Rows[0]
	if len(chf.Spent.Rows) != 3 || !first.Alias || first.Name != "Coop" || first.Total.String() != "15.15" || first.Count != 4 ||
		len(first.Children) != 2 || first.Children[0].Name != "Coop Sion" {
		t.Errorf("%+v", chf.Spent.Rows)
	}
	if one := chf.Received.Rows[0]; !one.Alias || one.Name != "Coop" || len(one.Children) != 1 {
		t.Errorf("a payee alone, to compare with a period that has more: %+v", one)
	}
}
