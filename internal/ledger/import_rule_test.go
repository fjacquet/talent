package ledger_test

import (
	"archive/zip"
	"bytes"
	"io"
	"strings"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/imports"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/store"
)

func rule(b ledgertest.Book, who store.Who, in imports.ImportRule, apply bool) (imports.ImportRule, int) {
	b.T.Helper()
	out, err := b.Imports.SaveImportRule(ctx, who, uuid.Nil(), in, apply)
	b.Must(err)
	return out.Rule, out.Changed
}

func TestImportRuleFollowsItsCategory(t *testing.T) {
	b := ledgertest.New(t)
	rule(b, b.Alice, imports.ImportRule{Text: "kiosque", Sense: "expense", Category: &b.Food}, false)
	of := func() *uuid.UUID {
		list, err := b.Imports.ImportRules(ctx, b.Alice)
		b.Must(err)
		if len(list) == 0 {
			return nil
		}
		return list[0].Category
	}
	// Merged by another member, and back.
	b.Must(b.MergeCategory(ctx, b.Bruno, b.Food, b.Fees))
	if got := of(); got == nil || *got != b.Fees {
		t.Fatal(got)
	}
	undo, err := b.NextUndo(ctx, b.Bruno)
	b.Must(err)
	_, err = b.Undo(ctx, b.Bruno, undo.ActionRef)
	b.Must(err)
	if got := of(); got == nil || *got != b.Food {
		t.Fatal(got)
	}
	b.Must(b.Names.DeleteCategory(ctx, b.Bruno, b.Food, &b.Fees))
	if got := of(); got == nil || *got != b.Fees {
		t.Fatal(got)
	}
	b.Must(b.Names.DeleteCategory(ctx, b.Bruno, b.Fees, nil))
	if got := of(); got != nil {
		t.Fatal(got)
	}
}

// A rule on an account that its author reads no longer would keep a family from being made again.
func TestImportRuleOfAnUnreadAccountIsNotExported(t *testing.T) {
	b := ledgertest.New(t)
	rule(b, b.Bruno, imports.ImportRule{Text: "kiosque", Sense: "expense", Account: &b.Joint, Excluded: true}, false)
	exported := func() string {
		var file bytes.Buffer
		b.Must(b.Export.Export(ctx, b.Bruno, "fr", &file))
		z, err := zip.NewReader(bytes.NewReader(file.Bytes()), int64(file.Len()))
		b.Must(err)
		r, err := z.Open("talent.json")
		b.Must(err)
		text, err := io.ReadAll(r)
		b.Must(err)
		return string(text)
	}
	if !strings.Contains(exported(), "kiosque") {
		t.Fatal("the rule is not there")
	}
	_, err := b.DB.Super.Exec(ctx, "DELETE FROM talent.account_access WHERE account_id = $1 AND user_id = $2", b.Joint, b.Bruno.User)
	b.Must(err)
	if strings.Contains(exported(), "kiosque") {
		t.Fatal("exported")
	}
}

// A payee merged since: nothing would change, and nothing is written.
func TestImportRuleOfAMergedPayee(t *testing.T) {
	b := ledgertest.New(t)
	alpha := b.Paid(b.Alice, b.Joint, "-12.00", "Alpha")
	beta := b.Paid(b.Alice, b.Joint, "-13.00", "Beta")
	b.Must(b.MergePayee(ctx, b.Alice, *alpha.PayeeID, *beta.PayeeID))
	preview, err := b.Imports.PreviewImportRule(ctx, b.Alice, uuid.Nil(), imports.ImportRule{Text: "beta", Sense: "expense", Payee: "Alpha"})
	b.Must(err)
	if preview.Count != 0 {
		t.Fatalf("%+v", preview)
	}
}
