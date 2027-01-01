package tax_test

import (
	"context"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/claims"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/loans"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/securities"
	taxfile "github.com/fjacquet/talent/internal/ledger/tax"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
)

var ctx = context.Background()

// taxLines writes a report one figure a line, "?" where a figure is unknown.
func taxLines(r taxfile.TaxReport) (out []string) {
	add := func(parts ...string) { out = append(out, strings.Join(parts, " ")) }
	figure := func(m *money.Money) string {
		if m == nil {
			return "?"
		}
		return m.String() + " " + m.Currency
	}
	named := func(what string, list []taxfile.TaxNamed) {
		for _, n := range list {
			add(strings.TrimSpace("missing " + what + " " + n.Name + " " + string(n.Day)))
		}
	}
	named("late", r.Missing.Late)
	if n := r.Missing.Uncategorized; n > 0 {
		add("missing category", strconv.Itoa(n))
	}
	named("unpriced", r.Missing.Unpriced)
	named("old price", r.Missing.OldPrices)
	named("split", r.Missing.Splits)
	named("balance only", r.Missing.BalanceOnly)
	named("interest of", r.Missing.InterestUnknown)
	if n := r.Missing.Untied; n > 0 {
		add("missing link", strconv.Itoa(n))
	}
	for _, a := range r.Accounts {
		line := []string{a.Code, a.Name, figure(a.Balance)}
		if a.Number != "" {
			line[1] += " (" + a.Number + ")"
		}
		if a.Interest != nil {
			line = append(line, "interest", figure(a.Interest))
		}
		if a.Closed {
			line = append(line, "closed")
		}
		add(line...)
	}
	for _, h := range r.Holdings {
		line := []string{h.Code, h.Name, h.Quantity, h.Price, figure(h.Value), "dividends", figure(&h.Dividends), "withheld", figure(&h.Withheld)}
		for _, m := range h.Moves {
			line = append(line, m.Kind, string(m.Day), m.Quantity)
		}
		add(line...)
	}
	for _, d := range r.Debts {
		line := []string{"610", d.Name, figure(&d.Due)}
		if d.Loan {
			line = append(line, "interest", figure(d.Interest))
		}
		add(line...)
	}
	for _, d := range r.Deductions {
		add(d.Code, d.Heading, figure(&d.Total))
	}
	for _, x := range r.Totals {
		add("total", x.Code, figure(&x.Total))
	}
	return out
}

func tax(b ledgertest.Book, who store.Who, year int) taxfile.TaxReport {
	b.T.Helper()
	out, err := b.Tax.Tax(ctx, who, year)
	b.Must(err)
	return out
}

