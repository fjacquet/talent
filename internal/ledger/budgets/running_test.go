package budgets_test

import (
	"slices"
	"testing"
	"uuid"

	"github.com/cockroachdb/apd/v3"
	"github.com/fjacquet/talent/internal/ledger/budgets"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/reports"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
)

func running(b ledgertest.Book, who store.Who, q budgets.RunningQuery) budgets.Running {
	b.T.Helper()
	out, err := b.Budgets.RunningTotal(ctx, who, q)
	b.Must(err)
	return out
}

// curve is the points as "date amount".
func curve(r budgets.Running) (s []string) {
	for _, p := range r.Points {
		s = append(s, string(p.Date)+" "+p.Balance.String())
	}
	return s
}

func end(t *testing.T, r budgets.Running) string {
	t.Helper()
	if len(r.Points) == 0 {
		t.Fatalf("no point: %+v", r)
	}
	return r.Points[len(r.Points)-1].Balance.String()
}

// The last point is what the report and the operation list say for the same filters; a refund lowers
// the line.
func TestRunningTotalEndsAtTheReport(t *testing.T) {
	b := ledgertest.NewBudgetBook(t) // the clock says 2026-04-15
	b.Add(b.Joint, "2026-04-01", "-60.00", &b.Food)
	b.Add(b.Joint, "2026-04-03", "-40.00", &b.Veg)
	b.Add(b.Joint, "2026-04-05", "10.00", &b.Veg) // refund
	b.Add(b.Joint, "2026-04-06", "-500.00", &b.Food, func(l *entries.SplitInput) { l.Excluded = true })
	b.Add(b.Joint, "2026-04-07", "-7.00", nil)
	b.Add(b.Joint, "2026-04-07", "2.00", nil) // received, without a category
	// Of an operation of two categories, the line of the category alone.
	in := b.Spend(b.Joint, "-50.00")
	in.OperatedOn = ledgertest.Date("2026-04-09")
	in.Splits = []entries.SplitInput{{Category: &b.Food, Amount: ledgertest.Amount("CHF", "-30.00")}, {Category: &b.Fees, Amount: ledgertest.Amount("CHF", "-20.00")}}
	b.Create(b.Alice, in)
	b.Add(b.Joint, "2026-04-15", "-1.00", &b.Food)   // today
	b.Add(b.Joint, "2026-04-16", "-9.00", &b.Food)   // tomorrow, posted all the same
	b.Add(b.Joint, "2026-04-17", "-800.00", &b.Food) // later: planned

	q := budgets.RunningQuery{From: "2026-04-01", To: "2026-04-30", Category: &b.Food, Subcategories: true, Side: "spent", Currency: "CHF"}
	got := running(b.Book, b.Alice, q)
	want := []string{"2026-04-01 60.00", "2026-04-02 60.00", "2026-04-03 100.00", "2026-04-04 100.00", "2026-04-05 90.00",
		"2026-04-06 90.00", "2026-04-07 90.00", "2026-04-08 90.00", "2026-04-09 120.00", "2026-04-10 120.00", "2026-04-11 120.00",
		"2026-04-12 120.00", "2026-04-13 120.00", "2026-04-14 120.00", "2026-04-15 130.00"}
	if !slices.Equal(curve(got), want) || got.From != "2026-04-01" || got.To != "2026-04-15" || got.Planned != nil {
		t.Fatalf("%q %+v", curve(got), got)
	}
	report := b.SpendingOf(b.Alice, reports.SpendingQuery{From: q.From, To: q.To, By: "category", Category: &b.Food})
	if total := report.Currencies[0].Spent.Total.String(); end(t, got) != total {
		t.Errorf("end %s, report %s", end(t, got), total)
	}
	for _, c := range []budgets.RunningQuery{
		q,
		{Category: &b.Food, Side: "spent", Currency: "CHF"}, // its own lines alone
		{Uncategorized: true, Side: "spent", Currency: "CHF"},
		{Uncategorized: true, Side: "received", Currency: "CHF"},
	} {
		page, err := b.Entries.ListOperations(ctx, b.Alice, entries.ListFilter{From: c.From, To: c.To, Category: c.Category,
			Subcategories: c.Subcategories, Uncategorized: c.Uncategorized, Side: c.Side, Currency: c.Currency})
		b.Must(err)
		total := page.Totals[0]
		if c.Side == "spent" {
			total = total.Neg()
		}
		if got := end(t, running(b.Book, b.Alice, c)); got != total.String() {
			t.Errorf("%+v: end %s, list %s", c, got, total)
		}
	}
	// Without a start, it begins with the first operation of the selection.
	if got := running(b.Book, b.Alice, budgets.RunningQuery{Category: &b.Veg, Side: "spent", Currency: "CHF"}); got.From != "2026-04-03" ||
		got.To != "2026-04-15" || len(got.Points) != 13 || end(t, got) != "30.00" {
		t.Errorf("veg = %+v %q", got, curve(got))
	}
	for _, none := range []budgets.RunningQuery{
		{Category: &b.Salary, Side: "received", Currency: "CHF"},
		{Category: &b.Food, Side: "spent", Currency: "EUR"},
		{From: "2026-05-01", Category: &b.Food, Side: "spent", Currency: "CHF"},
	} {
		if got := running(b.Book, b.Alice, none); got.Points == nil || len(got.Points) != 0 {
			t.Errorf("%+v: %+v", none, got)
		}
	}
	for _, bad := range []budgets.RunningQuery{
		{Side: "spent", Currency: "CHF"},
		{Category: &b.Food, Currency: "CHF"},
		{Category: &b.Food, Side: "spent"},
		{Category: &b.Food, Side: "spent", Currency: "CHF", From: "x"},
		{Line: &b.Food},
		{Budget: &b.Food},
	} {
		_, err := b.Budgets.RunningTotal(ctx, b.Alice, bad)
		ledgertest.Code(t, err, "invalid_request")
	}
}

