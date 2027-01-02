package imports_test

import (
	"testing"

	"github.com/fjacquet/talent/internal/ledger/ledgertest"
)

// No PDF of a bank can be made here: the preview of another file is made unproven in the database.
func TestAnUnprovenPreviewIsNotWrittenUncompared(t *testing.T) {
	b := ledgertest.New(t)
	b.PreviewFile(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 1, 31, []ledgertest.BankEntry{{Day: 2, Cents: -500, Ref: "A", Info: "shop"}}))
	_, err := b.DB.Super.Exec(ctx, `UPDATE talent.import SET mapping = '{"unproven":true,"checks":[{"line":3,"printed":"30","read":"10.5","currency":"CHF"}]}' WHERE state = 'preview'`)
	b.Must(err)
	p, err := b.Imports.CurrentPreview(ctx, b.Alice)
	b.Must(err)
	p = b.MakeAccounts(b.Alice, p)
	if !p.Unproven || len(p.Checks) != 1 || p.Checks[0].Gap != "19.5" || p.ReadRows != 1 {
		t.Fatalf("preview: unproven %v, checks %+v, read %d", p.Unproven, p.Checks, p.ReadRows)
	}
	_, err = b.Imports.CommitImport(ctx, b.Alice, p.Digest, false)
	ledgertest.Code(t, err, "unproven_unconfirmed")
	if _, err := b.Imports.CommitImport(ctx, b.Alice, p.Digest, true); err != nil {
		t.Fatal(err)
	}
}
