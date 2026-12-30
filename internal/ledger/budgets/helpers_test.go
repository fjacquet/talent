package budgets

import (
	"errors"
	"testing"

	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
)

// code is the refusal that err holds, "" for none.
func code(err error) string {
	var rule *terms.ErrRule
	var clash *terms.ErrConflict
	switch {
	case errors.As(err, &rule):
		return rule.Code
	case errors.As(err, &clash):
		return clash.Code
	case err != nil:
		return err.Error()
	}
	return ""
}

func francs(t *testing.T, amount string) money.Money {
	t.Helper()
	m, err := money.Parse(amount, "CHF")
	if err != nil {
		t.Fatal(err)
	}
	return m
}
