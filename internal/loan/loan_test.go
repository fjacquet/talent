package loan

import (
	"errors"
	"fmt"
	"testing"

	"github.com/cockroachdb/apd/v3"
	"github.com/fjacquet/talent/internal/money"
)

func dec(s string) apd.Decimal {
	d, _, err := apd.NewFromString(s)
	if err != nil {
		panic(err)
	}
	return *d
}

func amount(s, currency string) money.Money {
	m, err := money.Parse(s, currency)
	if err != nil {
		panic(err)
	}
	return m
}

func months(n int) (days []string) {
	for k := range n {
		days = append(days, fmt.Sprintf("%04d-%02d-01", 2030+k/12, k%12+1))
	}
	return days
}

func line(r Row) string {
	return fmt.Sprintf("%s %s %s %s %s", r.Payment, r.Interest, r.Capital, r.Insurance, r.Remaining)
}

func table(t *testing.T, capital, currency string, terms Terms, days []string) []Row {
	t.Helper()
	rows, err := Table(amount(capital, currency), terms, days)
	if err != nil {
		t.Fatal(err)
	}
	// Whatever the terms: the parts add up, the capital only falls, by what each row says.
	left := amount(capital, currency)
	for i, r := range rows {
		sum, _ := r.Capital.Add(r.Interest)
		sum, _ = sum.Add(r.Insurance)
		left, _ = left.Add(r.Capital.Neg())
		if sum.String() != r.Payment.String() || left.String() != r.Remaining.String() || left.Amount.Sign() < 0 {
			t.Fatalf("row %d: %s, %s left", i, line(r), left)
		}
	}
	return rows
}

func fixed(rate, repayment string) Terms {
	return Terms{Fixed: true, Every: 1, Rates: []Rate{{Rate: dec(rate), Repayment: dec(repayment)}}}
}

func want(t *testing.T, r Row, text string) {
	t.Helper()
	if line(r) != text {
		t.Errorf("%s: %s, want %s", r.Day, line(r), text)
	}
}

// The reference of the design, checked there against razorpay/go-financial.
func TestReference(t *testing.T) {
	rows := table(t, "300000.00", "CHF", fixed("1.8", "0"), months(180))
	if len(rows) != 180 {
		t.Fatal(len(rows))
	}
	want(t, rows[0], "1903.02 450.00 1453.02 0.00 298546.98")
	// The last one takes what the roundings left.
	if r := rows[179]; r.Remaining.String() != "0.00" || r.Payment.String() == "" {
		t.Error(line(r))
	}
}

// Computed by hand in exact fractions (python fractions, rounding half to even at each row):
// 1000.00 at 12 % over 3 months, i = 1/100, payment 1000*i/(1-(1+i)^-3) = 340.02.
func TestSmall(t *testing.T) {
	terms := fixed("12", "0")
	terms.Insurance = dec("5")
	rows := table(t, "1000.00", "CHF", terms, months(3))
	want(t, rows[0], "345.02 10.00 330.02 5.00 669.98")
	want(t, rows[1], "345.02 6.70 333.32 5.00 336.66")
	want(t, rows[2], "345.03 3.37 336.66 5.00 0.00")
}

func TestZeroRateAndNoDecimals(t *testing.T) {
	// 1000 / 3 = 333.33, the last one takes the cent.
	rows := table(t, "1000.00", "CHF", fixed("0", "0"), months(3))
	want(t, rows[2], "333.34 0.00 333.34 0.00 0.00")
	// Yen: 100000 at 6 % over 2 months, i = 0.005: 50375.31 gives 50375; 500 of interest, then 250.
	rows = table(t, "100000", "JPY", fixed("6", "0"), months(2))
	want(t, rows[0], "50375 500 49875 0 50125")
	want(t, rows[1], "50376 251 50125 0 0")
}

// 1200.00 over 4 quarters at 4 %, then 8 % from the third: i = 1 % then 2 %. By hand: payment
// 1200*.01/(1-1.01^-4) = 307.54; after two rows 605.96 is left; over 2 at 2 % that is 312.10.
func TestQuarterlyWithAChangeOfRate(t *testing.T) {
	days := []string{"2030-01-31", "2030-04-30", "2030-07-31", "2030-10-31"}
	terms := Terms{Fixed: true, Every: 3, Rates: []Rate{{Rate: dec("4")}, {From: "2030-07-31", Rate: dec("8")}}}
	rows := table(t, "1200.00", "CHF", terms, days)
	want(t, rows[0], "307.54 12.00 295.54 0.00 904.46")
	want(t, rows[1], "307.54 9.04 298.50 0.00 605.96")
	want(t, rows[2], "312.10 12.12 299.98 0.00 305.98")
	want(t, rows[3], "312.10 6.12 305.98 0.00 0.00")
}

func TestInterestOnlyForEver(t *testing.T) {
	terms := Terms{Every: 3, Rates: []Rate{{Rate: dec("2")}}}
	rows := table(t, "400000.00", "CHF", terms, months(1200))
	if len(rows) != 1200 {
		t.Fatal(len(rows))
	}
	want(t, rows[1199], "2000.00 2000.00 0.00 0.00 400000.00")
}

// A repayment larger than what is left pays what is left, and stops.
func TestRepaymentLargerThanWhatIsLeft(t *testing.T) {
	terms := Terms{Every: 1, Rates: []Rate{{Rate: dec("12"), Repayment: dec("600")}}}
	rows := table(t, "1000.00", "CHF", terms, months(12))
	if len(rows) != 2 {
		t.Fatal(len(rows))
	}
	want(t, rows[1], "404.00 4.00 400.00 0.00 0.00")
	// The same for a fixed loan whose bank takes more than computed.
	if rows = table(t, "1000.00", "CHF", fixed("12", "600"), months(12)); len(rows) != 2 {
		t.Fatal(len(rows))
	}
	want(t, rows[1], "414.10 4.10 410.00 0.00 0.00")
}

func TestNeverRepaid(t *testing.T) {
	for name, terms := range map[string]Terms{"an instalment below the interest": fixed("12", "5"), "a rate that leaves no capital": fixed("100", "0")} {
		if _, err := Table(amount("1000.00", "CHF"), terms, months(1200)); !errors.Is(err, ErrNeverRepaid) {
			t.Error(name, err)
		}
	}
}

func TestNothingDue(t *testing.T) {
	for _, capital := range []string{"0.00", "-5.00"} {
		if rows := table2(t, capital); len(rows) != 0 {
			t.Error(capital, len(rows))
		}
	}
}

func table2(t *testing.T, capital string) []Row {
	rows, err := Table(amount(capital, "CHF"), fixed("1", "0"), months(3))
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

// go-financial divides by zero on no period, with or without a rate: it must not reach it.
func TestNoPeriodDoesNotPanic(t *testing.T) {
	p := dec("1000")
	for _, rate := range []string{"0", "0.01"} {
		i := dec(rate)
		for _, n := range []int{0, -1} {
			if _, err := annuity(&p, &i, n); err == nil {
				t.Error(rate, n)
			}
		}
	}
	if rows, err := Table(amount("1000.00", "CHF"), fixed("1", "0"), nil); err != nil || len(rows) != 0 {
		t.Error(rows, err)
	}
}

// The longest and dearest tables still come at once.
func TestLongestTables(t *testing.T) {
	for _, rate := range []string{"1.234567", "0.000001"} {
		if rows := table(t, "900000000.00", "CHF", fixed(rate, "0"), months(1200)); len(rows) != 1200 {
			t.Error(rate, len(rows))
		}
	}
}
