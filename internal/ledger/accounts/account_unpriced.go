package accounts

import (
	"cmp"
)

// Unpriced names what a figure lacks, for want of a price: a holding to who reads its account, else no
// more than the currency.
type Unpriced struct {
	Currency string `json:"currency"`
	Name     string `json:"name,omitempty"`
}

// CompareUnpriced orders by currency, then by name.
func CompareUnpriced(a, b Unpriced) int {
	return cmp.Or(cmp.Compare(a.Currency, b.Currency), cmp.Compare(a.Name, b.Name))
}
