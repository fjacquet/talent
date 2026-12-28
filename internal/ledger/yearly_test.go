package ledger_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/fjacquet/talent/internal/ledger"
)

// The year on one page repeats the figures of the reports, and compares with the year before only when
// the books hold the whole of it.
func TestYearRepeatsTheReports(t *testing.T) {
	b := newBudgetBook(t) // 15 April 2026; the accounts open on testdb.Opening
	b.add(b.Joint, "2026-01-10", "-120.00", &b.Food)
	b.add(b.Joint, "2026-02-10", "4000.00", &b.salary)
	secret := b.spend(b.Private, "-777.00")
	secret.OperatedOn, secret.Payee = date("2026-02-11"), "Surgeon"
	b.create(b.Alice, secret)
	b.book = b.at("2027-03-01T10:00:00Z")

	year, err := b.Year(ctx, b.Alice, 2026)
	b.must(err)
	same := func(got, want any) {
		t.Helper()
		a, err := json.Marshal(got)
		b.must(err)
		c, err := json.Marshal(want)
		b.must(err)
		if string(a) != string(c) {
			t.Fatalf("\n got %s\nwant %s", a, c)
		}
	}
	summary, err := b.Summary(ctx, b.Alice, "2026-01-01", "2026-12-31")
	b.must(err)
	same(year.Flows, summary)
	spending, err := b.Spending(ctx, b.Alice, ledger.SpendingQuery{From: "2026-01-01", To: "2026-12-31", By: "category"})
	b.must(err)
	same(year.Categories, spending)
	worth, err := b.NetWorth(ctx, b.Alice, ledger.NetWorthQuery{From: "2026-12-31", To: "2026-12-31", Step: "day"})
	b.must(err)
	same(year.WorthEnd, worth)
	if year.Provisional || year.Before != nil {
		t.Fatalf("%+v: 2025 is not in the books", year)
	}
	in := cash("CHF", "0")
	in.Name, in.OpeningDate = "Late in 2026", "2026-05-01"
	_, err = b.CreateAccount(ctx, b.Alice, in)
	b.must(err)
	now, err := b.Year(ctx, b.Alice, 2027)
	b.must(err)
	if !now.Provisional || now.Before == nil {
		t.Fatalf("%+v: 2026 is", now)
	}
	if len(now.BeforeStarted) != 1 || now.BeforeStarted[0].Name != "Late in 2026" || len(year.BeforeStarted) != 0 {
		t.Fatalf("begun in the year before = %+v, %+v", now.BeforeStarted, year.BeforeStarted)
	}
	// Bruno does not read the private account: nothing of it, its name neither.
	of, err := b.Year(ctx, b.Bruno, 2026)
	b.must(err)
	text, err := json.Marshal(of)
	b.must(err)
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
