package budgets_test

import (
	"context"
	"slices"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/budgets"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/reports"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/store"
)

var ctx = context.Background()

// spentBy gives, per line, what it counts in the period of the day; "outside" for the rest.
func spentBy(b ledgertest.BudgetBook, day string) map[string]string {
	b.T.Helper()
	list := b.Seen(b.Alice, day)
	if len(list) != 1 {
		b.T.Fatalf("budgets = %+v", list)
	}
	names := map[uuid.UUID]string{b.Food: "food", b.Veg: "veg", b.Salary: "salary"}
	out := map[string]string{"outside": list[0].Outside.String()}
	for _, l := range list[0].Lines {
		name := "others"
		if l.Category != nil {
			name = names[*l.Category]
		}
		out[name] = l.Spent.String()
	}
	return out
}

func expect(t *testing.T, got, want map[string]string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %s, want %s (all: %v)", k, got[k], v, got)
		}
	}
}

// Test 4 of lot 2: each category line once, the line of its category first, then of the parent, then
// the others; refunds reduce; transfers, adjustments, planned and excluded lines are not spent.
func TestBudgetCountsEachLineOnce(t *testing.T) {
	b := ledgertest.NewBudgetBook(t)
	b.Book = b.At("2026-06-15T10:00:00Z")
	b.Add(b.Joint, "2026-04-01", "-60.00", &b.Food)
	b.Add(b.Joint, "2026-04-02", "-40.00", &b.Veg)
	b.Add(b.Joint, "2026-04-03", "10.00", &b.Veg) // refund
	b.Add(b.Joint, "2026-04-04", "-7.00", nil)
	b.Add(b.Joint, "2026-04-05", "-25.00", &b.Fees)
	b.Add(b.Joint, "2026-04-06", "-500.00", &b.Food, func(l *entries.SplitInput) { l.Excluded = true })
	b.Add(b.Joint, "2026-04-07", "-5.00", nil, func(l *entries.SplitInput) { l.Kind = "adjustment" })
	b.Add(b.Joint, "2150-04-01", "-900.00", &b.Food)   // planned
	b.Add(b.Private, "2026-04-08", "-300.00", &b.Food) // not of the budget
	b.Transfer(b.Alice, ledgertest.Chf(b.Joint, b.Savings, "50.00"))
	b.Add(b.Joint, "2026-03-31", "-3.00", &b.Food)
	b.Add(b.Joint, "2026-03-30", "-11.00", &b.Food, func(l *entries.SplitInput) { l.BudgetShift = 1 })
	b.Add(b.Joint, "2026-05-01", "-13.00", &b.Food, func(l *entries.SplitInput) { l.BudgetShift = -1 })
	b.Add(b.Joint, "2026-04-30", "-17.00", &b.Food, func(l *entries.SplitInput) { l.BudgetShift = 1 })

	id := b.Budget(b.Alice, []budgets.LineInput{ledgertest.Envelope(&b.Food, "spent", "400.00")}, b.Joint)
	// 60 + 40 - 10 + 11 shifted in + 13 shifted in; 7 and 25 have no line.
	expect(t, spentBy(b, "2026-04-15"), map[string]string{"food": "114.00", "outside": "32.00"})
	b.Must(b.Budgets.AddBudgetLine(ctx, b.Alice, id, ledgertest.Envelope(&b.Veg, "spent", "50.00")))
	b.Must(b.Budgets.AddBudgetLine(ctx, b.Alice, id, ledgertest.Envelope(nil, "spent", "100.00")))
	expect(t, spentBy(b, "2026-04-15"), map[string]string{"food": "84.00", "veg": "30.00", "others": "32.00", "outside": "0.00"})
	expect(t, spentBy(b, "2026-03-15"), map[string]string{"food": "3.00", "veg": "0.00", "others": "0.00", "outside": "0.00"})
	expect(t, spentBy(b, "2026-05-15"), map[string]string{"food": "17.00", "veg": "0.00", "others": "0.00", "outside": "0.00"})
	ledgertest.Code(t, b.Budgets.AddBudgetLine(ctx, b.Alice, id, ledgertest.Envelope(&b.Veg, "spent", "1.00")), "budget_line_taken")
	// A line for a sense that the category cannot have would never count.
	ledgertest.Code(t, b.Budgets.AddBudgetLine(ctx, b.Alice, id, ledgertest.Envelope(&b.Salary, "spent", "1.00")), "invalid_request")
}

// Carried over without end, the rest and the excess; an amount changed for one period, from one on, or
// for all, the past staying as it was.
func TestBudgetCarryAndAmounts(t *testing.T) {
	b := ledgertest.NewBudgetBook(t)
	b.Add(b.Joint, "2026-01-10", "-70.00", &b.Food)
	b.Add(b.Joint, "2026-02-10", "-150.00", &b.Food)
	b.Add(b.Joint, "2026-04-10", "-20.00", &b.Food)
	line := ledgertest.Envelope(&b.Food, "spent", "100.00")
	line.Carry = true
	id := b.Budget(b.Alice, []budgets.LineInput{line}, b.Joint)
	figures := func(day string) string {
		l := b.Seen(b.Alice, day)[0].Lines[0]
		return l.Amount.String() + " " + l.Carried.String() + " " + l.Spent.String() + " " + l.Left.String()
	}
	check := func(day, want string) {
		t.Helper()
		if got := figures(day); got != want {
			t.Errorf("%s: %s, want %s", day, got, want)
		}
	}
	check("2026-01-15", "100.00 0.00 70.00 30.00")
	check("2026-02-15", "100.00 30.00 150.00 -20.00")
	check("2026-03-15", "100.00 -20.00 0.00 80.00")
	check("2026-04-15", "100.00 80.00 20.00 160.00")

	lineID := b.Seen(b.Alice, "")[0].Lines[0].ID
	change := func(a, scope, day string) {
		t.Helper()
		m := ledgertest.Amount("CHF", a)
		_, err := b.Budgets.UpdateBudgetLine(ctx, b.Alice, id, lineID, budgets.LinePatch{Amount: &m, Scope: scope, Date: terms.Date(day)})
		b.Must(err)
	}
	change("200.00", "", "2026-03-20") // from now on
	check("2026-02-15", "100.00 30.00 150.00 -20.00")
	check("2026-04-15", "200.00 180.00 20.00 360.00")
	change("0.00", "period", "2026-04-01")
	check("2026-04-15", "0.00 180.00 20.00 160.00")
	check("2026-05-15", "200.00 160.00 0.00 360.00")
	change("80.00", "all", "2026-04-01")
	check("2026-01-15", "80.00 0.00 70.00 10.00")
	check("2026-05-15", "80.00 80.00 0.00 160.00")
}

