package ledger

import (
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/money"
)

func chf(t *testing.T, amount string) money.Money {
	t.Helper()
	m, err := money.Parse(amount, "CHF")
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestTaxYears(t *testing.T) {
	accounts := []taxAccountRow{{Opened: "2028-06-01", Private: true, Level: LevelRead},
		{Opened: "2000-01-01", Private: false, Level: LevelBalance}}
	for _, c := range []struct {
		today     string
		asked     int
		want      int
		wantError bool
	}{
		{"2030-02-28", 0, 2029, false},
		{"2030-03-01", 0, 2030, false},
		{"2028-01-15", 0, 2028, false},
		{"2030-03-01", 2028, 2028, false},
		{"2030-03-01", 2027, 0, true},
		{"2030-03-01", 2031, 0, true},
	} {
		today, err := time.Parse(time.DateOnly, c.today)
		if err != nil {
			t.Fatal(err)
		}
		_, got, err := taxYears(accounts, false, today, c.asked)
		if got != c.want || (err != nil) != c.wantError {
			t.Errorf("%s asked %d: %d %v, want %d", c.today, c.asked, got, err, c.want)
		}
	}
}

func TestTaxAccountsOfTheYear(t *testing.T) {
	row := func(name string, level int, opened, closed string) taxAccountRow {
		return taxAccountRow{ID: uuid.NewV7(), Name: name, Level: level, Opened: opened, Closed: closed, Private: level > LevelBalance}
	}
	accounts := []taxAccountRow{row("whole", LevelRead, "2029-01-01", ""), row("late", LevelRead, "2030-03-01", ""),
		row("gone", LevelRead, "2028-01-01", "2029-12-31"), row("balance", LevelBalance, "", "")}
	var m TaxMissing
	ids, open := m.accounts(accounts, false, "2030-01-01", "2030-12-31")
	if len(ids) != 3 || len(open) != 2 || len(m.Late) != 1 || m.Late[0].Name != "late" || len(m.BalanceOnly) != 1 {
		t.Errorf("ids %d, open %d, %+v", len(ids), len(open), m)
	}
}

func TestTaxWealth(t *testing.T) {
	account := func(name, kind, closed string) taxAccountRow {
		return taxAccountRow{ID: uuid.NewV7(), Name: name, Type: kind, Currency: "CHF", Closed: closed, IBAN: "CH93 0076 2011 6238 5295 7"}
	}
	cash, over, shut := account("cash", "cash", ""), account("over", "cash", ""), account("shut", "cash", "2030-05-01")
	repaid, loan := account("repaid", "loan", ""), account("loan", "loan", "")
	open := []taxAccountRow{cash, over, shut, repaid, loan}
	balances := map[uuid.UUID]money.Money{cash.ID: chf(t, "100"), over.ID: chf(t, "-30"), repaid.ID: chf(t, "0"), loan.ID: chf(t, "-500")}
	if err := closedAtZero(open, balances, "2030-12-31"); err != nil {
		t.Fatal(err)
	}
	var out TaxReport
	out.addWealth(open, nil, nil, balances, nil, map[uuid.UUID]taxLoan{repaid.ID: {due: chf(t, "0")},
		loan.ID: {due: chf(t, "500")}}, "2030-12-31")
	if len(out.Accounts) != 2 || out.Accounts[0].Number != "23852957" {
		t.Errorf("accounts %+v", out.Accounts)
	}
	if len(out.Debts) != 2 || out.Debts[0].Name != "over" || out.Debts[1].Name != "loan" {
		t.Errorf("debts %+v", out.Debts)
	}
	if len(out.Missing.InterestUnknown) != 1 || out.Missing.InterestUnknown[0].Name != "loan" {
		t.Errorf("interest unknown %+v", out.Missing.InterestUnknown)
	}
	var totals []string
	for _, x := range out.Totals {
		totals = append(totals, x.Total.String())
	}
	if !slices.Equal(totals, []string{"100.00", "530.00"}) {
		t.Errorf("totals %v", totals)
	}
}

func TestExpectedBack(t *testing.T) {
	split, closed := uuid.NewV7(), uuid.NewV7()
	claims := []Claim{{Operation: split, Left: chf(t, "80")}, {Operation: closed, Left: chf(t, "10"), Closed: true}}
	var out []string
	got := expectedBack(claims, map[uuid.UUID]money.Money{split: chf(t, "50"), closed: chf(t, "10")}, &out)
	if len(got) != 1 || got[0].String() != "50.00" {
		t.Errorf("%v", got)
	}
}

func TestTaxAddExpected(t *testing.T) {
	out := TaxReport{Deductions: []TaxDeduction{{Code: "999", Heading: "other", Total: chf(t, "1")}}}
	if err := out.addExpected([]money.Money{chf(t, "20")}); err != nil {
		t.Fatal(err)
	}
	d := out.Deductions[0]
	if len(out.Deductions) != 2 || d.Heading != "health" || !d.Total.IsZero() || d.Expected.String() != "20.00" {
		t.Errorf("%+v", out.Deductions)
	}
}

func TestTaxSecurities(t *testing.T) {
	account := uuid.NewV7()
	h := Holding{ID: uuid.NewV7(), Account: account, Name: "Fund", Nature: "security", Currency: "CHF"}
	old := Holding{ID: uuid.NewV7(), Account: account, Name: "Sold before", Nature: "security", Currency: "CHF"}
	trade := func(h Holding, day Date, kind, quantity, amount string) Trade {
		return Trade{ID: uuid.NewV7(), Holding: h.ID, Day: day, Kind: kind, Quantity: quantity, Amount: chf(t, amount), Fee: chf(t, "0")}
	}
	trades := []Trade{trade(old, "2028-01-10", "buy", "1", "10"), trade(old, "2028-02-10", "sell", "1", "11"),
		trade(h, "2029-01-10", "buy", "3", "30"), trade(h, "2029-02-01", "dividend", "0", "2"),
		trade(h, "2030-02-01", "dividend", "0", "5"), trade(h, "2030-03-01", "sell", "1", "12"),
		trade(h, "2031-01-05", "buy", "7", "70")}
	var out TaxReport
	values, err := out.addSecurities([]Holding{h, old}, trades, nil, nil, map[uuid.UUID]string{account: "Broker"}, nil,
		"2030-01-01", "2030-12-31", "2030-12-31")
	if err != nil {
		t.Fatal(err)
	}
	if len(values) != 0 || len(out.Holdings) != 1 || len(out.Missing.OldPrices) != 1 {
		t.Fatalf("%v %+v %+v", values, out.Holdings, out.Missing)
	}
	got := out.Holdings[0]
	if got.Quantity != "2" || got.Dividends.String() != "5.00" || got.AccountName != "Broker" || len(got.Moves) != 1 {
		t.Errorf("%+v", got)
	}
}
