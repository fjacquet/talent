package ledger

import (
	"errors"
	"strings"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/money"
)

func TestListQuery(t *testing.T) {
	s := &Service{SkipAccessChecks: true}
	category, budget := uuid.NewV7(), uuid.NewV7()

	f := ListFilter{From: "2026-01-01", Category: &category, Budget: &budget, State: "planned", Text: "a", OrAmount: "5"}
	q, err := s.listQuery(f)
	if err != nil || q.filter.Limit != defaultLimit || q.counted != "planned" || q.value != "m.amount" || !q.lines {
		t.Fatalf("%+v %v", q, err)
	}
	// The date, the category, the lines of the budget, the state, the amount and the text, in that order.
	if len(q.where.args) != 6 || q.splitsAt != 2 || q.where.args[q.splitsAt] != nil || !strings.Contains(q.source, "s.id = ANY($3)") {
		t.Errorf("%d arguments, splits at %d: %s", len(q.where.args), q.splitsAt, q.source)
	}

	// The first refusal is told.
	for _, c := range []struct {
		f     ListFilter
		field string
	}{
		{ListFilter{Limit: -1, Side: "x"}, "limit"},
		{ListFilter{Currency: "no", AmountGt: "-1"}, "currency"},
		{ListFilter{AmountGt: "-1", Side: "x"}, "amount_gt"},
		{ListFilter{Side: "x", State: "x"}, "side"},
		{ListFilter{State: "x", Only: "x"}, "state"},
		{ListFilter{Only: "x", OrAmount: "1"}, "only"},
		{ListFilter{OrAmount: "1", Cursor: "x"}, "or_amount"},
		{ListFilter{Cursor: "x"}, "cursor"},
	} {
		_, err := s.listQuery(c.f)
		rule, ok := err.(*ErrRule)
		if !ok || rule.Field != c.field {
			t.Errorf("%+v: %v, want %s", c.f, err, c.field)
		}
	}
}

func TestCursorAfter(t *testing.T) {
	booked := Date("2026-03-01")
	o := Operation{ID: uuid.NewV7(), BookedOn: &booked}
	day, id, err := parseCursor(cursorAfter(o))
	if err != nil || day != "2026-03-01" || id != o.ID {
		t.Errorf("%s %s %v", day, id, err)
	}
}

func TestFlowOf(t *testing.T) {
	flow, err := flowOf("CHF", "12", "3")
	spent := francs(t, "12")
	if err != nil || !sameMoney(&flow.Spent, &spent) {
		t.Errorf("%+v %v", flow, err)
	}
	if _, err := flowOf("EUR", "1"+strings.Repeat("0", 40), "0"); !errors.Is(err, money.ErrAmount) {
		t.Errorf("more than an amount holds: %v", err)
	}
}
