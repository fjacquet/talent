package ledger_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/store"
)

func TestKnownLabels(t *testing.T) {
	b := newBook(t)
	result, err := b.ImportKnown(ctx, b.Alice, ledger.KnownFiles{
		Categories: "categories:\n  - name: Restaurants\n    keywords: [bar, pizza]\n  - name: Courses\n    keywords: [pizza, coop]\n  - name: Salaire\n    keywords: [salaire]\n",
		Debtors:    "coop-2231 montreux: Courses\ncafé du bar: Food\nlibrairie: Livres\nx: Non Classé\n",
		Creditors:  "coop-2231 montreux: Restaurants\n",
	})
	b.must(err)
	if result.Categories != 3 || result.Words != 4 || result.Names != 3 ||
		len(result.Unknown) != 1 || result.Unknown[0] != (ledger.UnknownLabel{Label: "librairie", Category: "Livres"}) {
		t.Fatalf("%+v", result)
	}
	names := func(who store.Who) map[string]string {
		list, err := b.Categories(ctx, who)
		b.must(err)
		m := map[string]string{}
		for _, c := range list {
			m[c.ID.String()] = c.Name
		}
		return m
	}
	check := func(who store.Who, text, expense, income string) {
		t.Helper()
		g, err := b.GuessCategory(ctx, who, text)
		b.must(err)
		got := [2]string{}
		if g.Expense != nil {
			got[0] = names(b.Alice)[g.Expense.String()]
		}
		if g.Income != nil {
			got[1] = names(b.Alice)[g.Income.String()]
		}
		if got != [2]string{expense, income} {
			t.Errorf("%q: %q", text, got)
		}
	}
	// Shared by the family, and only by it.
	check(b.Bruno, "COOP-2231  Montreux", "Courses", "Restaurants")
	check(b.David, "COOP-2231 Montreux", "", "")
	// A whole name before a word, whatever the accents; a word only when whole.
	check(b.Alice, "Cafe du Bar", "Food", "")
	check(b.Alice, "Le Bar, Sion", "Restaurants", "")
	check(b.Alice, "Barbier", "", "")
	// Of two words, the first of the file.
	check(b.Alice, "coop pizza", "Restaurants", "")
	check(b.Alice, "Salaire mai", "", "Salaire")
	check(b.Alice, "", "", "")

	// Again: nothing twice, and the file decides.
	result, err = b.ImportKnown(ctx, b.Bruno, ledger.KnownFiles{Debtors: "Coop-2231 Montreux: Food"})
	b.must(err)
	if result.Categories != 0 || result.Names != 1 {
		t.Fatalf("%+v", result)
	}
	check(b.Alice, "coop-2231 montreux", "Food", "Restaurants")

	// The names follow a deleted category to its replacement, or go with it.
	id := func(name string) (c ledger.Category) {
		list, err := b.Categories(ctx, b.Alice)
		b.must(err)
		for _, c = range list {
			if c.Name == name {
				return c
			}
		}
		t.Fatal(name)
		return c
	}
	courses, restaurants := id("Courses").ID, id("Restaurants").ID
	b.must(b.DeleteCategory(ctx, b.Alice, restaurants, &courses))
	check(b.Alice, "le bar", "Courses", "")
	b.must(b.DeleteCategory(ctx, b.Alice, courses, nil))
	check(b.Alice, "le bar", "", "")

	for _, wrong := range []ledger.KnownFiles{{}, {Debtors: "- a"}, {Creditors: "a: [b]"}, {Categories: "a: b"}} {
		_, err := b.ImportKnown(ctx, b.Alice, wrong)
		code(t, err, "invalid_request")
	}
}

// Set TALENT_CAMT_CSV to the database folder of camt-csv to try the real files.
func TestKnownLabelsOfCamtCSV(t *testing.T) {
	dir := os.Getenv("TALENT_CAMT_CSV")
	if dir == "" {
		t.Skip("TALENT_CAMT_CSV is not set")
	}
	b := newBook(t)
	read := func(name string) string {
		text, err := os.ReadFile(filepath.Join(dir, name))
		b.must(err)
		return string(text)
	}
	result, err := b.ImportKnown(ctx, b.Alice, ledger.KnownFiles{
		Categories: read("categories.yaml"), Creditors: read("creditors.yaml"), Debtors: read("debtors.yaml")})
	b.must(err)
	t.Logf("%d categories, %d names, %d words, %d unknown", result.Categories, result.Names, result.Words, len(result.Unknown))
	if len(result.Unknown) > 10 {
		t.Error("too many names without a category")
	}
}