// Test 5 of lot 2: a budget is shared with who reads all its accounts, and losing one of these rights
// takes it away at once.
func TestBudgetSharing(t *testing.T) {
	b := ledgertest.NewBudgetBook(t)
	id := b.Budget(b.Alice, []budgets.LineInput{ledgertest.Envelope(&b.Food, "spent", "400.00")}, b.Joint, b.Savings)
	b.Add(b.Joint, "2026-04-01", "-60.00", &b.Food)
	b.Must(b.Budgets.ShareBudget(ctx, b.Alice, id, []uuid.UUID{b.Bruno.User, b.Chloe.User}))
	// Bruno reads the joint account and not the savings.
	if got := b.Seen(b.Bruno, ""); len(got) != 0 {
		t.Fatalf("Bruno sees %+v", got)
	}
	has := func() map[uuid.UUID]bool {
		out := map[uuid.UUID]bool{}
		for _, s := range b.Seen(b.Alice, "")[0].Shares {
			out[s.User] = *s.Has
		}
		return out
	}
	if h := has(); h[b.Bruno.User] || h[b.Chloe.User] {
		t.Fatalf("has = %v", h)
	}
	b.Must(b.Accounts.SetAccess(ctx, b.Alice, b.Savings, b.Bruno.User, terms.LevelRead))
	got := b.Seen(b.Bruno, "")
	if len(got) != 1 || got[0].Mine || got[0].Shares != nil || got[0].Lines[0].Spent.String() != "60.00" {
		t.Fatalf("Bruno sees %+v", got)
	}
	if !has()[b.Bruno.User] {
		t.Error("the owner does not see that Bruno has it")
	}
	// Who sees it does not change it.
	ledgertest.Code(t, b.Budgets.DeleteBudget(ctx, b.Bruno, id), "forbidden")
	ledgertest.Code(t, b.Budgets.AddBudgetLine(ctx, b.Bruno, id, ledgertest.Envelope(nil, "spent", "1.00")), "forbidden")
	ledgertest.Code(t, b.Budgets.DeleteBudget(ctx, b.Chloe, id), "not_found")

	b.Must(b.Accounts.SetAccess(ctx, b.Alice, b.Savings, b.Bruno.User, terms.LevelBalance))
	if got := b.Seen(b.Bruno, ""); len(got) != 0 {
		t.Fatalf("after the right is gone, Bruno sees %+v", got)
	}
	ledgertest.Code(t, b.Budgets.DeleteBudget(ctx, b.Bruno, id), "not_found")
}

// Merged or deleted, a category takes its lines of budgets along, those of others included, and the
// undo of a merge brings them back.
func TestBudgetFollowsCategories(t *testing.T) {
	b := ledgertest.NewBudgetBook(t)
	b.Add(b.Joint, "2026-04-01", "-60.00", &b.Food)
	b.Add(b.Joint, "2026-04-02", "-25.00", &b.Fees)
	id := b.Budget(b.Alice, []budgets.LineInput{ledgertest.Envelope(&b.Food, "spent", "400.00"), ledgertest.Envelope(&b.Fees, "spent", "30.00")}, b.Joint)
	_ = id
	amounts := func() map[string]string {
		out := map[string]string{}
		for _, l := range b.Seen(b.Alice, "")[0].Lines {
			name := "others"
			if l.Category != nil {
				name = map[uuid.UUID]string{b.Food: "food", b.Fees: "fees"}[*l.Category]
			}
			out[name] = l.Amount.String() + " " + l.Spent.String()
		}
		return out
	}
	b.Must(b.MergeCategory(ctx, b.Bruno, b.Fees, b.Food))
	expect(t, amounts(), map[string]string{"food": "430.00 85.00"})
	preview, err := b.NextUndo(ctx, b.Bruno)
	b.Must(err)
	_, err = b.Undo(ctx, b.Bruno, preview.ActionRef)
	b.Must(err)
	expect(t, amounts(), map[string]string{"food": "400.00 60.00", "fees": "30.00 25.00"})

	other, err := b.Names.CreateCategory(ctx, b.Alice, names.CategoryInput{Name: "Bank", Sense: "expense"})
	b.Must(err)
	b.Must(b.Names.DeleteCategory(ctx, b.Bruno, b.Fees, &other.ID))
	got := b.Seen(b.Alice, "")[0]
	if len(got.Lines) != 2 || got.Lines[0].Spent.String() == got.Lines[1].Spent.String() {
		t.Fatalf("after a replacement: %+v", got.Lines)
	}
	b.Must(b.Names.DeleteCategory(ctx, b.Bruno, other.ID, nil))
	got = b.Seen(b.Alice, "")[0]
	if len(got.Lines) != 1 || got.Outside.String() != "25.00" {
		t.Fatalf("after a deletion: %+v, outside %s", got.Lines, got.Outside)
	}
}

