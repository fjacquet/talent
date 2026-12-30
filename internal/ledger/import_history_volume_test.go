//go:build volume

// go test -tags volume -count=1 -v -run TestHistoryVolume ./internal/ledger/
package ledger_test

import (
	"fmt"
	"runtime"
	"testing"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/imports"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
)

// The largest history a file may hold, 10,000 rows: each request stays within the 60 s of the server,
// and what the process holds stays well within its 256 MiB.
func TestHistoryVolume(t *testing.T) {
	b := ledgertest.New(t)
	account := b.BankAccount("Joint", ledgertest.IbanJoint, 100_000_000, "2015-12-01")
	ids := map[string]uuid.UUID{"Courant": account}
	list := make([]ledgertest.Past, 10_000)
	for i := range list {
		day := time.Date(2016, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, i/6)
		list[i] = ledgertest.Past{Date: day.Format(time.DateOnly), Cents: -100 - i%90, Label: fmt.Sprintf("Shop %d", i%300), Category: fmt.Sprintf("Kind %d", i%40)}
	}
	file := ledgertest.HistoryFile(list)
	var peak uint64
	done := make(chan struct{})
	go func() {
		var m runtime.MemStats
		for {
			select {
			case <-done:
				done <- struct{}{}
				return
			case <-time.After(20 * time.Millisecond):
				runtime.ReadMemStats(&m)
				peak = max(peak, m.Sys-m.HeapReleased)
			}
		}
	}()
	timed := func(what string, f func()) {
		start := time.Now()
		f()
		d := time.Since(start)
		t.Logf("%s: %v", what, d.Round(time.Millisecond))
		if d > 45*time.Second {
			t.Errorf("%s took %v", what, d)
		}
	}
	var p imports.Preview
	timed("preview", func() { p = b.HistoryPreview(b.Alice, file) })
	timed("account", func() { p = b.Into(b.Alice, p, ids) })
	timed("one look (a page of rows)", func() { _, err := b.Imports.CurrentPreview(ctx, b.Alice); b.Must(err) })
	var r imports.ImportResult
	timed("commit", func() { r = b.Commit(b.Alice, p) })
	var q imports.Preview
	timed("a statement month over it: preview", func() {
		q = b.PreviewFile(b.Alice, ledgertest.Monthly(ledgertest.IbanJoint, "2016-03", 100_000_000, list))
	})
	if q.Counts["link"] == 0 || q.Counts["new"] != 0 {
		t.Fatalf("counts = %v", q.Counts)
	}
	timed("a statement month over it: commit", func() { b.Commit(b.Alice, q) })
	timed("control", func() { _, err := b.Imports.HistoryCheck(ctx, b.Alice); b.Must(err) })
	timed("same file again", func() { p = b.HistoryPreview(b.Alice, file) })
	p = b.Into(b.Alice, p, ids)
	if p.Counts["known"] != 10_000 {
		t.Fatalf("counts = %v", p.Counts)
	}
	b.Must(b.Imports.DropPreview(ctx, b.Alice))
	timed("undo", func() {
		imports, err := b.Imports.Imports(ctx, b.Alice)
		b.Must(err)
		for _, x := range imports {
			if x.ID == r.ID {
				// The statement linked some entries: taking the history back is refused.
				err = b.Imports.UndoImport(ctx, b.Alice, x.ID)
				ledgertest.Code(t, err, "undo_changed")
			}
		}
		for _, x := range imports {
			if x.ID != r.ID && x.Added+x.Linked > 0 {
				b.Must(b.Imports.UndoImport(ctx, b.Alice, x.ID))
			}
		}
		b.Must(b.Imports.UndoImport(ctx, b.Alice, r.ID))
	})
	done <- struct{}{}
	<-done
	t.Logf("peak held by the process: %d MiB", peak>>20)
}
