package budgets_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/budgets"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
)

// The life of a provision: it counts what is set aside, takes each gesture once, and gives it back.
func TestProvisions(t *testing.T) {
	b := ledgertest.NewBudgetBook(t) // 15 April 2026, the shared account holds 500
	every, m100 := 1, ledgertest.Amount("CHF", "100.00")
	due := terms.Date("2027-01-31")
	id, err := b.Budgets.SetGoal(ctx, b.Alice, uuid.Nil(), budgets.GoalInput{Name: "Tax", Account: b.Joint, Target: ledgertest.Amount("CHF", "1000.00"),
		Due: &due, Every: entries.Set(&every)})
	b.Must(err)
	get := func() budgets.Goal {
		t.Helper()
		book, err := b.Budgets.GoalBook(ctx, b.Alice)
		b.Must(err)
		if len(book.Goals) != 1 {
			t.Fatalf("%+v", book)
		}
		return book.Goals[0]
	}
	text := func(m *money.Money) string {
		if m == nil {
			return "-"
		}
		return m.String()
	}
	show := func() string {
		g := get()
		return fmt.Sprintf("v%d due=%s aside=%s saved=%s target=%s monthly=%s done=%t undo=%s", g.Version, *g.Due,
			text(g.SetAside), text(g.Saved), g.Target.String(), text(g.Monthly), g.SetThisMonth, g.Undo)
	}
	want := func(step, w string) {
		t.Helper()
		if got := show(); got != w {
			t.Fatalf("%s:\n got %s\nwant %s", step, got, w)
		}
	}
	refused := func(err error, code string) {
		t.Helper()
		var rule *terms.ErrRule
		var conflict *terms.ErrConflict
		if !(errors.As(err, &rule) && rule.Code == code || errors.As(err, &conflict) && conflict.Code == code) {
			t.Fatalf("got %v, want %s", err, code)
		}
	}
	// Alone on its account, yet not the whole balance. 1000 over 9 monthly dates.
	want("new", "v1 due=2027-01-31 aside=- saved=0.00 target=1000.00 monthly=111.12 done=false undo=")
	b.Must(b.Budgets.SetAsideMonth(ctx, b.Alice, id, 1))
	// What lacks is told again, and is not asked twice this month.
	want("set aside", "v2 due=2027-01-31 aside=111.12 saved=111.12 target=1000.00 monthly=98.77 done=true undo=put")
	refused(b.Budgets.SetAsideMonth(ctx, b.Alice, id, 1), "version_conflict")
	refused(b.Budgets.SetAsideMonth(ctx, b.Alice, id, 2), "already_set_aside")

	// More than was set aside: nothing is left, never less. 31 January gives the end of February.
	b.Must(b.Budgets.PayProvision(ctx, b.Alice, id, budgets.Payment{Version: 2, Amount: m100}))
	want("paid less", "v3 due=2027-02-28 aside=11.12 saved=11.12 target=1000.00 monthly=98.89 done=true undo=paid")
	refused(b.Budgets.PayProvision(ctx, b.Alice, id, budgets.Payment{Version: 2, Amount: m100}), "version_conflict")
	b.Must(b.Budgets.PayProvision(ctx, b.Alice, id, budgets.Payment{Version: 3, Amount: m100, Retarget: true}))
	want("paid more", "v4 due=2027-03-31 aside=0.00 saved=0.00 target=100.00 monthly=9.10 done=true undo=paid")
	b.Must(b.Budgets.UndoProvision(ctx, b.Alice, id, 4))
	want("undone", "v5 due=2027-02-28 aside=11.12 saved=11.12 target=1000.00 monthly=98.89 done=true undo=")
	refused(b.Budgets.UndoProvision(ctx, b.Alice, id, 5), "version_conflict")

	// The day chosen is kept through an edit of the rest, and the step of one that says none.
	feb := terms.Date("2027-02-28")
	_, err = b.Budgets.SetGoal(ctx, b.Alice, id, budgets.GoalInput{Name: "Taxes", Account: b.Joint, Target: ledgertest.Amount("CHF", "1000.00"), Due: &feb})
	b.Must(err)
	b.Must(b.Budgets.PayProvision(ctx, b.Alice, id, budgets.Payment{Version: 6, Amount: m100}))
	if g := get(); g.Every != 1 || *g.Due != "2027-03-31" {
		t.Fatalf("%+v", g)
	}
	// A change after a gesture takes its undo away.
	_, err = b.Budgets.SetGoal(ctx, b.Alice, id, budgets.GoalInput{Name: "Taxes", Account: b.Joint, Target: ledgertest.Amount("CHF", "900.00"), Due: &feb})
	b.Must(err)
	refused(b.Budgets.UndoProvision(ctx, b.Alice, id, 7), "version_conflict")

	// Several periods late: all that lacks is for now, and one payment moves one step.
	old := terms.Date("2025-12-31")
	_, err = b.Budgets.SetGoal(ctx, b.Alice, id, budgets.GoalInput{Name: "Taxes", Account: b.Joint, Target: ledgertest.Amount("CHF", "900.00"), Due: &old,
		SetAside: entries.Set[money.Money](nil)})
	b.Must(err)
	if g := get(); !g.Late || text(g.Monthly) != "900.00" {
		t.Fatalf("late: %s", show())
	}
	b.Must(b.Budgets.PayProvision(ctx, b.Alice, id, budgets.Payment{Version: 9, Amount: m100}))
	if g := get(); *g.Due != "2026-01-31" || !g.Late {
		t.Fatalf("one step: %s", show())
	}

	// Somebody else knows nothing of it.
	if err := b.Budgets.PayProvision(ctx, b.Bruno, id, budgets.Payment{Version: 10, Amount: m100}); !errors.Is(err, terms.ErrNotFound) {
		t.Fatal(err)
	}
	refused(b.Budgets.PayProvision(ctx, b.Alice, id, budgets.Payment{Version: 10, Amount: ledgertest.Amount("EUR", "1.00")}), "currency_mismatch")

	// A plain goal beside it shares the account, and has no gesture.
	plain, err := b.Budgets.SetGoal(ctx, b.Alice, uuid.Nil(), budgets.GoalInput{Name: "Trip", Account: b.Joint, Target: m100})
	b.Must(err)
	refused(b.Budgets.SetAsideMonth(ctx, b.Alice, plain, 1), "not_a_provision")
	book, err := b.Budgets.GoalBook(ctx, b.Alice)
	b.Must(err)
	if len(book.Accounts) != 1 || !book.Goals[1].Undivided && !book.Goals[0].Undivided {
		t.Fatalf("shared: %+v", book)
	}
	// The export says what a provision is.
	if got := b.Book.Exported(b.Alice); !strings.Contains(got, `"every_months":1`) && !strings.Contains(got, `"every_months": 1`) ||
		!strings.Contains(got, "2025-12-31") {
		t.Fatalf("export: %s", got)
	}
}

