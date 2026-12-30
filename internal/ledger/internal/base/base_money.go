package base

import (
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
)

// SameMoney reports the same amount in the same currency, or none on both sides.
func SameMoney(a, b *money.Money) bool {
	return a == b || a != nil && b != nil && a.Currency == b.Currency && a.String() == b.String()
}

// CheckAmount refuses an amount in another currency than currency, or below zero.
func CheckAmount(m money.Money, currency string) error {
	if m.Currency != currency {
		return &terms.ErrRule{Code: "currency_mismatch"}
	}
	if m.Amount.Sign() < 0 {
		return Invalid("amount")
	}
	return nil
}
