package ledger_test

import (
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
)

// CPT-4: a personal floor, said to be crossed now or by what is written ahead.
func TestMinimumBalance(t *testing.T) {
	b, _ := clocked(t, "2027-01-01")
	below := func(who int) string {
		t.Helper()
		a := find(t, b.accounts(b.Alice), b.Joint)
		if who == 1 {
			a = find(t, b.accounts(b.Bruno), b.Joint)
		}
		return a.Below
	}
	floor := amount("CHF", "350.00")
	b.must(b.SetMinimum(ctx, b.Alice, b.Joint, &floor))
	if below(0) != "" {
		t.Fatal("below at 500")
	}
	b.series(b.Alice, b.rent(b.Joint, "2027-01-01"))
	if got := below(0); got != "ahead" {
		t.Fatalf("below = %q", got)
	}
	if a := find(t, b.accounts(b.Bruno), b.Joint); a.Minimum != nil || a.Below != "" {
		t.Fatalf("personal: %+v", a)
	}
	// Arranging the accounts keeps it.
	b.must(b.SetView(ctx, b.Alice, []ledger.View{{Account: b.Joint, Position: 3}}))
	b.must(b.SetView(ctx, b.Alice, nil))
	if a := find(t, b.accounts(b.Alice), b.Joint); a.Minimum.String() != "350.00" || a.Position != 0 {
		t.Fatalf("after arranging: %+v", a)
	}
	floor = amount("CHF", "600.00")
	b.must(b.SetMinimum(ctx, b.Alice, b.Joint, &floor))
	if got := below(0); got != "now" {
		t.Fatalf("below = %q", got)
	}
	b.must(b.SetMinimum(ctx, b.Alice, b.Joint, nil))
	if below(0) != "" {
		t.Fatal("still there")
	}
	other := amount("EUR", "1.00")
	code(t, b.SetMinimum(ctx, b.Alice, b.Joint, &other), "currency_mismatch")
	code(t, b.SetMinimum(ctx, b.Alice, uuid.NewV7(), &floor), "not_found")
}
