package imports_test

import (
	"maps"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/imports"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
)

// What the person chose in the preview teaches the family; what Talent proposed, or a rule filed, does not.
func TestImportTeachesWhatWasChosen(t *testing.T) {
	b := ledgertest.New(t)
	entries1 := []ledgertest.BankEntry{
		{Day: 2, Cents: -450, Ref: "R1", Info: "PMT CARTE CAFE"},
		{Day: 3, Cents: -900, Ref: "R2", Info: "PMT CARTE KIOSK"},
	}
	p := b.MakeAccounts(b.Alice, b.PreviewFile(b.Alice, camtcsvFile(foodName(b), entries1)))
	if p.Rows[0].Category == nil || p.Rows[1].Category == nil {
		t.Fatalf("nothing proposed: %+v", p.Rows)
	}
	p = b.Choose(b.Alice, imports.RowChoice{Position: 2, Choice: imports.Choice{Category: entries.Set(&b.Fees)}})
	b.Commit(b.Alice, p)

	list, _, err := b.Names.KnownLabels(ctx, b.Alice, "", false)
	b.Must(err)
	got := map[string]uuid.UUID{}
	for _, l := range list {
		got[l.Label] = l.Category
	}
	if !maps.Equal(got, map[string]uuid.UUID{"Kiosk": b.Fees}) {
		t.Fatalf("names = %v", got)
	}
}