// One invented year, every figure computed by hand.
func TestTaxYear(t *testing.T) {
	b := ledgertest.New(t).At("2027-02-10T10:00:00Z")
	category := func(name, sense string, parent *uuid.UUID) *uuid.UUID {
		c, err := b.Names.CreateCategory(ctx, b.Alice, names.CategoryInput{Name: name, Sense: sense, Parent: parent})
		b.Must(err)
		return &c.ID
	}
	health := category("Santé", "expense", nil)
	dentist := category("Dentist", "expense", health)
	gifts := category("Dons", "expense", nil)
	income := category("Revenus Financiers", "income", nil)
	category("Impôts", "expense", nil)
	account := func(name, kind, opening, day string) uuid.UUID {
		a, err := b.Accounts.CreateAccount(ctx, b.Alice, accounts.AccountInput{Name: name, Type: kind, Currency: "CHF",
			OpeningBalance: ledgertest.Amount("CHF", opening), OpeningDate: day})
		b.Must(err)
		return a.ID
	}
	add := func(who uuid.UUID, currency, total, day string, c *uuid.UUID) {
		b.Create(b.Alice, entries.OperationInput{ID: uuid.NewV7(), Account: who, Amount: ledgertest.Amount(currency, total), OperatedOn: ledgertest.Date(day),
			Splits: []entries.SplitInput{{Category: c, Amount: ledgertest.Amount(currency, total)}}})
	}
	add(b.Private, "CHF", "12.50", "2026-12-31", income)
	add(b.Private, "CHF", "-300.00", "2026-03-01", health)
	add(b.Private, "CHF", "-100.00", "2026-03-02", dentist) // follows its mother
	add(b.Private, "CHF", "250.00", "2026-04-01", health)   // paid back
	add(b.Private, "CHF", "30.00", "2027-01-05", health)    // counts the year it arrives
	add(b.Private, "CHF", "-5.00", "2026-05-01", nil)
	add(b.Joint, "CHF", "-50.00", "2026-06-01", gifts)
	add(b.Euros, "EUR", "-80.00", "2026-06-01", health)
	account("Late", "current", "10.00", "2026-03-01")
	account("Card", "card", "-120.00", "2026-01-01")
	b.Must(b.At("2026-08-15T10:00:00Z").Accounts.CloseAccount(ctx, b.Alice, b.Dollars))

	shares := account("Shares", "invest", "5000.00", "2026-01-01")
	named := b.Holding(b.Alice, shares, "=1+1", "ONE", "CHF")
	sold := b.Holding(b.Alice, shares, "Sold Fund", "SOLD", "CHF")
	stale := b.Holding(b.Alice, shares, "Stale Fund", "STAL", "CHF")
	given := b.Holding(b.Alice, shares, "Unpriced Fund", "NONE", "CHF")
	b.Trade(b.Alice, ledgertest.Deal(named, "2026-01-10", "buy", "10", "1000.00", ""))
	b.Trade(b.Alice, ledgertest.Deal(named, "2026-03-01", "dividend", "", "20.00", "7.00"))
	b.Trade(b.Alice, ledgertest.Deal(named, "2026-09-01", "dividend", "", "10.00", "3.50"))
	b.Trade(b.Alice, ledgertest.Deal(named, "2027-01-15", "dividend", "", "99.00", ""))
	b.Trade(b.Alice, ledgertest.Deal(named, "2027-01-15", "buy", "1", "200.00", ""))
	b.Trade(b.Alice, ledgertest.Deal(sold, "2026-02-01", "buy", "5", "500.00", ""))
	b.Trade(b.Alice, ledgertest.Deal(sold, "2026-05-01", "dividend", "", "8.00", ""))
	b.Trade(b.Alice, ledgertest.Deal(sold, "2026-06-15", "sell", "5", "550.00", ""))
	b.Trade(b.Alice, ledgertest.Deal(stale, "2026-03-02", "buy", "1", "100.00", ""))
	b.Trade(b.Alice, ledgertest.Deal(given, "2026-03-02", "in", "3", "0.00", ""))
	coin, err := b.Securities.CreateHolding(ctx, b.Alice, securities.Holding{ID: uuid.NewV7(), Account: shares, Name: "Sample Coin",
		Symbol: "COIN", Nature: "crypto", Currency: "CHF"})
	b.Must(err)
	b.Trade(b.Alice, ledgertest.Deal(coin, "2026-06-01", "buy", "2", "50.00", ""))
	b.Must(b.Securities.SetPrice(ctx, b.Alice, coin.ID, "2026-12-31", "30"))
	account("Purse", "cash", "200.00", "2026-01-01")
	b.Must(b.Securities.SetPrice(ctx, b.Alice, named.ID, "2026-12-30", "120"))

	paying := account("Paying", "current", "5000.00", "2026-01-01")
	loan := account("Loan", "loan", "-10000.00", "2026-01-01")
	b.Must(b.Loans.SetLoan(ctx, b.Alice, loan, loans.LoanInput{Kind: "fixed", Every: 1, FirstOn: "2026-02-01", Count: 10,
		Insurance: ledgertest.Amount("CHF", "0.00"), Rates: []loans.LoanRate{{From: "2026-01-01", Rate: "12"}},
		InterestCategory: &b.Fees, Paying: entries.Set(&paying)}))
	for range 2 {
		_, err := b.Loans.RecordInstalment(ctx, b.Alice, loan, ledgertest.Instalment(paying, b.LoanView(b.Alice, loan)))
		b.Must(err)
	}

	got := tax(b, b.Alice, 2026)
	want := []string{
		"missing late Late 2026-03-01",
		"missing category 1",
		"missing unpriced Unpriced Fund",
		"missing old price Stale Fund 2026-03-02",
		"410 Dollars (-Dollars) 0.00 USD closed",
		"410 Euros (AN-Euros) 2920.00 EUR", // 3000 - 80
		"410 Joint (AN-Joint) 450.00 CHF",  // 500 - 50
		"410 Late 10.00 CHF",
		"410 Paying 2888.36 CHF",                               // 5000 - 2 x 1055.82
		"410 Private (-Private) 857.50 CHF interest 12.50 CHF", // 1000 + 12.50 - 300 - 100 + 250 - 5
		"420 Purse 200.00 CHF",
		"410 Savings (-Savings) 2000.00 CHF",
		"410 Shares 3927.50 CHF", // 5000 - 1000 - 500 + 550 - 100 - 50 + 13 + 6.50 + 8; its dividends are no interest
		"410 =1+1 10 120 1200.00 CHF dividends 30.00 CHF withheld 10.50 CHF buy 2026-01-10 10", // 10 x 120
		"420 Sample Coin 2 30 60.00 CHF dividends 0.00 CHF withheld 0.00 CHF buy 2026-06-01 2",
		"410 Sold Fund 0 110 0.00 CHF dividends 8.00 CHF withheld 0.00 CHF buy 2026-02-01 5 sell 2026-06-15 5",
		"410 Stale Fund 1 100 100.00 CHF dividends 0.00 CHF withheld 0.00 CHF buy 2026-03-02 1",
		"410 Unpriced Fund 3  ? dividends 0.00 CHF withheld 0.00 CHF in 2026-03-02 3",
		"610 Card 120.00 CHF",
		// 1 % a month: 100.00 of 1055.82, then 90.44 on 9044.18 left.
		"610 Loan 8078.80 CHF interest 190.44 CHF",
		"710 health 150.00 CHF", // 300 + 100 - 250
		"710 health 80.00 EUR",
		"720 donation 50.00 CHF",
		// No total of 410 in francs: one of its securities has no value.
		"total 410 2920.00 EUR",
		"total 410 0.00 USD",
		"total 420 260.00 CHF", // 200 + 60
		"total 610 8198.80 CHF",
	}
	if lines := taxLines(got); !slices.Equal(lines, want) {
		t.Errorf("2026:\n%s", strings.Join(lines, "\n"))
	}
	if got.Provisional || got.Day != "2026-12-31" || !slices.Equal(got.Years, []int{2026, 2027}) {
		t.Errorf("year = %v %v %v", got.Provisional, got.Day, got.Years)
	}
	// In January and February the year asked by default is the past one.
	if d := tax(b, b.Alice, 0); d.Year != 2026 {
		t.Errorf("default year = %d", d.Year)
	}
	if d := tax(b, b.Alice, 2027); !d.Provisional || d.Day != "2027-02-10" {
		t.Errorf("2027 = %v %v", d.Provisional, d.Day)
	}
	for _, year := range []int{2025, 2028} {
		_, err := b.Tax.Tax(ctx, b.Alice, year)
		ledgertest.Code(t, err, "invalid_request")
	}

	file := string(got.CSV("fr"))
	missing, first := strings.Index(file, "Il manque;"), strings.Index(file, "\n410;")
	if missing < 0 || first < missing || !strings.Contains(file, "410;Titres et autres placements de capitaux;'=1+1;") {
		t.Errorf("csv:\n%s", file)
	}
	// The form of the canton is in French: another language says both titles.
	german := string(got.CSV("de"))
	if !strings.Contains(german, "Es fehlt;") || !strings.Contains(german, "410;Wertschriften und sonstige Kapitalanlagen (Titres et autres placements de capitaux);'=1+1;") {
		t.Errorf("csv:\n%s", german)
	}
}

