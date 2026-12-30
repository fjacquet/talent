//go:build volume

// go test -tags volume -count=1 -v -run TestImportVolume ./internal/ledger/
package ledger_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/imports"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/names"
)

// A file of 1,000 rows is previewed and written in less than 5 s, one of 5,000, the most a file may
// hold, in less than 20 s, and « Défaire » takes it back in that time.
func TestImportVolume(t *testing.T) {
	for rows, budget := range map[int]time.Duration{1000: 5 * time.Second, 5000: 20 * time.Second} {
		t.Run(fmt.Sprint(rows), func(t *testing.T) {
			b := ledgertest.New(t)
			b.Must(b.Names.SetKnownLabel(ctx, b.Alice, names.KnownLabel{Kind: "word", Sense: "both", Label: "shop", Category: b.Food}))
			list := make([]ledgertest.BankEntry, rows)
			for i := range list {
				list[i] = ledgertest.BankEntry{Day: 1 + i%28, Cents: -100 - i%700, Ref: fmt.Sprintf("R%d", i), Info: fmt.Sprintf("PMT CARTE SHOP %c%c", 'A'+i%26, 'A'+i/26%26)}
			}
			file := ledgertest.Camt(ledgertest.IbanJoint, 100_000_000, 1, 31, list)
			timed := func(what string, f func()) {
				start := time.Now()
				f()
				d := time.Since(start)
				t.Logf("%s: %v", what, d.Round(time.Millisecond))
				if d > budget {
					t.Errorf("%s took %v, budget %v", what, d, budget)
				}
			}
			var p imports.Preview
			timed("preview", func() { p = b.PreviewFile(b.Alice, file) })
			p = b.MakeAccounts(b.Alice, p)
			var r imports.ImportResult
			timed("commit", func() { r = b.Commit(b.Alice, p) })
			ledgertest.Golden(t, r)
			timed("same file again", func() { p = b.PreviewFile(b.Alice, file) })
			if p.Counts["known"] != rows {
				t.Fatalf("counts = %v", p.Counts)
			}
			var u entries.UndoPreview
			timed("next undo", func() {
				var err error
				u, err = b.NextUndo(ctx, b.Alice)
				b.Must(err)
			})
			if u.Import == nil || u.Import.ID != r.ID || u.Import.Operations != rows {
				t.Fatalf("undo = %+v", u.Import)
			}
			timed("undo", func() {
				_, err := b.Undo(ctx, b.Alice, u.ActionRef)
				b.Must(err)
			})
		})
	}
}

// What one answer costs: itself, and one look at the preview, which is what each page of rows costs.
func TestImportAnswerVolume(t *testing.T) {
	for _, rows := range []int{1000, 5000} {
		t.Run(fmt.Sprint(rows), func(t *testing.T) {
			b := ledgertest.New(t)
			list := make([]ledgertest.BankEntry, rows)
			for i := range list {
				list[i] = ledgertest.BankEntry{Day: 1 + i%28, Cents: -100 - i%700, Ref: fmt.Sprintf("R%d", i), Info: fmt.Sprintf("PMT CARTE SHOP %c%c", 'A'+i%26, 'A'+i/26%26)}
			}
			p := b.MakeAccounts(b.Alice, b.PreviewFile(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100_000_000, 1, 31, list)))
			timed := func(what string, f func()) {
				start := time.Now()
				f()
				t.Logf("%s: %v", what, time.Since(start).Round(time.Millisecond))
			}
			for i := range 3 {
				timed("answer", func() {
					p = b.Choose(b.Alice, imports.RowChoice{Position: 10 + i, Choice: imports.Choice{Category: entries.Set(&b.Fees)}})
				})
				if len(p.Changed) != 1 || p.Moved {
					t.Fatalf("changed %d rows", len(p.Changed))
				}
				timed("one look (a page of rows)", func() {
					_, err := b.Imports.CurrentPreview(ctx, b.Alice)
					b.Must(err)
				})
			}
		})
	}
}

// Books of many payees do not stop the preview of a file of as many new names: the names are looked
// up together, within the statement timeout.
func TestImportManyPayeesVolume(t *testing.T) {
	b := ledgertest.New(t)
	file := func(prefix string) []byte {
		list := make([]ledgertest.BankEntry, 5000)
		for i := range list {
			list[i] = ledgertest.BankEntry{Day: 1 + i%28, Cents: -100 - i%700, Ref: fmt.Sprintf("%s%d", prefix, i),
				Info: fmt.Sprintf("PMT CARTE %s %c%c%c", prefix, 'A'+i%26, 'A'+i/26%26, 'A'+i/676%26)}
		}
		return ledgertest.Camt(ledgertest.IbanJoint, 100_000_000, 1, 31, list)
	}
	b.Load(b.Alice, file("OLD"))
	start := time.Now()
	p := b.PreviewFile(b.Alice, file("NEW"))
	t.Logf("preview: %v", time.Since(start).Round(time.Millisecond))
	if p.Counts["new"] != 5000 {
		t.Fatalf("counts = %v", p.Counts)
	}
	start = time.Now()
	b.Commit(b.Alice, p)
	t.Logf("commit: %v", time.Since(start).Round(time.Millisecond))
}