// The averages of the whole months before this one, from three months of data.
func TestBudgetProposal(t *testing.T) {
	b := ledgertest.NewBudgetBook(t)
	propose := func() budgets.BudgetProposal {
		out, err := b.Budgets.ProposeBudget(ctx, b.Alice, "CHF", []uuid.UUID{b.Joint})
		b.Must(err)
		return out
	}
	b.Add(b.Joint, "2026-02-01", "-100.00", &b.Food)
	b.Add(b.Joint, "2026-03-05", "-50.00", &b.Veg)
	if p := propose(); p.Months != 2 || len(p.Lines) != 0 {
		t.Fatalf("two months: %+v", p)
	}
	b.Add(b.Joint, "2026-01-01", "-50.01", &b.Food)
	b.Add(b.Joint, "2026-04-05", "-9999.00", &b.Food) // the month under way
	p := propose()
	if p.Months != 3 || len(p.Lines) != 1 || *p.Lines[0].Category != b.Food || p.Lines[0].Amount.String() != "66.67" {
		t.Fatalf("three months: %+v", p)
	}
	_, err := b.Budgets.ProposeBudget(ctx, b.Chloe, "CHF", []uuid.UUID{b.Private})
	ledgertest.Code(t, err, "not_found")
}

func Goals(b ledgertest.Book, ctx context.Context, who store.Who) ([]budgets.Goal, error) {
	out, err := b.Budgets.GoalBook(ctx, who)
	return out.Goals, err
}

func TestGoals(t *testing.T) {
	b := ledgertest.NewBudgetBook(t)
	b.Add(b.Joint, "2026-03-10", "300.00", &b.Salary)
	in := budgets.GoalInput{Name: "Trip", Account: b.Joint, Target: ledgertest.Amount("CHF", "1800.00"), Due: ledgertest.Date("2026-07-31")}
	id, err := b.Budgets.SetGoal(ctx, b.Alice, uuid.Nil(), in)
	b.Must(err)
	goals := func(who store.Who) []budgets.Goal {
		out, err := Goals(b.Book, ctx, who)
		b.Must(err)
		return out
	}
	// 800 saved, 1000 to go in three months, rounded up.
	g := goals(b.Alice)[0]
	if g.Saved.String() != "800.00" || g.Monthly.String() != "333.34" || g.Reached || g.Arrival != nil {
		t.Fatalf("goal = %+v", g)
	}
	in.Due = nil
	_, err = b.Budgets.SetGoal(ctx, b.Alice, id, in)
	b.Must(err)
	// 300 gained in three months: ten months for the 1000 that are left.
	if g := goals(b.Alice)[0]; g.Monthly != nil || g.Arrival == nil || *g.Arrival != "2027-02-15" {
		t.Fatalf("without a date: %+v %v", g, g.Arrival)
	}
	if got := goals(b.Bruno); len(got) != 0 {
		t.Fatalf("Bruno sees %+v", got)
	}
	ledgertest.Code(t, b.Budgets.DeleteGoal(ctx, b.Bruno, id), "not_found")
	b.Must(b.Budgets.DeleteGoal(ctx, b.Alice, id))
	in.Account, in.Target = b.Private, ledgertest.Amount("EUR", "10.00")
	_, err = b.Budgets.SetGoal(ctx, b.Alice, uuid.Nil(), in)
	ledgertest.Code(t, err, "currency_mismatch")
}

// OPE-10: an excluded line is out of the reports, the summary and their lists, and stays in the
// balance; the flags are changed on the operation and undone with it.
func TestExcludedLines(t *testing.T) {
	b := ledgertest.NewBudgetBook(t)
	op := b.Add(b.Joint, "2026-04-01", "-60.00", &b.Food)
	before := b.Balance(b.Alice, b.Joint)
	split := []entries.SplitInput{{Category: &b.Food, Amount: ledgertest.Amount("CHF", "-60.00"), Excluded: true, BudgetShift: -1}}
	got := b.Patch(b.Alice, op.ID, op.Version, entries.OperationPatch{Splits: split})
	if !got.Splits[0].Excluded || got.Splits[0].BudgetShift != -1 || !b.Get(b.Alice, op.ID).Splits[0].Excluded {
		t.Fatalf("splits = %+v", got.Splits)
	}
	if b.Balance(b.Alice, b.Joint) != before {
		t.Errorf("balance changed")
	}
	sum, err := b.Entries.Summary(ctx, b.Alice, "2026-01-01", "2026-12-31")
	b.Must(err)
	report := b.SpendingOf(b.Alice, reports.SpendingQuery{By: "category"})
	page, err := b.Entries.ListOperations(ctx, b.Alice, entries.ListFilter{Side: "spent"})
	b.Must(err)
	all, err := b.Entries.ListOperations(ctx, b.Alice, entries.ListFilter{Category: &b.Food})
	b.Must(err)
	if len(sum.Currencies) != 0 || len(report.Currencies) != 0 || page.Count != 0 || all.Count != 1 {
		t.Errorf("summary %+v, report %+v, list of the side %d, of the category %d", sum, report, page.Count, all.Count)
	}
	preview, err := b.NextUndo(ctx, b.Alice)
	b.Must(err)
	_, err = b.Undo(ctx, b.Alice, preview.ActionRef)
	b.Must(err)
	if l := b.Get(b.Alice, op.ID).Splits[0]; l.Excluded || l.BudgetShift != 0 {
		t.Errorf("after the undo: %+v", l)
	}
	_, err = b.Entries.UpdateOperation(ctx, b.Alice, op.ID, 3, entries.OperationPatch{Splits: []entries.SplitInput{
		{Category: &b.Food, Amount: ledgertest.Amount("CHF", "-60.00"), BudgetShift: 2}}})
	ledgertest.Code(t, err, "invalid_request")
}

