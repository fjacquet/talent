package ledger_test

import (
	"context"
	"slices"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/store"
)

type budgetBook struct {
	book
	veg, salary uuid.UUID
}

func newBudgetBook(t *testing.T) budgetBook {
	b := budgetBook{book: newBook(t).at("2026-04-15T10:00:00Z")}
	veg, err := b.CreateCategory(ctx, b.Alice, ledger.CategoryInput{Name: "Vegetables", Sense: "expense", Parent: &b.Food})
	b.must(err)
	salary, err := b.CreateCategory(ctx, b.Alice, ledger.CategoryInput{Name: "Salary", Sense: "income"})
	b.must(err)
	b.veg, b.salary = veg.ID, salary.ID
	return b
}

func (b budgetBook) add(account uuid.UUID, day, total string, category *uuid.UUID, change ...func(*ledger.SplitInput)) ledger.Operation {
	b.t.Helper()
	in := b.spend(account, total)
	in.OperatedOn = date(day)
	in.Splits = []ledger.SplitInput{{Category: category, Amount: amount("CHF", total)}}
	for _, c := range change {
		c(&in.Splits[0])
	}
	return b.create(b.Alice, in)
}

func envelope(category *uuid.UUID, side, a string) ledger.LineInput {
	return ledger.LineInput{Category: category, Side: side, Amount: amount("CHF", a), Every: 1, Unit: "month", Starts: "2026-01-01"}
}

func (b budgetBook) budget(who store.Who, lines []ledger.LineInput, accounts ...uuid.UUID) uuid.UUID {
	b.t.Helper()
	id, err := b.CreateBudget(ctx, who, ledger.BudgetInput{Name: "Home", Currency: "CHF", Accounts: accounts, Lines: lines})
	b.must(err)
	return id
}

func (b budgetBook) seen(who store.Who, day string) []ledger.Budget {
	b.t.Helper()
	out, err := b.Budgets(ctx, who, ledger.Date(day))
	b.must(err)
	return out
}

// spentBy gives, per line, what it counts in the period of the day; "outside" for the rest.
func (b budgetBook) spentBy(day string) map[string]string {
	b.t.Helper()
	list := b.seen(b.Alice, day)
	if len(list) != 1 {
		b.t.Fatalf("budgets = %+v", list)
	}
	names := map[uuid.UUID]string{b.Food: "food", b.veg: "veg", b.salary: "salary"}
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
	b := newBudgetBook(t)
	b.book = b.at("2026-06-15T10:00:00Z")
	b.add(b.Joint, "2026-04-01", "-60.00", &b.Food)
	b.add(b.Joint, "2026-04-02", "-40.00", &b.veg)
	b.add(b.Joint, "2026-04-03", "10.00", &b.veg) // refund
	b.add(b.Joint, "2026-04-04", "-7.00", nil)
	b.add(b.Joint, "2026-04-05", "-25.00", &b.Fees)
	b.add(b.Joint, "2026-04-06", "-500.00", &b.Food, func(l *ledger.SplitInput) { l.Excluded = true })
	b.add(b.Joint, "2026-04-07", "-5.00", nil, func(l *ledger.SplitInput) { l.Kind = "adjustment" })
	b.add(b.Joint, "2150-04-01", "-900.00", &b.Food)   // planned
	b.add(b.Private, "2026-04-08", "-300.00", &b.Food) // not of the budget
	b.transfer(b.Alice, chf(b.Joint, b.Savings, "50.00"))
	b.add(b.Joint, "2026-03-31", "-3.00", &b.Food)
	b.add(b.Joint, "2026-03-30", "-11.00", &b.Food, func(l *ledger.SplitInput) { l.BudgetShift = 1 })
	b.add(b.Joint, "2026-05-01", "-13.00", &b.Food, func(l *ledger.SplitInput) { l.BudgetShift = -1 })
	b.add(b.Joint, "2026-04-30", "-17.00", &b.Food, func(l *ledger.SplitInput) { l.BudgetShift = 1 })

	id := b.budget(b.Alice, []ledger.LineInput{envelope(&b.Food, "spent", "400.00")}, b.Joint)
	// 60 + 40 - 10 + 11 shifted in + 13 shifted in; 7 and 25 have no line.
	expect(t, b.spentBy("2026-04-15"), map[string]string{"food": "114.00", "outside": "32.00"})
	b.must(b.AddBudgetLine(ctx, b.Alice, id, envelope(&b.veg, "spent", "50.00")))
	b.must(b.AddBudgetLine(ctx, b.Alice, id, envelope(nil, "spent", "100.00")))
	expect(t, b.spentBy("2026-04-15"), map[string]string{"food": "84.00", "veg": "30.00", "others": "32.00", "outside": "0.00"})
	expect(t, b.spentBy("2026-03-15"), map[string]string{"food": "3.00", "veg": "0.00", "others": "0.00", "outside": "0.00"})
	expect(t, b.spentBy("2026-05-15"), map[string]string{"food": "17.00", "veg": "0.00", "others": "0.00", "outside": "0.00"})
	code(t, b.AddBudgetLine(ctx, b.Alice, id, envelope(&b.veg, "spent", "1.00")), "budget_line_taken")
	// A line for a sense that the category cannot have would never count.
	code(t, b.AddBudgetLine(ctx, b.Alice, id, envelope(&b.salary, "spent", "1.00")), "invalid_request")
}

