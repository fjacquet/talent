package ledger

import (
	"slices"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/money"
)

func TestAccountTasks(t *testing.T) {
	old, recent, unchecked, checked, fed, young := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	broker := uuid.NewV7()
	imports, statements, lines := accountTasks("2026-03-15", []todoAccount{
		// 32 days without a line, and 31.
		{id: old, lastLine: "2026-02-11", opened: "2020-01-01", validated: "2026-02-28"},
		{id: recent, lastLine: "2026-02-12", opened: "2020-01-01", validated: "2026-02-28", open: 3},
		// Never checked nor fed by a file: nothing is asked.
		{id: unchecked, opened: "2020-01-01"},
		{id: checked, opened: "2020-01-01", validated: "2026-02-27"},
		{id: fed, lastLine: "2026-03-14", opened: "2026-02-28"},
		// Opened after the last whole month: it has nothing to check yet.
		{id: young, lastLine: "2026-03-14", opened: "2026-03-01"},
		// An account of securities is never checked; its files and lines are asked like any other's.
		{id: broker, securities: true, lastLine: "2026-02-11", opened: "2020-01-01", validated: "2026-01-31", open: 2},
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