// A line opens the operations behind its bar: the same lines, shifted ones and subcategories included,
// and none of those that another line counts.
func TestBudgetLineOpensWhatItCounts(t *testing.T) {
	b := ledgertest.NewBudgetBook(t)
	b.Book = b.At("2026-06-15T10:00:00Z")
	b.Add(b.Joint, "2026-04-01", "-60.00", &b.Food)
	b.Add(b.Joint, "2026-04-02", "-40.00", &b.Veg)
	b.Add(b.Joint, "2026-03-30", "-11.00", &b.Food, func(l *entries.SplitInput) { l.BudgetShift = 1 })
	b.Add(b.Joint, "2026-04-30", "-17.00", &b.Food, func(l *entries.SplitInput) { l.BudgetShift = 1 })
	b.Add(b.Joint, "2026-04-06", "-500.00", &b.Food, func(l *entries.SplitInput) { l.Excluded = true })
	b.Add(b.Joint, "2026-04-07", "-25.00", &b.Fees)
	b.Add(b.Private, "2026-04-08", "-300.00", &b.Food)
	carried := ledgertest.Envelope(&b.Food, "spent", "400.00")
	carried.Carry = true
	id := b.Budget(b.Alice, []budgets.LineInput{carried, ledgertest.Envelope(&b.Veg, "spent", "50.00")}, b.Joint)
	lines := b.Seen(b.Alice, "2026-04-15")[0].Lines
	list := func(who store.Who, line *uuid.UUID) (entries.Page, error) {
		return b.Entries.ListOperations(ctx, who, entries.ListFilter{Budget: &id, Line: line, Date: "2026-04-15"})
	}
	for _, l := range lines {
		page, err := list(b.Alice, &l.ID)
		b.Must(err)
		if len(page.Totals) != 1 || page.Totals[0].Neg().String() != l.Spent.String() {
			t.Errorf("line with %s spent lists %+v", l.Spent, page.Totals)
		}
	}
	page, err := list(b.Alice, nil)
	b.Must(err)
	if page.Count != 1 || page.Totals[0].String() != "-25.00" {
		t.Errorf("outside = %d %+v", page.Count, page.Totals)
	}
	_, err = list(b.Bruno, nil)
	ledgertest.Code(t, err, "not_found")
}

// An ended line keeps showing its last period, with what was spent in it and the operations behind.
func TestEndedBudgetLine(t *testing.T) {
	b := ledgertest.NewBudgetBook(t)
	b.Book = b.At("2026-06-20T10:00:00Z")
	b.Add(b.Joint, "2026-02-10", "-70.00", &b.Food)
	line := ledgertest.Envelope(&b.Food, "spent", "100.00")
	line.Ends = ledgertest.Date("2026-02-28")
	id := b.Budget(b.Alice, []budgets.LineInput{line}, b.Joint)
	for _, day := range []string{"2026-02-15", "2026-03-15", "2026-04-15", "2026-06-15"} {
		l := b.Seen(b.Alice, day)[0].Lines[0]
		page, err := b.Entries.ListOperations(ctx, b.Alice, entries.ListFilter{Budget: &id, Line: &l.ID, Date: terms.Date(day)})
		b.Must(err)
		if l.From != "2026-02-01" || l.To != "2026-02-28" || l.Spent.String() != "70.00" || l.Left.String() != "30.00" || page.Count != 1 {
			t.Errorf("%s: %s to %s, spent %s, left %s, %d listed", day, l.From, l.To, l.Spent, l.Left, page.Count)
		}
	}
}

// The largest average first, as numbers; a first month entered part of the way counts for nothing.
func TestBudgetProposalOrderAndFirstMonth(t *testing.T) {
	b := ledgertest.NewBudgetBook(t)
	b.Book = b.At("2026-06-15T10:00:00Z")
	propose := func() budgets.BudgetProposal {
		out, err := b.Budgets.ProposeBudget(ctx, b.Alice, "CHF", []uuid.UUID{b.Joint})
		b.Must(err)
		return out
	}
	b.Add(b.Joint, "2026-03-31", "-900.00", &b.Food)
	b.Add(b.Joint, "2026-04-05", "-900.00", &b.Food)
	b.Add(b.Joint, "2026-05-05", "-900.00", &b.Food)
	if p := propose(); p.Months != 2 || len(p.Lines) != 0 {
		t.Fatalf("two whole months: %+v", p)
	}
	b.Add(b.Joint, "2026-03-01", "-1.00", &b.Food)
	for _, month := range []string{"03", "04", "05"} {
		b.Add(b.Joint, "2026-"+month+"-10", "-20.00", &b.Fees)
		b.Add(b.Joint, "2026-"+month+"-10", "-1000.00", nil)
	}
	var got []string
	for _, l := range propose().Lines {
		got = append(got, l.Amount.String())
	}
	if !slices.Equal(got, []string{"1000.00", "900.33", "20.00"}) {
		t.Errorf("proposed %v", got)
	}
}

// "This period only" on a line that has not started is its first period.
func TestBudgetAmountBeforeTheStart(t *testing.T) {
	b := ledgertest.NewBudgetBook(t)
	line := ledgertest.Envelope(&b.Food, "spent", "100.00")
	line.Starts = "2026-07-01"
	id := b.Budget(b.Alice, []budgets.LineInput{line}, b.Joint)
	m := ledgertest.Amount("CHF", "70.00")
	_, err := b.Budgets.UpdateBudgetLine(ctx, b.Alice, id, b.Seen(b.Alice, "")[0].Lines[0].ID, budgets.LinePatch{Amount: &m, Scope: "period"})
	b.Must(err)
	for day, want := range map[string]string{"2026-07-15": "70.00", "2026-08-15": "100.00"} {
		if got := b.Seen(b.Alice, day)[0].Lines[0].Amount.String(); got != want {
			t.Errorf("%s: %s, want %s", day, got, want)
		}
	}
}

