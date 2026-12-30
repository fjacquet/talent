package ledgertest

import (
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/store"
)

func (b Book) LoanView(who store.Who, id uuid.UUID) ledger.LoanView {
	b.T.Helper()
	v, err := b.Loan(ctx, who, id)
	b.Must(err)
	return v
}

// Instalment is the first one, as the table proposes it.
func Instalment(from uuid.UUID, v ledger.LoanView) ledger.InstalmentInput {
	r := v.Rows[0]
	return ledger.InstalmentInput{Day: ledger.Date(r.Day), Date: ledger.Date(r.Day), Paid: r.Payment, Interest: r.Interest,
		Insurance: r.Insurance, ExpenseID: uuid.NewV7(), ID: uuid.NewV7(), OutID: uuid.NewV7(), InID: uuid.NewV7(), From: from}
}
