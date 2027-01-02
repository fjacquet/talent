package imports

import (
	"testing"

	"github.com/fjacquet/go-bankfiles/statement"
	"github.com/fjacquet/talent/internal/money"
	"github.com/shopspring/decimal"
)

// The ends of an export come from its balances, whatever the order of its rows; a broken chain has no
// sure end, and none is compared.
func TestBalancesOfAnExport(t *testing.T) {
	row := func(amount, balance string) statement.Row {
		b := decimal.RequireFromString(balance)
		return statement.Row{BookedOn: "2026-01-02", Amount: decimal.RequireFromString(amount), Balance: &b}
	}
	for name, c := range map[string]struct {
		rows             []statement.Row
		opening, closing string
	}{
		"any order":     {[]statement.Row{row("-5", "85"), row("-10", "90")}, "100.00", "85.00"},
		"back to start": {[]statement.Row{row("-10", "90"), row("10", "100")}, "100.00", "100.00"},
		"broken":        {[]statement.Row{row("-10", "90"), row("-5", "40")}, "100.00", ""},
	} {
		opening, closing := balances(c.rows, "CHF")
		text := func(m *money.Money) string {
			if m == nil {
				return ""
			}
			return m.String()
		}
		if text(opening) != c.opening || text(closing) != c.closing {
			t.Errorf("%s: %q to %q", name, text(opening), text(closing))
		}
	}
}
