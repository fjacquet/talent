package reconcile_test

import (
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/money"
)

// Payments become transfers to an account, and an income one from it; the account that paid keeps its balance, and
// one undo gives all back.
func TestMove(t *testing.T) {
	b := ledgertest.New(t)
	spent, again, got := b.Create(b.Alice, b.Spend(b.Private, "-100.00")), b.Create(b.Alice, b.Spend(b.Private, "-100.00")), b.Create(b.Alice, b.Spend(b.Private, "30.00"))
	paid, saved, held := b.Balance(b.Alice, b.Private), b.Balance(b.Alice, b.Joint), b.OperationCount(b.Alice, b.Joint)
	b.Must(b.Reconcile.Move(ctx, b.Alice, []uuid.UUID{spent.ID, again.ID, got.ID, got.ID}, b.Joint))
	for _, was := range []entries.Operation{spent, again, got} {
		now := b.Get(b.Alice, was.ID)
		if now.Transfer == nil || now.Transfer.State != "complete" || now.Payee != was.Payee || now.Version != was.Version+1 {
			t.Fatalf("moved = %+v", now)
		}
	}
	first := money.Money{}
	for _, o := range b.OperationsOf(b.Alice, b.Joint) {
		if o.Transfer != nil && o.Transfer.ID == b.Get(b.Alice, spent.ID).Transfer.ID {
			first = o.Amount
			if o.ClearedAt != nil || o.State != "posted" || o.OperatedOn == nil || *o.OperatedOn != *spent.OperatedOn {
				t.Fatalf("the other side = %+v", o)
			}
		}
	}
	if first.String() != "100.00" || b.Balance(b.Alice, b.Private) != paid || b.Balance(b.Alice, b.Joint) == saved || b.OperationCount(b.Alice, b.Joint) != held+3 {
		t.Fatalf("other side %s, balances %s and %s", first, b.Balance(b.Alice, b.Private), b.Balance(b.Alice, b.Joint))
	}
	b.MustUndo(b.Alice)
	if o := b.Get(b.Alice, spent.ID); o.Transfer != nil || *o.Splits[0].Category != b.Food || b.Balance(b.Alice, b.Joint) != saved || b.OperationCount(b.Alice, b.Joint) != held {
		t.Fatalf("after the undo = %+v", o)
	}
}

// One that cannot be moved refuses the whole.
func TestMoveRefuses(t *testing.T) {
	b := ledgertest.New(t)
	good := b.Create(b.Alice, b.Spend(b.Private, "-10.00"))
	several := b.Spend(b.Private, "-10.00")
	several.Splits = []entries.SplitInput{{Category: &b.Food, Amount: ledgertest.Amount("CHF", "-4.00")}, {Amount: ledgertest.Amount("CHF", "-6.00")}}
	parts := b.Create(b.Alice, several)
	booked := b.Spend(b.Private, "-10.00")
	booked.BookedOn = ledgertest.Date("2026-02-01")
	early := b.Create(b.Alice, booked)
	account := func(currency, on string) uuid.UUID {
		a, err := b.Accounts.CreateAccount(ctx, b.Alice, accounts.AccountInput{Name: currency + on, Type: "savings", Currency: currency,
			OpeningBalance: ledgertest.Amount(currency, "0"), OpeningDate: on})
		b.Must(err)
		return a.ID
	}
	refuse := func(name, code string, account uuid.UUID, ids ...uuid.UUID) {
		t.Helper()
		t.Run(name, func(t *testing.T) {
			ledgertest.Code(t, b.Reconcile.Move(ctx, b.Alice, append(ids, good.ID), account), code)
		})
	}
	refuse("several lines", "transfer_invalid", b.Joint, parts.ID)
	refuse("its own account", "transfer_invalid", b.Private)
	refuse("unknown", "not_found", b.Joint, uuid.NewV7())
	refuse("no such account", "not_found", uuid.NewV7())
	refuse("another currency", "currency_mismatch", account("EUR", "2026-01-01"))
	refuse("before the account begins", "before_opening", account("CHF", "2026-02-15"), early.ID)
	// Bruno does not see the private account of Alice.
	ledgertest.Code(t, b.Reconcile.Move(ctx, b.Bruno, []uuid.UUID{good.ID}, b.Joint), "not_found")
	if o := b.Get(b.Alice, good.ID); o.Transfer != nil || o.Version != good.Version {
		t.Fatalf("changed all the same: %+v", o)
	}
}
