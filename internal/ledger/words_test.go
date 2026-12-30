package ledger_test

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/fjacquet/talent/internal/ledger/export"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/tax"
	"github.com/fjacquet/talent/internal/ledger/terms"
)

// spelled fails on what a language of the server lacks, and on the letter that Switzerland does not write.
func spelled(t *testing.T, what, text string) {
	t.Helper()
	if strings.TrimSpace(text) == "" || strings.ContainsRune(text, 'ß') {
		t.Errorf("%s: %q", what, text)
	}
}

func TestEveryWordIsInEveryLanguage(t *testing.T) {
	list, err := names.ReadCategories(names.DefaultCategories)
	if err != nil {
		t.Fatal(err)
	}
	// A name, in whatever language, is that of one category only.
	owner := map[string]string{}
	for _, c := range list {
		for _, l := range terms.Languages {
			spelled(t, c.Name+" "+l, c.In(l))
			if other, there := owner[base.LabelKey(c.In(l))]; there && other != c.Name {
				t.Errorf("%q is both %s and %s", c.In(l), other, c.Name)
			}
			owner[base.LabelKey(c.In(l))] = c.Name
		}
	}
	for _, c := range tax.TaxCodes {
		for l, title := range map[string]string{"fr": c.FR, "en": c.EN, "de": c.DE, "it": c.IT} {
			spelled(t, c.Code+" "+l, title)
		}
	}
	for _, words := range []map[string]map[string]string{tax.TaxWords, export.ExportWords} {
		for _, l := range terms.Languages {
			if got, want := slices.Sorted(maps.Keys(words[l])), slices.Sorted(maps.Keys(words["fr"])); !slices.Equal(got, want) {
				t.Errorf("%s: words %v, want %v", l, got, want)
			}
			for key, word := range words[l] {
				spelled(t, key+" "+l, word)
			}
			if got, want := strings.Count(words[l]["header"], ";"), strings.Count(words["fr"]["header"], ";"); got != want {
				t.Errorf("%s: %d columns, want %d", l, got+1, want+1)
			}
		}
	}
	for _, l := range terms.Languages {
		spelled(t, "notice "+l, export.Readmes[l])
	}
}

// A file of the server's own that has only French names.
func TestCategoriesOfAFileFallBackOnItsName(t *testing.T) {
	list, err := names.CompleteCategories([]byte("categories:\n  - name: Jardin\n"))
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range terms.Languages {
		if got := list[0].In(l); got != "Jardin" {
			t.Errorf("%s: %q", l, got)
		}
	}
}
