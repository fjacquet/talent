package ledger_test

import (
	"errors"
	"slices"
	"testing"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/store"
)

func TestAliasIsTheFamilysAndItsPayeesAreThoseInSight(t *testing.T) {
	b := ledgertest.New(t)
	b.Paid(b.Alice, b.Joint, "-10.00", "Modele Sion")
	b.Paid(b.Alice, b.Joint, "-20.00", "Modele Bulle")
	b.Paid(b.Alice, b.Private, "-40.00", "Modele Secret")
	id, err := b.CreateAlias(ctx, b.Alice, ledger.AliasInput{Name: "Modele", Starts: []string{"modele"}, Category: &b.Food})
	b.Must(err)

	for _, c := range []struct {
		who   store.Who
		total string
		count int
	}{{b.Alice, "70.00", 3}, {b.Bruno, "30.00", 2}} {
		r, err := b.Spending(ctx, c.who, ledger.SpendingQuery{By: "payee"})
		b.Must(err)
		row := r.Currencies[0].Spent.Rows[0]
		if !row.Alias || *row.ID != id || row.Total.String() != c.total || len(row.Children) != c.count {
			t.Errorf("%+v", row)
		}
		page, err := b.ListOperations(ctx, c.who, ledger.ListFilter{Alias: &id, From: "2000-01-01"})
		b.Must(err)
		if page.Count != c.count {
			t.Errorf("%d operations, want %d", page.Count, c.count)
		}
	}
	g, err := b.GuessCategory(ctx, b.Bruno, "MODELE 9 AIGLE")
	b.Must(err)
	if g.Expense == nil || *g.Expense != b.Food {
		t.Error("the category of the alias is not proposed")
	}
	if list, _, err := b.Aliases(ctx, b.David); err == nil && len(list) != 0 {
		t.Error("another family reads it")
	}

	var rule *ledger.ErrRule
	if _, err := b.CreateAlias(ctx, b.Bruno, ledger.AliasInput{Name: "Again", Starts: []string{"MODELE"}}); !errors.As(err, &rule) || rule.Code != "alias_start_taken" {
		t.Errorf("one start in two aliases: %v", err)
	}
	b.Must(b.UpdateAlias(ctx, b.Bruno, id, ledger.AliasInput{Name: "Other", Starts: []string{"modele", "autre"}, Category: &b.Food}))
	// The category goes on to the one that replaces it.
	b.Must(b.DeleteCategory(ctx, b.Alice, b.Food, &b.Fees))
	list, _, err := b.Aliases(ctx, b.Alice)
	b.Must(err)
	if len(list) != 1 || list[0].Name != "Other" || !slices.Equal(list[0].Starts, []string{"modele", "autre"}) || list[0].Category == nil || *list[0].Category != b.Fees {
		t.Errorf("%+v", list)
	}
	into, err := b.CreateCategory(ctx, b.Alice, ledger.CategoryInput{Name: "Into", Sense: "expense"})
	b.Must(err)
	b.Must(b.MergeCategory(ctx, b.Alice, b.Fees, into.ID))
	list, _, err = b.Aliases(ctx, b.Alice)
	b.Must(err)
	if len(list) != 1 || list[0].Category == nil || *list[0].Category != into.ID {
		t.Errorf("after the merge of its category: %+v", list)
	}
	b.Must(b.DeleteAlias(ctx, b.Bruno, id))
	if err := b.DeleteAlias(ctx, b.Bruno, id); !errors.Is(err, ledger.ErrNotFound) {
		t.Error(err)
	}
}

// What is proposed comes from the payees in sight, and a refusal is of the person alone.
func TestAliasProposalsAreOfOnePerson(t *testing.T) {
	b := ledgertest.New(t)
	for _, name := range []string{"Modele 1 Nord", "Modele 2 Sud", "Modele 3 Gare"} {
		b.Paid(b.Alice, b.Private, "-1.00", name)
	}
	proposed := func(who store.Who) int {
		_, list, err := b.Aliases(ctx, who)
		b.Must(err)
		return len(list)
	}
	if proposed(b.Alice) != 1 || proposed(b.Bruno) != 0 {
		t.Fatal(proposed(b.Alice), proposed(b.Bruno))
	}
	b.Must(b.RefuseAlias(ctx, b.Alice, "modele"))
	if proposed(b.Alice) != 0 {
		t.Error("it is proposed again")
	}
	var n int
	b.Must(b.DB.Super.QueryRow(ctx, "SELECT count(*) FROM talent.payee_alias_refused WHERE owner_id = $1", b.Alice.User).Scan(&n))
	if n != 1 {
		t.Error(n)
	}
}
