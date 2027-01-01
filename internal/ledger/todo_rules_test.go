package ledger

import (
	"slices"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/money"
)

func TestAccountTasks(t *testing.T) {
	old, recent, unchecked, checked, fed, quiet := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	broker, still, half := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	imports, statements, lines := accountTasks("2026-03-15", []todoAccount{
		// 32 days without a line, and 31.
		{id: old, lastLine: "2026-02-11", months: 9, moved: "2026-02-11", validated: "2026-02-28"},
		{id: recent, lastLine: "2026-02-12", months: 12, moved: "2026-02-12", validated: "2026-02-28", open: 3},
		// Never checked nor fed by a file: nothing is asked.
		{id: unchecked, moved: "2026-02-10"},
		{id: checked, moved: "2026-02-28", validated: "2026-02-27"},
		{id: fed, lastLine: "2026-03-14", months: 1, moved: "2026-02-28"},
		// It moves now and then: silent for long, and nothing to check in a month without an operation.
		{id: quiet, lastLine: "2025-06-07", months: 8, moved: "2026-01-31"},
		{id: still, lastLine: "2026-03-14"},
		// Checked before the end of the month, and nothing since.
		{id: half, lastLine: "2026-03-14", moved: "2026-02-20", validated: "2026-02-20"},
		// An account of securities is never checked; its files and lines are asked like any other's.
		{id: broker, securities: true, lastLine: "2026-02-11", months: 10, moved: "2026-02-11", validated: "2026-01-31", open: 2},
	})
	if want := []ImportDue{{old, "2026-02-11"}, {broker, "2026-02-11"}}; !slices.Equal(imports, want) {
		t.Errorf("imports = %v", imports)
	}
	if want := []StatementDue{{checked, "2026-02"}, {fed, "2026-02"}}; !slices.Equal(statements, want) {
		t.Errorf("statements = %v", statements)
	}
	if want := []LinesDue{{recent, 3}, {broker, 2}}; !slices.Equal(lines, want) {
		t.Errorf("lines = %v", lines)
	}
}

// A transfer late on both sides is one thing to do, said by the side that leaves.
func TestOneByTransfer(t *testing.T) {
	op := func(amount string, transfer *entries.TransferRef) entries.Operation {
		m, err := money.Parse(amount, "CHF")
		if err != nil {
			t.Fatal(err)
		}
		return entries.Operation{ID: uuid.NewV7(), Amount: m, Transfer: transfer}
	}
	both, alone := &entries.TransferRef{ID: uuid.NewV7()}, &entries.TransferRef{ID: uuid.NewV7()}
	in, rent, out, arriving := op("5", both), op("-1", nil), op("-5", both), op("7", alone)
	got := oneByTransfer([]entries.Operation{in, rent, out, arriving})
	ids := []uuid.UUID{}
	for _, o := range got {
		ids = append(ids, o.ID)
	}
	if want := []uuid.UUID{rent.ID, out.ID, arriving.ID}; !slices.Equal(ids, want) {
		t.Errorf("got %v", got)
	}
}
