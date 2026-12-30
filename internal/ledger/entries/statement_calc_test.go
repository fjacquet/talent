package entries

import (
	"slices"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/internal/base"
)

func TestTickedItemsAndClosable(t *testing.T) {
	a, b := uuid.NewV7(), uuid.NewV7()
	list, sum, gap, err := tickedItems(francs(t, "100"), francs(t, "70"), []uuid.UUID{a, b},
		map[uuid.UUID]StatementItem{a: {Ticked: true}, b: {}},
		[]Operation{{ID: b, Amount: francs(t, "-5")}, {ID: a, Amount: francs(t, "-30")}}, nil)
	v := StatementView{Lines: list, Ticked: sum, Gap: gap}
	ticked := francs(t, "-30")
	if err != nil || len(v.Lines) != 2 || v.Lines[0].Operation.ID != a || !base.SameMoney(&v.Ticked, &ticked) || !v.Gap.Amount.IsZero() {
		t.Fatalf("%+v %v", v, err)
	}
	if ids, err := v.closable(); err != nil || !slices.Equal(ids, []uuid.UUID{a}) {
		t.Errorf("%v %v", ids, err)
	}
	v.Gap = francs(t, "1")
	if _, err := v.closable(); code(err) != "statement_gap" {
		t.Errorf("with a gap: %v", err)
	}
	v.Unlinked = []UnlinkedLine{{}}
	if _, err := v.closable(); code(err) != "statement_lines" {
		t.Errorf("with a line of the bank: %v", err)
	}
	v.Lines[0].Partial = true
	if _, err := v.closable(); code(err) != "statement_partial" {
		t.Errorf("with a part link: %v", err)
	}
}
