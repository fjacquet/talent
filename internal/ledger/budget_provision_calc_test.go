package ledger

import (
	"testing"
	"uuid"
)

func TestProvisionIn(t *testing.T) {
	id := uuid.NewV7()
	goals := []Goal{{ID: id, Version: 2, Every: 12}}
	for _, c := range []struct {
		id             uuid.UUID
		version, every int
		refused        string
	}{{id, 2, 12, ""}, {uuid.NewV7(), 2, 12, ErrNotFound.Error()}, {id, 1, 12, "version_conflict"}, {id, 2, 0, "not_a_provision"}} {
		goals[0].Every = c.every
		if _, err := provisionIn(goals, c.id, c.version); code(err) != c.refused {
			t.Errorf("%+v: %v", c, err)
		}
	}
}

func TestPaidWith(t *testing.T) {
	g := Goal{Due: new(Date("2026-02-28")), Anchor: new(Date("2026-01-31")), Every: 1, SetAside: new(francs(t, "50"))}
	for paid, want := range map[string]string{"20": "30.00", "80": "0"} {
		left, next, err := g.paidWith(francs(t, paid))
		if err != nil || left.Text('f') != want || !next.Equal(day("2026-03-31")) {
			t.Errorf("paid %s: %s left, next %s, %v", paid, left.Text('f'), next, err)
		}
	}
}
