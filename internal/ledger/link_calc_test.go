package ledger

import (
	"testing"
	"time"
	"uuid"
)

func TestAddedToAndRecleared(t *testing.T) {
	a, b, by := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	links, total, err := addedTo([]opLink{{Line: a, Amount: "-4", Method: "auto"}}, b, francs(t, "-6"), "CHF")
	whole := francs(t, "-10")
	if err != nil || len(links) != 2 || links[1].Method != "manual" || !sameMoney(&total, &whole) {
		t.Fatalf("%+v %s %v", links, total, err)
	}
	cur := Operation{Amount: whole}
	next := cur
	if err := recleared(&next, &cur, total, francs(t, "-6"), by, time.Time{}); err != nil || next.ClearedBy == nil {
		t.Errorf("all of it is accounted for: %v", err)
	}
	// It was, and a line put on it again takes it past its amount.
	cur, next = next, next
	if err := recleared(&next, &cur, francs(t, "-11"), francs(t, "-1"), by, time.Time{}); err != nil || next.ClearedBy != nil {
		t.Errorf("no longer accounted for: %v", err)
	}
}

func TestShareLinks(t *testing.T) {
	a, b := uuid.NewV7(), uuid.NewV7()
	kept, moved, part, linked, err := shareLinks([]opLink{{Line: a, Amount: "-4"}, {Line: b, Amount: "-6"}}, []uuid.UUID{b}, "CHF")
	six, ten := francs(t, "-6"), francs(t, "-10")
	if err != nil || len(kept) != 1 || len(moved) != 1 || moved[0].Line != b || !sameMoney(&part, &six) || !sameMoney(&linked, &ten) {
		t.Errorf("%v %v %s %s %v", kept, moved, part, linked, err)
	}
}
