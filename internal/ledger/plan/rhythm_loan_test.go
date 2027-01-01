package plan_test

import (
	"testing"

	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/terms"
)

// What a loan brought in lowers no month: only what is paid back goes out.
func TestRhythmLeavesOutWhatWasBorrowed(t *testing.T) {
	b := ledgertest.New(t).At("2026-08-10T10:00:00Z")
	loan, err := b.Accounts.CreateAccount(ctx, b.Alice, accounts.AccountInput{Name: "Loan", Type: "loan", Currency: "CHF",
		OpeningBalance: ledgertest.Amount("CHF", "-10000.00"), OpeningDate: "2026-01-01"})
	b.Must(err)
	b.Transfer(b.Alice, ledgertest.Chf(loan.ID, b.Joint, "20000.00"))
	for _, day := range []terms.Date{"2026-02-01", "2026-03-01", "2026-04-01", "2026-05-01", "2026-06-01", "2026-07-01"} {
		back := ledgertest.Chf(b.Joint, loan.ID, "500.00")
		back.Date = day
		b.Transfer(b.Alice, back)
	}
	report, err := b.Plan.Rhythm(ctx, b.Alice)
	b.Must(err)
	for _, c := range report.Currencies {
		if c.Currency == "CHF" && c.Loans != nil && c.Loans.String() == "500.00" {
			return
		}
	}
	t.Fatalf("%+v", report.Currencies)
}
