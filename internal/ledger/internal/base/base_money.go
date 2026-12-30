package base

import (
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
)

func SameMoney(a, b *money.Money) bool {
	return a == b || a != nil && b != nil && a.Currency == b.Currency && a.String() == b.String()
}

func CheckAmount(m money.Money, currency string) error {
	if m.Currency != currency {
		return &terms.ErrRule{Code: "currency_mismatch"}
	}
	if m.Amount.Sign() < 0 {
		return Invalid("amount")
	}
	return nil
}
