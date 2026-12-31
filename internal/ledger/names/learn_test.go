package names_test

import (
	"maps"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/jackc/pgx/v5"
)

func TestLearn(t *testing.T) {
	b := ledgertest.New(t)
	learn := func(list ...names.Learnt) {
		t.Helper()
		// Bruno writes on the account: row-level security lets a member teach the family.
		b.Must(b.DB.App.Write(ctx, b.Bruno, func(tx pgx.Tx) error { return names.LearnTx(ctx, tx, list) }))
	}
	_, err := b.Names.ImportKnown(ctx, b.Alice, names.KnownFiles{Categories: "categories:\n  - name: Food\n    keywords: [bakery]\n"})
	b.Must(err)
	b.Must(b.Names.SetKnownLabel(ctx, b.Alice, names.KnownLabel{Kind: "name", Sense: "expense", Label: "Corner Shop Sion", Category: b.Food}))
	b.Must(b.Names.SetKnownLabel(ctx, b.Alice, names.KnownLabel{Kind: "name", Sense: "expense", Label: "Corner Shop Bex", Category: b.Food}))

	b.Must(b.Names.SetKnownLabel(ctx, b.Alice, names.KnownLabel{Kind: "name", Sense: "expense", Label: "Corner Shop Monthey", Category: b.Food}))

	said := func(payee string, category uuid.UUID) names.Learnt {
		return names.Learnt{Payee: payee, Sense: "expense", Category: category}
	}
	learn()
	learn(said("Corner Shop Aigle", b.Food), // the family of names agrees
		said("Old Bakery", b.Food),       // a word agrees
		said("Corner Shop Sion", b.Fees), // the exact name says otherwise
		said("Corner Shop Visp", b.Fees), // an exception to the family
		said("Kiosk 7", b.Food), said("kiosk  7", b.Fees), said("***", b.Food))
	learn(said("Kiosk 7", b.Food))

	list, _, err := b.Names.KnownLabels(ctx, b.Alice, "", false)
	b.Must(err)
	got := map[string]uuid.UUID{}
	for _, l := range list {
		if l.Kind == "name" {
			got[l.Label] = l.Category
		}
	}
	want := map[string]uuid.UUID{"Corner Shop Sion": b.Food, "Corner Shop Bex": b.Food, "Corner Shop Monthey": b.Food, "Corner Shop Visp": b.Fees, "Kiosk 7": b.Food}
	if !maps.Equal(got, want) {
		t.Fatalf("names = %v", got)
	}
}

func TestLesson(t *testing.T) {
	id := uuid.NewV7()
	spent, received := ledgertest.Amount("CHF", "-5.00"), ledgertest.Amount("CHF", "5.00")
	expense, both := names.Category{ID: id, Sense: "expense"}, names.Category{ID: id, Sense: "both"}
	if l, ok := names.Lesson("Kiosk", spent, expense); !ok || l != (names.Learnt{Payee: "Kiosk", Sense: "expense", Category: id}) {
		t.Errorf("an expense = %v %v", l, ok)
	}
	if l, ok := names.Lesson("Kiosk", received, both); !ok || l.Sense != "income" {
		t.Errorf("both ways = %v %v", l, ok)
	}
	for name, ok := range map[string]bool{
		"a refund":           second(names.Lesson("Kiosk", received, expense)),
		"no payee":           second(names.Lesson("", spent, expense)),
		"a category removed": second(names.Lesson("Kiosk", spent, names.Category{})),
	} {
		if ok {
			t.Errorf("%s teaches", name)
		}
	}
}

func second(_ names.Learnt, ok bool) bool { return ok }
