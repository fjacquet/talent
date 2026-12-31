package reconcile_test

import (
	"context"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/reconcile"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/store"
)

var ctx = context.Background()

func proposals(b ledgertest.Book, who store.Who) []reconcile.Proposal {
	b.T.Helper()
	list, err := b.Reconcile.Proposals(ctx, who)
	b.Must(err)
	return list
}

func accepted(p reconcile.Proposal) reconcile.Accepted {
	return reconcile.Accepted{Left: p.Left.ID, Right: p.Right[0].ID, Versions: [2]int{p.Left.Version, p.Right[0].Version}}
}

func only(b ledgertest.Book, who store.Who) reconcile.Proposal {
	b.T.Helper()
	list := proposals(b, who)
	if len(list) != 1 || len(list[0].Right) != 1 {
		b.T.Fatalf("proposals = %+v", list)
	}
	return list[0]
}

// An expense and an income become the two sides of one transfer; the balances stay, and one undo gives all back.
func TestTieAnExpenseAndAnIncome(t *testing.T) {
	b := ledgertest.New(t)
	out, in := b.Create(b.Alice, b.Spend(b.Private, "-10.00")), b.Create(b.Alice, b.Spend(b.Joint, "10.00"))
	before := [2]string{b.Balance(b.Alice, b.Private), b.Balance(b.Alice, b.Joint)}
	p := only(b, b.Alice)
	if p.Sure || p.Kind != "link" || p.Left.ID != out.ID || p.Right[0].ID != in.ID {
		t.Fatalf("proposal = %+v", p)
	}
	b.Must(b.Reconcile.Apply(ctx, b.Alice, []reconcile.Accepted{accepted(p)}))
	x, y := b.Get(b.Alice, out.ID), b.Get(b.Alice, in.ID)
	if b.Shape(x) != "transfer -10.00" || b.Shape(y) != "transfer 10.00" || x.Transfer.ID != y.Transfer.ID || x.Transfer.State != "complete" {
		t.Fatalf("tied = %+v, %+v", x, y)
	}
	if now := [2]string{b.Balance(b.Alice, b.Private), b.Balance(b.Alice, b.Joint)}; now != before {
		t.Fatalf("balances %v, were %v", now, before)
	}
	if len(proposals(b, b.Alice)) != 0 {
		t.Fatal("proposed again")
	}
	// The same answer from another device changes nothing.
	ledgertest.Code(t, b.Reconcile.Apply(ctx, b.Alice, []reconcile.Accepted{accepted(p)}), "version_conflict")
	b.MustUndo(b.Alice)
	if got := b.Get(b.Alice, out.ID); got.Transfer != nil || got.Splits[0].Category == nil || *got.Splits[0].Category != b.Food {
		t.Fatalf("after the undo = %+v", got)
	}
}

// Several sure ones are one action.
func TestTieTheSureOnesTogether(t *testing.T) {
	b := ledgertest.New(t)
	var list []reconcile.Accepted
	for _, amount := range []string{"10.00", "20.00"} {
		tr := b.Transfer(b.Alice, ledgertest.Chf(b.Private, b.Joint, amount))
		out := tr.Operations[0]
		_, err := b.Entries.UnlinkTransfer(ctx, b.Alice, out.ID, out.Version)
		b.Must(err)
	}
	for _, p := range proposals(b, b.Alice) {
		if !p.Sure {
			t.Fatalf("not sure: %+v", p)
		}
		list = append(list, accepted(p))
	}
	if len(list) != 2 {
		t.Fatalf("pairs = %+v", list)
	}
	b.Must(b.Reconcile.Apply(ctx, b.Alice, list))
	if len(proposals(b, b.Alice)) != 0 {
		t.Fatal("something left")
	}
	b.MustUndo(b.Alice)
	if n := len(proposals(b, b.Alice)); n != 2 {
		t.Fatalf("one undo left %d of 2", n)
	}
}