// Carried over without end, the rest and the excess; an amount changed for one period, from one on, or
// for all, the past staying as it was.
func TestBudgetCarryAndAmounts(t *testing.T) {
	b := newBudgetBook(t)
	b.add(b.Joint, "2026-01-10", "-70.00", &b.Food)
	b.add(b.Joint, "2026-02-10", "-150.00", &b.Food)
	b.add(b.Joint, "2026-04-10", "-20.00", &b.Food)
	line := envelope(&b.Food, "spent", "100.00")
	line.Carry = true
	id := b.budget(b.Alice, []ledger.LineInput{line}, b.Joint)
	figures := func(day string) string {
		l := b.seen(b.Alice, day)[0].Lines[0]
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

	lineID := b.seen(b.Alice, "")[0].Lines[0].ID
	change := func(a, scope, day string) {
		t.Helper()
		m := amount("CHF", a)
		_, err := b.UpdateBudgetLine(ctx, b.Alice, id, lineID, ledger.LinePatch{Amount: &m, Scope: scope, Date: ledger.Date(day)})
		b.must(err)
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
	b := newBudgetBook(t)
	id := b.budget(b.Alice, []ledger.LineInput{envelope(&b.Food, "spent", "400.00")}, b.Joint, b.Savings)
	b.add(b.Joint, "2026-04-01", "-60.00", &b.Food)
	b.must(b.ShareBudget(ctx, b.Alice, id, []uuid.UUID{b.Bruno.User, b.Chloe.User}))
	// Bruno reads the joint account and not the savings.
	if got := b.seen(b.Bruno, ""); len(got) != 0 {
		t.Fatalf("Bruno sees %+v", got)
	}
	has := func() map[uuid.UUID]bool {
		out := map[uuid.UUID]bool{}
		for _, s := range b.seen(b.Alice, "")[0].Shares {
			out[s.User] = *s.Has
		}
		return out
	}
	if h := has(); h[b.Bruno.User] || h[b.Chloe.User] {
		t.Fatalf("has = %v", h)
	}
	b.must(b.SetAccess(ctx, b.Alice, b.Savings, b.Bruno.User, ledger.LevelRead))
	got := b.seen(b.Bruno, "")
	if len(got) != 1 || got[0].Mine || got[0].Shares != nil || got[0].Lines[0].Spent.String() != "60.00" {
		t.Fatalf("Bruno sees %+v", got)
	}
	if !has()[b.Bruno.User] {
		t.Error("the owner does not see that Bruno has it")
	}
	// Who sees it does not change it.
	code(t, b.DeleteBudget(ctx, b.Bruno, id), "forbidden")
	code(t, b.AddBudgetLine(ctx, b.Bruno, id, envelope(nil, "spent", "1.00")), "forbidden")
	code(t, b.DeleteBudget(ctx, b.Chloe, id), "not_found")

	b.must(b.SetAccess(ctx, b.Alice, b.Savings, b.Bruno.User, ledger.LevelBalance))
	if got := b.seen(b.Bruno, ""); len(got) != 0 {
		t.Fatalf("after the right is gone, Bruno sees %+v", got)
	}
	code(t, b.DeleteBudget(ctx, b.Bruno, id), "not_found")
}

// Merged or deleted, a category takes its lines of budgets along, those of others included, and the
// undo of a merge brings them back.
func TestBudgetFollowsCategories(t *testing.T) {
	b := newBudgetBook(t)
	b.add(b.Joint, "2026-04-01", "-60.00", &b.Food)
	b.add(b.Joint, "2026-04-02", "-25.00", &b.Fees)
	id := b.budget(b.Alice, []ledger.LineInput{envelope(&b.Food, "spent", "400.00"), envelope(&b.Fees, "spent", "30.00")}, b.Joint)
	_ = id
	amounts := func() map[string]string {
		out := map[string]string{}
		for _, l := range b.seen(b.Alice, "")[0].Lines {
			name := "others"
			if l.Category != nil {
				name = map[uuid.UUID]string{b.Food: "food", b.Fees: "fees"}[*l.Category]
			}
			out[name] = l.Amount.String() + " " + l.Spent.String()
		}
		return out
	}
	b.must(b.MergeCategory(ctx, b.Bruno, b.Fees, b.Food))
	expect(t, amounts(), map[string]string{"food": "430.00 85.00"})
	preview, err := b.NextUndo(ctx, b.Bruno)
	b.must(err)
	_, err = b.Undo(ctx, b.Bruno, preview.ActionRef)
	b.must(err)
	expect(t, amounts(), map[string]string{"food": "400.00 60.00", "fees": "30.00 25.00"})

	other, err := b.CreateCategory(ctx, b.Alice, ledger.CategoryInput{Name: "Bank", Sense: "expense"})
	b.must(err)
	b.must(b.DeleteCategory(ctx, b.Bruno, b.Fees, &other.ID))
	got := b.seen(b.Alice, "")[0]
	if len(got.Lines) != 2 || got.Lines[0].Spent.String() == got.Lines[1].Spent.String() {
		t.Fatalf("after a replacement: %+v", got.Lines)
	}
	b.must(b.DeleteCategory(ctx, b.Bruno, other.ID, nil))
	got = b.seen(b.Alice, "")[0]
	if len(got.Lines) != 1 || got.Outside.String() != "25.00" {
		t.Fatalf("after a deletion: %+v, outside %s", got.Lines, got.Outside)
	}
}

// The averages of the whole months before this one, from three months of data.
func TestBudgetProposal(t *testing.T) {
	b := newBudgetBook(t)
	propose := func() ledger.BudgetProposal {
		out, err := b.ProposeBudget(ctx, b.Alice, "CHF", []uuid.UUID{b.Joint})
		b.must(err)
		return out
	}
	b.add(b.Joint, "2026-02-01", "-100.00", &b.Food)
	b.add(b.Joint, "2026-03-05", "-50.00", &b.veg)
	if p := propose(); p.Months != 2 || len(p.Lines) != 0 {
		t.Fatalf("two months: %+v", p)
	}
	b.add(b.Joint, "2026-01-01", "-50.01", &b.Food)
	b.add(b.Joint, "2026-04-05", "-9999.00", &b.Food) // the month under way
	p := propose()
	if p.Months != 3 || len(p.Lines) != 1 || *p.Lines[0].Category != b.Food || p.Lines[0].Amount.String() != "66.67" {
		t.Fatalf("three months: %+v", p)
	}
	_, err := b.ProposeBudget(ctx, b.Chloe, "CHF", []uuid.UUID{b.Private})
	code(t, err, "not_found")
}

func (b book) Goals(ctx context.Context, who store.Who) ([]ledger.Goal, error) {
	out, err := b.GoalBook(ctx, who)
	return out.Goals, err
}

func TestGoals(t *testing.T) {
	b := newBudgetBook(t)
	b.add(b.Joint, "2026-03-10", "300.00", &b.salary)
	in := ledger.GoalInput{Name: "Trip", Account: b.Joint, Target: amount("CHF", "1800.00"), Due: date("2026-07-31")}
	id, err := b.SetGoal(ctx, b.Alice, uuid.Nil(), in)
	b.must(err)
	goals := func(who store.Who) []ledger.Goal {
		out, err := b.Goals(ctx, who)
		b.must(err)
		return out
	}
	// 800 saved, 1000 to go in three months, rounded up.
	g := goals(b.Alice)[0]
	if g.Saved.String() != "800.00" || g.Monthly.String() != "333.34" || g.Reached || g.Arrival != nil {
		t.Fatalf("goal = %+v", g)
	}
	in.Due = nil
	_, err = b.SetGoal(ctx, b.Alice, id, in)
	b.must(err)
	// 300 gained in three months: ten months for the 1000 that are left.
	if g := goals(b.Alice)[0]; g.Monthly != nil || g.Arrival == nil || *g.Arrival != "2027-02-15" {
		t.Fatalf("without a date: %+v %v", g, g.Arrival)
	}
	if got := goals(b.Bruno); len(got) != 0 {
		t.Fatalf("Bruno sees %+v", got)
	}
	code(t, b.DeleteGoal(ctx, b.Bruno, id), "not_found")
	b.must(b.DeleteGoal(ctx, b.Alice, id))
	in.Account, in.Target = b.Private, amount("EUR", "10.00")
	_, err = b.SetGoal(ctx, b.Alice, uuid.Nil(), in)
	code(t, err, "currency_mismatch")
}

// OPE-10: an excluded line is out of the reports, the summary and their lists, and stays in the
// balance; the flags are changed on the operation and undone with it.
func TestExcludedLines(t *testing.T) {
	b := newBudgetBook(t)
	op := b.add(b.Joint, "2026-04-01", "-60.00", &b.Food)
	before := b.balance(b.Alice, b.Joint)
	split := []ledger.SplitInput{{Category: &b.Food, Amount: amount("CHF", "-60.00"), Excluded: true, BudgetShift: -1}}
	got := b.patch(b.Alice, op.ID, op.Version, ledger.OperationPatch{Splits: split})
	if !got.Splits[0].Excluded || got.Splits[0].BudgetShift != -1 || !b.get(b.Alice, op.ID).Splits[0].Excluded {
		t.Fatalf("splits = %+v", got.Splits)
	}
	if b.balance(b.Alice, b.Joint) != before {
		t.Errorf("balance changed")
	}
	sum, err := b.Summary(ctx, b.Alice, "2026-01-01", "2026-12-31")
	b.must(err)
	report := b.spending(b.Alice, ledger.SpendingQuery{By: "category"})
	page, err := b.ListOperations(ctx, b.Alice, ledger.ListFilter{Side: "spent"})
	b.must(err)
	all, err := b.ListOperations(ctx, b.Alice, ledger.ListFilter{Category: &b.Food})
	b.must(err)
	if len(sum.Currencies) != 0 || len(report.Currencies) != 0 || page.Count != 0 || all.Count != 1 {
		t.Errorf("summary %+v, report %+v, list of the side %d, of the category %d", sum, report, page.Count, all.Count)
	}
	preview, err := b.NextUndo(ctx, b.Alice)
	b.must(err)
	_, err = b.Undo(ctx, b.Alice, preview.ActionRef)
	b.must(err)
	if l := b.get(b.Alice, op.ID).Splits[0]; l.Excluded || l.BudgetShift != 0 {
		t.Errorf("after the undo: %+v", l)
	}
	_, err = b.UpdateOperation(ctx, b.Alice, op.ID, 3, ledger.OperationPatch{Splits: []ledger.SplitInput{
		{Category: &b.Food, Amount: amount("CHF", "-60.00"), BudgetShift: 2}}})
	code(t, err, "invalid_request")
}

// A line opens the operations behind its bar: the same lines, shifted ones and subcategories included,
// and none of those that another line counts.
func TestBudgetLineOpensWhatItCounts(t *testing.T) {
	b := newBudgetBook(t)
	b.book = b.at("2026-06-15T10:00:00Z")
	b.add(b.Joint, "2026-04-01", "-60.00", &b.Food)
	b.add(b.Joint, "2026-04-02", "-40.00", &b.veg)
	b.add(b.Joint, "2026-03-30", "-11.00", &b.Food, func(l *ledger.SplitInput) { l.BudgetShift = 1 })
	b.add(b.Joint, "2026-04-30", "-17.00", &b.Food, func(l *ledger.SplitInput) { l.BudgetShift = 1 })
	b.add(b.Joint, "2026-04-06", "-500.00", &b.Food, func(l *ledger.SplitInput) { l.Excluded = true })
	b.add(b.Joint, "2026-04-07", "-25.00", &b.Fees)
	b.add(b.Private, "2026-04-08", "-300.00", &b.Food)
	carried := envelope(&b.Food, "spent", "400.00")
	carried.Carry = true
	id := b.budget(b.Alice, []ledger.LineInput{carried, envelope(&b.veg, "spent", "50.00")}, b.Joint)
	lines := b.seen(b.Alice, "2026-04-15")[0].Lines
	list := func(who store.Who, line *uuid.UUID) (ledger.Page, error) {
		return b.ListOperations(ctx, who, ledger.ListFilter{Budget: &id, Line: line, Date: "2026-04-15"})
	}
	for _, l := range lines {
		page, err := list(b.Alice, &l.ID)
		b.must(err)
		if len(page.Totals) != 1 || page.Totals[0].Neg().String() != l.Spent.String() {
			t.Errorf("line with %s spent lists %+v", l.Spent, page.Totals)
		}
	}
	page, err := list(b.Alice, nil)
	b.must(err)
	if page.Count != 1 || page.Totals[0].String() != "-25.00" {
		t.Errorf("outside = %d %+v", page.Count, page.Totals)
	}
	_, err = list(b.Bruno, nil)
	code(t, err, "not_found")
}

// An ended line keeps showing its last period, with what was spent in it and the operations behind.
func TestEndedBudgetLine(t *testing.T) {
	b := newBudgetBook(t)
	b.book = b.at("2026-06-20T10:00:00Z")
	b.add(b.Joint, "2026-02-10", "-70.00", &b.Food)
	line := envelope(&b.Food, "spent", "100.00")
	line.Ends = date("2026-02-28")
	id := b.budget(b.Alice, []ledger.LineInput{line}, b.Joint)
	for _, day := range []string{"2026-02-15", "2026-03-15", "2026-04-15", "2026-06-15"} {
		l := b.seen(b.Alice, day)[0].Lines[0]
		page, err := b.ListOperations(ctx, b.Alice, ledger.ListFilter{Budget: &id, Line: &l.ID, Date: ledger.Date(day)})
		b.must(err)
		if l.From != "2026-02-01" || l.To != "2026-02-28" || l.Spent.String() != "70.00" || l.Left.String() != "30.00" || page.Count != 1 {
			t.Errorf("%s: %s to %s, spent %s, left %s, %d listed", day, l.From, l.To, l.Spent, l.Left, page.Count)
		}
	}
}

// The largest average first, as numbers; a first month entered part of the way counts for nothing.
func TestBudgetProposalOrderAndFirstMonth(t *testing.T) {
	b := newBudgetBook(t)
	b.book = b.at("2026-06-15T10:00:00Z")
	propose := func() ledger.BudgetProposal {
		out, err := b.ProposeBudget(ctx, b.Alice, "CHF", []uuid.UUID{b.Joint})
		b.must(err)
		return out
	}
	b.add(b.Joint, "2026-03-31", "-900.00", &b.Food)
	b.add(b.Joint, "2026-04-05", "-900.00", &b.Food)
	b.add(b.Joint, "2026-05-05", "-900.00", &b.Food)
	if p := propose(); p.Months != 2 || len(p.Lines) != 0 {
		t.Fatalf("two whole months: %+v", p)
	}
	b.add(b.Joint, "2026-03-01", "-1.00", &b.Food)
	for _, month := range []string{"03", "04", "05"} {
		b.add(b.Joint, "2026-"+month+"-10", "-20.00", &b.Fees)
		b.add(b.Joint, "2026-"+month+"-10", "-1000.00", nil)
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
	b := newBudgetBook(t)
	line := envelope(&b.Food, "spent", "100.00")
	line.Starts = "2026-07-01"
	id := b.budget(b.Alice, []ledger.LineInput{line}, b.Joint)
	m := amount("CHF", "70.00")
	_, err := b.UpdateBudgetLine(ctx, b.Alice, id, b.seen(b.Alice, "")[0].Lines[0].ID, ledger.LinePatch{Amount: &m, Scope: "period"})
	b.must(err)
	for day, want := range map[string]string{"2026-07-15": "70.00", "2026-08-15": "100.00"} {
		if got := b.seen(b.Alice, day)[0].Lines[0].Amount.String(); got != want {
			t.Errorf("%s: %s, want %s", day, got, want)
		}
	}
}

// The side of a line follows its category when the sense of the category changes, and comes back.
func TestBudgetLineFollowsTheSense(t *testing.T) {
	b := newBudgetBook(t)
	b.add(b.Joint, "2026-04-01", "-60.00", &b.Food)
	b.budget(b.Alice, []ledger.LineInput{envelope(&b.Food, "spent", "400.00")}, b.Joint)
	check := func(sense, side, spent string) {
		t.Helper()
		_, err := b.UpdateCategory(ctx, b.Alice, b.Food, ledger.CategoryPatch{Sense: &sense})
		b.must(err)
		if l := b.seen(b.Alice, "")[0].Lines[0]; l.Side != side || l.Spent.String() != spent {
			t.Errorf("%s: line of %s with %s, want %s with %s", sense, l.Side, l.Spent, side, spent)
		}
	}
	both := "both"
	_, err := b.UpdateCategory(ctx, b.Alice, b.veg, ledger.CategoryPatch{Sense: &both})
	b.must(err)
	// What was spent in a category of income is what it received, less.
	check("income", "received", "-60.00")
	check("expense", "spent", "60.00")
}

// An owner who loses a right on an account of their budget loses the budget, and finds it with the right.
func TestBudgetOwnerLosesARight(t *testing.T) {
	b := newBudgetBook(t)
	b.must(b.SetAccess(ctx, b.Alice, b.Joint, b.Bruno.User, ledger.LevelHolder))
	id := b.budget(b.Bruno, []ledger.LineInput{envelope(&b.Food, "spent", "400.00")}, b.Joint)
	b.must(b.SetAccess(ctx, b.Alice, b.Joint, b.Bruno.User, ledger.LevelBalance))
	if got := b.seen(b.Bruno, ""); len(got) != 0 {
		t.Fatalf("Bruno sees %+v", got)
	}
	code(t, b.DeleteBudget(ctx, b.Bruno, id), "not_found")
	b.must(b.SetAccess(ctx, b.Alice, b.Joint, b.Bruno.User, ledger.LevelRead))
	if got := b.seen(b.Bruno, ""); len(got) != 1 {
		t.Fatalf("with the right again, Bruno sees %+v", got)
	}
}

// Merged lines of different periods do not add up: the line of the category that stays is kept, and
// the undo brings the other back as it was.
func TestBudgetMergeOfDifferentPeriods(t *testing.T) {
	b := newBudgetBook(t)
	b.add(b.Joint, "2026-04-01", "-60.00", &b.Food)
	b.add(b.Joint, "2026-04-02", "-25.00", &b.Fees)
	yearly := envelope(&b.Fees, "spent", "300.00")
	yearly.Unit = "year"
	b.budget(b.Alice, []ledger.LineInput{envelope(&b.Food, "spent", "400.00"), yearly}, b.Joint)
	amounts := func() (out []string) {
		for _, l := range b.seen(b.Alice, "")[0].Lines {
			out = append(out, l.Unit+" "+l.Amount.String()+" "+l.Spent.String())
		}
		slices.Sort(out)
		return out
	}
	b.must(b.MergeCategory(ctx, b.Bruno, b.Fees, b.Food))
	if got := amounts(); !slices.Equal(got, []string{"month 400.00 85.00"}) {
		t.Errorf("merged: %v", got)
	}
	preview, err := b.NextUndo(ctx, b.Bruno)
	b.must(err)
	_, err = b.Undo(ctx, b.Bruno, preview.ActionRef)
	b.must(err)
	if got := amounts(); !slices.Equal(got, []string{"month 400.00 60.00", "year 300.00 25.00"}) {
		t.Errorf("undone: %v", got)
	}
}

// Who reads the accounts of a budget is checked twice: the database refuses when Go does not look,
// and Go refuses when the function of the policies lets everything through.
func TestBudgetCheckedTwice(t *testing.T) {
	b := newBudgetBook(t)
	id := b.budget(b.Alice, []ledger.LineInput{envelope(&b.Food, "spent", "400.00")}, b.Joint, b.Savings)
	b.must(b.ShareBudget(ctx, b.Alice, id, []uuid.UUID{b.Bruno.User}))
	refused := func(when string) {
		t.Helper()
		// Bruno is ticked and does not read the savings; Chloe is not ticked.
		for _, who := range []store.Who{b.Bruno, b.Chloe} {
			if got := b.seen(who, ""); len(got) != 0 {
				t.Errorf("%s: %+v", when, got)
			}
			_, err := b.ListOperations(ctx, who, ledger.ListFilter{Budget: &id})
			code(t, err, "not_found")
		}
	}
	b.SkipAccessChecks = true
	refused("without the Go checks")
	b.SkipAccessChecks = false
	_, err := b.db.Super.Exec(ctx, `CREATE OR REPLACE FUNCTION talent.budgets_seen() RETURNS SETOF uuid
		LANGUAGE sql STABLE SECURITY DEFINER SET search_path = talent, pg_temp AS 'SELECT id FROM budget'`)
	b.must(err)
	refused("with a policy that lets everything through")
}

// The fee of a transfer that changes stays out of the budgets, as it was marked.
func TestTransferFeeKeepsItsMarks(t *testing.T) {
	b := newBudgetBook(t)
	fee := amount("CHF", "2.00")
	in := chf(b.Joint, b.Savings, "50.00")
	in.Fee, in.FeeCategory, in.Received = &fee, &b.Fees, amount("CHF", "48.00")
	b.transfer(b.Alice, in)
	out := b.get(b.Alice, in.OutID)
	var lines []ledger.SplitInput
	for _, l := range out.Splits {
		lines = append(lines, ledger.SplitInput{Kind: l.Kind, Category: l.Category, Amount: l.Amount,
			Excluded: l.Kind == "category"})
	}
	out = b.patch(b.Alice, out.ID, out.Version, ledger.OperationPatch{Splits: lines})
	more := amount("CHF", "3.00")
	_, err := b.UpdateTransfer(ctx, b.Alice, in.ID, [2]int{out.Version, b.get(b.Alice, in.InID).Version},
		ledger.TransferPatch{Fee: ledger.Set(&more), FeeCategory: ledger.Set(&b.Fees)})
	b.must(err)
	for _, l := range b.get(b.Alice, in.OutID).Splits {
		if l.Kind == "category" && (!l.Excluded || l.Amount.String() != "-3.00") {
			t.Errorf("fee line = %+v", l)
		}
	}
}

// An account that changed currency while it had no operation: its goal stays listed, without figures,
// and can be deleted.
func TestGoalOfAnAccountOfAnotherCurrency(t *testing.T) {
	b := newBudgetBook(t)
	id, err := b.SetGoal(ctx, b.Alice, uuid.Nil(), ledger.GoalInput{Name: "Trip", Account: b.Savings, Target: amount("CHF", "100.00"), Due: date("2026-12-31")})
	b.must(err)
	_, err = b.db.Super.Exec(ctx, "UPDATE talent.account SET currency = 'EUR' WHERE id = $1", b.Savings)
	b.must(err)
	goals, err := b.Goals(ctx, b.Alice)
	b.must(err)
	if len(goals) != 1 || goals[0].Saved != nil || goals[0].Monthly != nil || goals[0].Arrival != nil || goals[0].Reached {
		t.Fatalf("goals = %+v", goals)
	}
	b.must(b.DeleteGoal(ctx, b.Alice, id))
}

// planned writes an operation that is still to come, as the day of the instant sees it.
func (b budgetBook) planned(written, day, total string, category *uuid.UUID, change ...func(*ledger.SplitInput)) ledger.Operation {
	b.t.Helper()
	b.book = b.at(written)
	op := b.add(b.Joint, day, total, category, change...)
	if op.Status != "planned" {
		b.t.Fatalf("status = %s", op.Status)
	}
	return op
}

// figures are what one budget says on a day: per line spent, planned and left, the month and the rest.
func (b budgetBook) plan(day string) ledger.Budget {
	b.t.Helper()
	list := b.seen(b.Alice, day)
	if len(list) != 1 {
		b.t.Fatalf("budgets = %+v", list)
	}
	return list[0]
}

func rentAndFood(t *testing.T, v ledger.Budget, rent, food, month, outsidePlanned string) {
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
	b := newBudgetBook(t)
	const today = "2026-04-10T10:00:00Z"
	b.book = b.at(today)
	id := b.budget(b.Alice, []ledger.LineInput{envelope(&b.Fees, "spent", "1500.00"), envelope(&b.Food, "spent", "600.00")}, b.Joint)
	b.add(b.Joint, "2026-04-05", "-400.00", &b.Food)
	b.planned(today, "2026-04-25", "-1500.00", &b.Fees)
	b.book = b.at(today)
	rentAndFood(t, b.plan(""), "0.00 1500.00 1500.00", "400.00 0.00 200.00", "2100.00 400.00 1500.00 200.00", "0.00")

	// Last month's rent, never confirmed: once, in the month of today.
	late := b.planned("2026-03-01T10:00:00Z", "2026-03-25", "-1500.00", &b.Fees)
	b.book = b.at(today)
	rentAndFood(t, b.plan(""), "0.00 3000.00 1500.00", "400.00 0.00 200.00", "2100.00 400.00 3000.00 -1300.00", "0.00")
	rentAndFood(t, b.plan("2026-03-15"), "0.00 0.00 1500.00", "0.00 0.00 600.00", "2100.00 0.00 0.00 2100.00", "0.00")

	line := b.plan("").Lines[0].ID
	if b.plan("").Lines[0].Amount.String() != "1500.00" {
		line = b.plan("").Lines[1].ID
	}
	list := func(state string, line *uuid.UUID) ledger.Page {
		page, err := b.ListOperations(ctx, b.Alice, ledger.ListFilter{Budget: &id, Line: line, State: state})
		b.must(err)
		return page
	}
	if p := list("planned", &line); p.Count != 2 || len(p.Totals) != 1 || p.Totals[0].String() != "-3000.00" {
		t.Errorf("planned list = %d %v", p.Count, p.Totals)
	}
	if p := list("", &line); p.Count != 0 {
		t.Errorf("list without state = %d %v", p.Count, p.Totals)
	}

	_, err := b.Confirm(ctx, b.Alice, late.ID, late.Version, nil)
	b.must(err)
	rentAndFood(t, b.plan(""), "0.00 1500.00 1500.00", "400.00 0.00 200.00", "2100.00 400.00 1500.00 200.00", "0.00")

	// No transfer, nothing left out on purpose, no adjustment.
	in := chf(b.Joint, b.Savings, "50.00")
	in.Date = "2026-04-20"
	b.transfer(b.Alice, in)
	b.planned(today, "2026-04-20", "-7.00", &b.Food, func(l *ledger.SplitInput) { l.Excluded = true })
	b.planned(today, "2026-04-20", "-5.00", nil, func(l *ledger.SplitInput) { l.Kind = "adjustment" })
	b.book = b.at(today)
	rentAndFood(t, b.plan(""), "0.00 1500.00 1500.00", "400.00 0.00 200.00", "2100.00 400.00 1500.00 200.00", "0.00")

	// Shifted, it waits for the next period; late, one shifted back counts today.
	b.planned(today, "2026-04-20", "-100.00", &b.Fees, func(l *ledger.SplitInput) { l.BudgetShift = 1 })
	b.planned(today, "2026-04-21", "-90.00", nil)
	b.planned("2026-03-01T10:00:00Z", "2026-03-20", "-30.00", &b.Food, func(l *ledger.SplitInput) { l.BudgetShift = -1 })
	b.book = b.at(today)
	rentAndFood(t, b.plan(""), "0.00 1500.00 1500.00", "400.00 30.00 200.00", "2100.00 400.00 1530.00 170.00", "90.00")
	rentAndFood(t, b.plan("2026-05-15"), "0.00 100.00 1500.00", "0.00 0.00 600.00", "2100.00 0.00 100.00 2000.00", "0.00")
	if p, err := b.ListOperations(ctx, b.Alice, ledger.ListFilter{Budget: &id, State: "planned"}); err != nil || p.Count != 1 || p.Totals[0].String() != "-90.00" {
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
		b := newBudgetBook(t)
		b.budget(b.Alice, []ledger.LineInput{envelope(&b.Fees, "spent", "1500.00")}, b.Joint)
		next := func(l *ledger.SplitInput) { l.BudgetShift = 1 }
		b.planned("2026-03-01T10:00:00Z", test.day, "-1500.00", &b.Fees, next)
		b.planned("2026-03-01T10:00:00Z", test.day, "-7.00", nil, next)
		b.book = b.at(test.seen)
		april, may := b.plan(""), b.plan("2026-05-15")
		if got := []string{april.Lines[0].Planned.String(), may.Lines[0].Planned.String(), april.OutsidePlanned.String(), may.OutsidePlanned.String()}; !slices.Equal(got, []string{test.april, test.may, test.outside, test.outsideMay}) {
			t.Errorf("%s: %v", test.name, got)
		}
	}
}

// Without a right on every account there is no budget, so nothing planned either.
func TestBudgetPlannedIsHidden(t *testing.T) {
	b := newBudgetBook(t)
	b.must(b.SetAccess(ctx, b.Alice, b.Savings, b.Bruno.User, ledger.LevelRead))
	id := b.budget(b.Alice, []ledger.LineInput{envelope(&b.Food, "spent", "400.00")}, b.Joint, b.Savings)
	b.add(b.Savings, "2026-04-25", "-60.00", &b.Food)
	b.must(b.ShareBudget(ctx, b.Alice, id, []uuid.UUID{b.Bruno.User}))
	if got := b.seen(b.Bruno, ""); len(got) != 1 || got[0].Month.Planned.String() != "60.00" {
		t.Fatalf("Bruno sees %+v", got)
	}
	b.must(b.SetAccess(ctx, b.Alice, b.Savings, b.Bruno.User, ledger.LevelBalance))
	if got := b.seen(b.Bruno, ""); len(got) != 0 {
		t.Fatalf("after the right is gone, Bruno sees %+v", got)
	}
	line := b.seen(b.Alice, "")[0].Lines[0].ID
	_, err := b.ListOperations(ctx, b.Bruno, ledger.ListFilter{Budget: &id, Line: &line, State: "planned"})
	code(t, err, "not_found")
}

// From pay to pay, what no line takes is said of the days of the figures, not of the calendar month, and
// the list of it shows the same.
func TestBudgetOutsideFollowsThePeriod(t *testing.T) {
	b := newBudgetBook(t)
	const today = "2026-04-10T10:00:00Z"
	line := envelope(&b.Food, "spent", "400.00")
	line.Starts = "2026-01-25"
	id := b.budget(b.Alice, []ledger.LineInput{line}, b.Joint)
	b.add(b.Joint, "2026-03-24", "-1.00", &b.Fees)
	b.add(b.Joint, "2026-03-25", "-2.00", &b.Fees)
	b.add(b.Joint, "2026-02-26", "-4.00", &b.Fees, func(l *ledger.SplitInput) { l.BudgetShift = 1 })
	b.planned(today, "2026-04-24", "-8.00", &b.Fees)
	b.planned(today, "2026-04-25", "-16.00", &b.Fees)
	b.book = b.at(today)
	v := b.plan("")
	if v.Month.From != "2026-03-25" || v.Month.To != "2026-04-24" || v.Outside.String() != "6.00" || v.OutsidePlanned.String() != "8.00" {
		t.Errorf("month = %+v, outside %s, planned %s", v.Month, v.Outside, v.OutsidePlanned)
	}
	for state, want := range map[string]string{"": "-6.00", "planned": "-8.00"} {
		p, err := b.ListOperations(ctx, b.Alice, ledger.ListFilter{Budget: &id, State: state})
		if err != nil || len(p.Totals) != 1 || p.Totals[0].String() != want {
			t.Errorf("list %q = %v %v, want %s", state, p.Totals, err, want)
		}
	}
}

// Who says what the amount was writes nothing over a change made since.
func TestBudgetLineAmountWas(t *testing.T) {
	b := newBudgetBook(t)
	id := b.budget(b.Alice, []ledger.LineInput{envelope(&b.Food, "spent", "400.00")}, b.Joint)
	line := b.seen(b.Alice, "")[0].Lines[0].ID
	change := func(to, was string) error {
		m, w := amount("CHF", to), amount("CHF", was)
		_, err := b.UpdateBudgetLine(ctx, b.Alice, id, line, ledger.LinePatch{Amount: &m, Was: &w, Date: "2026-04-15"})
		return err
	}
	b.must(change("500.00", "400.00"))
	code(t, change("600.00", "400.00"), "version_conflict")
	if got := b.seen(b.Alice, "")[0].Lines[0].Amount.String(); got != "500.00" {
		t.Errorf("amount = %s, want 500.00", got)
	}
}

// A change says what the amounts were, so that they can be given back exactly, those dated later included,
// and only while nothing else has moved them.
func TestBudgetLineAmountsGivenBack(t *testing.T) {
	b := newBudgetBook(t)
	b.must(b.SetAccess(ctx, b.Alice, b.Joint, b.Bruno.User, ledger.LevelRead))
	id := b.budget(b.Alice, []ledger.LineInput{envelope(&b.Food, "spent", "400.00")}, b.Joint)
	b.must(b.ShareBudget(ctx, b.Alice, id, []uuid.UUID{b.Bruno.User}))
	line := b.seen(b.Alice, "")[0].Lines[0].ID
	change := func(who store.Who, p ledger.LinePatch) (*ledger.LineAmounts, error) {
		return b.UpdateBudgetLine(ctx, who, id, line, p)
	}
	set := func(day, to, was string) (*ledger.LineAmounts, error) {
		m, w := amount("CHF", to), amount("CHF", was)
		return change(b.Alice, ledger.LinePatch{Amount: &m, Was: &w, Date: ledger.Date(day)})
	}
	figures := func() (out string) {
		for _, day := range []string{"2026-04-15", "2026-07-15"} {
			out += b.seen(b.Alice, day)[0].Lines[0].Amount.String() + " "
		}
		for _, a := range b.seen(b.Alice, "2026-04-15")[0].Lines[0].Later {
			out += string(a.From) + "=" + a.Amount.String()
		}
		return out
	}
	_, err := set("2026-06-15", "750.00", "400.00")
	b.must(err)
	if got := figures(); got != "400.00 750.00 2026-06-01=750.00" {
		t.Fatalf("before: %s", got)
	}

	done, err := set("2026-04-15", "500.00", "400.00")
	b.must(err)
	if got := figures(); got != "500.00 500.00 " {
		t.Fatalf("changed: %s", got)
	}
	back := ledger.LinePatch{Amounts: done.Previous, Replacing: done.Amounts}
	_, err = change(b.Bruno, back)
	code(t, err, "forbidden")
	_, err = change(b.Alice, ledger.LinePatch{Amounts: []ledger.LineAmount{{From: "2026-01-01", Amount: amount("EUR", "1.00")}}, Replacing: done.Amounts})
	code(t, err, "currency_mismatch")
	_, err = change(b.Alice, ledger.LinePatch{Amounts: []ledger.LineAmount{{From: "2026-01-15", Amount: amount("CHF", "1.00")}}, Replacing: done.Amounts})
	code(t, err, "invalid_request")
	_, err = change(b.Alice, ledger.LinePatch{Amounts: done.Previous})
	code(t, err, "invalid_request")
	_, err = change(b.Alice, back)
	b.must(err)
	if got := figures(); got != "400.00 750.00 2026-06-01=750.00" {
		t.Fatalf("given back: %s", got)
	}

	// Somebody changes a later period between the change and its undo: nothing is written.
	done, err = set("2026-04-15", "500.00", "400.00")
	b.must(err)
	_, err = set("2026-07-15", "900.00", "500.00")
	b.must(err)
	_, err = change(b.Alice, ledger.LinePatch{Amounts: done.Previous, Replacing: done.Amounts})
	code(t, err, "version_conflict")
	if got := figures(); got != "500.00 900.00 2026-07-01=900.00" {
		t.Errorf("after the refusal: %s", got)
	}
}
