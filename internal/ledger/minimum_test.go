package ledger_test

import (
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
)

// CPT-4: a personal floor, said to be crossed now or by what is written ahead.
func TestMinimumBalance(t *testing.T) {
	b, _ := ledgertest.Clocked(t, "2027-01-01")
	below := func(who int) string {
		t.Helper()
		a := ledgertest.Find(t, b.Accounts(b.Alice), b.Joint)
		if who == 1 {
			a = ledgertest.Find(t, b.Accounts(b.Bruno), b.Joint)
		}
		return a.Below
	}
	floor := ledgertest.Amount("CHF", "350.00")
	b.Must(b.SetMinimum(ctx, b.Alice, b.Joint, &floor))
	if below(0) != "" {
		t.Fatal("below at 500")
	}
	b.Series(b.Alice, b.Rent(b.Joint, "2027-01-01"))
	if got := below(0); got != "ahead" {
		t.Fatalf("below = %q", got)
	}
	if a := ledgertest.Find(t, b.Accounts(b.Bruno), b.Joint); a.Minimum != nil || a.Below != "" {
		t.Fatalf("personal: %+v", a)
	}
	// Arranging the accounts keeps it.
	b.Must(b.SetView(ctx, b.Alice, []ledger.View{{Account: b.Joint, Position: 3}}))
	b.Must(b.SetView(ctx, b.Alice, nil))
	if a := ledgertest.Find(t, b.Accounts(b.Alice), b.Joint); a.Minimum.String() != "350.00" || a.Position != 0 {
		t.Fatalf("after arranging: %+v", a)
	}
	floor = ledgertest.Amount("CHF", "600.00")
	b.Must(b.SetMinimum(ctx, b.Alice, b.Joint, &floor))
	if got := below(0); got != "now" {
		t.Fatalf("below = %q", got)
	}
	b.Must(b.SetMinimum(ctx, b.Alice, b.Joint, nil))
	if below(0) != "" {
		t.Fatal("still there")
	}
	other := ledgertest.Amount("EUR", "1.00")
	ledgertest.Code(t, b.SetMinimum(ctx, b.Alice, b.Joint, &other), "currency_mismatch")
	ledgertest.Code(t, b.SetMinimum(ctx, b.Alice, uuid.NewV7(), &floor), "not_found")
}
