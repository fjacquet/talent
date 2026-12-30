package ledger

import (
	"slices"
	"testing"
	"uuid"
)

func TestFilable(t *testing.T) {
	open, other, shut := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	editable := map[uuid.UUID]editableAccount{open: {}, other: {}, shut: {closed: true}}
	if got := filable(editable, &open); !slices.Equal(got, []uuid.UUID{open}) {
		t.Errorf("the one of the rule: %v", got)
	}
	if got := filable(editable, nil); len(got) != 2 || slices.Contains(got, shut) {
		t.Errorf("every open one: %v", got)
	}
	if got := filable(editable, &shut); got != nil {
		t.Errorf("a closed one: %v", got)
	}
}

func TestRefile(t *testing.T) {
	food, pay := uuid.NewV7(), uuid.NewV7()
	was := RuleChange{Before: Filing{Payee: "Shop", Category: &food}}
	for _, c := range []struct {
		name     string
		rule     ImportRule
		payee    string
		category Category
		refund   bool
		changes  bool
	}{
		{name: "as it is, the payee by case alone", rule: ImportRule{Sense: "expense", Category: &food}, payee: "SHOP", category: Category{Sense: "expense"}},
		{name: "another payee", payee: "Market", changes: true},
		{name: "another category", rule: ImportRule{Sense: "expense", Category: &pay}, category: Category{Sense: "expense"}, changes: true},
		{name: "left out of budgets", rule: ImportRule{Excluded: true}, changes: true},
		{name: "a refund not yet marked", rule: ImportRule{Sense: "income", Category: &food}, category: Category{Sense: "expense"}, changes: true},
		{name: "a refund marked", rule: ImportRule{Sense: "income", Category: &food}, category: Category{Sense: "expense"}, refund: true},
	} {
		got, changes := c.rule.refile(was, c.payee, c.category, c.refund)
		if changes != c.changes || got.Before != was.Before {
			t.Errorf("%s: %v %+v", c.name, changes, got.After)
		}
		if !c.changes && got.After.Payee != "Shop" {
			t.Errorf("%s: payee %q", c.name, got.After.Payee)
		}
	}
}
