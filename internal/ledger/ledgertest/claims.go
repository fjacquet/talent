package ledgertest

import (
	"fmt"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/claims"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/store"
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

// ClaimExpense enters an expense of spent on the joint account and asks for asked of it.
func (b Book) ClaimExpense(spent, asked string) entries.Operation {
	b.T.Helper()
	op := b.Create(b.Alice, b.Spend(b.Joint, "-"+spent))
	b.Must(b.Claims.SetClaim(ctx, b.Alice, op.ID, claims.ClaimInput{Amount: Amount("CHF", asked), From: "Insurer"}))
	return op
}

// ClaimFigures is "amount received left" of each claim of who, closed and paid ones included.
func (b Book) ClaimFigures(who store.Who) (s []string) {
	b.T.Helper()
	book, err := b.Claims.Claims(ctx, who, true)
	b.Must(err)
	for _, c := range book.Claims {
		s = append(s, fmt.Sprintf("%s %s %s", c.Amount, c.Received, c.Left))
	}
	return s
}

// WantClaims fails unless the figures of the claims of who are want.
func (b Book) WantClaims(who store.Who, want ...string) {
	b.T.Helper()
	if got := b.ClaimFigures(who); fmt.Sprint(got) != fmt.Sprint(want) {
		b.T.Fatalf("claims = %v, want %v", got, want)
	}
}
