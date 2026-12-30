package ledger_test

import (
	"errors"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
)

// A saved report is its author's alone, and an account they no longer read leaves it without a word.
func TestSavedReports(t *testing.T) {
	b := ledgertest.New(t)
	back := 1
	accounts := []uuid.UUID{b.Joint, b.Savings, b.Savings}
	in := ledger.ReportSettings{Name: " Groceries ", Period: "month", Back: &back, Side: "spent", By: "payee",
		Compare: "year", Accounts: &accounts}
	_, err := b.SaveReport(ctx, b.Bruno, in)
	ledgertest.Code(t, err, "forbidden") // of the savings he has the balance alone
	hidden := in
	hidden.Accounts = &[]uuid.UUID{b.Private}
	_, err = b.SaveReport(ctx, b.Bruno, hidden)
	ledgertest.Code(t, err, "not_found")
	id, err := b.SaveReport(ctx, b.Alice, in)
	b.Must(err)
	list, err := b.SavedReports(ctx, b.Alice)
	b.Must(err)
	if len(list) != 1 || list[0].Name != "Groceries" || *list[0].Back != 1 || list[0].Compare != "year" || len(*list[0].Accounts) != 2 {
		t.Fatalf("saved = %+v", list)
	}
	if others, err := b.SavedReports(ctx, b.Bruno); err != nil || len(others) != 0 {
		t.Fatalf("Bruno sees %+v, %v", others, err)
	}
	ledgertest.Code(t, b.RenameReport(ctx, b.Bruno, id, "Mine"), "not_found")
	ledgertest.Code(t, b.DeleteReport(ctx, b.Bruno, id), "not_found")

	// Bruno saves the joint account, then only has its balance: it leaves his report, which stays about it.
	joint := []uuid.UUID{b.Joint}
	_, err = b.SaveReport(ctx, b.Bruno, ledger.ReportSettings{Name: "Ours", Period: "free", From: "2026-01-01", To: "2026-02-01",
		Side: "spent", By: "category", Accounts: &joint})
	b.Must(err)
	b.Must(b.SetAccess(ctx, b.Alice, b.Joint, b.Bruno.User, ledger.LevelBalance))
	list, err = b.SavedReports(ctx, b.Bruno)
	b.Must(err)
	if len(list) != 1 || list[0].Accounts == nil || len(*list[0].Accounts) != 0 {
		t.Fatalf("Bruno has %+v", list)
	}

	b.Must(b.RenameReport(ctx, b.Alice, id, "Renamed"))
	list, err = b.SavedReports(ctx, b.Alice)
	b.Must(err)
	if list[0].Name != "Renamed" || len(*list[0].Accounts) != 2 {
		t.Fatalf("renamed = %+v", list)
	}
	b.Must(b.DeleteReport(ctx, b.Alice, id))
	ledgertest.Code(t, b.DeleteReport(ctx, b.Alice, id), "not_found")
}

// What makes no sense is refused, a relative period and a fixed one never both.
func TestSavedReportRefusals(t *testing.T) {
	b := ledgertest.New(t)
	back := 0
	ok := ledger.ReportSettings{Name: "n", Period: "month", Back: &back, Side: "spent", By: "category"}
	for field, change := range map[string]func(*ledger.ReportSettings){
		"name":   func(r *ledger.ReportSettings) { r.Name = " " },
		"period": func(r *ledger.ReportSettings) { r.Period = "week" },
		"from":   func(r *ledger.ReportSettings) { r.Back = nil },
		"back":   func(r *ledger.ReportSettings) { r.From = "2026-01-01" },
		"to": func(r *ledger.ReportSettings) {
			r.Period, r.Back, r.From = "free", nil, "2026-02-01"
			r.To = "2026-01-01"
		},
		"compare":     func(r *ledger.ReportSettings) { r.Compare = "decade" },
		"account_ids": func(r *ledger.ReportSettings) { r.Accounts = &[]uuid.UUID{} },
	} {
		in := ok
		change(&in)
		_, err := b.SaveReport(ctx, b.Alice, in)
		var refused *ledger.ErrRule
		if !errors.As(err, &refused) || refused.Field != field {
			t.Errorf("%s: refusal = %v", field, err)
		}
	}
}

// Only the chosen accounts count, in the report and in the list behind a figure; an unread one adds nothing.
func TestReportAmongAccounts(t *testing.T) {
	b := ledgertest.NewBudgetBook(t)
	b.Add(b.Joint, "2026-04-01", "-60.00", &b.Food)
	b.Add(b.Savings, "2026-04-01", "-5.00", &b.Food)
	b.Add(b.Private, "2026-04-01", "-7.00", &b.Food)
	got := b.SpendingOf(b.Alice, ledger.SpendingQuery{By: "category", Among: []uuid.UUID{b.Joint, b.Savings}})
	if total := got.Currencies[0].Spent.Total.String(); total != "65.00" {
		t.Errorf("total = %s", total)
	}
	page, err := b.ListOperations(ctx, b.Alice, ledger.ListFilter{Among: []uuid.UUID{b.Joint, b.Savings}, Side: "spent"})
	b.Must(err)
	if page.Count != 2 {
		t.Errorf("count = %d", page.Count)
	}
	if got := b.SpendingOf(b.Bruno, ledger.SpendingQuery{By: "category", Among: []uuid.UUID{b.Private}}); len(got.Currencies) != 0 {
		t.Errorf("Bruno reads %+v", got)
	}
}
