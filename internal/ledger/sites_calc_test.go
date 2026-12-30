package ledger

import (
	"slices"
	"testing"
	"uuid"
)

func TestMerchantNames(t *testing.T) {
	family, child, a, b := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	categories := map[uuid.UUID]markedCategory{family: {people: true}, child: {parent: &family, shops: true}}
	names := merchantNames(categories, []payeeUse{
		{id: a, name: "Zorblat", operations: 3, categories: []uuid.UUID{child, uuid.NewV7()}},
		{id: b, name: "ZORBLAT", shared: true, logo: true, operations: 9, transfer: true, uncategorized: true},
	}, []knownName{{key: "zorblat", written: "zorblat sa", sense: "income"}, {key: "qux", written: "Qux", sense: "expense", category: child}})
	n := names["zorblat"]
	if n.w.Name != "Zorblat" || n.w.Operations != 3 || !slices.Equal(n.w.Payees, []uuid.UUID{a}) || !n.w.Family {
		t.Errorf("payees: %+v", n.w)
	}
	// A subcategory is of persons as its mother is; a category that is gone says nothing.
	if !slices.Equal(n.seen, []seenIn{{shops: true, people: true}, {}}) || !n.transfer || !n.known || !n.income || !n.lacksLogo {
		t.Errorf("marks: %+v", n)
	}
	if q := names["qux"]; q.w.Name != "Qux" || !q.known || q.income || q.lacksLogo || len(q.seen) != 1 {
		t.Errorf("a known name alone: %+v", q)
	}
}

func TestWanted(t *testing.T) {
	name := func(key string, operations int, lacks, known bool) logoName {
		return logoName{w: Wanted{Key: key, Name: key, Operations: operations}, lacksLogo: lacks, known: known}
	}
	names := map[string]logoName{
		"":         name("", 1, true, false),
		"refused":  name("refused", 1, true, false),
		"has logo": name("has logo", 1, false, false),
		"pictured": name("pictured", 1, false, true),
		"nothing":  name("nothing", 1, true, false),
		"kept":     name("kept", 2, true, false),
		"known":    name("known", 0, false, true),
		"used":     name("used", 5, true, false),
	}
	kept := map[string]keptSite{
		"refused": {}, "pictured": {"pictured.ch", true}, "has logo": {site: "logo.ch"},
		"kept": {site: "kept.ch"}, "known": {site: "known.ch"}, "used": {site: "used.ch"}, "": {site: "empty.ch"},
	}
	var got []string
	for _, w := range logoSearches(nil, names, kept) {
		got = append(got, w.Key+" "+w.Sure[0])
	}
	// The most used first.
	if want := []string{"used used.ch", "kept kept.ch", "known known.ch"}; !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
	if out := logoSearches(nil, nil, nil); out != nil {
		t.Errorf("none: %v", out)
	}
}