// The side of a line follows its category when the sense of the category changes, and comes back.
func TestBudgetLineFollowsTheSense(t *testing.T) {
	b := ledgertest.NewBudgetBook(t)
	b.Add(b.Joint, "2026-04-01", "-60.00", &b.Food)
	b.Budget(b.Alice, []budgets.LineInput{ledgertest.Envelope(&b.Food, "spent", "400.00")}, b.Joint)
	check := func(sense, side, spent string) {
		t.Helper()
		_, err := b.Names.UpdateCategory(ctx, b.Alice, b.Food, names.CategoryPatch{Sense: &sense})
		b.Must(err)
		if l := b.Seen(b.Alice, "")[0].Lines[0]; l.Side != side || l.Spent.String() != spent {
			t.Errorf("%s: line of %s with %s, want %s with %s", sense, l.Side, l.Spent, side, spent)
		}
	}
	both := "both"
	_, err := b.Names.UpdateCategory(ctx, b.Alice, b.Veg, names.CategoryPatch{Sense: &both})
	b.Must(err)
	// What was spent in a category of income is what it received, less.
	check("income", "received", "-60.00")
	check("expense", "spent", "60.00")
}

// An owner who loses a right on an account of their budget loses the budget, and finds it with the right.
func TestBudgetOwnerLosesARight(t *testing.T) {
	b := ledgertest.NewBudgetBook(t)
	b.Must(b.Accounts.SetAccess(ctx, b.Alice, b.Joint, b.Bruno.User, terms.LevelHolder))
	id := b.Budget(b.Bruno, []budgets.LineInput{ledgertest.Envelope(&b.Food, "spent", "400.00")}, b.Joint)
	b.Must(b.Accounts.SetAccess(ctx, b.Alice, b.Joint, b.Bruno.User, terms.LevelBalance))
	if got := b.Seen(b.Bruno, ""); len(got) != 0 {
		t.Fatalf("Bruno sees %+v", got)
	}
	ledgertest.Code(t, b.Budgets.DeleteBudget(ctx, b.Bruno, id), "not_found")
	b.Must(b.Accounts.SetAccess(ctx, b.Alice, b.Joint, b.Bruno.User, terms.LevelRead))
	if got := b.Seen(b.Bruno, ""); len(got) != 1 {
		t.Fatalf("with the right again, Bruno sees %+v", got)
	}
}

// Merged lines of different periods do not add up: the line of the category that stays is kept, and
// the undo brings the other back as it was.
func TestBudgetMergeOfDifferentPeriods(t *testing.T) {
	b := ledgertest.NewBudgetBook(t)
	b.Add(b.Joint, "2026-04-01", "-60.00", &b.Food)
	b.Add(b.Joint, "2026-04-02", "-25.00", &b.Fees)
	yearly := ledgertest.Envelope(&b.Fees, "spent", "300.00")
	yearly.Unit = "year"
	b.Budget(b.Alice, []budgets.LineInput{ledgertest.Envelope(&b.Food, "spent", "400.00"), yearly}, b.Joint)
	amounts := func() (out []string) {
		for _, l := range b.Seen(b.Alice, "")[0].Lines {
			out = append(out, l.Unit+" "+l.Amount.String()+" "+l.Spent.String())
		}
		slices.Sort(out)
		return out
	}
	b.Must(b.MergeCategory(ctx, b.Bruno, b.Fees, b.Food))
	if got := amounts(); !slices.Equal(got, []string{"month 400.00 85.00"}) {
		t.Errorf("merged: %v", got)
	}
	preview, err := b.NextUndo(ctx, b.Bruno)
	b.Must(err)
	_, err = b.Undo(ctx, b.Bruno, preview.ActionRef)
	b.Must(err)
	if got := amounts(); !slices.Equal(got, []string{"month 400.00 60.00", "year 300.00 25.00"}) {
		t.Errorf("undone: %v", got)
	}
}

// Who reads the accounts of a budget is checked twice: the database refuses when Go does not look,
// and Go refuses when the function of the policies lets everything through.
func TestBudgetCheckedTwice(t *testing.T) {
	b := ledgertest.NewBudgetBook(t)
	id := b.Budget(b.Alice, []budgets.LineInput{ledgertest.Envelope(&b.Food, "spent", "400.00")}, b.Joint, b.Savings)
	b.Must(b.Budgets.ShareBudget(ctx, b.Alice, id, []uuid.UUID{b.Bruno.User}))
	refused := func(when string) {
		t.Helper()
		// Bruno is ticked and does not read the savings; Chloe is not ticked.
		for _, who := range []store.Who{b.Bruno, b.Chloe} {
			if got := b.Seen(who, ""); len(got) != 0 {
				t.Errorf("%s: %+v", when, got)
			}
			_, err := b.Entries.ListOperations(ctx, who, entries.ListFilter{Budget: &id})
			ledgertest.Code(t, err, "not_found")
		}
	}
	b.SetSkipAccessChecks(true)
	refused("without the Go checks")
	b.SetSkipAccessChecks(false)
	_, err := b.DB.Super.Exec(ctx, `CREATE OR REPLACE FUNCTION talent.budgets_seen() RETURNS SETOF uuid
		LANGUAGE sql STABLE SECURITY DEFINER SET search_path = talent, pg_temp AS 'SELECT id FROM budget'`)
	b.Must(err)
	refused("with a policy that lets everything through")
}

