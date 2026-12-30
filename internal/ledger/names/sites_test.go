package names

import (
	"slices"
	"strings"
	"testing"
)

func newService(t *testing.T) *Service {
	t.Helper()
	s, err := New(nil)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// The resolver: the only place where a name becomes an address. Every name here is invented.
func TestWhatANameMayBeTurnedInto(t *testing.T) {
	s := newService(t)
	if err := s.UseMerchants([]byte("# comment\nmigros;www.migros.ch\nMigros Bank;www.migrosbank.ch\nsbb;www.sbb.ch\n")); err != nil {
		t.Fatal(err)
	}
	shop := []seenIn{{shops: true}}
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
		// Two or three capitalised words may be a person, filed under a shop by mistake or not.
		"Jeanne Zorblat":       nil,
		"ZORBLAT Jeanne":       nil,
		"Zorblat, Jeanne":      nil,
		"Jean-Pierre Zorblat":  nil,
		"Jean de la Zorblat":   nil,
		"jeanne zorblat":       nil,
		"TWINT Jeanne Zorblat": nil,
		"Zorblat 24":           {"zorblat.ch", "zorblat.com", "zorblat.fr"},
		"Zorblat":              {"zorblat.ch", "zorblat.com", "zorblat.fr"},
	} {
		got := sites(sitesFor(s.merchants, name, shop, false))
		if name == "jean.zorblat@example.com" {
			got = sitesFor(s.merchants, name, shop, false).sure
		}
		if !slices.Equal(got, want) {
			t.Errorf("%q: %v, want %v", name, got, want)
		}
	}

	// In a category of persons: nothing at all, not even what the text or the list say.
	for _, name := range []string{"Zorblat", "zorblat.ch", "Migros"} {
		if got := sites(sitesFor(s.merchants, name, []seenIn{{shops: true}, {people: true}}, false)); got != nil {
			t.Errorf("%q: %v", name, got)
		}
	}
	// A transfer between accounts carries no category: nothing either.
	if got := sites(sitesFor(s.merchants, "Zorblat", nil, true)); got != nil {
		t.Errorf("a transfer: %v", got)
	}
	// No guess without a category, or with one that does not say shops.
	for _, seen := range [][]seenIn{nil, {{}}, {{shops: true}, {}}} {
		if l := sitesFor(s.merchants, "Zorblat", seen, false); len(l.guess) != 0 {
			t.Errorf("seen in %v: %v", seen, l.guess)
		}
		if got := sitesFor(s.merchants, "Migros", seen, false).sure; len(got) != 1 {
			t.Errorf("a brand seen in %v: %v", seen, got)
		}
	}
}

// The marks of the starting categories, as ruled.
func TestCategoryMarks(t *testing.T) {
	var shops, people []string
	for _, c := range newService(t).starting {
		if c.Shops != nil && *c.Shops {
			shops = append(shops, c.Name)
		}
		if c.People != nil && *c.People {
			people = append(people, c.Name)
		}
	}
	slices.Sort(shops)
	slices.Sort(people)
	wantShops := []string{"Abonnements", "Activités", "Alimentation", "Animaux", "Courses", "Divertissement", "Loisirs",
		"Mobilier", "Restaurants", "Shopping", "Sport", "Séjours", "Transport Privé", "Transports Publics", "Utilités",
		"Vacances", "Voiture", "Voyages", "Équipement Maison"}
	wantPeople := []string{"Allocations", "Cadeaux", "Dons", "Enfants", "Famille", "Pension", "Prêts", "Revenus Locatifs",
		"Revenus Professionnels", "Salaire", "Transferts", "Virements", "Épargne"}
	slices.Sort(wantShops)
	slices.Sort(wantPeople)
	if !slices.Equal(shops, wantShops) || !slices.Equal(people, wantPeople) {
		t.Errorf("shops %v\npeople %v", shops, people)
	}
}

func TestMerchantsFile(t *testing.T) {
	s := newService(t) // the file of the program is read, or New fails
	if len(s.merchants) < 250 {
		t.Fatalf("%d brands", len(s.merchants))
	}
	for _, m := range s.merchants {
		if strings.TrimSpace(m.name) == "" {
			t.Errorf("no name for %s", m.site)
		}
	}
	for _, wrong := range []string{"", "migros", "migros;localhost", "migros;https://127.0.0.1/", ";www.migros.ch", "a;a.ch\na;b.ch"} {
		if s.UseMerchants([]byte(wrong)) == nil {
			t.Errorf("%q was taken", wrong)
		}
	}
}
