package ledger

import (
	"fmt"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/budgets"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
)

// What is left until the next income, one rule a case. Today is 10 March 2027.
func TestLeeway(t *testing.T) {
	today := time.Date(2027, 3, 10, 0, 0, 0, 0, time.UTC)
	chf := func(s string) money.Money {
		m, err := money.Parse(s, "CHF")
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	current, card, savings := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	account := func(id uuid.UUID, balance string, minimum ...string) leewayAccount {
		a := leewayAccount{id: id, name: "A", balance: chf(balance)}
		if len(minimum) > 0 {
			m := chf(minimum[0])
			a.minimum = &m
		}
		return a
	}
	bank := []leewayAccount{account(current, "1000")}
	at := func(on terms.Date, amount, name string) dueEntry {
		return dueEntry{account: current, on: on, amount: chf(amount), name: name}
	}
	move := func(from, to uuid.UUID, on terms.Date, amount string) []dueEntry {
		return []dueEntry{
			{account: from, other: to, transfer: true, on: on, amount: chf("-" + amount)},
			{account: to, other: from, transfer: true, on: on, amount: chf(amount)},
		}
	}
	goal := func(name string, account uuid.UUID, every int, aside, asked string) budgets.Goal {
		g := budgets.Goal{ID: uuid.NewV7(), Name: name, Account: account, Target: chf("9000"), Every: every}
		if aside != "" {
			m := chf(aside)
			g.SetAside = &m
		}
		if asked != "" {
			m := chf(asked)
			g.AskedThisMonth = &m
		}
		return g
	}
	salary := at("2027-03-25", "4000", "Salary")
	two := []leewayAccount{account(current, "1000"), account(card, "200")}
	pair := uuid.NewV7()
	half := func(on, other uuid.UUID, day terms.Date, amount string) []dueEntry {
		return []dueEntry{{account: on, other: other, transfer: true, done: true, on: day, amount: chf(amount)}}
	}
	raised := func(g budgets.Goal, by string) budgets.Goal {
		m := chf(by)
		g.Raised, g.SetThisMonth = &m, true
		return g
	}

	for _, c := range []struct {
		name     string
		accounts []leewayAccount
		entries  []dueEntry
		goals    []budgets.Goal
		want     string
		usual    string
		arrived  string
	}{
		{"nothing planned: the end of the month, its last day included", bank,
			[]dueEntry{at("2027-03-31", "-100", "Rent"), at("2027-04-01", "-50", "Later")}, nil,
			"2027-03-31 days=22 left=900.00 per=40.90 balance=1000.00 planned=-100.00", "", ""},
		{"a small refund is no salary, and what is due on the day of the income is not before it", bank,
			[]dueEntry{at("2027-03-12", "30", "Refund"), at("2027-03-15", "-200", "Bill"), salary, at("2027-03-25", "-900", "Rent"),
				at("2027-04-25", "4100", "Salary")}, nil,
			"2027-03-25 income=4000.00 days=15 left=830.00 per=55.33 balance=1000.00 planned=30.00 planned=-200.00", "", ""},
		{"a refund alone is no salary to who is used to one", bank,
			[]dueEntry{at("2027-03-12", "30", "Refund"), at("2027-03-20", "-500", "Bill")}, nil,
			"2027-03-31 days=22 left=530.00 per=24.09 balance=1000.00 planned=30.00 planned=-500.00", "4000", ""},
		{"a bonus to come does not hide the salary", bank, []dueEntry{salary, at("2027-04-28", "10000", "Bonus")}, nil,
			"2027-03-25 income=4000.00 days=15 left=1000.00 per=66.66 balance=1000.00", "4000", ""},
		{"a transfer half done: its other side counts, even after the income", two,
			append(half(current, card, "2027-04-02", "-100"), half(card, current, "2027-03-01", "40")...), nil,
			"2027-03-31 days=22 left=1140.00 per=51.81 balance=1000.00 balance=200.00 planned=40.00 planned=-100.00", "", ""},
		{"the fee of a transfer between counted accounts", two, []dueEntry{
			{account: current, other: card, transfer: true, pair: pair, on: "2027-03-15", amount: chf("-105")},
			{account: card, other: current, transfer: true, pair: pair, on: "2027-03-15", amount: chf("100")}}, nil,
			"2027-03-31 days=22 left=1195.00 per=54.31 balance=1000.00 balance=200.00 fees=-5.00", "", ""},
		{"a transfer that has arrived covers what is not raised yet", bank, nil,
			[]budgets.Goal{raised(goal("Car", savings, 0, "300", ""), "80"), goal("Trip", savings, 0, "100", "120"), goal("Whole", card, 0, "", "10")},
			"2027-03-31 days=22 left=990.00 per=45.00 balance=1000.00 to_set_aside=-10.00", "", "200"},
		{"a transfer all put aside for one goal covers no other, even once the goal is reached", bank, nil,
			[]budgets.Goal{raised(goal("Car", savings, 0, "600", ""), "600"), goal("Trip", savings, 0, "100", "100")},
			"2027-03-31 days=22 left=900.00 per=40.90 balance=1000.00 to_set_aside=-100.00", "", "600"},
		{"an income alone, with no past to compare it to", bank, []dueEntry{at("2027-03-12", "30", "Pocket money")}, nil,
			"2027-03-12 income=30.00 days=2 left=1000.00 per=500.00 balance=1000.00", "", ""},
		{"a late income and one due today are named, not counted; a late bill is counted", bank,
			[]dueEntry{at("2027-03-09", "4000", "Salary"), at("2027-03-10", "20", "Refund"), at("2027-03-01", "-100", "Late bill")}, nil,
			"2027-03-31 days=22 left=900.00 per=40.90 late=4000.00 late=20.00 balance=1000.00 planned=-100.00", "", ""},
		{"a transfer between counted accounts is nothing; one from outside is no income", []leewayAccount{account(current, "1000"), account(card, "-300")},
			append(append(move(current, card, "2027-03-15", "300"), move(savings, current, "2027-03-20", "5000")...), salary), nil,
			"2027-03-25 income=4000.00 days=15 left=700.00 per=46.66 balance=1000.00 balance=-300.00", "", ""},
		{"a transfer to the account of a goal counts towards its effort, once", bank,
			move(current, savings, "2027-03-20", "150"), []budgets.Goal{goal("A", savings, 0, "", "100"), goal("B", savings, 0, "", "200")},
			"2027-03-31 days=22 left=700.00 per=31.81 balance=1000.00 planned=-150.00 to_set_aside=-150.00", "", ""},
		{"a bill of the name of a provision: the larger of the two", bank,
			[]dueEntry{at("2027-03-20", "-300", " taxes "), at("2027-03-21", "-10", "Insurance")},
			[]budgets.Goal{goal("Taxes", current, 3, "200", "50"), goal("Insurance", savings, 12, "999", "80")},
			// Taxes: 300 is more than 250, nothing else is taken. Insurance, elsewhere: 80 is more than 10.
			"2027-03-31 days=22 left=620.00 per=28.18 balance=1000.00 planned=-300.00 planned=-10.00 to_set_aside=-70.00", "", ""},
		{"the minimum, and what is set aside on a counted account alone", []leewayAccount{account(current, "1000", "100")},
			nil, []budgets.Goal{goal("Here", current, 0, "250", ""), goal("Away", savings, 0, "400", "")},
			"2027-03-31 days=22 left=650.00 per=29.54 balance=1000.00 minimum=-100.00 set_aside=-250.00", "", ""},
		{"short: no figure a day", []leewayAccount{account(card, "-120")}, nil, nil,
			"2027-03-31 days=22 left=-120.00 balance=-120.00", "", ""},
	} {
		var usual money.Money
		if c.usual != "" {
			usual = chf(c.usual)
		}
		arrived := map[uuid.UUID]money.Money{}
		if c.arrived != "" {
			arrived[savings] = chf(c.arrived)
		}
		out, err := leeway("CHF", today, c.accounts, c.entries, c.goals, usual, arrived)
		if err != nil {
			t.Fatal(err)
		}
		got := []string{string(out.Until)}
		if out.Income != nil {
			got = append(got, "income="+out.Income.Amount.String())
		}
		got = append(got, fmt.Sprintf("days=%d left=%s", out.Days, out.Left.String()))
		if out.PerDay != nil {
			got = append(got, "per="+out.PerDay.String())
		}
		for _, l := range out.LateIncome {
			got = append(got, "late="+l.Amount.String())
		}
		total := chf("0")
		for _, i := range out.Items {
			got = append(got, i.Kind+"="+i.Amount.String())
			if total, err = total.Add(i.Amount); err != nil {
				t.Fatal(err)
			}
		}
		if total.String() != out.Left.String() {
			t.Errorf("%s: left %s is not the sum of the items %s", c.name, out.Left, total)
		}
		if strings.Join(got, " ") != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, strings.Join(got, " "), c.want)
		}
	}
}

// A regular payment that no series holds is said each time it comes before the income; one that is
// missing, in another currency or on an account that does not count, is not.
func TestLeewayUnscheduled(t *testing.T) {
	here := uuid.NewV7()
	regular := func(account uuid.UUID, currency, amount string, next terms.Date, missing bool) Regular {
		m, err := money.Parse(amount, currency)
		if err != nil {
			t.Fatal(err)
		}
		return Regular{Account: account, Every: 1, Last: m, Next: next, Missing: missing}
	}
	list := []Regular{regular(here, "CHF", "20.00", "2027-03-05", false), regular(here, "CHF", "5.50", "2027-04-25", false),
		regular(here, "CHF", "70.00", "2027-02-01", true), regular(here, "EUR", "9.00", "2027-03-12", false),
		regular(uuid.NewV7(), "CHF", "8.00", "2027-03-12", false)}
	figure := Leeway{Currency: "CHF", Until: "2027-04-25", Income: &LeewayIncome{}}
	got, err := figure.unscheduled(list, []leewayAccount{{id: here}})
	if err != nil || got == nil || got.Count != 1 || got.About.String() != "40.00" {
		t.Fatalf("unscheduled = %+v, %v", got, err)
	}
}