// Over 401 days the points are a week apart, and still end at the total.
func TestRunningTotalOfALongPeriod(t *testing.T) {
	b := ledgertest.NewBudgetBook(t)
	b.Add(b.Joint, "2025-03-11", "-5.00", &b.Food)
	b.Add(b.Joint, "2026-04-15", "-7.00", &b.Food)
	got := running(b.Book, b.Alice, budgets.RunningQuery{From: "2025-03-11", Category: &b.Food, Side: "spent", Currency: "CHF"})
	if len(got.Points) != 58 || got.Points[0].Date != "2025-03-12" || got.Points[0].Balance.String() != "5.00" ||
		got.Points[57].Date != "2026-04-15" || end(t, got) != "12.00" {
		t.Fatalf("%q", curve(got))
	}
}

// The last point is what the budget shows as spent, shifted lines on the first and last days of the
// period; Planned is the amount and what is carried over.
func TestRunningTotalOfABudgetLine(t *testing.T) {
	b := ledgertest.NewBudgetBook(t)
	b.Book = b.At("2026-06-15T10:00:00Z")
	b.Add(b.Joint, "2026-03-10", "-70.00", &b.Food)
	b.Add(b.Joint, "2026-03-30", "-11.00", &b.Food, func(l *entries.SplitInput) { l.BudgetShift = 1 })
	b.Add(b.Joint, "2026-04-02", "-40.00", &b.Veg)
	b.Add(b.Joint, "2026-05-02", "-13.00", &b.Food, func(l *entries.SplitInput) { l.BudgetShift = -1 })
	b.Add(b.Joint, "2026-04-07", "-25.00", &b.Fees)
	line := ledgertest.Envelope(&b.Food, "spent", "100.00")
	line.Carry = true
	id := b.Budget(b.Alice, []budgets.LineInput{line}, b.Joint)
	l := b.Seen(b.Alice, "2026-04-15")[0].Lines[0]
	got := running(b.Book, b.Alice, budgets.RunningQuery{Budget: &id, Line: &l.ID, Date: "2026-04-15"})
	// 100 a month since January, of which March spent 70: 230 are carried over.
	if got.From != "2026-04-01" || got.To != "2026-04-30" || len(got.Points) != 30 || got.Planned == nil || got.Planned.String() != "330.00" ||
		curve(got)[0] != "2026-04-01 11.00" || curve(got)[28] != "2026-04-29 51.00" || curve(got)[29] != "2026-04-30 64.00" {
		t.Fatalf("%+v %v %q", got, got.Planned, curve(got))
	}
	if end(t, got) != l.Spent.String() {
		t.Errorf("end %s, budget %s", end(t, got), l.Spent)
	}
	// Under way, it stops today.
	now := running(b.Book, b.Alice, budgets.RunningQuery{Budget: &id, Line: &l.ID})
	// Nothing spent yet: the period has begun all the same, at zero under its planned amount.
	if now.From != "2026-06-01" || now.To != "2026-06-15" || len(now.Points) != 15 || end(t, now) != "0.00" || now.Planned == nil || now.Months != nil {
		t.Errorf("June = %+v", now)
	}
	b.Add(b.Joint, "2026-06-03", "-4.00", &b.Food)
	if now = running(b.Book, b.Alice, budgets.RunningQuery{Budget: &id, Line: &l.ID}); len(now.Points) != 15 || end(t, now) != "4.00" {
		t.Errorf("June = %q", curve(now))
	}
}

