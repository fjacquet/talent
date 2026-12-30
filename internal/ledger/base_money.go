package ledger

import (
	"github.com/fjacquet/talent/internal/money"
)

func sameMoney(a, b *money.Money) bool {
	return a == b || a != nil && b != nil && a.Currency == b.Currency && a.String() == b.String()
}

func checkAmount(m money.Money, currency string) error {
	if m.Currency != currency {
		return &ErrRule{Code: "currency_mismatch"}
	}
	if m.Amount.Sign() < 0 {
		return invalid("amount")
	}
	return nil
}
