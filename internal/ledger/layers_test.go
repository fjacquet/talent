package ledger_test

import (
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// mayImport is the table of the packages under internal/ledger, "ledger" being the root. It is
// transitive: what a package may import, those above it may too.
var mayImport = map[string][]string{
	"terms":         nil,
	"internal/base": {"terms"},
	"accounts":      {"internal/base"},
	"names":         {"internal/base"},
	"entries":       {"accounts", "names"},
	"claims":        {"entries"},
	"loans":         {"entries"},
	"securities":    {"entries"},
	"budgets":       {"entries"},
	"plan":          {"budgets", "claims"},
	"reports":       {"budgets", "securities"},
	"imports":       {"securities", "plan"},
	"reconcile":     {"securities"},
	"tax":           {"claims", "loans", "securities", "reports"},
	"export":        {"imports", "tax", "reconcile"}, // that is every domain
	"learnt":        {"entries"},
	"ledger":        {"export", "learnt"},
	// For tests alone: nothing lists it, and the files of tests are not read here.
	"ledgertest": {"ledger"},
}

func mayReach(from, to string) bool {
	return slices.ContainsFunc(mayImport[from], func(d string) bool { return d == to || mayReach(d, to) })
}

func TestLayers(t *testing.T) {
	const root = "github.com/fjacquet/talent/internal/ledger"
	name := func(dir string) string {
		if dir == "." || dir == "" {
			return "ledger"
		}
		return dir
	}
	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		from := name(filepath.ToSlash(filepath.Dir(path)))
		if _, ok := mayImport[from]; !ok {
			t.Errorf("%s: package %s is not in the table", path, from)
			return nil
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, i := range f.Imports {
			p, err := strconv.Unquote(i.Path.Value)
			if err != nil {
				return err
			}
			if p != root && !strings.HasPrefix(p, root+"/") {
				continue
			}
			to := name(strings.TrimPrefix(strings.TrimPrefix(p, root), "/"))
			if !mayReach(from, to) {
				t.Errorf("%s: %s may not import %s", path, from, to)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
