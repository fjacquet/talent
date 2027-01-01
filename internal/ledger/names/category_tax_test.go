package names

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
	got := TaxHeadings(list, map[uuid.UUID]string{mother: "health", child: "health", own: "insurance", refused: "health"})
	want := map[uuid.UUID]string{mother: "health", chosen: "donation", child: "donation", own: "insurance"}
	if !maps.Equal(got, want) {
		t.Fatalf("headings = %v", got)
	}
}

func TestKeptHeadings(t *testing.T) {
	id, mother, gifts, dentist := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	health := map[uuid.UUID]string{id: "health"}
	plain := []Category{{ID: id}}
	for name, c := range map[string]struct {
		before, after []Category
		was, is, want map[uuid.UUID]string
	}{
		"renamed":                  {plain, plain, health, nil, health},
		"in another language":      {plain, plain, health, health, nil},
		"to another known name":    {plain, plain, health, map[uuid.UUID]string{id: "donation"}, nil},
		"no heading before":        {plain, plain, nil, nil, nil},
		"its choice taken back":    {[]Category{{ID: id, Tax: "health"}}, plain, health, nil, nil},
		"another choice":           {plain, []Category{{ID: id, Tax: "none"}}, health, nil, nil},
		"under a mother that says": {plain, []Category{{ID: id, Parent: &mother}, {ID: mother, Tax: "none"}}, health, nil, nil},
		"with daughters": {plain, []Category{{ID: id}, {ID: gifts, Parent: &id}, {ID: dentist, Parent: &id}},
			map[uuid.UUID]string{id: "health", gifts: "donation"}, map[uuid.UUID]string{gifts: "donation"},
			map[uuid.UUID]string{id: "health", gifts: "donation"}},
	} {
		if got := keptHeadings(c.before, c.after, c.was, c.is, id); !maps.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}
