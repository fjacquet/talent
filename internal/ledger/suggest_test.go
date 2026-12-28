package ledger_test

import (
	"slices"
	"testing"

	"github.com/fjacquet/talent/internal/ledger"
)

// Every text of the review of this feature, all invented, and what leaves for it. Unmarked: the file does
// not say that a card paid a shop, so nothing leaves whatever the words. Card: as a card statement would
// give a shop, "" for what reads like a person.
func TestSuggestionsSendMerchantsOfCardPaymentsAlone(t *testing.T) {
	unmarked := []string{
		"Anna Pfister", "Virement a Jean Picard", "VIR SEPA Marc Leclerc", "Claire Payot", "Landi Marco",
		"Raiffeisen Jean Modele", "Wise Jean Modele", "Migros Jean Modele", "Ordre permanent Jean Modele",
		"E-banking paiement Jean Modele", "Paiement a Jean Modele", "Loyer appartement chez Jean Modele",
		"Loyer Jean Modele janvier", "Salaire nounou Maria Modele", "Dauerauftrag Hans Muster Miete",
		"Remboursement Jean Modele merci", "Cadeau anniversaire Leonie", "Ref ABCDEF Jean Modele",
		"Transf. Jean Modele Exemple Test", "Modele", "Jean Modele Auto", "Cabinet Jean Modele",
		"Boulangerie Modele", "SumUp *Jean Modele", "PMT TWINT Jean Modele", "PMT CARTE TWINT Jean Modele",
		"VIRT BANC Kiosque Modele", "BCV-NET Restaurant Modele",
	}
	card := []struct{ written, sent string }{
		// Persons who take cards, or whose name is all there is.
		{"Anna Pfister", ""}, {"Jean Picard", ""}, {"Marc Leclerc", ""}, {"Claire Payot", ""}, {"Landi Marco", ""},
		{"Raiffeisen Jean Modele", ""}, {"Wise Jean Modele", ""}, {"Migros Jean Modele", ""}, {"Jean Modele", ""},
		{"JEAN MODELE", ""}, {"Jean modele", ""}, {"modele jean", ""}, {"Jean-Pierre Modele", ""}, {"J. Modele", ""},
		{"Modele, Jean", ""}, {"Jean Pierre Marie Modele", ""}, {"Jean et Marie Modele Exemple", ""},
		{"Jean Modele Rue du Lac", ""}, {"Jean Modele Lausanne", ""}, {"Jean Modele 1003 Lausanne", ""},
		{"张伟", ""}, {"SumUp *Jean Modele", ""}, {"Hoirie Modele", ""}, {"Etude Modele", ""},
		{"Cabinet Dr Modele", ""}, {"Herr Modele", ""}, {"Quincaillerie Exemple", ""},
		// Words with a digit count before they go.
		{"Jean 4471 Modele", ""}, {"Jean M0dele", ""},
		// A brand of our list counts only as the whole name.
		{"SumUp Jean Modele", ""}, {"Taxi Jean Modele", ""}, {"Pfister Anna", ""},
		{"Coop Pronto", "Coop Pronto"}, {"Burger King", "Burger King"}, {"McDonald's", "McDonald's"},
		{"Orell Füssli", "Orell Füssli"}, {"Coop-2231 Montreux", "Coop"},
		// Shops, one named after its owner included: it is the name of the shop.
		{"Jean Modele Auto", "Jean Modele Auto"}, {"Jean Modele Sport", "Jean Modele Sport"},
		{"Cabinet Jean Modele", "Cabinet Jean Modele"}, {"Cabinet medical Modele", "Cabinet medical Modele"},
		{"SumUp *Modele Coiffure", "SumUp Modele Coiffure"}, {"Modele", "Modele"}, {"Migros", "Migros"},
		{"Boulangerie Modele Lausanne", "Boulangerie Modele Lausanne"}, {"Restaurant Du Lac", "Restaurant Du Lac"},
		{"Kiosque Exemple, Lausanne", "Kiosque Exemple"}, {"Pizzeria CH9300762011623852957", "Pizzeria"},
		// A member of the family.
		{"Chez Bruno", ""},
	}
	var entries []bankEntry
	var want []string
	add := func(info string) {
		n := len(entries)
		entries = append(entries, bankEntry{1 + n%28, -100 - n, "S" + string(rune('A'+n/26)) + string(rune('A'+n%26)), info})
	}
	for _, text := range unmarked {
		add(text)
	}
	for _, c := range card {
		add("PMT CARTE " + c.written)
		if c.sent != "" {
			want = append(want, c.sent)
		}
	}
	b := newBook(t)
	b.Service.Suggests = true
	p := b.makeAccounts(b.Alice, b.preview(b.Alice, camt("CH9300762011623852957", 1000000, 1, 28, entries)))
	q, err := b.Question(ctx, b.Alice)
	b.must(err)
	slices.Sort(want)
	got := slices.Sorted(slices.Values(q.Merchants))
	if !slices.Equal(got, want) || p.Suggest != len(want) {
		t.Fatalf("%d\nsent %q\nwant %q", p.Suggest, got, want)
	}
}

// A CSV whose columns the person mapped says nothing of how a row was paid.
func TestSuggestionsSendNothingOfAMappedCSV(t *testing.T) {
	b := newBook(t)
	b.Service.Suggests = true
	p := b.onto(b.Alice, b.previewCSV(b.Alice, bankCSV("05.01.2026;PMT CARTE Boulangerie Modele;-12,00;CHF")), b.Joint)
	q, err := b.Question(ctx, b.Alice)
	b.must(err)
	if p.Suggest != 0 || len(q.Merchants) != 0 {
		t.Fatalf("%d %q", p.Suggest, q.Merchants)
	}
}

func TestSuggestionsOfferStartingCategoriesAlone(t *testing.T) {
	b := newBook(t)
	make := func(name string) ledger.Category {
		c, err := b.CreateCategory(ctx, b.Alice, ledger.CategoryInput{Name: name, Sense: "expense"})
		b.must(err)
		return c
	}
	make("Argent de poche Bruno")
	make("Nounou Maria Modele")
	make("🎁")
	groceries := make("Courses")
	make("Enfants") // a starting name that marks persons
	b.exec(b.Alice, "UPDATE category SET people = true WHERE name = 'Enfants'")
	make("Courses") // the same name twice: the first counts
	p := b.makeAccounts(b.Alice, b.preview(b.Alice, camt("CH9300762011623852957", 1000000, 1, 28, []bankEntry{
		{2, -500, "A", "PMT CARTE Boulangerie Modele"}, {3, -600, "B", "PMT CARTE Pizzeria Modele"}})))
	b.Service.Suggests = true
	q, err := b.Question(ctx, b.Alice)
	b.must(err)
	// "Food" is the English name of a starting category, "Fees" of none.
	if !slices.Equal(q.Categories, []string{"Food", "Courses"}) {
		t.Fatalf("%q", q.Categories)
	}

	// An answer outside the list, empty, or about nothing asked, is dropped.
	got := q.Answer(map[int]string{0: "courses", 1: "", 7: "Courses"})
	if len(got) != 1 || got[0].Category != groceries.ID || got[0].Name != "Boulangerie Modele" || !slices.Equal(got[0].Rows, []int{1}) {
		t.Fatalf("%+v %+v", got, p.Rows)
	}
}
