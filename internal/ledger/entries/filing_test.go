package entries_test

import (
	"slices"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/store"
)

func TestPreviewSaysWhatFilingByNamesDoes(t *testing.T) {
	b := ledgertest.New(t)
	// The names come last: what is spent here would otherwise teach them.
	spend := func(payee, amount string, category *uuid.UUID) entries.Operation {
		in := b.Spend(b.Joint, amount)
		in.Payee, in.Splits[0].Category = payee, category
		return b.Create(b.Alice, in)
	}
	all := []entries.Operation{
		spend("Burger House", "-1.00", nil),
		spend("Nobody Knows", "-2.00", nil),
		spend("Burger House", "-3.00", &b.Food),
		spend("Burger House", "-4.00", &b.Food),
		spend("Alpine Kiosk", "-5.00", &b.Food),
		spend("Corner Once", "-6.00", &b.Food),
		spend("Burger House", "7.00", &b.Food), // a refund
		spend("Burger House", "-8.00", &b.Fees),
	}
	for _, name := range []string{"Burger House", "Alpine Kiosk", "Corner Once"} {
		b.Must(b.Names.SetKnownLabel(ctx, b.Alice, names.KnownLabel{Kind: "name", Sense: "expense", Label: name, Category: b.Fees}))
	}
	_, err := b.DB.Super.Exec(ctx, "INSERT INTO talent.label_once (space_id, sense, label, category_id) "+
		"SELECT space_id, 'expense', 'corner once', id FROM talent.category WHERE id = $1", b.Food)
	b.Must(err)
	f := entries.Filings{Known: true}
	for _, o := range all {
		f.Operations = append(f.Operations, o.ID)
	}
	categories := func() (list []uuid.UUID) {
		for _, o := range all {
			c := b.Get(b.Alice, o.ID).Splits[0].Category
			if c == nil {
				c = new(uuid.Nil())
			}
			list = append(list, *c)
		}
		return list
	}
	before := categories()

	got, err := b.Entries.PreviewFilings(ctx, b.Alice, f)
	b.Must(err)
	want := []entries.Refiling{{Name: "Burger House", From: b.Food, To: b.Fees, Count: 2}, {Name: "Alpine Kiosk", From: b.Food, To: b.Fees, Count: 1}}
	if got.Unfiled != 1 || got.Unknown != 1 || !slices.Equal(got.Changes, want) {
		t.Fatalf("preview = %+v", got)
	}
	if !slices.Equal(categories(), before) {
		t.Fatal("the preview wrote")
	}

	if n := file(b, b.Alice, f); n != got.Unfiled {
		t.Fatalf("changed %d", n)
	}
	b.MustUndo(b.Alice)
	f.Refile = true
	if n := file(b, b.Alice, f); n != got.Unfiled+3 {
		t.Fatalf("changed %d with refile", n)
	}
	after := []uuid.UUID{b.Fees, uuid.Nil(), b.Fees, b.Fees, b.Fees, b.Food, b.Food, b.Fees}
	if c := categories(); !slices.Equal(c, after) {
		t.Fatalf("categories = %v", c)
	}
	b.MustUndo(b.Alice)
	if !slices.Equal(categories(), before) {
		t.Fatal("not undone at once")
	}

	private := b.Create(b.Alice, b.Spend(b.Private, "-1.00"))
	one := []uuid.UUID{all[0].ID}
	for name, x := range map[string]struct {
		who  store.Who
		f    entries.Filings
		want string
	}{
		"nothing":          {b.Alice, entries.Filings{Known: true}, "invalid_request"},
		"not by the names": {b.Alice, entries.Filings{Operations: one, Category: entries.Set(&b.Fees)}, "invalid_request"},
		"two things":       {b.Alice, entries.Filings{Operations: one, Known: true, Category: entries.Set(&b.Fees)}, "invalid_request"},
		"reads only":       {b.Chloe, entries.Filings{Operations: one, Known: true}, "forbidden"},
		"out of sight":     {b.Bruno, entries.Filings{Operations: []uuid.UUID{private.ID}, Known: true}, "not_found"},
	} {
		if _, err := b.Entries.PreviewFilings(ctx, x.who, x.f); err == nil || err.Error() != x.want {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := b.Entries.FileOperations(ctx, b.Alice, entries.Filings{Operations: one, Category: entries.Set(&b.Fees), Refile: true}); err == nil {
		t.Fatal("refile without the names")
	}
}

// The name of the payee is asked before the text of the bank.
func TestFilingAsksThePayeeFirst(t *testing.T) {
	b := ledgertest.New(t)
	b.Exec(b.Alice, "UPDATE account_private SET iban = $2 WHERE account_id = $1", b.Joint, ledgertest.IbanJoint)
	b.Load(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100_000, 1, 31, []ledgertest.BankEntry{{Day: 5, Cents: -1200, Ref: "R1", Info: "Bank Text"}}))
	var id uuid.UUID
	b.Must(b.DB.Super.QueryRow(ctx, "SELECT operation_id FROM talent.allocation").Scan(&id))
	o := b.Get(b.Alice, id)
	payee, line := "Settled", o.Splits[0]
	b.Patch(b.Alice, id, o.Version, entries.OperationPatch{Payee: &payee,
		Splits: []entries.SplitInput{{Amount: line.Amount}}})
	b.Exec(b.Alice, "DELETE FROM known_label")
	for name, category := range map[string]uuid.UUID{"Bank Text": b.Food, "Settled": b.Fees} {
		b.Must(b.Names.SetKnownLabel(ctx, b.Alice, names.KnownLabel{Kind: "name", Sense: "expense", Label: name, Category: category}))
	}
	_, err := b.Entries.FileOperations(ctx, b.Alice, entries.Filings{Operations: []uuid.UUID{id}, Known: true})
	b.Must(err)
	if c := b.Get(b.Alice, id).Splits[0].Category; c == nil || *c != b.Fees {
		t.Fatalf("filed under %v", c)
	}
}
