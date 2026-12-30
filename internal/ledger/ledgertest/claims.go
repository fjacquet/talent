package ledgertest

import (
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/claims"
	"github.com/fjacquet/talent/internal/ledger/entries"
)

// Repaid enters money on account, without category.
func (b Book) Repaid(account uuid.UUID, a string) entries.Operation {
	b.T.Helper()
	return b.Create(b.Alice, entries.OperationInput{ID: uuid.NewV7(), Account: account, Amount: Amount("CHF", a),
		OperatedOn: Date("2026-02-10")})
}

func Link(op entries.Operation, a string) claims.ClaimLink {
	return claims.ClaimLink{Operation: op.ID, Amount: Amount("CHF", a)}
}