// The fee of a transfer that changes stays out of the budgets, as it was marked.
func TestTransferFeeKeepsItsMarks(t *testing.T) {
	b := ledgertest.NewBudgetBook(t)
	fee := ledgertest.Amount("CHF", "2.00")
	in := ledgertest.Chf(b.Joint, b.Savings, "50.00")
	in.Fee, in.FeeCategory, in.Received = &fee, &b.Fees, ledgertest.Amount("CHF", "48.00")
	b.Transfer(b.Alice, in)
	out := b.Get(b.Alice, in.OutID)
	var lines []entries.SplitInput
	for _, l := range out.Splits {
		lines = append(lines, entries.SplitInput{Kind: l.Kind, Category: l.Category, Amount: l.Amount,
			Excluded: l.Kind == "category"})
	}
	out = b.Patch(b.Alice, out.ID, out.Version, entries.OperationPatch{Splits: lines})
	more := ledgertest.Amount("CHF", "3.00")
	_, err := b.Entries.UpdateTransfer(ctx, b.Alice, in.ID, [2]int{out.Version, b.Get(b.Alice, in.InID).Version},
		entries.TransferPatch{Fee: entries.Set(&more), FeeCategory: entries.Set(&b.Fees)})
	b.Must(err)
	for _, l := range b.Get(b.Alice, in.OutID).Splits {
		if l.Kind == "category" && (!l.Excluded || l.Amount.String() != "-3.00") {
			t.Errorf("fee line = %+v", l)
		}
	}
}

// An account that changed currency while it had no operation: its goal stays listed, without figures,
// and can be deleted.
func TestGoalOfAnAccountOfAnotherCurrency(t *testing.T) {
	b := ledgertest.NewBudgetBook(t)
	id, err := b.Budgets.SetGoal(ctx, b.Alice, uuid.Nil(), budgets.GoalInput{Name: "Trip", Account: b.Savings, Target: ledgertest.Amount("CHF", "100.00"), Due: ledgertest.Date("2026-12-31")})
	b.Must(err)
	_, err = b.DB.Super.Exec(ctx, "UPDATE talent.account SET currency = 'EUR' WHERE id = $1", b.Savings)
	b.Must(err)
	goals, err := Goals(b.Book, ctx, b.Alice)
	b.Must(err)
	if len(goals) != 1 || goals[0].Saved != nil || goals[0].Monthly != nil || goals[0].Arrival != nil || goals[0].Reached {
		t.Fatalf("goals = %+v", goals)
	}
	b.Must(b.Budgets.DeleteGoal(ctx, b.Alice, id))
}

// planned writes an operation that is still to come, as the day of the instant sees it.
func planned(b ledgertest.BudgetBook, written, day, total string, category *uuid.UUID, change ...func(*entries.SplitInput)) entries.Operation {
	b.T.Helper()
	b.Book = b.At(written)
	op := b.Add(b.Joint, day, total, category, change...)
	if op.Status != "planned" {
		b.T.Fatalf("status = %s", op.Status)
	}
	return op
}

// figures are what one budget says on a day: per line spent, planned and left, the month and the rest.
func plan(b ledgertest.BudgetBook, day string) budgets.Budget {
	b.T.Helper()
	list := b.Seen(b.Alice, day)
	if len(list) != 1 {
		b.T.Fatalf("budgets = %+v", list)
	}
	return list[0]
}

func rentAndFood(t *testing.T, v budgets.Budget, rent, food, month, outsidePlanned string) {
	t.Helper()
	got := map[uuid.UUID]string{}
	for _, l := range v.Lines {
		got[*l.Category] = l.Spent.String() + " " + l.Planned.String() + " " + l.Left.String()
	}
	m := v.Month
	sums := m.Amount.String() + " " + m.Spent.String() + " " + m.Planned.String() + " " + m.Left.String()
	if len(got) != 2 || got[*v.Lines[0].Category] == "" || sums != month || v.OutsidePlanned.String() != outsidePlanned {
		t.Errorf("lines %v, month %q, outside %s", got, sums, v.OutsidePlanned)
	}
	for _, l := range v.Lines {
		want := food
		if l.Amount.String() == "1500.00" {
			want = rent
		}
		if got[*l.Category] != want {
			t.Errorf("line of %s = %q, want %q", l.Amount, got[*l.Category], want)
		}
	}
}

