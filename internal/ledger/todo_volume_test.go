//go:build volume

// go test -tags volume -count=1 -v -run TestTodoVolume ./internal/ledger/
package ledger_test

import (
	"fmt"
	"testing"
	"time"
	"uuid"
)

// What is left to do on 10,000 operations without a category or with one, and 5,000 bank lines.
func TestTodoVolume(t *testing.T) {
	b := newBook(t)
	account := b.bankAccount("Joint", ibanJoint, 100_000_000, "2015-12-01")
	list := make([]past, 10_000)
	for i := range list {
		day := time.Now().AddDate(0, 0, -1700+i/6)
		list[i] = past{date: day.Format(time.DateOnly), cents: -100 - i%90, label: fmt.Sprintf("Shop %d", i%300), category: fmt.Sprintf("Kind %d", i%40)}
	}
	b.commit(b.Alice, b.into(b.Alice, b.historyPreview(b.Alice, history(list)), map[string]uuid.UUID{"Courant": account}))
	lines := make([]bankEntry, 5000)
	for i := range lines {
		lines[i] = bankEntry{1 + i%28, -100 - i%700, fmt.Sprintf("R%d", i), fmt.Sprintf("PMT CARTE SHOP %c%c", 'A'+i%26, 'A'+i/26%26)}
	}
	b.load(b.Alice, camt(ibanOther, 100_000_000, 1, 31, lines))
	b.exec(b.Alice, "DELETE FROM allocation") // the worst case: every line still to link
	for range 3 {
		start := time.Now()
		out, err := b.Todo(ctx, b.Alice)
		b.must(err)
		d := time.Since(start)
		t.Logf("todo: %v (%d uncategorised, %d late, lines %v)", d.Round(time.Millisecond), out.Uncategorised.Count, len(out.Late), out.Lines)
		if d > 2*time.Second {
			t.Errorf("todo took %v", d)
		}
	}
}
