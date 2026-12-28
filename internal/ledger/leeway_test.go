package ledger

import (
	"fmt"
	"strings"
	"testing"
	"time"
	"uuid"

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
	at := func(on Date, amount, name string) dueEntry {
		return dueEntry{account: current, on: on, amount: chf(amount), name: name}
	}
	move := func(from, to uuid.UUID, on Date, amount string) []dueEntry {
		return []dueEntry{
			{account: from, other: to, transfer: true, on: on, amount: chf("-" + amount)},
			{account: to, other: from, transfer: true, on: on, amount: chf(amount)},
		}
	}
	goal := func(name string, account uuid.UUID, every int, aside, asked string) Goal {
		g := Goal{ID: uuid.NewV7(), Name: name, Account: account, Target: chf("9000"), Every: every}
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

	for _, c := range []struct {
		name     string
		accounts []leewayAccount
		entries  []dueEntry
		goals    []Goal
		want     string
	}{
		{"nothing planned: the end of the month, its last day included", bank,
			[]dueEntry{at("2027-03-31", "-100", "Rent"), at("2027-04-01", "-50", "Later")}, nil,
			"2027-03-31 days=22 left=900.00 per=40.90 balance=1000.00 planned=-100.00"},
		{"a small refund is no salary, and what is due on the day of the income is not before it", bank,
			[]dueEntry{at("2027-03-12", "30", "Refund"), at("2027-03-15", "-200", "Bill"), salary, at("2027-03-25", "-900", "Rent"),
				at("2027-04-25", "4100", "Salary")}, nil,
			"2027-03-25 income=4000.00 days=15 left=830.00 per=55.33 balance=1000.00 planned=30.00 planned=-200.00"},
		// The rule of the document as it is written: alone, a refund is the largest, so it is run to.
		{"a small refund alone is taken for the income", bank, []dueEntry{at("2027-03-12", "30", "Refund")}, nil,
			"2027-03-12 income=30.00 days=2 left=1000.00 per=500.00 balance=1000.00"},
		{"a late income and one due today are named, not counted; a late bill is counted", bank,
			[]dueEntry{at("2027-03-09", "4000", "Salary"), at("2027-03-10", "20", "Refund"), at("2027-03-01", "-100", "Late bill")}, nil,
			"2027-03-31 days=22 left=900.00 per=40.90 late=4000.00 late=20.00 balance=1000.00 planned=-100.00"},
		{"a transfer between counted accounts is nothing; one from outside is no income", []leewayAccount{account(current, "1000"), account(card, "-300")},
			append(append(move(current, card, "2027-03-15", "300"), move(savings, current, "2027-03-20", "5000")...), salary), nil,
			"2027-03-25 income=4000.00 days=15 left=700.00 per=46.66 balance=1000.00 balance=-300.00"},
		{"a transfer to the account of a goal counts towards its effort, once", bank,
			move(current, savings, "2027-03-20", "150"), []Goal{goal("A", savings, 0, "", "100"), goal("B", savings, 0, "", "200")},
			"2027-03-31 days=22 left=700.00 per=31.81 balance=1000.00 planned=-150.00 to_set_aside=-150.00"},
		{"a bill of the name of a provision: the larger of the two", bank,
			[]dueEntry{at("2027-03-20", "-300", " taxes "), at("2027-03-21", "-10", "Insurance")},
			[]Goal{goal("Taxes", current, 3, "200", "50"), goal("Insurance", savings, 12, "999", "80")},
			// Taxes: 300 is more than 250, nothing else is taken. Insurance, elsewhere: 80 is more than 10.
			"2027-03-31 days=22 left=620.00 per=28.18 balance=1000.00 planned=-300.00 planned=-10.00 to_set_aside=-70.00"},
		{"the minimum, and what is set aside on a counted account alone", []leewayAccount{account(current, "1000", "100")},
			nil, []Goal{goal("Here", current, 0, "250", ""), goal("Away", savings, 0, "400", "")},
			"2027-03-31 days=22 left=650.00 per=29.54 balance=1000.00 minimum=-100.00 set_aside=-250.00"},
		{"short: no figure a day", []leewayAccount{account(card, "-120")}, nil, nil,
			"2027-03-31 days=22 left=-120.00 balance=-120.00"},
	} {
		out, err := leeway("CHF", today, c.accounts, c.entries, c.goals)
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
