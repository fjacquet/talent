package ledger_test

import (
	"slices"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/reports"
	"github.com/fjacquet/talent/internal/money"
)

// mark makes account a savings account with that mark, as Alice.
func mark(b ledgertest.Book, account uuid.UUID, pension string) {
	b.T.Helper()
	_, err := b.Accounts.UpdateAccount(ctx, b.Alice, account, accounts.AccountPatch{Type: new("savings"), Pension: &pension})
	b.Must(err)
}

func amounts(list []money.Money) (s []string) {
	for _, m := range list {
		s = append(s, m.String()+" "+m.Currency)
	}
	return s
}

func TestPensionAccountIsOutOfTheTotal(t *testing.T) {
	b := ledgertest.New(t)
	// Private 1000, Joint 500, Savings 2000 in CHF.
	mark(b, b.Savings, "2")

	check := func(who string, list accounts.Accounts, total, pension []string) {
		t.Helper()
		if !slices.Equal(ledgertest.Totals(list)[:1], total) || !slices.Equal(amounts(list.Pension), pension) {
			t.Fatalf("%s: totals %v pension %v", who, ledgertest.Totals(list), amounts(list.Pension))
		}
	}
	check("marked", b.AccountList(b.Alice), []string{"1500.00 CHF"}, []string{"2000.00 CHF"})
	situation, err := b.Reports.Situation(ctx, b.Alice)
	b.Must(err)
	worth, err := b.Reports.NetWorth(ctx, b.Alice, reports.NetWorthQuery{Step: "month"})
	b.Must(err)
	forecast, err := b.Plan.Forecast(ctx, b.Alice, 3)
	b.Must(err)
	points := worth.Currencies[0].Points
	if got := points[len(points)-1].Balance.String(); got != "1500.00" {
		t.Fatalf("net worth = %s", got)
	}
	for _, line := range forecast.Lines {
		if line.Currency == "CHF" && line.Account == nil && line.Today.String() != "1500.00" {
			t.Fatalf("forecast = %s", line.Today)
		}
	}
	// Nothing moved in a month: the change of the total is nil with or without the account, so what
	// counts is that the marked one is not left out as unreadable either.
	if situation.LeftOut != 0 {
		t.Fatalf("situation = %+v", situation)
	}

	// Put back by one person, for that person alone.
	b.Must(b.Accounts.SetView(ctx, b.Alice, []accounts.View{{Account: b.Savings, InTotal: new(true)}}))
	check("put back", b.AccountList(b.Alice), []string{"3500.00 CHF"}, nil)
	if list := b.AccountList(b.Bruno); ledgertest.Find(t, list, b.Savings).InTotal || !slices.Equal(amounts(list.Pension), []string{"2000.00 CHF"}) {
		t.Fatalf("Bruno = %+v", list)
	}

	// Only on an account that saves, whichever of the two changes.
	for _, patch := range []accounts.AccountPatch{{Pension: new("1")}, {Type: new("current")}} {
		_, err = b.Accounts.UpdateAccount(ctx, b.Alice, b.Savings, patch)
		ledgertest.Code(t, err, "invalid_request")
	}
	_, err = b.Accounts.UpdateAccount(ctx, b.Alice, b.Joint, accounts.AccountPatch{Pension: new("3a")})
	ledgertest.Code(t, err, "invalid_request")
	in := ledgertest.Cash("CHF", "0")
	in.Pension = "3a"
	_, err = b.Accounts.CreateAccount(ctx, b.Alice, in)
	ledgertest.Code(t, err, "invalid_request")

	// Removing the mark gives the account back to the total.
	_, err = b.Accounts.UpdateAccount(ctx, b.Alice, b.Savings, accounts.AccountPatch{Pension: new("")})
	b.Must(err)
	if list := b.AccountList(b.Bruno); !ledgertest.Find(t, list, b.Savings).InTotal || len(list.Pension) != 0 {
		t.Fatalf("Bruno = %+v", list)
	}
}

// Both have arranged their accounts before the mark, and neither chose to count this one.
func TestMarkingLaterMovesEveryone(t *testing.T) {
	b := ledgertest.New(t)
	// The screen sends in_total for every account at each saving.
	b.Must(b.Accounts.SetView(ctx, b.Alice, []accounts.View{{Account: b.Joint, Group: "g", InTotal: new(true)}}))
	b.Must(b.Accounts.SetView(ctx, b.Bruno, []accounts.View{{Account: b.Joint, InTotal: new(true)}}))
	mark(b, b.Joint, "3a")
	if ledgertest.Find(t, b.AccountList(b.Alice), b.Joint).InTotal || ledgertest.Find(t, b.AccountList(b.Bruno), b.Joint).InTotal {
		t.Fatal("still in a total")
	}
}
