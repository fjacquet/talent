package statement

import (
	"bytes"
	"context"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestRealSecurities counts the files of securities and crypto under the folders of STATEMENT_REAL: kinds, rows and
// rejections, never a name, an amount or a text of a file.
func TestRealSecurities(t *testing.T) {
	root := os.Getenv("STATEMENT_REAL")
	if root == "" {
		t.Skip("STATEMENT_REAL is not set")
	}
	files, kinds, reasons := map[string]int{}, map[string]int{}, map[string]int{}
	held := map[string]int{}
	walk := func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		format, ok := Detect(data[:min(len(data), 4096)])
		if !ok || format != "selma" && !strings.HasPrefix(format, "revolut-") {
			return nil
		}
		files[format]++
		res, err := Parse(context.Background(), format, bytes.NewReader(data), nil)
		if err != nil {
			reasons[format+" failed"]++
			return nil
		}
		why := map[string]int{}
		rows := 0
		for _, r := range res.Rejected {
			reasons[format+" "+r.Reason]++
			why[r.Reason]++
		}
		for _, st := range res.Statements {
			rows += len(st.Rows)
		}
		t.Logf("a %s file: %d statements, %d rows, rejected %v", format, len(res.Statements), rows, why)
		// The most one file holds of a movement: files overlap.
		mine := map[string]int{}
		for _, st := range res.Statements {
			for _, r := range st.Rows {
				mine[format+" "+r.Security.Kind+r.Security.Charge+r.Kind+" "+r.Key]++
				for _, c := range r.Security.Attached {
					mine[format+" attached to a "+r.Security.Kind+" "+c.Key]++
				}
			}
		}
		for k, n := range mine {
			held[k] = max(held[k], n)
		}
		return nil
	}
	for _, folder := range filepath.SplitList(root) {
		if err := filepath.WalkDir(folder, walk); err != nil {
			t.Fatal("cannot walk a folder")
		}
	}
	for k, n := range held {
		kinds[k[:strings.LastIndexByte(k, ' ')]] += n
	}
	t.Logf("files %v", files)
	for _, k := range slices.Sorted(maps.Keys(kinds)) {
		t.Logf("%s: %d", k, kinds[k])
	}
	t.Logf("rejected, over all files %v", reasons)
}