// What was put aside this month is known by its amount, whatever the effort is afterwards.
func TestRaisedThisMonth(t *testing.T) {
	b := ledgertest.NewBudgetBook(t) // 15 April 2026
	every, due := 1, terms.Date("2027-01-31")
	in := budgets.GoalInput{Name: "Tax", Account: b.Joint, Target: ledgertest.Amount("CHF", "1000.00"), Due: &due, Every: entries.Set(&every)}
	tax, err := b.Budgets.SetGoal(ctx, b.Alice, uuid.Nil(), in)
	b.Must(err)
	trip := budgets.GoalInput{Name: "Trip", Account: b.Joint, Target: ledgertest.Amount("CHF", "600.00"), Due: &due}
	id, err := b.Budgets.SetGoal(ctx, b.Alice, uuid.Nil(), trip)
	b.Must(err)
	want := func(step, w string) {
		t.Helper()
		book, err := b.Budgets.GoalBook(ctx, b.Alice)
		b.Must(err)
		got := map[string]string{}
		for _, g := range book.Goals {
			got[g.Name] = "-"
			if g.Raised != nil {
				got[g.Name] = g.Raised.String()
			}
		}
		if all := got["Tax"] + " " + got["Trip"]; all != w {
			t.Fatalf("%s: got %s, want %s", step, all, w)
		}
	}
	by := func(id uuid.UUID, in budgets.GoalInput, aside string) {
		t.Helper()
		m := ledgertest.Amount("CHF", aside)
		in.SetAside = entries.Set(&m)
		_, err := b.Budgets.SetGoal(ctx, b.Alice, id, in)
		b.Must(err)
	}
	want("new", "- -")
	by(id, trip, "600.00")
	want("by hand, the goal reached", "- 600.00")
	by(id, trip, "250.00")
	want("a mistake taken back", "- 250.00")
	b.Must(b.Budgets.SetAsideMonth(ctx, b.Alice, tax, 1))
	want("the month of a provision", "111.12 250.00")
	b.Must(b.Budgets.PayProvision(ctx, b.Alice, tax, budgets.Payment{Version: 2, Amount: ledgertest.Amount("CHF", "100.00")}))
	want("paid: it was put aside all the same", "111.12 250.00")
	by(tax, in, "61.12")
	want("a provision raised by hand too", "161.12 250.00")
	if got := b.Book.Exported(b.Alice); !strings.Contains(got, "161.12") {
		t.Fatalf("export: %s", got)
	}
}

// The undo of the month's effort takes back what it had put aside.
func TestUndoTakesTheRaiseBack(t *testing.T) {
	b := ledgertest.NewBudgetBook(t)
	every, due := 1, terms.Date("2027-01-31")
	id, err := b.Budgets.SetGoal(ctx, b.Alice, uuid.Nil(), budgets.GoalInput{Name: "Tax", Account: b.Joint, Target: ledgertest.Amount("CHF", "1000.00"),
		Due: &due, Every: entries.Set(&every)})
	b.Must(err)
	b.Must(b.Budgets.SetAsideMonth(ctx, b.Alice, id, 1))
	b.Must(b.Budgets.UndoProvision(ctx, b.Alice, id, 2))
	book, err := b.Budgets.GoalBook(ctx, b.Alice)
	b.Must(err)
	if g := book.Goals[0]; g.Raised != nil || g.SetAside != nil {
		t.Fatalf("%+v", g)
	}
}
