package ledgertest

import (
	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/store"
)

func (b Book) SpendingOf(who store.Who, q ledger.SpendingQuery) ledger.SpendingReport {
	b.T.Helper()
	out, err := b.Spending(ctx, who, q)
	b.Must(err)
	return out
}