func TestTaxOfWhoSeesLess(t *testing.T) {
	for _, skip := range []bool{false, true} {
		b := ledgertest.New(t).At("2027-02-10T10:00:00Z")
		b.SetSkipAccessChecks(skip)
		old, err := b.Accounts.CreateAccount(ctx, b.Alice, accounts.AccountInput{Name: "Old Secret", Type: "invest", Currency: "CHF",
			OpeningBalance: ledgertest.Amount("CHF", "777.00"), OpeningDate: "2024-01-01"})
		b.Must(err)
		h := b.Holding(b.Alice, old.ID, "Hidden Fund", "HIDE", "CHF")
		b.Trade(b.Alice, ledgertest.Deal(h, "2026-01-10", "in", "3", "0.00", ""))
		health, err := b.Names.CreateCategory(ctx, b.Alice, names.CategoryInput{Name: "Santé", Sense: "expense"})
		b.Must(err)
		for _, c := range []*uuid.UUID{&health.ID, nil} {
			in := b.Spend(b.Private, "-333.00")
			in.OperatedOn, in.Splits[0].Category = ledgertest.Date("2026-03-01"), c
			b.Create(b.Alice, in)
		}

		got := tax(b, b.Bruno, 2026)
		want := []string{"missing balance only Savings", "410 Joint (AN-Joint) 500.00 CHF", "total 410 500.00 CHF"}
		if lines := taxLines(got); !slices.Equal(lines, want) || !slices.Equal(got.Years, []int{2026, 2027}) {
			t.Errorf("skip %v: %v\n%s", skip, got.Years, strings.Join(lines, "\n"))
		}
		data, err := json.Marshal(got)
		b.Must(err)
		for _, hidden := range []string{"Private", "Secret", "Hidden", "Euros", "Dollars", "333.00", "777.00"} {
			if strings.Contains(string(data), hidden) {
				t.Errorf("skip %v: %q in %s", skip, hidden, data)
			}
		}
		_, err = b.Tax.Tax(ctx, b.Bruno, 2025)
		ledgertest.Code(t, err, "invalid_request")
	}
}

