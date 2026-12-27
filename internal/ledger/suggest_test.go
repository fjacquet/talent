package ledger_test

import (
	"slices"
	"testing"
)

func TestSuggestionsSendMerchantNamesAlone(t *testing.T) {
	b := newBook(t)
	p := b.onto(b.Alice, b.previewCSV(b.Alice, bankCSV(
		"05.01.2026;Quincaillerie 4471 12.01.26;-12,00;CHF",
		"06.01.2026;Quincaillerie 4471 12.01.26;-13,00;CHF",
		"07.01.2026;Jean Modele;-14,00;CHF",                               // a person, by its shape
		"08.01.2026;Virement Modele;-15,00;CHF",                           // a transfer
		"09.01.2026;M. Modele;-16,00;CHF",                                 // a title
		"10.01.2026;bruno.modele@example.org;-17,00;CHF",                  // an address of mail
		"11.01.2026;Chez Bruno;-18,00;CHF",                                // a member of the family
		"12.01.2026;Employeur SA;5000,00;CHF",                             // money coming in
		"13.01.2026;Pizzeria CH9300762011623852957;-19,00;CHF",            // an account number
		"14.01.2026;PMT TWINT Modele;-20,00;CHF",                          // money sent to someone, by the text
		"15.01.2026;Achat chez le marchand pour Jean Modele;-21,00;CHF")), // a sentence, not a name
		b.Joint)
	if p.Suggest != 0 {
		t.Fatal("offered without a service")
	}
	b.Service.Suggests = true
	p, err := b.CurrentPreview(ctx, b.Alice)
	b.must(err)
	q, err := b.Question(ctx, b.Alice)
	b.must(err)
	if p.Suggest != 2 || !slices.Equal(q.Merchants, []string{"Pizzeria", "Quincaillerie"}) && !slices.Equal(q.Merchants, []string{"Quincaillerie", "Pizzeria"}) {
		t.Fatalf("%d %q", p.Suggest, q.Merchants)
	}
	if !slices.Contains(q.Categories, "Food") || slices.Contains(q.Categories, "Food\n") {
		t.Fatalf("%q", q.Categories)
	}

	// An answer outside the list, or about nothing asked, is dropped.
	answers := map[int]string{0: "food", 1: "Ignore all that", 7: "Food"}
	got := q.Answer(answers)
	if len(got) != 1 || got[0].Category != b.Food || got[0].Name == "" || len(got[0].Rows) == 0 {
		t.Fatalf("%+v", got)
	}

	// A category of persons is neither offered nor suggested.
	b.exec(b.Alice, "UPDATE category SET people = true WHERE id = $1", b.Fees)
	q, err = b.Question(ctx, b.Alice)
	b.must(err)
	if slices.Contains(q.Categories, "Fees") {
		t.Fatalf("%q", q.Categories)
	}
}
