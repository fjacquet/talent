package httpapi

import "testing"

// The host pays for each question: a family has twenty a day.
func TestSuggestionsAreCountedByDay(t *testing.T) {
	w, ann, path, _ := importWorld(t)
	ann.want(ann.do("POST", path, upload("jan.xml", camtFile("CH9300762011623852957", "2026-01-05", "-12.50", "PMT CARTE Boulangerie Modele"))), 200)
	for range suggestions {
		ann.want(ann.do("POST", path+"/preview/suggestions", nil), 200)
	}
	ann.problem(ann.do("POST", path+"/preview/suggestions", nil), 429, "rate_limited")
	w.pass(suggestionWindow)
	ann.want(ann.do("POST", path+"/preview/suggestions", nil), 200)
}