// Amounts are of what one reads, and a budget not seen, or a line of another, is missing: with the Go
// checks and without.
func TestRunningTotalHidesWhatOneDoesNotRead(t *testing.T) {
	b := ledgertest.NewBudgetBook(t)
	b.Add(b.Joint, "2026-04-01", "-60.00", &b.Food)
	b.Add(b.Private, "2026-04-02", "-300.00", &b.Food)
	id := b.Budget(b.Alice, []budgets.LineInput{ledgertest.Envelope(&b.Food, "spent", "400.00")}, b.Joint)
	other := b.Budget(b.Alice, []budgets.LineInput{ledgertest.Envelope(&b.Food, "spent", "1.00")}, b.Private)
	line := func(budget uuid.UUID) uuid.UUID {
		for _, v := range b.Seen(b.Alice, "") {
			if v.ID == budget {
				return v.Lines[0].ID
			}
		}
		t.Fatal("no budget")
		return uuid.Nil()
	}
	mine, theirs := line(id), line(other)
	b.Must(b.Budgets.ShareBudget(ctx, b.Alice, id, []uuid.UUID{b.Bruno.User}))
	category := budgets.RunningQuery{Category: &b.Food, Side: "spent", Currency: "CHF"}
	budget := budgets.RunningQuery{Budget: &id, Line: &mine}
	for _, skip := range []bool{false, true} {
		b.SetSkipAccessChecks(skip)
		if got := end(t, running(b.Book, b.Bruno, category)); got != "60.00" {
			t.Errorf("skip %v: Bruno counts %s", skip, got)
		}
		among := category
		among.Among = []uuid.UUID{b.Private}
		if got := running(b.Book, b.Bruno, among); len(got.Points) != 0 {
			t.Errorf("skip %v: the private account gives %+v", skip, got)
		}
		if got := end(t, running(b.Book, b.Bruno, budget)); got != "60.00" {
			t.Errorf("skip %v: Bruno's budget counts %s", skip, got)
		}
		for _, q := range []budgets.RunningQuery{{Budget: &other, Line: &theirs}, {Budget: &id, Line: &theirs}} {
			_, err := b.Budgets.RunningTotal(ctx, b.Bruno, q)
			ledgertest.Code(t, err, "not_found")
		}
	}
	b.SetSkipAccessChecks(false)
	b.Must(b.Budgets.ShareBudget(ctx, b.Alice, id, nil))
	_, err := b.Budgets.RunningTotal(ctx, b.Bruno, budget)
	ledgertest.Code(t, err, "not_found")
}

