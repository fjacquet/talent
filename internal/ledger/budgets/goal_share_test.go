package budgets_test

import (
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/budgets"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
)

// Sums that no amount holds leave the division unsaid; the goals are still there.
func TestGoalsSetAsideBeyondAnAmount(t *testing.T) {
	b := ledgertest.NewBudgetBook(t)
	most := ledgertest.Amount("CHF", "900000000000000.00")
	for _, name := range []string{"One", "Two"} {
		_, err := b.Budgets.SetGoal(ctx, b.Alice, uuid.Nil(), budgets.GoalInput{Name: name, Account: b.Joint, Target: most, SetAside: entries.Set(&most)})
		b.Must(err)
	}
	got, err := b.Budgets.GoalBook(ctx, b.Alice)
	b.Must(err)
	if len(got.Goals) != 2 || len(got.Accounts) != 0 || got.Goals[0].Saved == nil {
		t.Fatalf("%+v", got)
	}
}

// Goals that share an account are divided by their owner, and by nobody else's.
func TestGoalsSharingAnAccount(t *testing.T) {
	b := ledgertest.NewBudgetBook(t)
	aside := func(a string) entries.Nullable[money.Money] { m := ledgertest.Amount("CHF", a); return entries.Set(&m) }
	set := func(who store.Who, id uuid.UUID, in budgets.GoalInput) uuid.UUID {
		t.Helper()
		out, err := b.Budgets.SetGoal(ctx, who, id, in)
		b.Must(err)
		return out
	}
	book := func() budgets.GoalBook {
		t.Helper()
		out, err := b.Budgets.GoalBook(ctx, b.Alice)
		b.Must(err)
		return out
	}
	trip := budgets.GoalInput{Name: "Trip", Account: b.Joint, Target: ledgertest.Amount("CHF", "1800.00")}
	id := set(b.Alice, uuid.Nil(), trip)
	// Another person's goal on the account is neither counted nor said.
	set(b.Bruno, uuid.Nil(), budgets.GoalInput{Name: "His", Account: b.Joint, Target: ledgertest.Amount("CHF", "50.00"), SetAside: aside("400.00")})
	if got := book(); len(got.Accounts) != 0 || got.Goals[0].Undivided || got.Goals[0].Saved.String() != "500.00" {
		t.Fatalf("alone: %+v", got)
	}
	car := budgets.GoalInput{Name: "Van", Account: b.Joint, Target: ledgertest.Amount("CHF", "900.00"), SetAside: aside("200.00")}
	other := set(b.Alice, uuid.Nil(), car)
	got := book()
	if len(got.Accounts) != 1 || got.Accounts[0].Balance.String() != "500.00" || got.Accounts[0].Left.String() != "300.00" ||
		!got.Goals[0].Undivided || got.Goals[0].Saved != nil || got.Goals[1].Saved.String() != "200.00" {
		t.Fatalf("shared: %+v", got)
	}
	of := func(goal uuid.UUID) string {
		t.Helper()
		for _, g := range book().Goals {
			if g.ID == goal && g.SetAside != nil {
				return g.SetAside.String() + " " + g.SetAside.Currency
			}
		}
		return ""
	}
	// Absent keeps.
	car.SetAside = entries.Nullable[money.Money]{}
	set(b.Alice, other, car)
	if of(other) != "200.00 CHF" {
		t.Fatalf("kept: %q", of(other))
	}
	// Null empties.
	car.SetAside = entries.Set[money.Money](nil)
	set(b.Alice, other, car)
	if of(other) != "" {
		t.Fatalf("emptied: %q", of(other))
	}
	trip.SetAside = aside("100.00")
	set(b.Alice, id, trip)
	// Another account empties it, unless an amount comes with it.
	trip.Account, trip.SetAside = b.Savings, entries.Nullable[money.Money]{}
	set(b.Alice, id, trip)
	if of(id) != "" {
		t.Fatalf("other account: %q", of(id))
	}
	for _, bad := range []struct {
		m    money.Money
		code string
	}{{ledgertest.Amount("EUR", "1.00"), "currency_mismatch"}, {ledgertest.Amount("CHF", "-1.00"), "invalid_request"}} {
		trip.SetAside = entries.Set(&bad.m)
		_, err := b.Budgets.SetGoal(ctx, b.Alice, id, trip)
		ledgertest.Code(t, err, bad.code)
	}
}

// An account that changed currency while it had no operation: what was set aside was given in the old one,
// and is never read in the new one. It is left out until given again.
func TestSetAsideIsNeverReadInAnotherCurrency(t *testing.T) {
	b := ledgertest.NewBudgetBook(t)
	m := ledgertest.Amount("CHF", "40.00")
	in := budgets.GoalInput{Name: "Trip", Account: b.Savings, Target: ledgertest.Amount("CHF", "100.00"), SetAside: entries.Set(&m)}
	id, err := b.Budgets.SetGoal(ctx, b.Alice, uuid.Nil(), in)
	b.Must(err)
	_, err = b.DB.Super.Exec(ctx, "UPDATE talent.account SET currency = 'EUR' WHERE id = $1", b.Savings)
	b.Must(err)
	in.Target, in.SetAside = ledgertest.Amount("EUR", "100.00"), entries.Nullable[money.Money]{}
	_, err = b.Budgets.SetGoal(ctx, b.Alice, id, in)
	b.Must(err)
	goals, err := Goals(b.Book, ctx, b.Alice)
	b.Must(err)
	if goals[0].SetAside != nil {
		t.Fatalf("set aside = %s %s", goals[0].SetAside, goals[0].SetAside.Currency)
	}
}
