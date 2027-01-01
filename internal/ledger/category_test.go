package ledger_test

import (
	"archive/zip"
	"bytes"
	"io"
	"maps"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/jackc/pgx/v5"
)

func TestNamesAndNotes(t *testing.T) {
	b := ledgertest.New(t)
	in := ledgertest.Cash("CHF", "0")
	in.Note = strings.Repeat("é", 2000)
	_, err := b.Accounts.CreateAccount(ctx, b.Alice, in)
	b.Must(err)
	in.Note += "é"
	_, err = b.Accounts.CreateAccount(ctx, b.Alice, in)
	ledgertest.Code(t, err, "invalid_request")
	long := in.Note
	_, err = b.Accounts.UpdateAccount(ctx, b.Alice, b.Joint, accounts.AccountPatch{Note: &long})
	ledgertest.Code(t, err, "invalid_request")
	// A name that reads otherwise than it is written, or that looks like another one.
	for _, name := range []string{"a\u202eb", "a\u2066b", "a\u200bb", "Food\ufeff", "a\u200fb"} {
		_, err := b.Names.CreateCategory(ctx, b.Alice, names.CategoryInput{Name: name, Sense: "expense"})
		ledgertest.Code(t, err, "invalid_request")
	}
}

func TestDeleteUsedCategory(t *testing.T) {
	b := ledgertest.New(t)
	op := b.Operation(b.Private, "CHF", "-5.00", "posted", false, nil, b.Food)
	// A locked line, on the same hidden account, is reclassified like the others.
	b.DB.Lock(t, op)
	child, err := b.Names.CreateCategory(ctx, b.Bruno, names.CategoryInput{Name: "Snacks", Sense: "expense", Parent: &b.Food})
	b.Must(err)
	ledgertest.Code(t, b.Names.DeleteCategory(ctx, b.Bruno, b.Food, &b.Fees), "category_has_children")
	b.Must(b.Names.DeleteCategory(ctx, b.Bruno, child.ID, nil))

	income, err := b.Names.CreateCategory(ctx, b.Bruno, names.CategoryInput{Name: "Pay", Sense: "income"})
	b.Must(err)
	alias, err := b.Names.CreateAlias(ctx, b.Bruno, names.AliasInput{Name: "Shop", Starts: []string{"shop"}, Category: &b.Food})
	b.Must(err)
	unknown := uuid.NewV7()
	for _, r := range []uuid.UUID{b.Food, income.ID, unknown} {
		ledgertest.Code(t, b.Names.DeleteCategory(ctx, b.Bruno, b.Food, &r), "category_replacement")
	}
	b.Must(b.Names.DeleteAlias(ctx, b.Bruno, alias))
	// Bruno reclassifies what he does not see, and learns nothing: not even whether there was any.
	b.Must(b.Names.DeleteCategory(ctx, b.Bruno, b.Food, &b.Fees))
	var category uuid.UUID
	b.Must(b.DB.Super.QueryRow(ctx, "SELECT category_id FROM talent.split").Scan(&category))
	if category != b.Fees {
		t.Fatalf("category = %s", category)
	}
	var seen string
	b.Must(b.DB.App.Read(ctx, b.Bruno, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT coalesce(string_agg(c::text, ' '), '') FROM change_log c").Scan(&seen)
	}))
	if strings.Contains(seen, b.Private.String()) || !strings.Contains(seen, b.Food.String()) {
		t.Fatalf("Bruno reads %s", seen)
	}
}

func TestSeedCategories(t *testing.T) {
	b := ledgertest.New(t)
	// Something exists already: no effect.
	b.Must(b.Names.SeedCategories(ctx, b.Alice, "fr"))
	list, err := b.Names.Categories(ctx, b.Alice)
	b.Must(err)
	if len(list) != 2 {
		t.Fatalf("%d categories", len(list))
	}
	for language, word := range map[string]string{"fr": "Alimentation", "en": "Food", "de": "Lebensmittel", "it": "Alimentari"} {
		_, err := b.DB.Super.Exec(ctx, "DELETE FROM talent.category")
		b.Must(err)
		b.Must(b.Names.SeedCategories(ctx, b.David, language))
		list, err := b.Names.Categories(ctx, b.David)
		b.Must(err)
		listed := []string{}
		for _, c := range list {
			listed = append(listed, c.Name)
			if !slices.Contains(names.Icons, c.Icon) || !slices.Contains(names.Colors, c.Color) || c.Parent != nil {
				t.Fatalf("%s: %+v", c.Name, c)
			}
		}
		if len(list) != 49 || !slices.Contains(listed, word) {
			t.Fatalf("%s: %d categories, %q", language, len(list), listed)
		}
	}
	ledgertest.Code(t, b.Names.SeedCategories(ctx, b.David, "es"), "invalid_request")
}

// A family made in one language and read in the other, whatever its interface was on the first day.
func TestStartingCategoriesHaveBothNames(t *testing.T) {
	b := ledgertest.New(t)
	_, err := b.DB.Super.Exec(ctx, "DELETE FROM talent.category")
	b.Must(err)
	b.Must(b.Names.SeedCategories(ctx, b.Alice, "en"))
	find := func(name string) names.Category {
		t.Helper()
		list, err := b.Names.Categories(ctx, b.Alice)
		b.Must(err)
		copied, err := b.Export.Copy(ctx, b.Alice)
		b.Must(err)
		if len(copied.Categories) != len(list) {
			t.Fatalf("%d categories in the copy, want %d", len(copied.Categories), len(list))
		}
		at := slices.IndexFunc(list, func(c names.Category) bool { return c.Name == name })
		if at < 0 {
			t.Fatalf("no category %q", name)
		}
		if !maps.Equal(list[at].Names, copied.Categories[at].Names) {
			t.Fatalf("names of the copy = %v, want %v", copied.Categories[at].Names, list[at].Names)
		}
		return list[at]
	}
	salary := find("Salary")
	if salary.Names["fr"] != "Salaire" || salary.Names["en"] != "Salary" {
		t.Fatalf("names = %v", salary.Names)
	}
	mine := "Salary of Alice"
	_, err = b.Names.UpdateCategory(ctx, b.Alice, salary.ID, names.CategoryPatch{Name: &mine})
	b.Must(err)
	if c := find(mine); c.Names != nil {
		t.Fatalf("a renamed category still has %v", c.Names)
	}
}