// Pension accounts are apart from the wealth, what was paid into them stands under 310, a refund
// still awaited beside the health costs, and a good under its own code.
func TestTaxPensionAndExpectedRefunds(t *testing.T) {
	b := ledgertest.New(t).At("2027-02-10T10:00:00Z")
	open := func(name, kind, pension, opening string) uuid.UUID {
		a, err := b.Accounts.CreateAccount(ctx, b.Alice, accounts.AccountInput{Name: name, Type: kind, Currency: "CHF", Pension: pension,
			OpeningBalance: ledgertest.Amount("CHF", opening), OpeningDate: "2026-01-01"})
		b.Must(err)
		return a.ID
	}
	pillar := open("Pillar", "savings", "3a", "100.00")
	open("Car", "asset", "", "9000.00")
	in := ledgertest.Chf(b.Private, pillar, "200.00")
	in.Date = "2026-03-01"
	b.Transfer(b.Alice, in)

	health, err := b.Names.CreateCategory(ctx, b.Alice, names.CategoryInput{Name: "Santé", Sense: "expense"})
	b.Must(err)
	// 100 of health and 50 of something else, 140 asked, 30 back on an account that Bruno does not see.
	bill := b.Create(b.Alice, entries.OperationInput{ID: uuid.NewV7(), Account: b.Joint, Amount: ledgertest.Amount("CHF", "-150.00"), OperatedOn: ledgertest.Date("2026-02-01"),
		Splits: []entries.SplitInput{{Category: &health.ID, Amount: ledgertest.Amount("CHF", "-100.00")}, {Category: &b.Fees, Amount: ledgertest.Amount("CHF", "-50.00")}}})
	b.Must(b.Claims.SetClaim(ctx, b.Alice, bill.ID, claims.ClaimInput{Amount: ledgertest.Amount("CHF", "140.00")}))
	expected := func(who store.Who) string {
		t.Helper()
		for _, d := range tax(b, who, 2026).Deductions {
			if d.Heading == "health" && d.Expected != nil {
				return d.Total.String() + " " + d.Expected.String()
			}
		}
		return ""
	}
	if got := expected(b.Alice); got != "100.00 100.00" { // no more than the health part
		t.Errorf("health = %q", got)
	}
	back := b.Repaid(b.Private, "90.00")
	b.Must(b.Claims.SetRefund(ctx, b.Alice, back.ID, []claims.ClaimLink{ledgertest.Link(bill, "90.00")}))

	got := tax(b, b.Alice, 2026)
	if len(got.Pension) != 1 || got.Pension[0].Name != "Pillar" || got.Pension[0].Balance.String() != "300.00" {
		t.Errorf("pension = %+v", got.Pension)
	}
	if len(got.Contributions) != 1 || got.Contributions[0].Name != "Alice" || got.Contributions[0].Paid.String() != "200.00" {
		t.Errorf("contributions = %+v", got.Contributions)
	}
	lines := taxLines(got)
	if !slices.Contains(lines, "445 Car 9000.00 CHF") || !slices.Contains(lines, "total 445 9000.00 CHF") ||
		slices.ContainsFunc(lines, func(l string) bool { return strings.Contains(l, "Pillar") }) {
		t.Errorf("lines:\n%s", strings.Join(lines, "\n"))
	}
	if got := expected(b.Alice); got != "100.00 50.00" {
		t.Errorf("health after the refund = %q", got)
	}
	// Bruno reads the joint account alone: nothing arrived for him, and there is no pension.
	if got := expected(b.Bruno); got != "100.00 100.00" {
		t.Errorf("health of Bruno = %q", got)
	}
	if other := tax(b, b.Bruno, 2026); len(other.Pension) != 0 || len(other.Contributions) != 0 {
		t.Errorf("Bruno: %+v %+v", other.Pension, other.Contributions)
	}
}