// What is planned stands beside what is spent, and what is late counts today.
func TestBudgetPlanned(t *testing.T) {
	b := ledgertest.NewBudgetBook(t)
	const today = "2026-04-10T10:00:00Z"
	b.Book = b.At(today)
	id := b.Budget(b.Alice, []budgets.LineInput{ledgertest.Envelope(&b.Fees, "spent", "1500.00"), ledgertest.Envelope(&b.Food, "spent", "600.00")}, b.Joint)
	b.Add(b.Joint, "2026-04-05", "-400.00", &b.Food)
	planned(b, today, "2026-04-25", "-1500.00", &b.Fees)
	b.Book = b.At(today)
	rentAndFood(t, plan(b, ""), "0.00 1500.00 1500.00", "400.00 0.00 200.00", "2100.00 400.00 1500.00 200.00", "0.00")

	// Last month's rent, never confirmed: once, in the month of today.
	late := planned(b, "2026-03-01T10:00:00Z", "2026-03-25", "-1500.00", &b.Fees)
	b.Book = b.At(today)
	rentAndFood(t, plan(b, ""), "0.00 3000.00 1500.00", "400.00 0.00 200.00", "2100.00 400.00 3000.00 -1300.00", "0.00")
	rentAndFood(t, plan(b, "2026-03-15"), "0.00 0.00 1500.00", "0.00 0.00 600.00", "2100.00 0.00 0.00 2100.00", "0.00")

	line := plan(b, "").Lines[0].ID
	if plan(b, "").Lines[0].Amount.String() != "1500.00" {
		line = plan(b, "").Lines[1].ID
	}
	list := func(state string, line *uuid.UUID) entries.Page {
		page, err := b.Entries.ListOperations(ctx, b.Alice, entries.ListFilter{Budget: &id, Line: line, State: state})
		b.Must(err)
		return page
	}
	if p := list("planned", &line); p.Count != 2 || len(p.Totals) != 1 || p.Totals[0].String() != "-3000.00" {
		t.Errorf("planned list = %d %v", p.Count, p.Totals)
	}
	if p := list("", &line); p.Count != 0 {
		t.Errorf("list without state = %d %v", p.Count, p.Totals)
	}

	_, err := b.Entries.Confirm(ctx, b.Alice, late.ID, late.Version, nil)
	b.Must(err)
	rentAndFood(t, plan(b, ""), "0.00 1500.00 1500.00", "400.00 0.00 200.00", "2100.00 400.00 1500.00 200.00", "0.00")

	// No transfer, nothing left out on purpose, no adjustment.
	in := ledgertest.Chf(b.Joint, b.Savings, "50.00")
	in.Date = "2026-04-20"
	b.Transfer(b.Alice, in)
	planned(b, today, "2026-04-20", "-7.00", &b.Food, func(l *entries.SplitInput) { l.Excluded = true })
	planned(b, today, "2026-04-20", "-5.00", nil, func(l *entries.SplitInput) { l.Kind = "adjustment" })
	b.Book = b.At(today)
	rentAndFood(t, plan(b, ""), "0.00 1500.00 1500.00", "400.00 0.00 200.00", "2100.00 400.00 1500.00 200.00", "0.00")

	// Shifted, it waits for the next period; late, one shifted back counts today.
	planned(b, today, "2026-04-20", "-100.00", &b.Fees, func(l *entries.SplitInput) { l.BudgetShift = 1 })
	planned(b, today, "2026-04-21", "-90.00", nil)
	planned(b, "2026-03-01T10:00:00Z", "2026-03-20", "-30.00", &b.Food, func(l *entries.SplitInput) { l.BudgetShift = -1 })
	b.Book = b.At(today)
	rentAndFood(t, plan(b, ""), "0.00 1500.00 1500.00", "400.00 30.00 200.00", "2100.00 400.00 1530.00 170.00", "90.00")
	rentAndFood(t, plan(b, "2026-05-15"), "0.00 100.00 1500.00", "0.00 0.00 600.00", "2100.00 0.00 100.00 2000.00", "0.00")
	if p, err := b.Entries.ListOperations(ctx, b.Alice, entries.ListFilter{Budget: &id, State: "planned"}); err != nil || p.Count != 1 || p.Totals[0].String() != "-90.00" {
		t.Errorf("outside planned = %d %v %v", p.Count, p.Totals, err)
	}
}

// A shift counts from the day of the payment: late, it is in the later of that period and today's.
func TestBudgetPlannedShiftedLate(t *testing.T) {
	for _, test := range []struct {
		name, day, seen     string
		april, may          string
		outside, outsideMay string
	}{
		{"said for May, late in April", "2026-04-28", "2026-04-29T10:00:00Z", "0.00", "1500.00", "0.00", "7.00"},
		{"said for April, late in April", "2026-03-28", "2026-04-10T10:00:00Z", "1500.00", "0.00", "7.00", "0.00"},
	} {
		b := ledgertest.NewBudgetBook(t)
		b.Budget(b.Alice, []budgets.LineInput{ledgertest.Envelope(&b.Fees, "spent", "1500.00")}, b.Joint)
		next := func(l *entries.SplitInput) { l.BudgetShift = 1 }
		planned(b, "2026-03-01T10:00:00Z", test.day, "-1500.00", &b.Fees, next)
		planned(b, "2026-03-01T10:00:00Z", test.day, "-7.00", nil, next)
		b.Book = b.At(test.seen)
		april, may := plan(b, ""), plan(b, "2026-05-15")
		if got := []string{april.Lines[0].Planned.String(), may.Lines[0].Planned.String(), april.OutsidePlanned.String(), may.OutsidePlanned.String()}; !slices.Equal(got, []string{test.april, test.may, test.outside, test.outsideMay}) {
			t.Errorf("%s: %v", test.name, got)
		}
	}
}

// Without a right on every account there is no budget, so nothing planned either.
func TestBudgetPlannedIsHidden(t *testing.T) {
	b := ledgertest.NewBudgetBook(t)
	b.Must(b.Accounts.SetAccess(ctx, b.Alice, b.Savings, b.Bruno.User, terms.LevelRead))
	id := b.Budget(b.Alice, []budgets.LineInput{ledgertest.Envelope(&b.Food, "spent", "400.00")}, b.Joint, b.Savings)
	b.Add(b.Savings, "2026-04-25", "-60.00", &b.Food)
	b.Must(b.Budgets.ShareBudget(ctx, b.Alice, id, []uuid.UUID{b.Bruno.User}))
	if got := b.Seen(b.Bruno, ""); len(got) != 1 || got[0].Month.Planned.String() != "60.00" {
		t.Fatalf("Bruno sees %+v", got)
	}
	b.Must(b.Accounts.SetAccess(ctx, b.Alice, b.Savings, b.Bruno.User, terms.LevelBalance))
	if got := b.Seen(b.Bruno, ""); len(got) != 0 {
		t.Fatalf("after the right is gone, Bruno sees %+v", got)
	}
	line := b.Seen(b.Alice, "")[0].Lines[0].ID
	_, err := b.Entries.ListOperations(ctx, b.Bruno, entries.ListFilter{Budget: &id, Line: &line, State: "planned"})
	ledgertest.Code(t, err, "not_found")
}

