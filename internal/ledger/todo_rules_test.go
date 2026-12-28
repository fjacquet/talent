package ledger

import (
	"slices"
	"testing"
	"uuid"
)

func TestAccountTasks(t *testing.T) {
	old, recent, unchecked, checked, fed, young := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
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
	})
	if want := []ImportDue{{old, "2026-02-11"}}; !slices.Equal(imports, want) {
		t.Errorf("imports = %v", imports)
	}
	if want := []StatementDue{{checked, "2026-02"}, {fed, "2026-02"}}; !slices.Equal(statements, want) {
		t.Errorf("statements = %v", statements)
	}
	if want := []LinesDue{{recent, 3}}; !slices.Equal(lines, want) {
		t.Errorf("lines = %v", lines)
	}
}
