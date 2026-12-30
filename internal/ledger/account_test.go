package ledger_test

import (
	"context"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
)

var ctx = context.Background()

// With force, all that the account holds goes, and the other accounts keep their balance.
func TestDeleteAccountWithAllItHolds(t *testing.T) {
	b := ledgertest.New(t)
	data := ledgertest.Camt(ledgertest.IbanJoint, 100000, 1, 31, ledgertest.January)
	p, first := b.Load(b.Alice, data)
	account := *p.Accounts[0].Account
	_, err := b.Entries.CreateTransfer(ctx, b.Alice, entries.TransferInput{ID: uuid.NewV7(), OutID: uuid.NewV7(), InID: uuid.NewV7(),
		From: account, To: b.Joint, Sent: ledgertest.Amount("CHF", "20.00"), Received: ledgertest.Amount("CHF", "20.00"), Date: "2026-02-05"})
	b.Must(err)
	balance := func() string {
		for _, a := range b.AccountList(b.Alice).Accounts {
			if a.ID == b.Joint {
				return a.Balance.String()
			}
		}
		return "gone"
	}
	before := balance()
	ledgertest.Code(t, b.Accounts.DeleteAccount(ctx, b.Bruno, account, true), "not_found")
	b.Must(b.Accounts.DeleteAccount(ctx, b.Alice, account, true))
	for _, table := range []string{"operation", "split", "bank_line", "allocation"} {
		if n := b.RowCount("SELECT count(*) FROM talent."+table+" WHERE account_id = $1", account); n != 0 {
			t.Errorf("%d rows left in %s", n, table)
		}
	}
	if got := balance(); got != before {
		t.Errorf("the other side: %s, was %s", got, before)
	}
	for _, o := range b.OperationsOf(b.Alice, b.Joint) {
		if o.Transfer == nil || o.Transfer.Counterpart != "awaited" {
			t.Errorf("the other side: %+v", o)
		}
	}
	// The list of the imports, and what it had kept of the file, went along.
	if list, err := b.Imports.Imports(ctx, b.Alice); err != nil || len(list) != 0 {
		t.Errorf("imports left: %+v %v", list, err)
	}
	if n := b.RowCount("SELECT count(*) FROM talent.import_row"); n != 0 {
		t.Errorf("%d lines of the file are still there", n)
	}
	// What can be undone is asked without a failure, and the same file is read again as new.
	_, err = b.NextUndo(ctx, b.Alice)
	b.Must(err)
	if _, again := b.Load(b.Alice, data); again.Added != first.Added {
		t.Errorf("read again: %d added, was %d", again.Added, first.Added)
	}
}
