package imports

import (
	"maps"
	"testing"
	"uuid"
)

func TestChangedRows(t *testing.T) {
	logo := uuid.NewV7()
	before := []PreviewRow{{Position: 1, Decision: "new"}, {Position: 2, Decision: "new"}, {Position: 3, Decision: "known", Reason: "unlinked"}}
	after := []PreviewRow{{Position: 1, Decision: "new"}, {Position: 2, Decision: "new", Logo: &logo}, {Position: 3, Decision: "known", Reason: "unlinked"}}
	rows, at, moved := changedRows(before, after, map[int]bool{2: true})
	// An answered row is sent with its logo; a logo alone changes nothing.
	if len(rows) != 1 || rows[0].Logo == nil || !maps.Equal(at, map[int]bool{2: true}) || moved {
		t.Errorf("answered: %v %v %v", rows, at, moved)
	}
	// Nothing changed: no row, and positions that are not nil, which would save every row.
	if rows, at, _ := changedRows(before, after, nil); rows != nil || at == nil || len(at) != 0 {
		t.Errorf("unchanged: %v %v", rows, at)
	}
	after[2].Reason = ""
	if rows, _, moved := changedRows(before, after, nil); len(rows) != 1 || !moved {
		t.Errorf("another reason of a known row: %v %v", rows, moved)
	}
}
