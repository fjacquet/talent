package budgets_test

import (
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/budgets"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/terms"
)

// What a dated goal asks this month: alone on its account, the effort on the balance of the 1st less what
// came in since; with an amount set aside by hand, nothing once that amount went up in the month.
func TestAskedThisMonth(t *testing.T) {
	b := ledgertest.NewBudgetBook(t) // 15 April 2026: Joint holds 500, Savings 2000
	due := terms.Date("2026-07-31")
	whole, err := b.Budgets.SetGoal(ctx, b.Alice, uuid.Nil(), budgets.GoalInput{Name: "Trip", Account: b.Joint, Target: ledgertest.Amount("CHF", "1500.00"), Due: &due})
	b.Must(err)
	goal := func(id uuid.UUID) budgets.Goal {
		t.Helper()
		list, err := Goals(b.Book, ctx, b.Alice)
		b.Must(err)
		for _, g := range list {
			if g.ID == id {
				return g
			}
		}
		t.Fatal("no goal")
		return budgets.Goal{}
	}
	asked := func(step string, id uuid.UUID, want string) {
		t.Helper()
		got := "-"
		if m := goal(id).AskedThisMonth; m != nil {
			got = m.String()
		}
		if got != want {
			t.Fatalf("%s: asked %s, want %s", step, got, want)
		}
	}
	// (1500 - 500) / 3 monthly dates.
	asked("nothing since the 1st", whole, "333.34")
	b.Add(b.Joint, "2026-04-05", "100.00", nil)
	asked("100 came in", whole, "233.34")
	b.Add(b.Joint, "2026-04-06", "-300.00", &b.Food)
	// What the account lost is not asked on top of the effort.
	asked("the account lost", whole, "333.34")
	b.Add(b.Joint, "2026-04-07", "700.00", nil)
	asked("the effort is made", whole, "-")

	in := budgets.GoalInput{Name: "Car", Account: b.Savings, Target: ledgertest.Amount("CHF", "3000.00"), Due: &due}
	in.SetAside = entries.Set(new(ledgertest.Amount("CHF", "600.00")))
	hand, err := b.Budgets.SetGoal(ctx, b.Alice, uuid.Nil(), in)
	b.Must(err)
	asked("made with an amount", hand, "800.00")
	change := func(a string) {
		t.Helper()
		in.SetAside = entries.Set(new(ledgertest.Amount("CHF", a)))
		_, err := b.Budgets.SetGoal(ctx, b.Alice, hand, in)
		b.Must(err)
	}
	change("700.00")
	asked("raised this month", hand, "-")
	change("650.00")
	asked("taken back", hand, "783.34")

	every := 3
	in = budgets.GoalInput{Name: "Tax", Account: b.Private, Target: ledgertest.Amount("CHF", "900.00"), Due: &due, Every: entries.Set(&every)}
	provision, err := b.Budgets.SetGoal(ctx, b.Alice, uuid.Nil(), in)
	b.Must(err)
	asked("provision", provision, "300.00")
	b.Must(b.Budgets.SetAsideMonth(ctx, b.Alice, provision, goal(provision).Version))
	asked("provision done", provision, "-")

	// Due in the middle of a month, an effort made stays made once fewer months are left.
	b = ledgertest.NewBudgetBook(t)
	due = "2026-06-10"
	whole, err = b.Budgets.SetGoal(ctx, b.Alice, uuid.Nil(), budgets.GoalInput{Name: "Mid", Account: b.Joint, Target: ledgertest.Amount("CHF", "1500.00"), Due: &due})
	b.Must(err)
	b.Add(b.Joint, "2026-04-05", "500.00", nil)
	asked("the effort is made, with one month left", whole, "-")
}
