package imports_test

import (
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/imports"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
)

// The files of Revolut that speak of one another. Invented data only.

const revolutInvestHead = "Date,Ticker,Type,Quantity,Price per share,Total Amount,Currency,FX Rate\n"

func revolutInvest(row string) []byte { return []byte(revolutInvestHead + row + "\n") }

// loaded imports a file that asks nothing, and gives its only account.
func loaded(b ledgertest.Book, data []byte) (uuid.UUID, imports.ImportResult) {
	b.T.Helper()
	p, r := b.Load(b.Alice, data)
	return *p.Accounts[0].Account, r
}

func TestInvestFundedFromAnotherCurrency(t *testing.T) {
	// Half past one in the morning in Switzerland, the day before in the file of the broker.
	bank := revolut("Transfer,Current,2026-07-03 01:30:00,2026-07-03 01:30:01,Vers le compte d'investissement,-100.00,0.00,CHF,COMPLETED,900.00")
	broker := revolutInvest("2026-07-02T23:30:01.5Z,,CASH TOP-UP,,,$110,USD,1.10")
	for name, files := range map[string][2][]byte{"bank first": {bank, broker}, "broker first": {broker, bank}} {
		t.Run(name, func(t *testing.T) {
			b := ledgertest.New(t).At("2026-08-01T10:00:00Z")
			one, r := loaded(b, files[0])
			if r.Awaiting != 1 {
				t.Fatalf("first = %+v", r)
			}
			two, r := loaded(b, files[1])
			if r.Awaiting != 0 || r.Added != 1 {
				t.Fatalf("second = %+v", r)
			}
			x, y := b.OperationsOf(b.Alice, one)[0], b.OperationsOf(b.Alice, two)[0]
			if x.Transfer == nil || y.Transfer == nil || x.Transfer.ID != y.Transfer.ID || x.Transfer.State != "complete" {
				t.Fatalf("transfers = %+v, %+v", x.Transfer, y.Transfer)
			}
		})
	}
}

func TestFrenchPocketIsNoExpense(t *testing.T) {
	b := ledgertest.New(t).At("2026-02-01T10:00:00Z")
	const text = "Sur la Pocket CHF Voyage depuis CHF"
	_, r := b.Load(b.Alice, revolut(
		"Transfer,Current,2026-01-05 10:00:00,2026-01-05 10:00:00,"+text+",-1.00,0.00,CHF,COMPLETED,9.00",
		"Transfer,Current,2026-01-06 11:00:00,2026-01-06 11:00:00,"+text+",-1.00,0.00,CHF,COMPLETED,8.00",
		"Transfer,Savings,2026-01-05 10:00:00,2026-01-05 10:00:00,"+text+",1.00,0.00,CHF,COMPLETED,1.00",
		"Transfer,Savings,2026-01-06 11:00:00,2026-01-06 11:00:00,"+text+",1.00,0.00,CHF,COMPLETED,2.00"))
	if r.Added != 4 || r.Uncategorised != 0 || r.Awaiting != 0 {
		t.Fatalf("result = %+v", r)
	}
}
