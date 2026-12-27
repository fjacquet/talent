package ledger

import (
	"slices"
	"strings"
	"testing"
)

// The resolver: the only place where a name becomes an address. Every name here is invented.
func TestWhatANameMayBeTurnedInto(t *testing.T) {
	s := New(nil, nil)
	if err := s.UseMerchants([]byte("# comment\nmigros;www.migros.ch\nMigros Bank;www.migrosbank.ch\nsbb;www.sbb.ch\n")); err != nil {
		t.Fatal(err)
	}
	shop := []seenIn{{name: "Courses", sense: "expense"}}
	sites := func(l lookup) (out []string) {
		out = append(out, l.sure...)
		for _, g := range l.guess {
			out = append(out, g.Site)
		}
		return out
	}
	for name, want := range map[string][]string{
		"AMZN.com/bill 123":        {"amzn.com"},
		"www.shop.example":         {"www.shop.example"},
		"MIGROS BANK Lausanne":     {"www.migrosbank.ch"},
		"Coop-Migros 12":           {"www.migros.ch"},
		"Migrosette":               {"migrosette.ch", "migrosette.com", "migrosette.fr"},
		"Zorblat Quimper SA":       {"zorblatquimper.ch", "zorblatquimper.com", "zorblatquimper.fr", "zorblat.ch", "zorblat.com", "zorblat.fr"},
		"Boulangerie Zorblat":      {"boulangeriezorblat.ch", "boulangeriezorblat.com", "boulangeriezorblat.fr"},
		"M. Zorblat":               nil,
		"Dr Zorblat":               nil,
		"jean.zorblat@example.com": nil,
		"42":                       nil,
	} {
		got := sites(s.lookup(name, shop, false))
		if name == "jean.zorblat@example.com" {
			got = s.lookup(name, shop, false).sure
		}
		if !slices.Equal(got, want) {
			t.Errorf("%q: %v, want %v", name, got, want)
		}
	}

	// A person's name in a category of persons: nothing at all, not even what the text or the list say.
	for _, category := range []string{"Transferts", "Virements", "Famille", "Family", "Salaire", "Pension", "Prêts",
		"Allocations", "Cadeaux", "Dons", "Revenus Locatifs", "Enfants", "Épargne", "Salary", "Loans", "Gifts"} {
		for _, name := range []string{"Zorblat Quimper", "zorblat.ch", "Migros"} {
			seen := append([]seenIn{{name: category, sense: "both"}}, shop...)
			if got := sites(s.lookup(name, seen, false)); got != nil {
				t.Errorf("%q in %q: %v", name, category, got)
			}
		}
	}
	// A transfer between accounts carries no category: nothing either.
	if got := sites(s.lookup("Zorblat Quimper", nil, true)); got != nil {
		t.Errorf("a transfer: %v", got)
	}
	// No guess without a category of spending: the name may be that of anyone.
	for _, seen := range [][]seenIn{nil, {{name: "Divers", sense: "both"}}, {{name: "Intérêts", sense: "income"}}} {
		l := s.lookup("Zorblat Quimper", seen, false)
		if len(l.guess) != 0 {
			t.Errorf("seen in %v: %v", seen, l.guess)
		}
		if got := s.lookup("Migros", seen, false).sure; len(got) != 1 {
			t.Errorf("a brand seen in %v: %v", seen, got)
		}
	}
}

func TestMerchantsFile(t *testing.T) {
	s := New(nil, nil) // the file of the program is read, or New panics
	if len(s.merchants) < 250 {
		t.Fatalf("%d brands", len(s.merchants))
	}
	for _, m := range s.merchants {
		if strings.TrimSpace(m.name) == "" {
			t.Errorf("no name for %s", m.site)
		}
	}
	for _, wrong := range []string{"", "migros", "migros;localhost", "migros;https://www.migros.ch", ";www.migros.ch", "a;a.ch\na;b.ch"} {
		if s.UseMerchants([]byte(wrong)) == nil {
			t.Errorf("%q was taken", wrong)
		}
	}
}