func TestRunningTotalBounds(t *testing.T) {
	b := ledgertest.NewBudgetBook(t) // the clock says 2026-04-15
	b.Add(b.Joint, "2026-03-02", "-10.00", &b.Food)
	b.Add(b.Joint, "2026-04-02", "-20.00", &b.Food)
	q := budgets.RunningQuery{To: "2026-03-31", Category: &b.Food, Side: "spent", Currency: "CHF"}
	got := running(b.Book, b.Alice, q)
	page, err := b.Entries.ListOperations(ctx, b.Alice, entries.ListFilter{To: q.To, Category: q.Category, Side: q.Side})
	b.Must(err)
	if got.To != "2026-03-31" || end(t, got) != page.Totals[0].Neg().String() {
		t.Errorf("until March = %+v %q, list %s", got, curve(got), page.Totals[0])
	}
	for _, q := range []budgets.RunningQuery{
		{From: "2026-05-01", Category: &b.Food, Side: "spent", Currency: "CHF"},
		{From: "2026-04-10", To: "2026-04-01", Category: &b.Food, Side: "spent", Currency: "CHF"},
	} {
		if got := running(b.Book, b.Alice, q); got.From != q.From || got.To != q.From || len(got.Points) != 0 {
			t.Errorf("%+v: %+v", q, got)
		}
	}
	b.Add(b.Joint, "2026-04-03", "5000.00", &b.Salary)
	id := b.Budget(b.Alice, []budgets.LineInput{ledgertest.Envelope(&b.Salary, "received", "6000.00")}, b.Joint)
	l := b.Seen(b.Alice, "")[0].Lines[0]
	got = running(b.Book, b.Alice, budgets.RunningQuery{Budget: &id, Line: &l.ID})
	if end(t, got) != "5000.00" || l.Spent.String() != "5000.00" || got.Planned.String() != "6000.00" {
		t.Errorf("received = %+v %q, budget %s", got, curve(got), l.Spent)
	}
}

// Each calendar month of the period has its exact total, however far apart the points are.
func TestRunningTotalByMonth(t *testing.T) {
	b := ledgertest.NewBudgetBook(t) // the clock says 2026-04-15
	b.Add(b.Joint, "2023-05-10", "-3.00", &b.Food)
	b.Add(b.Joint, "2025-03-11", "-5.00", &b.Food)
	b.Add(b.Joint, "2025-03-31", "-1.00", &b.Food)
	b.Add(b.Joint, "2025-04-01", "-2.00", &b.Food)
	b.Add(b.Joint, "2025-06-02", "-4.00", &b.Food)
	b.Add(b.Joint, "2025-06-03", "20.00", &b.Food) // refund
	b.Add(b.Joint, "2026-04-16", "-7.00", &b.Food) // tomorrow: in the month of today
	for _, c := range []struct {
		from   terms.Date
		months int
	}{{"2025-03-11", 14}, {"2023-04-16", 37}} {
		got := running(b.Book, b.Alice, budgets.RunningQuery{From: c.from, Category: &b.Food, Side: "spent", Currency: "CHF"})
		of := map[string]string{}
		sum := new(apd.Decimal)
		for _, m := range got.Months {
			of[m.Month] = m.Total.String()
			_, err := apd.BaseContext.WithPrecision(38).Add(sum, sum, &m.Total.Amount)
			b.Must(err)
		}
		if len(got.Months) != c.months || got.Months[0].Month != string(c.from)[:7] || got.Months[c.months-1].Month != "2026-04" {
			t.Fatalf("from %s: %d months %v", c.from, len(got.Months), of)
		}
		last, _ := money.Parse(sum.Text('f'), "CHF")
		if last.String() != end(t, got) {
			t.Errorf("from %s: months add up to %s, the line ends at %s", c.from, last, end(t, got))
		}
		for month, want := range map[string]string{"2025-03": "6.00", "2025-04": "2.00", "2025-05": "0.00", "2025-06": "-16.00", "2026-04": "7.00"} {
			if of[month] != want {
				t.Errorf("from %s: %s = %s, want %s", c.from, month, of[month], want)
			}
		}
	}
	if got := running(b.Book, b.Alice, budgets.RunningQuery{Category: &b.Salary, Side: "received", Currency: "CHF"}); got.Months != nil {
		t.Errorf("nothing = %+v", got.Months)
	}
}

// Months are given for as many as the line has points at most: a day typed far in the past gives none.
func TestRunningTotalOfTooManyMonths(t *testing.T) {
	b := ledgertest.NewBudgetBook(t) // the clock says 2026-04-15
	b.Add(b.Joint, "2026-04-01", "-5.00", &b.Food)
	for from, months := range map[terms.Date]int{"1993-01-01": 400, "1992-12-31": 0} {
		got := running(b.Book, b.Alice, budgets.RunningQuery{From: from, Category: &b.Food, Side: "spent", Currency: "CHF"})
		if len(got.Months) != months || end(t, got) != "5.00" {
			t.Errorf("from %s: %d months, want %d", from, len(got.Months), months)
		}
	}
}
