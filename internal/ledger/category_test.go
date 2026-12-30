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

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/jackc/pgx/v5"
)

func TestNamesAndNotes(t *testing.T) {
	b := newBook(t)
	in := cash("CHF", "0")
	in.Note = strings.Repeat("é", 2000)
	_, err := b.CreateAccount(ctx, b.Alice, in)
	b.must(err)
	in.Note += "é"
	_, err = b.CreateAccount(ctx, b.Alice, in)
	code(t, err, "invalid_request")
	long := in.Note
	_, err = b.UpdateAccount(ctx, b.Alice, b.Joint, ledger.AccountPatch{Note: &long})
	code(t, err, "invalid_request")
	// A name that reads otherwise than it is written, or that looks like another one.
	for _, name := range []string{"a\u202eb", "a\u2066b", "a\u200bb", "Food\ufeff", "a\u200fb"} {
		_, err := b.CreateCategory(ctx, b.Alice, ledger.CategoryInput{Name: name, Sense: "expense"})
		code(t, err, "invalid_request")
	}
}

func TestDeleteUsedCategory(t *testing.T) {
	b := newBook(t)
	op := b.operation(b.Private, "CHF", "-5.00", "posted", false, nil, b.Food)
	// A locked line, on the same hidden account, is reclassified like the others.
	b.db.Lock(t, op)
	child, err := b.CreateCategory(ctx, b.Bruno, ledger.CategoryInput{Name: "Snacks", Sense: "expense", Parent: &b.Food})
	b.must(err)
	code(t, b.DeleteCategory(ctx, b.Bruno, b.Food, &b.Fees), "category_has_children")
	b.must(b.DeleteCategory(ctx, b.Bruno, child.ID, nil))

	income, err := b.CreateCategory(ctx, b.Bruno, ledger.CategoryInput{Name: "Pay", Sense: "income"})
	b.must(err)
	alias, err := b.CreateAlias(ctx, b.Bruno, ledger.AliasInput{Name: "Shop", Starts: []string{"shop"}, Category: &b.Food})
	b.must(err)
	unknown := uuid.NewV7()
	for _, r := range []uuid.UUID{b.Food, income.ID, unknown} {
		code(t, b.DeleteCategory(ctx, b.Bruno, b.Food, &r), "category_replacement")
	}
	b.must(b.DeleteAlias(ctx, b.Bruno, alias))
	// Bruno reclassifies what he does not see, and learns nothing: not even whether there was any.
	b.must(b.DeleteCategory(ctx, b.Bruno, b.Food, &b.Fees))
	var category uuid.UUID
	b.must(b.db.Super.QueryRow(ctx, "SELECT category_id FROM talent.split").Scan(&category))
	if category != b.Fees {
		t.Fatalf("category = %s", category)
	}
	var seen string
	b.must(b.db.App.Read(ctx, b.Bruno, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT coalesce(string_agg(c::text, ' '), '') FROM change_log c").Scan(&seen)
	}))
	if strings.Contains(seen, b.Private.String()) || !strings.Contains(seen, b.Food.String()) {
		t.Fatalf("Bruno reads %s", seen)
	}
}

func TestSeedCategories(t *testing.T) {
	b := newBook(t)
	// Something exists already: no effect.
	b.must(b.SeedCategories(ctx, b.Alice, "fr"))
	list, err := b.Categories(ctx, b.Alice)
	b.must(err)
	if len(list) != 2 {
		t.Fatalf("%d categories", len(list))
	}
	for language, word := range map[string]string{"fr": "Alimentation", "en": "Food", "de": "Lebensmittel", "it": "Alimentari"} {
		_, err := b.db.Super.Exec(ctx, "DELETE FROM talent.category")
		b.must(err)
		b.must(b.SeedCategories(ctx, b.David, language))
		list, err := b.Categories(ctx, b.David)
		b.must(err)
		names := []string{}
		for _, c := range list {
			names = append(names, c.Name)
			if !slices.Contains(ledger.Icons, c.Icon) || !slices.Contains(ledger.Colors, c.Color) || c.Parent != nil {
				t.Fatalf("%s: %+v", c.Name, c)
			}
		}
		if len(list) != 49 || !slices.Contains(names, word) {
			t.Fatalf("%s: %d categories, %q", language, len(list), names)
		}
	}
	code(t, b.SeedCategories(ctx, b.David, "es"), "invalid_request")
}