func TestExportNamesStartingCategoriesInItsLanguage(t *testing.T) {
	b := ledgertest.New(t)
	day := terms.Date("2026-02-01")
	_, err := b.Entries.CreateOperation(ctx, b.Alice, entries.OperationInput{ID: uuid.NewV7(), Account: b.Private, OperatedOn: &day,
		Amount: ledgertest.Amount("CHF", "-5.00"), Splits: []entries.SplitInput{{Category: &b.Food, Amount: ledgertest.Amount("CHF", "-5.00")}}})
	b.Must(err)
	for language, want := range map[string]string{"fr": ";Alimentation;", "en": ";Food;", "de": ";Lebensmittel;", "it": ";Alimentari;"} {
		var out bytes.Buffer
		b.Must(b.Export.Export(ctx, b.Alice, language, &out))
		files, err := zip.NewReader(bytes.NewReader(out.Bytes()), int64(out.Len()))
		b.Must(err)
		var text strings.Builder
		for _, f := range files.File {
			if strings.HasSuffix(f.Name, ".csv") {
				r, err := f.Open()
				b.Must(err)
				_, err = io.Copy(&text, r)
				b.Must(err)
			}
		}
		if !strings.Contains(text.String(), want) {
			t.Errorf("%s: no %q in %q", language, want, text.String())
		}
	}
}

func TestUseCategories(t *testing.T) {
	b := ledgertest.New(t)
	// The file of camt-csv as it is: names, keywords, and one entry that means no category.
	b.Must(b.Names.UseCategories([]byte("categories:\n  - name: Courses\n    keywords: [coop]\n  - name: Non Classé\n  - name: Jardin\n")))
	_, err := b.DB.Super.Exec(ctx, "DELETE FROM talent.category")
	b.Must(err)
	b.Must(b.Names.SeedCategories(ctx, b.David, "en"))
	list, err := b.Names.Categories(ctx, b.David)
	b.Must(err)
	if len(list) != 2 || list[0].Name != "Groceries" || list[0].Icon != "shopping-basket" ||
		list[1].Name != "Jardin" || list[1].Icon != "tag" || list[1].Sense != "expense" {
		t.Fatalf("%+v", list)
	}
	for _, wrong := range []string{"", "categories: 3", "categories: [{name: ' '}]", "categories: [{name: A}, {name: A}]",
		"categories: [{name: A, icon: nope}]", "categories: [{name: A, sense: nope}]"} {
		if b.Names.UseCategories([]byte(wrong)) == nil {
			t.Errorf("accepted %q", wrong)
		}
	}
}

func TestCategoryIconAndColor(t *testing.T) {
	b := ledgertest.New(t)
	c, err := b.Names.CreateCategory(ctx, b.Bruno, names.CategoryInput{Name: "Pets", Sense: "expense"})
	b.Must(err)
	if c.Icon != "tag" || c.Color != "slate" {
		t.Fatalf("defaults: %+v", c)
	}
	icon, color := "paw-print", "teal"
	c, err = b.Names.UpdateCategory(ctx, b.Bruno, c.ID, names.CategoryPatch{Icon: &icon, Color: &color})
	b.Must(err)
	name := "Animals"
	c, err = b.Names.UpdateCategory(ctx, b.Bruno, c.ID, names.CategoryPatch{Name: &name})
	b.Must(err)
	if c.Icon != icon || c.Color != color {
		t.Fatalf("after a rename: %+v", c)
	}
	bad := "rocket"
	_, err = b.Names.CreateCategory(ctx, b.Bruno, names.CategoryInput{Name: "x", Sense: "expense", Icon: bad})
	ledgertest.Code(t, err, "invalid_request")
	_, err = b.Names.UpdateCategory(ctx, b.Bruno, c.ID, names.CategoryPatch{Color: &bad})
	ledgertest.Code(t, err, "invalid_request")
}

// The form always sends the heading, "" when nobody chose one.
func TestRenamedCategoryKeepsItsHeading(t *testing.T) {
	b := ledgertest.New(t)
	health, err := b.Names.CreateCategory(ctx, b.Alice, names.CategoryInput{Name: "Santé", Sense: "expense"})
	b.Must(err)
	gifts, err := b.Names.CreateCategory(ctx, b.Alice, names.CategoryInput{Name: "Dons", Sense: "expense", Parent: &health.ID})
	b.Must(err)
	name, none := "Frais de santé", ""
	out, err := b.Names.UpdateCategory(ctx, b.Alice, health.ID, names.CategoryPatch{Name: &name, Tax: &none})
	b.Must(err)
	if out.Tax != "health" {
		t.Errorf("answer = %+v", out)
	}
	list, err := b.Names.Categories(ctx, b.Alice)
	b.Must(err)
	for _, c := range list {
		if want := map[uuid.UUID]string{health.ID: "health", gifts.ID: "donation"}[c.ID]; c.TaxHeading != want {
			t.Errorf("%s: %q, want %q", c.Name, c.TaxHeading, want)
		}
	}
}
