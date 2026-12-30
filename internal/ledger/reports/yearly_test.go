package reports_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/reports"
)

// The year on one page repeats the figures of the reports, and compares with the year before only when
// the books hold the whole of it.
func TestYearRepeatsTheReports(t *testing.T) {
	b := ledgertest.NewBudgetBook(t) // 15 April 2026; the accounts open on testdb.Opening
	b.Add(b.Joint, "2026-01-10", "-120.00", &b.Food)
	b.Add(b.Joint, "2026-02-10", "4000.00", &b.Salary)
	secret := b.Spend(b.Private, "-777.00")
	secret.OperatedOn, secret.Payee = ledgertest.Date("2026-02-11"), "Surgeon"
	b.Create(b.Alice, secret)
	b.Book = b.At("2027-03-01T10:00:00Z")

	year, err := b.Reports.Year(ctx, b.Alice, 2026)
	b.Must(err)
	same := func(got, want any) {
		t.Helper()
		a, err := json.Marshal(got)
		b.Must(err)
		c, err := json.Marshal(want)
		b.Must(err)
		if string(a) != string(c) {
			t.Fatalf("\n got %s\nwant %s", a, c)
		}
	}
	summary, err := b.Entries.Summary(ctx, b.Alice, "2026-01-01", "2026-12-31")
	b.Must(err)
	same(year.Flows, summary)
	spending, err := b.Reports.Spending(ctx, b.Alice, reports.SpendingQuery{From: "2026-01-01", To: "2026-12-31", By: "category"})
	b.Must(err)
	same(year.Categories, spending)
	worth, err := b.Reports.NetWorth(ctx, b.Alice, reports.NetWorthQuery{From: "2026-12-31", To: "2026-12-31", Step: "day"})
	b.Must(err)
	same(year.WorthEnd, worth)
	if year.Provisional || year.Before != nil {
		t.Fatalf("%+v: 2025 is not in the books", year)
	}
	in := ledgertest.Cash("CHF", "0")
	in.Name, in.OpeningDate = "Late in 2026", "2026-05-01"
	_, err = b.Accounts.CreateAccount(ctx, b.Alice, in)
	b.Must(err)
	now, err := b.Reports.Year(ctx, b.Alice, 2027)
	b.Must(err)
	if !now.Provisional || now.Before == nil {
		t.Fatalf("%+v: 2026 is", now)
	}
	if len(now.BeforeStarted) != 1 || now.BeforeStarted[0].Name != "Late in 2026" || len(year.BeforeStarted) != 0 {
		t.Fatalf("begun in the year before = %+v, %+v", now.BeforeStarted, year.BeforeStarted)
	}
	// Bruno does not read the private account: nothing of it, its name neither.
	of, err := b.Reports.Year(ctx, b.Bruno, 2026)
	b.Must(err)
	text, err := json.Marshal(of)
	b.Must(err)
	// The joint account alone: 120 of food.
	if got := of.Flows.Currencies[0].Spent.String(); got != "120.00" {
		t.Errorf("Bruno spent %s", got)
	}
	for _, hidden := range []string{b.Private.String(), "Surgeon", "777.00"} {
		if strings.Contains(string(text), hidden) {
			t.Errorf("Bruno is told %q: %s", hidden, text)
		}
	}
}