func TestTieWithAFee(t *testing.T) {
	b := ledgertest.New(t)
	tr := b.Transfer(b.Alice, ledgertest.Chf(b.Private, b.Joint, "500.00"))
	out, in := tr.Operations[0], tr.Operations[1]
	_, err := b.Entries.UnlinkTransfer(ctx, b.Alice, out.ID, out.Version)
	b.Must(err)
	b.Remove(b.Alice, in.ID, b.Get(b.Alice, in.ID).Version)
	b.Create(b.Alice, b.Spend(b.Joint, "495.00"))
	p := only(b, b.Alice)
	if p.Sure || p.Right[0].Fee.String() != "5.00" {
		t.Fatalf("proposal = %+v", p)
	}
	b.Must(b.Reconcile.Apply(ctx, b.Alice, []reconcile.Accepted{accepted(p)}))
	if got := b.Get(b.Alice, out.ID); got.Amount.String() != "-500.00" || len(got.Splits) != 2 || got.Splits[0].Amount.String() != "-495.00" ||
		got.Splits[1].Kind != "category" || got.Splits[1].Amount.String() != "-5.00" || got.Transfer.State != "complete" {
		t.Fatalf("departure = %+v", got)
	}
}

// Bruno reads the joint account and does not see the private one: nothing tells him that it exists.
func TestProposalsNeedBothAccounts(t *testing.T) {
	b := ledgertest.New(t)
	out, in := b.Create(b.Alice, b.Spend(b.Private, "-10.00")), b.Create(b.Alice, b.Spend(b.Joint, "10.00"))
	if list := proposals(b, b.Bruno); len(list) != 0 {
		t.Fatalf("Bruno is told %+v", list)
	}
	pair := []reconcile.Accepted{{Left: out.ID, Right: in.ID, Versions: [2]int{out.Version, in.Version}}}
	ledgertest.Code(t, b.Reconcile.Apply(ctx, b.Bruno, pair), "not_found")
	ledgertest.Code(t, b.Reconcile.Refuse(ctx, b.Bruno, out.ID, in.ID, true), "not_found")
	b.Must(b.Accounts.SetAccess(ctx, b.Alice, b.Private, b.Bruno.User, terms.LevelRead))
	if list := proposals(b, b.Bruno); len(list) != 0 {
		t.Fatalf("a reader is told %+v", list)
	}
}

func TestRefusedIsNotProposedAgain(t *testing.T) {
	b := ledgertest.New(t)
	if list := proposals(b, b.Alice); list == nil || len(list) != 0 {
		t.Fatalf("nothing to propose is an empty list: %#v", list)
	}
	b.Create(b.Alice, b.Spend(b.Private, "-10.00"))
	b.Create(b.Alice, b.Spend(b.Joint, "10.00"))
	p := only(b, b.Alice)
	b.Must(b.Reconcile.Refuse(ctx, b.Alice, p.Right[0].ID, p.Left.ID, true))
	b.Must(b.Reconcile.Refuse(ctx, b.Alice, p.Left.ID, p.Right[0].ID, true))
	if len(proposals(b, b.Alice)) != 0 {
		t.Fatal("proposed again")
	}
	b.Must(b.Reconcile.Refuse(ctx, b.Alice, p.Left.ID, p.Right[0].ID, false))
	only(b, b.Alice)
}

func TestApplyRefusesWhatDoesNotGoTogether(t *testing.T) {
	b := ledgertest.New(t)
	one := func(account uuid.UUID, a string) entries.Operation { return b.Create(b.Alice, b.Spend(account, a)) }
	out, other, in := one(b.Private, "-10.00"), one(b.Joint, "11.00"), one(b.Joint, "10.00")
	pair := func(x, y entries.Operation) reconcile.Accepted {
		return reconcile.Accepted{Left: x.ID, Right: y.ID, Versions: [2]int{x.Version, y.Version}}
	}
	ledgertest.Code(t, b.Reconcile.Apply(ctx, b.Alice, []reconcile.Accepted{pair(out, other)}), "reconcile_changed")
	ledgertest.InvalidField(t, b.Reconcile.Apply(ctx, b.Alice, []reconcile.Accepted{pair(out, in), pair(out, other)}), "pairs")
	ledgertest.InvalidField(t, b.Reconcile.Apply(ctx, b.Alice, nil), "pairs")
}
