//go:build volume

// go test -tags volume -count=1 -v -run TestTodoVolume ./internal/ledger/
package ledger_test

import (
	"fmt"
	"testing"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/ledgertest"
)

// What is left to do on 10,000 operations without a category or with one, and 5,000 bank lines.
func TestTodoVolume(t *testing.T) {
	b := ledgertest.New(t)
	account := b.BankAccount("Joint", ledgertest.IbanJoint, 100_000_000, "2015-12-01")
	list := make([]ledgertest.Past, 10_000)
	for i := range list {
		day := time.Now().AddDate(0, 0, -1700+i/6)
		list[i] = ledgertest.Past{Date: day.Format(time.DateOnly), Cents: -100 - i%90, Label: fmt.Sprintf("Shop %d", i%300), Category: fmt.Sprintf("Kind %d", i%40)}
	}
	b.Commit(b.Alice, b.Into(b.Alice, b.HistoryPreview(b.Alice, ledgertest.HistoryFile(list)), map[string]uuid.UUID{"Courant": account}))
	lines := make([]ledgertest.BankEntry, 5000)
	for i := range lines {
		lines[i] = ledgertest.BankEntry{Day: 1 + i%28, Cents: -100 - i%700, Ref: fmt.Sprintf("R%d", i), Info: fmt.Sprintf("PMT CARTE SHOP %c%c", 'A'+i%26, 'A'+i/26%26)}
	}
	b.Load(b.Alice, ledgertest.Camt(ledgertest.IbanOther, 100_000_000, 1, 31, lines))
	b.Exec(b.Alice, "DELETE FROM allocation") // the worst case: every line still to link
	for range 3 {
		start := time.Now()
		out, err := b.Todo(ctx, b.Alice)
		b.Must(err)
		d := time.Since(start)
		t.Logf("todo: %v (%d uncategorised, %d late, lines %v)", d.Round(time.Millisecond), out.Uncategorised.Count, len(out.Late), out.Lines)
		if d > 2*time.Second {
			t.Errorf("todo took %v", d)
		}
	}
}
