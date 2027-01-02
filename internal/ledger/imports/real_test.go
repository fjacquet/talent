package imports_test

import (
	"crypto/sha256"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/fjacquet/go-bankfiles/statement"
	"github.com/fjacquet/talent/internal/ledger/imports"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
)

// Real statements stay on this machine, and nothing of them is printed: only counts, decisions and
// the number of balances that differ. Errors are reported by their code.
//
//	STATEMENT_REAL=/some/folder go test -run TestRealStatements -v ./internal/ledger/imports
func TestRealStatements(t *testing.T) {
	root := os.Getenv("STATEMENT_REAL")
	if root == "" {
		t.Skip("STATEMENT_REAL is not set")
	}
	type source struct {
		path, format, from string
	}
	var files []source
	seen := map[[32]byte]bool{}
	err := filepath.WalkDir(root, func(path string, e fs.DirEntry, err error) error {
		if err != nil || e.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		format, ok := statement.Detect(data[:min(len(data), 4096)])
		if !ok || format != "camt053" && format != "revolut" {
			return nil
		}
		res, err := statement.Parse(ctx, format, strings.NewReader(string(data)), nil)
		if err != nil || seen[sha256.Sum256(data)] {
			return nil
		}
		seen[sha256.Sum256(data)] = true
		from := ""
		for _, st := range res.Statements {
			for _, d := range []string{st.From, firstDay(st.Rows)} {
				if d != "" && (from == "" || d < from) {
					from = d
				}
			}
		}
		files = append(files, source{path, format, from})
		return nil
	})
	if err != nil {
		t.Fatal("cannot walk the folder")
	}
	slices.SortStableFunc(files, func(a, b source) int { return strings.Compare(a.from, b.from) })

	b := ledgertest.New(t)
	b.Must(b.Names.SeedCategories(ctx, b.David, "fr"))
	who := b.David
	formats, totals, reasons := map[string]int{}, map[string]int{}, map[string]int{}
	var failed, gaps, compared, added, linked, known, ignored, rejected, uncategorised, awaiting int
	lastGap := map[string]bool{}
	for _, f := range files {
		data, err := os.ReadFile(f.path)
		b.Must(err)
		p, err := b.Imports.PreviewImport(ctx, who, imports.ImportFile{Name: "file", Data: data})
		if err != nil {
			failed++
			reasons[err.Error()]++
			continue
		}
		formats[f.format]++
		p = b.MakeAccounts(who, p)
		var rows []imports.RowChoice
		for _, row := range p.Rows {
			totals[row.Decision]++
			if row.Reason != "" {
				reasons[row.Decision+":"+row.Reason]++
			}
			if row.Decision == "check" {
				rows = append(rows, imports.RowChoice{Position: row.Position, Choice: imports.Choice{New: true}})
			}
		}
		if len(rows) > 0 {
			p = b.Choose(who, rows...)
		}
		r, err := b.Imports.CommitImport(ctx, who, p.Digest, false)
		if err != nil {
			failed++
			reasons[err.Error()]++
			continue
		}
		added, linked, known = added+r.Added, linked+r.Linked, known+r.Known
		ignored, rejected = ignored+r.Ignored, rejected+r.Rejected
		uncategorised, awaiting = uncategorised+r.Uncategorised, awaiting+r.Awaiting
		for _, a := range r.Accounts {
			compared++
			lastGap[a.Account.String()] = a.Bank.String() != a.Talent.String()
			if a.Bank.String() != a.Talent.String() {
				gaps++
			}
		}
	}
	finalGaps := 0
	for _, gap := range lastGap {
		if gap {
			finalGaps++
		}
	}
	t.Logf("files: %v, failed: %d", formats, failed)
	t.Logf("rows by decision: %v", totals)
	for _, k := range slices.Sorted(maps.Keys(reasons)) {
		t.Logf("  %s: %d", k, reasons[k])
	}
	t.Logf("added %d, linked %d, known %d, ignored %d, rejected %d, uncategorised %d, awaiting %d",
		added, linked, known, ignored, rejected, uncategorised, awaiting)
	t.Logf("balances compared: %d, gaps: %d; accounts with a balance: %d, with a gap at their last file: %d",
		compared, gaps, len(lastGap), finalGaps)
}

func firstDay(rows []statement.Row) (day string) {
	for _, r := range rows {
		for _, d := range []string{r.BookedOn, r.OperatedOn} {
			if d != "" && (day == "" || d < day) {
				day = d
			}
		}
	}
	return day
}
