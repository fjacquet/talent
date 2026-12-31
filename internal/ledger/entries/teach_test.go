package entries_test

import (
	"maps"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/names"
)

func TestEntriesTeach(t *testing.T) {
	b := ledgertest.New(t)
	spend := func(payee string, category *uuid.UUID) entries.Operation {
		in := b.Spend(b.Private, "-1.00")
		in.Payee, in.Splits[0].Category = payee, category
		return b.Create(b.Alice, in)
	}
	file := func(f entries.Filings, o ...entries.Operation) {
		for _, x := range o {
			f.Operations = append(f.Operations, x.ID)
		}
		_, err := b.Entries.FileOperations(ctx, b.Alice, f)
		b.Must(err)
	}
	line := func(category *uuid.UUID, a string) entries.SplitInput {
		return entries.SplitInput{Category: category, Amount: ledgertest.Amount("CHF", a)}
	}

	spend("Entered", &b.Food)
	detail := spend("Detail", nil)
	b.Patch(b.Alice, detail.ID, 1, entries.OperationPatch{Splits: []entries.SplitInput{line(&b.Fees, "-1.00")}})
	file(entries.Filings{Category: entries.Set(&b.Food)}, spend("Many One", nil), spend("Many Two", &b.Fees))

	// "Many Two" keeps what was said first: a contradiction waits for a person.

	// Nothing from these.
	several := b.Spend(b.Joint, "-5.00")
	several.Payee, several.Splits = "Several", []entries.SplitInput{line(&b.Food, "-2.00"), line(&b.Fees, "-3.00")}
	b.Create(b.Alice, several)
	kept := spend("Kept", nil)
	file(entries.Filings{Category: entries.Set[uuid.UUID](nil)}, kept)
	// Already filed as chosen: saving it again, or filing it again, says nothing new.
	old := b.Operation(b.Joint, "CHF", "-1.00", "posted", false, nil, b.Food)
	payee := "Renamed"
	b.Patch(b.Alice, old, 1, entries.OperationPatch{Payee: &payee})
	file(entries.Filings{Category: entries.Set(&b.Food)}, b.Get(b.Alice, old))
	b.Transfer(b.Alice, ledgertest.Chf(b.Joint, b.Private, "5.00"))
	refund := b.Spend(b.Joint, "3.00")
	refund.Payee = "Refunded"
	b.Create(b.Alice, refund)
	filed := spend("Burger", nil)
	b.Must(b.Names.SetKnownLabel(ctx, b.Alice, names.KnownLabel{Kind: "name", Sense: "expense", Label: "Burger House", Category: b.Fees}))
	name := "Burger House"
	b.Patch(b.Alice, filed.ID, 1, entries.OperationPatch{Payee: &name})
	file(entries.Filings{Known: true}, b.Get(b.Alice, filed.ID))

	list, _, err := b.Names.KnownLabels(ctx, b.Bruno, "", false)
	b.Must(err)
	got := map[string]uuid.UUID{}
	for _, l := range list {
		got[l.Label] = l.Category
	}
	want := map[string]uuid.UUID{"Entered": b.Food, "Detail": b.Fees, "Many One": b.Food, "Many Two": b.Fees, "Burger House": b.Fees}
	if !maps.Equal(got, want) {
		t.Fatalf("names = %v", got)
	}
}
