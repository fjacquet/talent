package ledger_test

import (
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
)

// What a dated goal asks this month: alone on its account, the effort on the balance of the 1st less what
// came in since; with an amount set aside by hand, nothing once that amount went up in the month.
func TestAskedThisMonth(t *testing.T) {
	b := newBudgetBook(t) // 15 April 2026: Joint holds 500, Savings 2000
	due := ledger.Date("2026-07-31")
	whole, err := b.SetGoal(ctx, b.Alice, uuid.Nil(), ledger.GoalInput{Name: "Trip", Account: b.Joint, Target: amount("CHF", "1500.00"), Due: &due})
	b.must(err)
	goal := func(id uuid.UUID) ledger.Goal {
		t.Helper()
		list, err := b.Goals(ctx, b.Alice)
		b.must(err)
		for _, g := range list {
			if g.ID == id {
				return g
			}
		}
		t.Fatal("no goal")
		return ledger.Goal{}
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
	b.add(b.Joint, "2026-04-05", "100.00", nil)
	asked("100 came in", whole, "233.34")
	b.add(b.Joint, "2026-04-06", "-300.00", &b.Food)
	// What the account lost is not asked on top of the effort.
	asked("the account lost", whole, "333.34")
	b.add(b.Joint, "2026-04-07", "700.00", nil)
	asked("the effort is made", whole, "-")

	in := ledger.GoalInput{Name: "Car", Account: b.Savings, Target: amount("CHF", "3000.00"), Due: &due}
	in.SetAside = ledger.Set(new(amount("CHF", "600.00")))
	hand, err := b.SetGoal(ctx, b.Alice, uuid.Nil(), in)
	b.must(err)
	asked("made with an amount", hand, "800.00")
	change := func(a string) {
		t.Helper()
		in.SetAside = ledger.Set(new(amount("CHF", a)))
		_, err := b.SetGoal(ctx, b.Alice, hand, in)
		b.must(err)
	}
	change("700.00")
	asked("raised this month", hand, "-")
	change("650.00")
	asked("taken back", hand, "783.34")

	every := 3
	in = ledger.GoalInput{Name: "Tax", Account: b.Private, Target: amount("CHF", "900.00"), Due: &due, Every: ledger.Set(&every)}
	provision, err := b.SetGoal(ctx, b.Alice, uuid.Nil(), in)
	b.must(err)
	asked("provision", provision, "300.00")
	b.must(b.SetAsideMonth(ctx, b.Alice, provision, goal(provision).Version))
	asked("provision done", provision, "-")

	// Due in the middle of a month, an effort made stays made once fewer months are left.
	b = newBudgetBook(t)
	due = "2026-06-10"
	whole, err = b.SetGoal(ctx, b.Alice, uuid.Nil(), ledger.GoalInput{Name: "Mid", Account: b.Joint, Target: amount("CHF", "1500.00"), Due: &due})
	b.must(err)
	b.add(b.Joint, "2026-04-05", "500.00", nil)
	asked("the effort is made, with one month left", whole, "-")
}