// Rewards of the year before are not of this one, and a loan repaid in the year says that its interest is missing.
func TestTaxRewardsAndRepaidLoan(t *testing.T) {
	b := ledgertest.New(t).At("2027-02-10T10:00:00Z")
	open := func(name, kind, opening string) uuid.UUID {
		a, err := b.Accounts.CreateAccount(ctx, b.Alice, accounts.AccountInput{Name: name, Type: kind, Currency: "CHF",
			OpeningBalance: ledgertest.Amount("CHF", opening), OpeningDate: "2025-01-01"})
		b.Must(err)
		return a.ID
	}
	coin, err := b.Securities.CreateHolding(ctx, b.Alice, securities.Holding{ID: uuid.NewV7(), Account: open("Coins", "invest", "0.00"),
		Name: "Sample Coin", Symbol: "COIN", Nature: "crypto", Currency: "CHF"})
	b.Must(err)
	b.Trade(b.Alice, ledgertest.Deal(coin, "2025-06-01", "reward", "2", "", ""))
	b.Must(b.Securities.SetPrice(ctx, b.Alice, coin.ID, "2025-06-01", "50"))
	b.Trade(b.Alice, ledgertest.Deal(coin, "2026-06-01", "reward", "1", "", ""))
	b.Must(b.Securities.SetPrice(ctx, b.Alice, coin.ID, "2026-06-01", "60"))
	loan := open("Loan", "loan", "-300.00")
	in := ledgertest.Chf(b.Private, loan, "300.00")
	in.Date = "2026-09-01"
	b.Transfer(b.Alice, in)

	for year, want := range map[int]struct {
		rewards string
		unknown int
	}{2025: {"100.00", 1}, 2026: {"60.00", 1}, 2027: {"", 0}} {
		got := tax(b, b.Alice, year)
		rewards := ""
		if r := got.Holdings[0].Rewards; r != nil {
			rewards = r.String()
		}
		if rewards != want.rewards || len(got.Missing.InterestUnknown) != want.unknown {
			t.Errorf("%d: rewards %q, interest unknown of %+v", year, rewards, got.Missing.InterestUnknown)
		}
	}
}

// A split entered on the other side of the end of the year counts with the prices that it explains.
func TestTaxSplitAcrossTheYear(t *testing.T) {
	for name, x := range map[string]struct{ announced, entered, price, want string }{
		"entered after":  {"2026-12-30", "2027-01-04", "25", "40"},
		"entered before": {"2027-01-04", "2026-12-30", "100", "10"},
	} {
		t.Run(name, func(t *testing.T) {
			b, h := ledgertest.InvestBook(t)
			b = b.At("2027-02-01T10:00:00Z")
			b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-02", "buy", "10", "900.00", ""))
			b.Trade(b.Alice, ledgertest.Deal(h, x.entered, "split", "4", "", ""))
			for _, sql := range []string{
				"INSERT INTO talent.quote SELECT space_id, id, account_id, currency, '2026-12-31', " + x.price + " FROM talent.holding WHERE id = $1",
				"INSERT INTO talent.quote_split SELECT space_id, id, account_id, '" + x.announced + "', 4, 1 FROM talent.holding WHERE id = $1",
			} {
				_, err := b.DB.Super.Exec(ctx, sql, h.ID)
				b.Must(err)
			}
			got := tax(b, b.Alice, 2026)
			if len(got.Holdings) != 1 || got.Holdings[0].Quantity != x.want || got.Holdings[0].Value.String() != "1000.00" || len(got.Missing.Splits) != 0 {
				t.Fatalf("%+v, missing %+v", got.Holdings, got.Missing)
			}
		})
	}
}

// The two sides of a transfer filed as an expense and an income are said to who may tie them, in their year.
func TestTaxSaysTransfersToTie(t *testing.T) {
	b := ledgertest.New(t).At("2027-02-10T10:00:00Z")
	savings, err := b.Accounts.CreateAccount(ctx, b.Alice, accounts.AccountInput{Name: "Pillar", Type: "savings", Currency: "CHF", Pension: "3a",
		OpeningBalance: ledgertest.Amount("CHF", "0.00"), OpeningDate: "2026-01-01"})
	b.Must(err)
	for account, amount := range map[uuid.UUID]string{b.Private: "-200.00", savings.ID: "200.00"} {
		in := b.Spend(account, amount)
		in.OperatedOn = ledgertest.Date("2026-03-01")
		b.Create(b.Alice, in)
	}
	for _, c := range []struct {
		who        store.Who
		year, want int
	}{{b.Alice, 2026, 1}, {b.Alice, 2027, 0}, {b.Bruno, 2026, 0}} {
		if got := tax(b, c.who, c.year).Missing.Untied; got != c.want {
			t.Errorf("%d: %d transfers to tie, want %d", c.year, got, c.want)
		}
	}
}