// A family made in one language and read in the other, whatever its interface was on the first day.
func TestStartingCategoriesHaveBothNames(t *testing.T) {
	b := newBook(t)
	_, err := b.db.Super.Exec(ctx, "DELETE FROM talent.category")
	b.must(err)
	b.must(b.SeedCategories(ctx, b.Alice, "en"))
	find := func(name string) ledger.Category {
		t.Helper()
		list, err := b.Categories(ctx, b.Alice)
		b.must(err)
		copied, err := b.Copy(ctx, b.Alice)
		b.must(err)
		if len(copied.Categories) != len(list) {
			t.Fatalf("%d categories in the copy, want %d", len(copied.Categories), len(list))
		}
		at := slices.IndexFunc(list, func(c ledger.Category) bool { return c.Name == name })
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
	_, err = b.UpdateCategory(ctx, b.Alice, salary.ID, ledger.CategoryPatch{Name: &mine})
	b.must(err)
	if c := find(mine); c.Names != nil {
		t.Fatalf("a renamed category still has %v", c.Names)
	}
}

func TestExportNamesStartingCategoriesInItsLanguage(t *testing.T) {
	b := newBook(t)
	day := ledger.Date("2026-02-01")
	_, err := b.CreateOperation(ctx, b.Alice, ledger.OperationInput{ID: uuid.NewV7(), Account: b.Private, OperatedOn: &day,
		Amount: amount("CHF", "-5.00"), Splits: []ledger.SplitInput{{Category: &b.Food, Amount: amount("CHF", "-5.00")}}})
	b.must(err)
	for language, want := range map[string]string{"fr": ";Alimentation;", "en": ";Food;", "de": ";Lebensmittel;", "it": ";Alimentari;"} {
		var out bytes.Buffer
		b.must(b.Export(ctx, b.Alice, language, &out))
		files, err := zip.NewReader(bytes.NewReader(out.Bytes()), int64(out.Len()))
		b.must(err)
		var text strings.Builder
		for _, f := range files.File {
			if strings.HasSuffix(f.Name, ".csv") {
				r, err := f.Open()
				b.must(err)
				_, err = io.Copy(&text, r)
				b.must(err)
			}
		}
		if !strings.Contains(text.String(), want) {
			t.Errorf("%s: no %q in %q", language, want, text.String())
		}
	}
}

func TestUseCategories(t *testing.T) {
	b := newBook(t)
	// The file of camt-csv as it is: names, keywords, and one entry that means no category.
	b.must(b.UseCategories([]byte("categories:\n  - name: Courses\n    keywords: [coop]\n  - name: Non Classé\n  - name: Jardin\n")))
	_, err := b.db.Super.Exec(ctx, "DELETE FROM talent.category")
	b.must(err)
	b.must(b.SeedCategories(ctx, b.David, "en"))
	list, err := b.Categories(ctx, b.David)
	b.must(err)
	if len(list) != 2 || list[0].Name != "Groceries" || list[0].Icon != "shopping-basket" ||
		list[1].Name != "Jardin" || list[1].Icon != "tag" || list[1].Sense != "expense" {
		t.Fatalf("%+v", list)
	}
	for _, wrong := range []string{"", "categories: 3", "categories: [{name: ' '}]", "categories: [{name: A}, {name: A}]",
		"categories: [{name: A, icon: nope}]", "categories: [{name: A, sense: nope}]"} {
		if b.UseCategories([]byte(wrong)) == nil {
			t.Errorf("accepted %q", wrong)
		}
	}
}

func TestCategoryIconAndColor(t *testing.T) {
	b := newBook(t)
	c, err := b.CreateCategory(ctx, b.Bruno, ledger.CategoryInput{Name: "Pets", Sense: "expense"})
	b.must(err)
	if c.Icon != "tag" || c.Color != "slate" {
		t.Fatalf("defaults: %+v", c)
	}
	icon, color := "paw-print", "teal"
	c, err = b.UpdateCategory(ctx, b.Bruno, c.ID, ledger.CategoryPatch{Icon: &icon, Color: &color})
	b.must(err)
	name := "Animals"
	c, err = b.UpdateCategory(ctx, b.Bruno, c.ID, ledger.CategoryPatch{Name: &name})
	b.must(err)
	if c.Icon != icon || c.Color != color {
		t.Fatalf("after a rename: %+v", c)
	}
	bad := "rocket"
	_, err = b.CreateCategory(ctx, b.Bruno, ledger.CategoryInput{Name: "x", Sense: "expense", Icon: bad})
	code(t, err, "invalid_request")
	_, err = b.UpdateCategory(ctx, b.Bruno, c.ID, ledger.CategoryPatch{Color: &bad})
	code(t, err, "invalid_request")
}
