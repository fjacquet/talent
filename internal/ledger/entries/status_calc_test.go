package entries

import (
	"errors"
	"testing"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
)

// code is the refusal that err holds, "" for none.
func code(err error) string {
	var rule *terms.ErrRule
	var clash *terms.ErrConflict
	switch {
	case errors.As(err, &rule):
		return rule.Code
	case errors.As(err, &clash):
		return clash.Code
	case err != nil:
		return err.Error()
	}
	return ""
}

func francs(t *testing.T, amount string) money.Money {
	t.Helper()
	m, err := money.Parse(amount, "CHF")
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestStepped(t *testing.T) {
	by, due, later := uuid.NewV7(), terms.Date("2026-03-01"), terms.Date("2026-05-01")
	for _, c := range []struct {
		name, action, before string
		cur                  Operation
		linked               bool
		state, refused       string
		cleared              bool
	}{
		{name: "confirm", action: "confirm", cur: Operation{State: "planned", OperatedOn: &due}, state: "posted"},
		{name: "confirm ahead", action: "confirm", cur: Operation{State: "planned", OperatedOn: &later}, refused: "date_in_future"},
		{name: "clear", action: "clear", cur: Operation{State: "posted"}, state: "posted", cleared: true},
		{name: "unclear linked", action: "unclear", cur: Operation{State: "posted", ClearedBy: &by}, linked: true, refused: "operation_linked"},
		{name: "unclear", action: "unclear", cur: Operation{State: "posted", ClearedBy: &by}, state: "posted"},
		{name: "cancel cleared", action: "cancel", cur: Operation{State: "posted", ClearedBy: &by}, refused: "invalid_state"},
		{name: "restore", action: "restore", cur: Operation{State: "cancelled", OperatedOn: &due}, before: "posted", state: "posted"},
		{name: "restore ahead", action: "restore", cur: Operation{State: "cancelled", OperatedOn: &later}, before: "posted", state: "planned"},
		{name: "restore posted", action: "restore", cur: Operation{State: "posted"}, refused: "invalid_state"},
	} {
		c.cur.Version = 3
		got, err := stepped(&c.cur, c.action, "2026-04-01", by, time.Time{}, c.linked, c.before)
		if code(err) != c.refused {
			t.Errorf("%s: %q, want %q", c.name, code(err), c.refused)
			continue
		}
		if err == nil && (got.State != c.state || got.Version != 4 || (got.ClearedBy != nil) != c.cleared) {
			t.Errorf("%s: %s version %d cleared %v", c.name, got.State, got.Version, got.ClearedBy != nil)
		}
	}
}

func TestReamountSides(t *testing.T) {
	whole := func(amount, kind string) Operation {
		return Operation{Amount: francs(t, amount), Splits: []Split{{Kind: kind, Amount: francs(t, amount)}},
			Transfer: &TransferRef{State: "complete"}}
	}
	for _, c := range []struct {
		name, kind, paid, refused string
		together                  bool
	}{
		{name: "alone", kind: "category", paid: "-12"},
		{name: "other sign", kind: "category", paid: "12", refused: "invalid_request"},
		{name: "one side of a transfer", kind: "transfer", paid: "-12", refused: "transfer_other_side"},
		{name: "both sides", kind: "transfer", paid: "-12", together: true},
	} {
		cur, other := whole("-10", c.kind), whole("10", c.kind)
		next, both, err := reamountSides(&cur, &other, cur, other, c.together, francs(t, c.paid))
		if code(err) != c.refused {
			t.Errorf("%s: %q, want %q", c.name, code(err), c.refused)
			continue
		}
		if err != nil {
			continue
		}
		wantBoth := "10"
		if c.together {
			wantBoth = "12"
		}
		a, b := francs(t, c.paid), francs(t, wantBoth)
		if !base.SameMoney(&next.Amount, &a) || !base.SameMoney(&next.Splits[0].Amount, &a) || !base.SameMoney(&both.Amount, &b) {
			t.Errorf("%s: %s and %s", c.name, next.Amount, both.Amount)
		}
		if old := francs(t, "-10"); !base.SameMoney(&cur.Splits[0].Amount, &old) {
			t.Errorf("%s: the lines of the current operation changed", c.name)
		}
	}
}
