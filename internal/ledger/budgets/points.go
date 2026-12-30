package budgets

import (
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
)

// NetWorthPoint is the balance at the end of a day.
type NetWorthPoint struct {
	Date terms.Date `json:"date"`
	// Balance is absent when nothing of the currency is known: positions without any price, and no money.
	Balance *money.Money `json:"balance,omitempty"`
	// Securities is the part of Balance made of positions: absent when none is valued on that day.
	Securities *money.Money `json:"securities,omitempty"`
	// Unpriced names the holdings that the figure lacks on that day.
	Unpriced []string `json:"unpriced,omitempty"`
}
