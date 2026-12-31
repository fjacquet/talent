package names_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/store"
	"go.yaml.in/yaml/v3"
)

var ctx = context.Background()

func TestKnownLabels(t *testing.T) {
	b := ledgertest.New(t)
	result, err := b.Names.ImportKnown(ctx, b.Alice, names.KnownFiles{
		Categories: "categories:\n  - name: Restaurants\n    keywords: [bar, pizza]\n  - name: Courses\n    keywords: [pizza, coop]\n  - name: Salaire\n    keywords: [salaire]\n",
		Debtors:    "coop-2231 montreux: Courses\ncafé du bar: Food\nlibrairie: Livres\nx: Non Classé\n",
		Creditors:  "coop-2231 montreux: Restaurants\n",
	})
	b.Must(err)
	if result.Categories != 3 || result.Words != 4 || result.Names != 3 ||
		len(result.Unknown) != 1 || result.Unknown[0] != (names.UnknownLabel{Label: "librairie", Category: "Livres"}) {
		t.Fatalf("%+v", result)
	}
	named := func(who store.Who) map[string]string {
		list, err := b.Names.Categories(ctx, who)
		b.Must(err)
		m := map[string]string{}
		for _, c := range list {
			m[c.ID.String()] = c.Name
		}
		return m
	}
	check := func(who store.Who, text, expense, income string) {
		t.Helper()
		g, err := b.Names.GuessCategory(ctx, who, text)
		b.Must(err)
		got := [2]string{}
		if g.Expense != nil {
			got[0] = named(b.Alice)[g.Expense.String()]
		}
		if g.Income != nil {
			got[1] = named(b.Alice)[g.Income.String()]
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
	result, err = b.Names.ImportKnown(ctx, b.Bruno, names.KnownFiles{Debtors: "Coop-2231 Montreux: Food"})
	b.Must(err)
	if result.Categories != 0 || result.Names != 1 {
		t.Fatalf("%+v", result)
	}
	check(b.Alice, "coop-2231 montreux", "Food", "Restaurants")

	id := func(name string) (c names.Category) {
		list, err := b.Names.Categories(ctx, b.Alice)
		b.Must(err)
		for _, c = range list {
			if c.Name == name {
				return c
			}
		}
		t.Fatal(name)
		return c
	}
	// One by one, and out again as camt-csv wrote it.
	food := id("Food").ID
	b.Must(b.Names.SetKnownLabel(ctx, b.Bruno, names.KnownLabel{Kind: "name", Sense: "expense", Label: " Kiosque-7 Gare ", Category: food}))
	b.Must(b.Names.SetKnownLabel(ctx, b.Bruno, names.KnownLabel{Kind: "word", Sense: "both", Label: "b&b", Category: food}))
	list, count, err := b.Names.KnownLabels(ctx, b.Alice, "KIOSQUE 7", false)
	b.Must(err)
	if count != 1 || len(list) != 1 || list[0].Label != "Kiosque-7 Gare" || list[0].Category != food {
		t.Fatalf("%d %+v", count, list)
	}
	export := func(who store.Who, file string) string {
		text, err := b.Names.ExportKnown(ctx, who, file)
		b.Must(err)
		return string(text)
	}
	if got := export(b.Alice, "debtors.yaml"); got != "Coop-2231 Montreux: Food\nKiosque-7 Gare: Food\ncafé du bar: Food\n" {
		t.Errorf("debtors:\n%s", got)
	}
	if got := export(b.David, "debtors.yaml"); got != "{}\n" {
		t.Errorf("another family gets %q", got)
	}
	before := export(b.Alice, "categories.yaml")
	files := names.KnownFiles{Categories: before, Creditors: export(b.Alice, "creditors.yaml"), Debtors: export(b.Alice, "debtors.yaml")}
	_, err = b.Names.ImportKnown(ctx, b.Alice, files)
	b.Must(err)
	if after := export(b.Alice, "categories.yaml"); after != before {
		t.Errorf("not the same after a round trip:\n%s\n%s", before, after)
	}
	check(b.Alice, "coop pizza", "Restaurants", "")
	b.Must(b.Names.DeleteKnownLabel(ctx, b.Alice, names.KnownLabel{Kind: "name", Sense: "expense", Label: "kiosque 7 gare"}))
	check(b.Alice, "Kiosque-7 Gare", "", "")
	for _, wrong := range []names.KnownLabel{{Kind: "name", Sense: "both", Label: "a"}, {Kind: "word", Sense: "expense", Label: "a"},
		{Kind: "name", Sense: "income", Label: " - "}, {Kind: "nope", Sense: "both", Label: "a"}} {
		ledgertest.Code(t, b.Names.SetKnownLabel(ctx, b.Alice, wrong), "invalid_request")
	}
	_, err = b.Names.ExportKnown(ctx, b.Alice, "other.yaml")
	ledgertest.Code(t, err, "not_found")

	// The names follow a deleted category to its replacement, or go with it.
	courses, restaurants := id("Courses").ID, id("Restaurants").ID
	b.Must(b.Names.DeleteCategory(ctx, b.Alice, restaurants, &courses))
	check(b.Alice, "le bar", "Courses", "")
	b.Must(b.Names.DeleteCategory(ctx, b.Alice, courses, nil))
	check(b.Alice, "le bar", "", "")

	for _, wrong := range []names.KnownFiles{{}, {Debtors: "- a"}, {Creditors: "a: [b]"}, {Categories: "a: b"}} {
		_, err := b.Names.ImportKnown(ctx, b.Alice, wrong)
		ledgertest.Code(t, err, "invalid_request")
	}
}

// Set TALENT_CAMT_CSV to the database folder of camt-csv to try the real files.
func TestKnownLabelsOfCamtCSV(t *testing.T) {
	dir := os.Getenv("TALENT_CAMT_CSV")
	if dir == "" {
		t.Skip("TALENT_CAMT_CSV is not set")
	}
	b := ledgertest.New(t)
	read := func(name string) string {
		text, err := os.ReadFile(filepath.Join(dir, name))
		b.Must(err)
		return string(text)
	}
	result, err := b.Names.ImportKnown(ctx, b.Alice, names.KnownFiles{
		Categories: read("categories.yaml"), Creditors: read("creditors.yaml"), Debtors: read("debtors.yaml")})
	b.Must(err)
	t.Logf("%d categories, %d names, %d words, %d unknown", result.Categories, result.Names, result.Words, len(result.Unknown))
	if len(result.Unknown) > 10 {
		t.Error("too many names without a category")
	}
	// Out again: the texts of the file, but those left out and those written twice.
	var in, out map[string]string
	b.Must(yaml.Unmarshal([]byte(read("debtors.yaml")), &in))
	text, err := b.Names.ExportKnown(ctx, b.Alice, "debtors.yaml")
	b.Must(err)
	b.Must(yaml.Unmarshal(text, &out))
	changed := 0
	for label, category := range out {
		// This family calls it Food.
		if in[label] != category && (in[label] != "Alimentation" || category != "Food") {
			changed++
		}
	}
	t.Logf("debtors: %d in, %d out, %d changed", len(in), len(out), changed)
	if changed > 0 {
		t.Error("the export changed names or categories")
	}
}
