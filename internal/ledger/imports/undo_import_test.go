package imports_test

import (
	"context"
	"testing"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/imports"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/terms"
)

func TestUndoImportIsAllOrNothing(t *testing.T) {
	for _, own := range []bool{false, true} {
		b := ledgertest.New(t)
		file := ledgertest.Camt(ledgertest.IbanJoint, 100000, 1, 31, ledgertest.January)
		b.Load(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 1, 1, nil))
		if own {
			// One export of two accounts: the shared one and one of Bruno's own.
			file = []byte("Date;Libellé;Montant;Devise;Compte\n02.01.2026;Shop;-5.00;CHF;shared\n03.01.2026;Shop;-6.00;CHF;mine\n")
		}
		shared := b.AccountList(b.Alice).Accounts
		var account uuid.UUID
		for _, a := range shared {
			if a.IBANLast4 == "2957" {
				account = a.ID
			}
		}
		grant(b, account, b.Bruno, terms.LevelEdit)
		var p imports.Preview
		if own {
			mine := b.NewAccount(b.Bruno, "Mine", "", "0")
			p = b.PreviewCSV(b.Bruno, file)
			var in imports.ImportChoices
			for _, a := range p.Accounts {
				to := mine
				if a.Key == "•••• ared" {
					to = account
				}
				in.Accounts = append(in.Accounts, imports.AccountChoice{Key: a.Key, Currency: a.Currency, Account: &to})
			}
			var err error
			p, err = b.Imports.ChooseImport(ctx, b.Bruno, in)
			b.Must(err)
		} else {
			p = b.PreviewFile(b.Bruno, file)
		}
		r := b.Commit(b.Bruno, p)
		before := b.OperationCount(b.Alice, account)
		revoke(b, account, b.Bruno)
		ledgertest.Code(t, b.Imports.UndoImport(ctx, b.Bruno, r.ID), "undo_blocked")
		list, err := b.Imports.Imports(ctx, b.Bruno)
		b.Must(err)
		next, err := b.NextUndo(ctx, b.Bruno)
		b.Must(err)
		if len(list) != 1 || b.OperationCount(b.Alice, account) != before || next.Possible {
			t.Fatalf("own=%t: %d imports, %d operations, next %+v", own, len(list), b.OperationCount(b.Alice, account), next)
		}
		grant(b, account, b.Bruno, terms.LevelEdit)
		b.Must(b.Imports.UndoImport(ctx, b.Bruno, r.ID))
		if b.OperationCount(b.Alice, account) != 0 {
			t.Fatal("not undone once the right is back")
		}
	}
}

// « Défaire » on an import says what it would take back without trying it, so without the lock of the
// space: nobody waits for it.
func TestNextUndoOfAnImportHoldsNoLock(t *testing.T) {
	b := ledgertest.New(t)
	_, r := b.Load(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 1, 31, ledgertest.January))
	tx, err := b.DB.Super.Begin(ctx)
	b.Must(err)
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, "SELECT FROM talent.space WHERE id = $1 FOR UPDATE", b.Alice.Space)
	b.Must(err)
	short, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	next, err := b.NextUndo(short, b.Alice)
	b.Must(err)
	if !next.Possible || next.Import == nil || next.Import.ID != r.ID || next.Import.Operations != 3 || next.Operation == nil {
		t.Fatalf("next = %+v", next)
	}
	if next.ActionRef == uuid.Nil() {
		t.Fatal("no reference")
	}
}
