package ledger

import (
	"slices"
	"strconv"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/money"
)

func aliasesFor(starts map[string][]string, category *uuid.UUID, sense string) AliasIndex {
	var list []PayeeAlias
	for name, s := range starts {
		list = append(list, PayeeAlias{ID: uuid.NewV7(), Name: name, Starts: s, Category: category, sense: sense})
	}
	return ByStart(list)
}

func TestAliasTakesByWholeWordsTheLongestStart(t *testing.T) {
	index := aliasesFor(map[string][]string{"Coop": {"coop"}, "Coop Vitality": {"coop vitality"}, "McDonald's": {"mcdonald s", "mcdonalds"}}, nil, "")
	for name, want := range map[string]string{
		"Coop": "Coop", "COOP-2231 Montreux": "Coop", "Coop Pronto, Sion CH": "Coop", "Coopérative du Lac": "",
		"Coop Vitality Sion": "Coop Vitality", "McDonald's Vevey": "McDonald's", "mcdonalds vevey": "McDonald's", "Pharmacie Coop": "", "": "",
	} {
		got := ""
		if a := index.Of(name); a != nil {
			got = a.Name
		}
		if got != want {
			t.Errorf("%q: %q, want %q", name, got, want)
		}
	}
}

func TestAliasInputIsCleaned(t *testing.T) {
	in := AliasInput{Name: " Coop ", Starts: []string{"COOP", "coop-", "Coop  Prontò"}}
	if err := in.Check(); err != nil || in.Name != "Coop" || !slices.Equal(in.Starts, []string{"coop", "coop pronto"}) {
		t.Errorf("%+v %v", in, err)
	}
	many := make([]string, maxStarts+1)
	for i := range many {
		many[i] = "shop " + strconv.Itoa(i)
	}
	for _, bad := range []AliasInput{{Name: "", Starts: []string{"a"}}, {Name: "A"}, {Name: "A", Starts: []string{"-"}}, {Name: "A", Starts: many}} {
		if bad.Check() == nil {
			t.Errorf("%+v is taken", bad)
		}
	}
}

func TestGuessTakesTheCategoryOfAnAlias(t *testing.T) {
	food, car := uuid.NewV7(), uuid.NewV7()
	known := newKnownNames([]knownRule{
		{"name", "expense", "coop mineraloel ag", "coop mineraloel ag", "expense", car},
		{"word", "both", "montreux", "montreux", "both", car}})
	known.aliases = aliasesFor(map[string][]string{"Coop": {"coop"}}, &food, "expense")
	for _, c := range []struct {
		sense, text string
		want        uuid.UUID
	}{{"expense", "PMT CARTE COOP-9999 MONTREUX", food}, {"expense", "Coop Mineraloel AG", car}, {"income", "COOP-9999 MONTREUX", car}} {
		if got := known.Guess(c.sense, c.text); got == nil || *got != c.want {
			t.Errorf("%s %q: %v", c.sense, c.text, got)
		}
	}
}

func TestReportPutsPayeesUnderTheirAlias(t *testing.T) {
	index := aliasesFor(map[string][]string{"Coop": {"coop"}}, nil, "")
	rows := map[spendingKey]ReportRow{}
	add := func(currency string, spent bool, name, amount string) {
		id := uuid.NewV7()
		m, err := money.Parse(amount, currency)
		if err != nil {
			t.Fatal(err)
		}
		rows[spendingKey{currency, spent, id}] = ReportRow{ID: &id, Name: name, Total: m, Count: 2}
	}
	add("CHF", true, "Coop Sion", "10.10")
	add("CHF", true, "Coop Pronto", "5.05")
	add("CHF", true, "Kiosk", "1.00")
	add("CHF", false, "Coop Sion", "3.00")
	add("EUR", true, "Coop Annecy", "7.00")
	nobody, _ := money.Parse("2.00", "CHF")
	rows[spendingKey{currency: "CHF", spent: true}] = ReportRow{Total: nobody, Count: 1}

	bad := map[string]bool{}
	parents, children := underAliases(rows, index, bad)
	list, out := spendingSections(parents, children, bad)
	if len(out) != 0 || len(list) != 2 {
		t.Fatalf("%+v %v", list, out)
	}
	chf := list[0]
	if chf.Spent.Total.String() != "18.15" || chf.Received.Total.String() != "3.00" || list[1].Spent.Total.String() != "7.00" {
		t.Errorf("the totals changed: %+v", list)
	}
	first := chf.Spent.Rows[0]
	if len(chf.Spent.Rows) != 3 || !first.Alias || first.Name != "Coop" || first.Total.String() != "15.15" || first.Count != 4 ||
		len(first.Children) != 2 || first.Children[0].Name != "Coop Sion" {
		t.Errorf("%+v", chf.Spent.Rows)
	}
	if one := chf.Received.Rows[0]; !one.Alias || one.Name != "Coop" || len(one.Children) != 1 {
		t.Errorf("a payee alone, to compare with a period that has more: %+v", one)
	}
}

func TestAliasesAreProposedForBrandsAlone(t *testing.T) {
	food, car := uuid.NewV7(), uuid.NewV7()
	names := []namedCategory{}
	add := func(category *uuid.UUID, list ...string) {
		for _, n := range list {
			names = append(names, namedCategory{n, category})
		}
	}
	add(&food, "COOP-2231 Montreux", "Coop Pronto Sion", "Coop Ts Bulle", "coop ts bulle")
	add(&food, "Burger Modele 1234 Sion", "Burger Modele 77 Nord", "PMT CARTE BURGER MODELE-12 GARE")
	add(&car, "Hotel du Lac", "Hotel des Alpes", "Hotel Modele")
	add(&car, "Jean Dupont", "Jean Martin", "Jean Marc Paul Modele", "Rue 1 Nord 2", "Rue 3 Sud 4", "Rue 5 Est 6")
	add(&food, "Migros Sion", "Migros Bulle")
	add(&food, "Fnac Sion 3", "Fnac Bulle 4")
	add(&car, "Fnac Nord 5")
	brand := func(key string) bool { return key == "coop" }

	got := proposeAliases(names, AliasIndex{}, nil, brand)
	var starts []string
	for _, p := range got {
		starts = append(starts, p.Start)
	}
	slices.Sort(starts)
	if !slices.Equal(starts, []string{"burger modele", "coop", "fnac"}) {
		t.Fatalf("%+v", got)
	}
	for _, p := range got {
		if p.Start == "coop" && (p.Name != "Coop" || p.Count != 3 || p.Category == nil || *p.Category != food) || p.Start == "fnac" && p.Category != nil {
			t.Errorf("%+v", p)
		}
	}
	paid := []namedCategory{{"PMT CARTE COOP PRONTO", nil}, {"PMT CARTE COOP SION", nil}, {"PayPal *Coop Bulle", nil}}
	if again := proposeAliases(paid, aliasesFor(map[string][]string{"Coop": {"coop"}}, nil, ""), nil, brand); len(again) != 0 {
		t.Errorf("an alias that is there is proposed again: %+v", again)
	}
	if left := proposeAliases(names, aliasesFor(map[string][]string{"Coop": {"coop"}}, nil, ""), []string{"fnac"}, brand); len(left) != 1 || left[0].Start != "burger modele" {
		t.Errorf("those there and those refused come back: %+v", left)
	}
}