// From pay to pay, what no line takes is said of the days of the figures, not of the calendar month, and
// the list of it shows the same.
func TestBudgetOutsideFollowsThePeriod(t *testing.T) {
	b := ledgertest.NewBudgetBook(t)
	const today = "2026-04-10T10:00:00Z"
	line := ledgertest.Envelope(&b.Food, "spent", "400.00")
	line.Starts = "2026-01-25"
	id := b.Budget(b.Alice, []budgets.LineInput{line}, b.Joint)
	b.Add(b.Joint, "2026-03-24", "-1.00", &b.Fees)
	b.Add(b.Joint, "2026-03-25", "-2.00", &b.Fees)
	b.Add(b.Joint, "2026-02-26", "-4.00", &b.Fees, func(l *entries.SplitInput) { l.BudgetShift = 1 })
	planned(b, today, "2026-04-24", "-8.00", &b.Fees)
	planned(b, today, "2026-04-25", "-16.00", &b.Fees)
	b.Book = b.At(today)
	v := plan(b, "")
	if v.Month.From != "2026-03-25" || v.Month.To != "2026-04-24" || v.Outside.String() != "6.00" || v.OutsidePlanned.String() != "8.00" {
		t.Errorf("month = %+v, outside %s, planned %s", v.Month, v.Outside, v.OutsidePlanned)
	}
	for state, want := range map[string]string{"": "-6.00", "planned": "-8.00"} {
		p, err := b.Entries.ListOperations(ctx, b.Alice, entries.ListFilter{Budget: &id, State: state})
		if err != nil || len(p.Totals) != 1 || p.Totals[0].String() != want {
			t.Errorf("list %q = %v %v, want %s", state, p.Totals, err, want)
		}
	}
}

// Who says what the amount was writes nothing over a change made since.
func TestBudgetLineAmountWas(t *testing.T) {
	b := ledgertest.NewBudgetBook(t)
	id := b.Budget(b.Alice, []budgets.LineInput{ledgertest.Envelope(&b.Food, "spent", "400.00")}, b.Joint)
	line := b.Seen(b.Alice, "")[0].Lines[0].ID
	change := func(to, was string) error {
		m, w := ledgertest.Amount("CHF", to), ledgertest.Amount("CHF", was)
		_, err := b.Budgets.UpdateBudgetLine(ctx, b.Alice, id, line, budgets.LinePatch{Amount: &m, Was: &w, Date: "2026-04-15"})
		return err
	}
	b.Must(change("500.00", "400.00"))
	ledgertest.Code(t, change("600.00", "400.00"), "version_conflict")
	if got := b.Seen(b.Alice, "")[0].Lines[0].Amount.String(); got != "500.00" {
		t.Errorf("amount = %s, want 500.00", got)
	}
}

// A change says what the amounts were, so that they can be given back exactly, those dated later included,
// and only while nothing else has moved them.
func TestBudgetLineAmountsGivenBack(t *testing.T) {
	b := ledgertest.NewBudgetBook(t)
	b.Must(b.Accounts.SetAccess(ctx, b.Alice, b.Joint, b.Bruno.User, terms.LevelRead))
	id := b.Budget(b.Alice, []budgets.LineInput{ledgertest.Envelope(&b.Food, "spent", "400.00")}, b.Joint)
	b.Must(b.Budgets.ShareBudget(ctx, b.Alice, id, []uuid.UUID{b.Bruno.User}))
	line := b.Seen(b.Alice, "")[0].Lines[0].ID
	change := func(who store.Who, p budgets.LinePatch) (*budgets.LineAmounts, error) {
		return b.Budgets.UpdateBudgetLine(ctx, who, id, line, p)
	}
	set := func(day, to, was string) (*budgets.LineAmounts, error) {
		m, w := ledgertest.Amount("CHF", to), ledgertest.Amount("CHF", was)
		return change(b.Alice, budgets.LinePatch{Amount: &m, Was: &w, Date: terms.Date(day)})
	}
	figures := func() (out string) {
		for _, day := range []string{"2026-04-15", "2026-07-15"} {
			out += b.Seen(b.Alice, day)[0].Lines[0].Amount.String() + " "
		}
		for _, a := range b.Seen(b.Alice, "2026-04-15")[0].Lines[0].Later {
			out += string(a.From) + "=" + a.Amount.String()
		}
		return out
	}
	_, err := set("2026-06-15", "750.00", "400.00")
	b.Must(err)
	if got := figures(); got != "400.00 750.00 2026-06-01=750.00" {
		t.Fatalf("before: %s", got)
	}

	done, err := set("2026-04-15", "500.00", "400.00")
	b.Must(err)
	if got := figures(); got != "500.00 500.00 " {
		t.Fatalf("changed: %s", got)
	}
	back := budgets.LinePatch{Amounts: done.Previous, Replacing: done.Amounts}
	_, err = change(b.Bruno, back)
	ledgertest.Code(t, err, "forbidden")
	_, err = change(b.Alice, budgets.LinePatch{Amounts: []budgets.LineAmount{{From: "2026-01-01", Amount: ledgertest.Amount("EUR", "1.00")}}, Replacing: done.Amounts})
	ledgertest.Code(t, err, "currency_mismatch")
	_, err = change(b.Alice, budgets.LinePatch{Amounts: []budgets.LineAmount{{From: "2026-01-15", Amount: ledgertest.Amount("CHF", "1.00")}}, Replacing: done.Amounts})
	ledgertest.Code(t, err, "invalid_request")
	_, err = change(b.Alice, budgets.LinePatch{Amounts: done.Previous})
	ledgertest.Code(t, err, "invalid_request")
	_, err = change(b.Alice, back)
	b.Must(err)
	if got := figures(); got != "400.00 750.00 2026-06-01=750.00" {
		t.Fatalf("given back: %s", got)
	}

	// Somebody changes a later period between the change and its undo: nothing is written.
	done, err = set("2026-04-15", "500.00", "400.00")
	b.Must(err)
	_, err = set("2026-07-15", "900.00", "500.00")
	b.Must(err)
	_, err = change(b.Alice, budgets.LinePatch{Amounts: done.Previous, Replacing: done.Amounts})
	ledgertest.Code(t, err, "version_conflict")
	if got := figures(); got != "500.00 900.00 2026-07-01=900.00" {
		t.Errorf("after the refusal: %s", got)
	}
}
