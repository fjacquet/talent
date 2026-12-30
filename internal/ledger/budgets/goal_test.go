package budgets

import (
	"fmt"
	"testing"
	"time"

	"github.com/cockroachdb/apd/v3"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
)

// One franc counts once: what each goal of an account has saved, from the balance and what was set aside.
func TestShareOut(t *testing.T) {
	today := time.Date(2026, 4, 15, 0, 0, 0, 0, time.UTC)
	chf := func(s string) money.Money {
		m, err := money.Parse(s, "CHF")
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	// A goal of 1000 due in three months, with what is set aside ("" for none).
	goal := func(aside string, due terms.Date) Goal {
		g := Goal{Target: chf("1000")}
		if aside != "" {
			m := chf(aside)
			g.SetAside = &m
		}
		if due != "" {
			g.Due = &due
		}
		return g
	}
	text := func(m *money.Money) string {
		if m == nil {
			return "-"
		}
		return m.String()
	}
	show := func(g Goal) string {
		out := fmt.Sprintf("saved=%s monthly=%s", text(g.Saved), text(g.Monthly))
		if g.Arrival != nil {
			out += " arrival=" + string(*g.Arrival)
		}
		for name, on := range map[string]bool{"reached": g.Reached, "undivided": g.Undivided} {
			if on {
				out += " " + name
			}
		}
		return out
	}
	due := terms.Date("2026-07-15")
	for _, c := range []struct {
		name, balance, past string
		goals               []Goal
		want                []string
		account             string // set aside and left, "" when the account says nothing
	}{
		{"alone", "400", "", []Goal{goal("", due)}, []string{"saved=400.00 monthly=200.00"}, ""},
		{"alone at the pace", "400", "100", []Goal{goal("", "")}, []string{"saved=400.00 monthly=- arrival=2026-10-15"}, ""},
		{"alone with an amount", "900", "", []Goal{goal("100", due)}, []string{"saved=100.00 monthly=300.00"}, ""},
		// 900 to go at the account's 100 a month.
		{"alone with an amount at the pace", "900", "600", []Goal{goal("100", "")}, []string{"saved=100.00 monthly=- arrival=2027-01-15"}, ""},
		{"two", "900", "100", []Goal{goal("400", due), goal("100", "")},
			[]string{"saved=400.00 monthly=200.00", "saved=100.00 monthly=-"}, "500.00 400.00"},
		{"one without an amount", "900", "100", []Goal{goal("400", due), goal("", due)},
			[]string{"saved=400.00 monthly=200.00", "saved=- monthly=- undivided"}, "400.00 500.00"},
		{"beyond the balance", "900", "", []Goal{goal("1000", due), goal("200", due)},
			[]string{"saved=1000.00 monthly=-", "saved=200.00 monthly=266.67"}, "1200.00 -300.00"},
		{"alone beyond the balance", "50", "", []Goal{goal("100", due)}, []string{"saved=100.00 monthly=300.00"}, "100.00 -50.00"},
		{"negative balance", "-50", "", []Goal{goal("", due)}, []string{"saved=-50.00 monthly=350.00"}, ""},
		{"negative balance divided", "-50", "", []Goal{goal("0", due), goal("", due)},
			[]string{"saved=0.00 monthly=333.34", "saved=- monthly=- undivided"}, "0.00 -50.00"},
		{"reached exactly", "1000", "", []Goal{goal("", due)}, []string{"saved=1000.00 monthly=- reached"}, ""},
		{"reached exactly and divided to the last cent", "1500", "", []Goal{goal("1000", due), goal("500", due)},
			[]string{"saved=1000.00 monthly=- reached", "saved=500.00 monthly=166.67"}, "1500.00 0.00"},
	} {
		balance, _, err := apd.NewFromString(c.balance)
		if err != nil {
			t.Fatal(err)
		}
		var past *apd.Decimal
		if c.past != "" {
			past, _, _ = apd.NewFromString(c.past)
		}
		got, account, err := shareOut(c.goals, *balance, past, today)
		if err != nil {
			t.Fatal(err)
		}
		for i, g := range got {
			if show(g) != c.want[i] {
				t.Errorf("%s, goal %d: %s, want %s", c.name, i, show(g), c.want[i])
			}
		}
		said := ""
		if account != nil {
			said = account.SetAside.String() + " " + account.Left.String()
		}
		if said != c.account {
			t.Errorf("%s: account %q, want %q", c.name, said, c.account)
		}
		if c.goals[0].Saved != nil {
			t.Errorf("%s: the goals given were changed", c.name)
		}
	}
}

// A provision alone is not the balance, each currency rounds up to its own decimals, and a month end
// is found again after a short month.
func TestProvisionReckoning(t *testing.T) {
	today := time.Date(2026, 4, 15, 0, 0, 0, 0, time.UTC)
	due := terms.Date("2026-07-15")
	for currency, want := range map[string]string{"JPY": "334", "KWD": "333.334"} {
		target, err := money.Parse("1000", currency)
		if err != nil {
			t.Fatal(err)
		}
		balance, _, _ := apd.NewFromString("5000")
		got, account, err := shareOut([]Goal{{Target: target, Due: &due, Every: 12}}, *balance, nil, today)
		if err != nil {
			t.Fatal(err)
		}
		if account != nil || got[0].Reached || got[0].Saved.Amount.Sign() != 0 || got[0].Monthly.String() != want {
			t.Errorf("%s: %+v %+v", currency, got[0], account)
		}
	}
	day := func(s string) time.Time {
		d, _ := time.Parse(time.DateOnly, s)
		return d
	}
	at := day("2027-01-31")
	for _, want := range []string{"2027-02-28", "2027-03-31", "2027-04-30", "2027-05-31"} {
		if at = nextDue(day("2027-01-31"), at, 1); at.Format(time.DateOnly) != want {
			t.Fatalf("got %s, want %s", at.Format(time.DateOnly), want)
		}
	}
}
