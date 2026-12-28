package ledger

import (
	"maps"
	"testing"
	"uuid"
)

func TestTaxHeadings(t *testing.T) {
	id := func() uuid.UUID { return uuid.NewV7() }
	mother, chosen, child, own, refused, renamed := id(), id(), id(), id(), id(), id()
	list := []Category{
		{ID: mother}, {ID: chosen, Tax: "donation"},
		{ID: child, Parent: &chosen}, // the mother's choice before its own proposal
		{ID: own, Parent: &mother},   // its own proposal before the mother's
		{ID: refused, Tax: "none"}, {ID: renamed},
	}
	got := taxHeadings(list, map[uuid.UUID]string{mother: "health", child: "health", own: "insurance", refused: "health"})
	want := map[uuid.UUID]string{mother: "health", chosen: "donation", child: "donation", own: "insurance"}
	if !maps.Equal(got, want) {
		t.Fatalf("headings = %v", got)
	}
}
