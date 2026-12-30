package ledger

import (
	"slices"
	"testing"
)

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
