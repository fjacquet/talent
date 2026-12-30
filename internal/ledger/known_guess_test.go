package ledger

import (
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/internal/base"
)

func TestGuessFromKnownNames(t *testing.T) {
	food, car, fun, insurance := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	said := map[uuid.UUID]string{food: "food", car: "car", fun: "fun", insurance: "insurance"}
	var rules []knownRule
	name := func(sense string, category uuid.UUID, written ...string) {
		for _, w := range written {
			rules = append(rules, knownRule{"name", sense, base.LabelKey(w), w, sense, category})
		}
	}
	word := func(category uuid.UUID, label, sense string) {
		rules = append(rules, knownRule{"word", "both", label, label, sense, category})
	}
	name("expense", food, "coop pronto 3521, montreux ch", "coop-2231 sion", "coop ts bulle", "k kiosk nord", "k kiosk sud", "k kiosk gare", "le grill", "le four", "le bol")
	name("expense", car, "coop mineraloel ag")
	name("expense", fun, "modele un", "modele deux", "twice, bern ch")
	name("expense", food, "modele trois", "twice")
	name("income", fun, "coop pronto 3521, montreux ch")
	word(insurance, "zurich", "expense")
	word(car, "parking", "both")
	word(food, "corner shop", "expense")
	word(car, "shop", "expense")
	known := newKnownNames(rules)

	for _, c := range []struct{ sense, text, payee, want string }{
		{"expense", "COOP  Mineraloel AG", "", "car"},               // written by the family: before all
		{"expense", "PMT CARTE COOP PRONTO 9999 AIGLE", "", "food"}, // the same once cleaned
		{"income", "coop pronto 1111", "", "fun"},                   // each direction for itself
		{"expense", "modele quatre", "", ""},                        // a family that disagrees
		{"expense", "twice 12345", "", ""},                          // two names alike that disagree
		{"expense", "k mart", "", ""},                               // a letter is no family
		{"expense", "k kiosk ouest", "", "food"},                    // with a word, it is
		{"expense", "le pneu", "", ""},                              // nor is an article
		{"expense", "Magasin, 8005 Zurich CH", "", ""},              // the town
		{"expense", "Zurich Assurances", "", "insurance"},           // the insurance
		{"income", "Zurich Assurances", "", ""},                     // of the other direction
		{"income", "parking", "", "car"},                            // of both
		{"expense", "the corner shop 12", "", "food"},               // the first word of the list
		{"expense", "shopping", "", ""},                             // a word only when whole
		{"expense", "parking 12", "COOP MINERALOEL AG", "car"},      // the payee is read too
		{"expense", "parking ref 8", "coop-2231 sion", "food"},      // a name of the payee before a word of the text
		{"expense", "", "", ""},
	} {
		got := ""
		if id := known.guess(c.sense, c.text, c.payee); id != nil {
			got = said[*id]
		}
		if got != c.want {
			t.Errorf("%s %q %q: %q, want %q", c.sense, c.text, c.payee, got, c.want)
		}
	}

	// Nine of ten make a family, eight of nine do not.
	for n, want := range map[int]bool{9: true, 8: false} {
		if got := (votes{food: n, car: 1}).winner(3, 90) != nil; got != want {
			t.Errorf("%d of %d: %v", n, n+1, got)
		}
	}
}
