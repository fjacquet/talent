package entries

import (
	"testing"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/internal/base"
)

func TestAddedToAndRecleared(t *testing.T) {
	a, b, by := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	links, total, err := addedTo([]opLink{{Line: a, Amount: "-4", Method: "auto"}}, b, francs(t, "-6"), "CHF")
	whole := francs(t, "-10")
	if err != nil || len(links) != 2 || links[1].Method != "manual" || !base.SameMoney(&total, &whole) {
		t.Fatalf("%+v %s %v", links, total, err)
	}
	next, err := recleared(Operation{Amount: whole}, whole, total, francs(t, "-6"), by, time.Time{})
	if err != nil || next.ClearedBy == nil {
		t.Errorf("all of it is accounted for: %v", err)
	}
	// It was, and a line put on it again takes it past its amount.
	after, err := recleared(next, whole, francs(t, "-11"), francs(t, "-1"), by, time.Time{})
	if err != nil || after.ClearedBy != nil || next.ClearedBy == nil {
		t.Errorf("no longer accounted for: %v", err)
	}
}
