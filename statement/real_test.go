package statement

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

// TestRealFiles reads the statements under STATEMENT_REAL and logs counts only:
// never a name, an amount or a text of a file.
func TestRealFiles(t *testing.T) {
	root := os.Getenv("STATEMENT_REAL")
	if root == "" {
		t.Skip("STATEMENT_REAL is not set")
	}
	type count struct {
		files, failed, statements, rows, rejected, pending, gaps, checked int
		reasons, errors                                                   map[string]int
	}
	counts := map[string]*count{}
	get := func(format string) *count {
		if counts[format] == nil {
			counts[format] = &count{reasons: map[string]int{}, errors: map[string]int{}}
		}
		return counts[format]
	}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		format, ok := Detect(data[:min(len(data), 4096)])
		if !ok {
			get("unknown").files++
			return nil
		}
		var m *Mapping
		if format == "csv" {
			guess, _, _, err := Guess(data)
			if err != nil {
				get(format).files++
				get(format).failed++
				return nil
			}
			m = &guess
		}
		c := get(format)
		c.files++
		res, err := Parse(context.Background(), format, bytes.NewReader(data), m)
		if err != nil {
			c.failed++
			c.errors[err.Error()]++ // parser errors quote no content
			return nil
		}
		c.statements += len(res.Statements)
		c.rejected += len(res.Rejected)
		for _, r := range res.Rejected {
			c.reasons[r.Reason]++
		}
		for _, s := range res.Statements {
			c.rows += len(s.Rows)
			var sum = s.Opening
			for _, r := range s.Rows {
				if r.Pending != "" {
					c.pending++
				} else if sum != nil {
					v := sum.Add(r.Amount)
					sum = &v
				}
			}
			if sum != nil && s.Closing != nil {
				c.checked++
				if !sum.Equal(*s.Closing) {
					c.gaps++
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var formats []string
	for f := range counts {
		formats = append(formats, f)
	}
	sort.Strings(formats)
	for _, f := range formats {
		c := counts[f]
		t.Logf("%s: files=%d failed=%d statements=%d rows=%d rejected=%d %v pending=%d balances checked=%d gaps=%d %v",
			f, c.files, c.failed, c.statements, c.rows, c.rejected, c.reasons, c.pending, c.checked, c.gaps, c.errors)
	}
}
