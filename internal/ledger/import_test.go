package ledger_test

import (
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/store"
)

func count(b ledgertest.Book, who store.Who, account uuid.UUID) int {
	b.T.Helper()
	page, err := b.Entries.ListOperations(ctx, who, entries.ListFilter{Account: &account})
	b.Must(err)
	return page.Count
}

func Test18UndoingAnImportRestoresWhatItTouched(t *testing.T) {
	for _, how := range []string{"import", "last action"} {
		t.Run(how, func(t *testing.T) {
			b := ledgertest.New(t)
			b.Load(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 10, 10, nil))
			first := b.PreviewFile(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 10, 10, nil))
			account := *first.Accounts[0].Account
			in := b.Spend(account, "300.00")
			in.OperatedOn, in.Splits = ledgertest.Date("2026-01-19"), nil
			typed := b.Create(b.Alice, in)
			typed = b.Get(b.Alice, typed.ID)

			// The file starts before the account: the opening moves back.
			file := ledgertest.Camt(ledgertest.IbanJoint, 100000+15000, 1, 31, ledgertest.January)
			p, r := b.Load(b.Alice, file)
			ledgertest.Want(t, ledgertest.Decisions(p), "new", "new", "link:match")
			ledgertest.Golden(t, r)
			if how == "import" {
				b.Must(b.Imports.UndoImport(ctx, b.Alice, r.ID))
				ledgertest.Code(t, b.Imports.UndoImport(ctx, b.Alice, r.ID), "not_found")
			} else {
				next, err := b.NextUndo(ctx, b.Alice)
				b.Must(err)
				if !next.Possible {
					t.Fatalf("next = %+v", next)
				}
				_, err = b.Undo(ctx, b.Alice, next.ActionRef)
				b.Must(err)
			}
			got := b.Get(b.Alice, typed.ID)
			a := ledgertest.Find(t, b.AccountList(b.Alice), account)
			if count(b, b.Alice, account) != 1 || got.Status != "entered" || got.BookedOn != nil || got.ClearedBy != nil ||
				*got.OperatedOn != "2026-01-19" || a.OpeningDate != "2026-01-10" || a.OpeningBalance.String() != "1000.00" {
				t.Fatalf("after = %+v, %+v", got, a)
			}
			// Importing the file again proposes it in full.
			p = b.PreviewFile(b.Alice, file)
			ledgertest.Want(t, ledgertest.Decisions(p), "new", "new", "link:match")
		})
	}
}
