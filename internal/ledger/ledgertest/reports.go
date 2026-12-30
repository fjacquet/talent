package ledgertest

import (
	"github.com/fjacquet/talent/internal/ledger/reports"
	"github.com/fjacquet/talent/internal/store"
)

func (b Book) SpendingOf(who store.Who, q reports.SpendingQuery) reports.SpendingReport {
	b.T.Helper()
	out, err := b.Reports.Spending(ctx, who, q)
	b.Must(err)
	return out
}
