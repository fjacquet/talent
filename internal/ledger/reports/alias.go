package reports

import (
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/names"
)

// underAliases puts the rows of payees that one alias takes under a row of their own, a single one too: two
// periods are then compared alike. bad gets the currencies of the sums that no amount can hold.
func underAliases(rows map[spendingKey]ReportRow, index names.AliasIndex, bad map[string]bool) (map[spendingKey]ReportRow, map[spendingKey][]ReportRow) {
	out, children, names := map[spendingKey]ReportRow{}, map[spendingKey][]ReportRow{}, map[uuid.UUID]string{}
	for k, row := range rows {
		if a := index.Of(row.Name); row.ID != nil && a != nil {
			group := spendingKey{k.currency, k.spent, a.ID}
			children[group], names[a.ID] = append(children[group], row), a.Name
		} else {
			out[k] = row
		}
	}
	for k, list := range children {
		var total base.ApdSum
		count := 0
		for _, row := range list {
			total.Add(row.Total)
			count += row.Count // an operation has one payee
		}
		sum, fits := total.Money(k.currency)
		if !fits {
			bad[k.currency] = true
			continue
		}
		out[k] = ReportRow{ID: &k.top, Name: names[k.top], Total: sum, Count: count, Alias: true}
	}
	return out, children
}
