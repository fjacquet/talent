package ledger_test

import (
	"reflect"
	"slices"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/money"
)

// mark makes account a savings account with that mark, as Alice.
func (b book) mark(account uuid.UUID, pension string) {
	b.t.Helper()
	_, err := b.UpdateAccount(ctx, b.Alice, account, ledger.AccountPatch{Type: new("savings"), Pension: &pension})
	b.must(err)
}

func amounts(list []money.Money) (s []string) {
	for _, m := range list {
		s = append(s, m.String()+" "+m.Currency)
	}
	return s
}

func TestPensionAccountIsOutOfTheTotal(t *testing.T) {
	b := newBook(t)
	// Private 1000, Joint 500, Savings 2000 in CHF.
	b.mark(b.Savings, "2")

	check := func(who string, list ledger.Accounts, total, pension []string) {
		t.Helper()
		if !slices.Equal(totals(list)[:1], total) || !slices.Equal(amounts(list.Pension), pension) {
			t.Fatalf("%s: totals %v pension %v", who, totals(list), amounts(list.Pension))
		}
	}
	check("marked", b.accounts(b.Alice), []string{"1500.00 CHF"}, []string{"2000.00 CHF"})
	situation, err := b.Situation(ctx, b.Alice)
	b.must(err)
	worth, err := b.NetWorth(ctx, b.Alice, ledger.NetWorthQuery{Step: "month"})
	b.must(err)
	forecast, err := b.Forecast(ctx, b.Alice, 3)
	b.must(err)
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
	b.must(b.SetView(ctx, b.Alice, []ledger.View{{Account: b.Savings, InTotal: new(true)}}))
	check("put back", b.accounts(b.Alice), []string{"3500.00 CHF"}, nil)
	if list := b.accounts(b.Bruno); find(t, list, b.Savings).InTotal || !slices.Equal(amounts(list.Pension), []string{"2000.00 CHF"}) {
		t.Fatalf("Bruno = %+v", list)
	}

	// Only on an account that saves, whichever of the two changes.
	for _, patch := range []ledger.AccountPatch{{Pension: new("1")}, {Type: new("current")}} {
		_, err = b.UpdateAccount(ctx, b.Alice, b.Savings, patch)
		code(t, err, "invalid_request")
	}
	_, err = b.UpdateAccount(ctx, b.Alice, b.Joint, ledger.AccountPatch{Pension: new("3a")})
	code(t, err, "invalid_request")
	in := cash("CHF", "0")
	in.Pension = "3a"
	_, err = b.CreateAccount(ctx, b.Alice, in)
	code(t, err, "invalid_request")

	// Removing the mark gives the account back to the total.
	_, err = b.UpdateAccount(ctx, b.Alice, b.Savings, ledger.AccountPatch{Pension: new("")})
	b.must(err)
	if list := b.accounts(b.Bruno); !find(t, list, b.Savings).InTotal || len(list.Pension) != 0 {
		t.Fatalf("Bruno = %+v", list)
	}
}

// Both have arranged their accounts before the mark, and neither chose to count this one.
func TestMarkingLaterMovesEveryone(t *testing.T) {
	b := newBook(t)
	// The screen sends in_total for every account at each saving.
	b.must(b.SetView(ctx, b.Alice, []ledger.View{{Account: b.Joint, Group: "g", InTotal: new(true)}}))
	b.must(b.SetView(ctx, b.Bruno, []ledger.View{{Account: b.Joint, InTotal: new(true)}}))
	b.mark(b.Joint, "3a")
	if find(t, b.accounts(b.Alice), b.Joint).InTotal || find(t, b.accounts(b.Bruno), b.Joint).InTotal {
		t.Fatal("still in a total")
	}
}

func TestContributions(t *testing.T) {
	b := newBook(t)
	open := func(name string) uuid.UUID {
		in := cash("CHF", "0")
		in.Name, in.Type, in.Pension = name, "savings", "3a"
		a, err := b.CreateAccount(ctx, b.Alice, in)
		b.must(err)
		return a.ID
	}
	pillar, other := open("Pillar"), open("Pillar two")
	paid := func(who string, year int, list []ledger.Contribution, account uuid.UUID, want, ceiling string, alone bool) {
		t.Helper()
		for _, c := range list {
			if !slices.Contains(c.Accounts, account) {
				continue
			}
			got := ""
			if c.Ceiling != nil {
				got = c.Ceiling.String()
			}
			if c.Paid.String() != want || got != ceiling || (c.User != uuid.Nil()) == alone {
				t.Fatalf("%s %d = %s of %q, user %s", who, year, c.Paid, got, c.User)
			}
			return
		}
		t.Fatalf("%s %d: account missing from %+v", who, year, list)
	}
	read := func(year int) []ledger.Contribution {
		t.Helper()
		out, err := b.Pension(ctx, b.Alice, year)
		b.must(err)
		return out.Contributions
	}
	send := func(from, to uuid.UUID, amount string) {
		in := chf(from, to, amount)
		in.Date = "2026-03-01"
		b.transfer(b.Alice, in)
	}

	send(b.Private, pillar, "2000.00")
	send(b.Private, pillar, "2000.00")
	paid("two payments", 2026, read(2026), pillar, "4000.00", "7258.00", false)
	send(pillar, b.Private, "500.00")
	paid("a return", 2026, read(2026), pillar, "3500.00", "7258.00", false)
	// Between two 3a, and an interest: nothing changes, and the two accounts are one person's.
	send(pillar, other, "1000.00")
	b.operation(pillar, "CHF", "12.00", "posted", true, nil, nil)
	paid("3a to 3a", 2026, read(2026), pillar, "3500.00", "7258.00", false)
	paid("3a to 3a", 2026, read(2026), other, "3500.00", "7258.00", false)
	// A year the file does not have: what was paid, without a ceiling.
	paid("no ceiling", 2024, read(2024), pillar, "0.00", "", false)

	// The other side is still awaited: counted.
	awaited := b.operation(other, "CHF", "100.00", "posted", false, nil, nil)
	b.exec(b.Alice, "UPDATE split SET kind = 'transfer', transfer_id = $2, category_id = NULL WHERE operation_id = $1", awaited, uuid.NewV7())
	paid("awaited", 2026, read(2026), other, "3600.00", "7258.00", false)

	// Bruno reads one of the two 3a and not the other: what came from it counts, and he is told neither
	// whose account it is nor a ceiling. At the balance level he is told nothing.
	b.must(b.SetAccess(ctx, b.Alice, other, b.Bruno.User, 2))
	b.must(b.SetAccess(ctx, b.Alice, pillar, b.Bruno.User, 1))
	out, err := b.Pension(ctx, b.Bruno, 2026)
	b.must(err)
	if len(out.Contributions) != 1 {
		t.Fatalf("Bruno = %+v", out.Contributions)
	}
	paid("Bruno", 2026, out.Contributions, other, "1100.00", "", true)
	// The database alone says the same.
	b.SkipAccessChecks = true
	bare, err := b.Pension(ctx, b.Bruno, 2026)
	b.must(err)
	b.SkipAccessChecks = false
	if !reflect.DeepEqual(bare, out) {
		t.Fatalf("without the Go checks = %+v", bare)
	}

	// Two holders: the account alone, without a person or a ceiling.
	b.must(b.SetAccess(ctx, b.Alice, other, b.Chloe.User, 4))
	// For Alice, who reads both, what came from the other 3a still does not count.
	paid("two holders", 2026, read(2026), other, "100.00", "", true)
	paid("the other", 2026, read(2026), pillar, "3500.00", "7258.00", false)
}
