package ledgertest

import (
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
)

// Repaid enters money on account, without category.
func (b Book) Repaid(account uuid.UUID, a string) ledger.Operation {
	b.T.Helper()
	return b.Create(b.Alice, ledger.OperationInput{ID: uuid.NewV7(), Account: account, Amount: Amount("CHF", a),
		OperatedOn: Date("2026-02-10")})
}

func Link(op ledger.Operation, a string) ledger.ClaimLink {
	return ledger.ClaimLink{Operation: op.ID, Amount: Amount("CHF", a)}
}
