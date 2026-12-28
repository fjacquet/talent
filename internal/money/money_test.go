package money_test

import (
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/cockroachdb/apd/v3"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/testdb"
)

type testCase struct {
	Fn, Amount, Currency, Value, Error, FourDecimals string

	A, B, Out, In [2]string

	Want json.RawMessage
}

func load(t *testing.T) (file struct {
	Random struct {
		Seed, Count int
		SHA256      string
	}
	Cases []testCase
}) {
	t.Helper()
	b, err := os.ReadFile("../../testdata/money-cases.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &file); err != nil {
		t.Fatal(err)
	}
	return file
}

func dec(t *testing.T, s string) apd.Decimal {
	t.Helper()
	d, _, err := apd.NewFromString(s)
	if err != nil {
		t.Fatal(err)
	}
	return *d
}

func mon(t *testing.T, v [2]string) money.Money {
	t.Helper()
	m, err := money.Parse(v[0], v[1])
	if err != nil {
		t.Fatalf("Parse(%q): %v", v, err)
	}
	return m
}

// plain writes a decimal as decimal.js toFixed() does: no exponent, no trailing zeros.
func plain(d apd.Decimal) string {
	var r apd.Decimal
	r.Reduce(&d)
	return r.Text('f')
}

// run returns the result of a case in the shape of its "want".
func run(t *testing.T, c testCase) (any, error) {
	t.Helper()
	switch c.Fn {
	case "parse":
		m, err := money.Parse(c.Amount, c.Currency)
		return m.String(), err
	case "add":
		m, err := mon(t, c.A).Add(mon(t, c.B))
		return m.String(), err
	case "rate":
		r, err := money.Rate(mon(t, c.Out), mon(t, c.In))
		if err != nil {
			return nil, err
		}
		var four apd.Decimal
		if _, err := apd.BaseContext.WithPrecision(38).Quantize(&four, &r, -4); err != nil {
			t.Fatal(err)
		}
		if four.Text('f') != c.FourDecimals {
			t.Errorf("four decimals: %s, want %s", four.Text('f'), c.FourDecimals)
		}
		return plain(r), nil
	case "round":
		m, err := money.Round(dec(t, c.Value), c.Currency)
		return m.String(), err
	}
	t.Fatalf("unknown function %q", c.Fn)
	return nil, nil
}

func TestSharedCases(t *testing.T) {
	for i, c := range load(t).Cases {
		if c.Fn == "evaluate" || c.Fn == "split" { // browser only
			continue
		}
		t.Run(fmt.Sprintf("%d_%s", i, c.Fn), func(t *testing.T) {
			got, err := run(t, c)
			if c.Error != "" {
				if err == nil || err.Error() != c.Error {
					t.Fatalf("%+v: error %v, want %s", c, err, c.Error)
				}
				return
			}
			if err != nil {
				t.Fatalf("%+v: %v", c, err)
			}
			var want any
			if err := json.Unmarshal(c.Want, &want); err != nil {
				t.Fatal(err)
			}
			b, err := json.Marshal(got)
			if err != nil {
				t.Fatal(err)
			}
			var back any
			if err := json.Unmarshal(b, &back); err != nil {
				t.Fatal(err)
			}
			if fmt.Sprint(back) != fmt.Sprint(want) {
				t.Errorf("%+v: got %v, want %v", c, back, want)
			}
		})
	}
}

// The same generator and the same digest are in web/src/money/money.test.ts.
func TestRandomAgreesWithBrowser(t *testing.T) {
	random := load(t).Random
	x := random.Seed
	next := func() int { x = x * 48271 % 2147483647; return x }
	format := func(units, decimals int) string {
		if decimals == 0 {
			return strconv.Itoa(units)
		}
		sign := ""
		if units < 0 {
			sign, units = "-", -units
		}
		s := fmt.Sprintf("%0*d", decimals+1, units)
		return sign + s[:len(s)-decimals] + "." + s[len(s)-decimals:]
	}
	var lines []string
	for range random.Count {
		i := next() % 3
		cur, d := []string{"CHF", "JPY", "KWD"}[i], []int{2, 0, 3}[i]
		out, in := next(), next()%100000+1
		rate, err := money.Rate(mon(t, [2]string{format(out, d), cur}), mon(t, [2]string{format(in, d), cur}))
		if err != nil {
			t.Fatal(err)
		}
		n := next() % 100000
		frac := next() % []int{100, 1, 1000}[i]
		sign := ""
		if next()%2 == 1 {
			sign = "-"
		}
		value := fmt.Sprintf("%s%d.", sign, n)
		if d > 0 {
			value += fmt.Sprintf("%0*d", d, frac)
		}
		rounded, err := money.Round(dec(t, value+"5"), cur)
		if err != nil {
			t.Fatal(err)
		}
		lines = append(lines, strings.Join([]string{cur, plain(rate), rounded.String()}, ";"))
	}
	if got := fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(lines, "\n")))); got != random.SHA256 {
		t.Errorf("digest %s, want %s; first line %s", got, random.SHA256, lines[0])
	}
}

func TestMoneyJSON(t *testing.T) {
	m := mon(t, [2]string{"-48.20", "CHF"})
	b, err := json.Marshal(m)
	if err != nil || string(b) != `{"amount":"-48.20","currency":"CHF"}` {
		t.Fatalf("Marshal: %s, %v", b, err)
	}
	var back money.Money
	if err := json.Unmarshal(b, &back); err != nil || back.String() != "-48.20" || back.Currency != "CHF" {
		t.Fatalf("Unmarshal: %v %v, %v", back, back.Currency, err)
	}
	for _, bad := range []string{
		`{"amount":-48.20,"currency":"CHF"}`, `{"amount":"1","currency":1}`, `"-48.20"`, `48.2`, `null`, `[]`, `{}`,
		`{"amount":"1"}`, `{"currency":"CHF"}`, `{"amount":null,"currency":"CHF"}`,
		`{"amount":"1","currency":"CHF","extra":1}`, `{"Amount":"1","Currency":"CHF"}`,
		`{"amount":"1","amount":"2","currency":"CHF"}`, `{"amount":"1.234","currency":"CHF"}`,
	} {
		var m money.Money
		if err := json.Unmarshal([]byte(bad), &m); err == nil {
			t.Errorf("Unmarshal(%s) accepted as %v %s", bad, m, m.Currency)
		}
	}
	if b, err := json.Marshal(money.Money{}); err == nil {
		t.Errorf("Marshal of the zero Money gave %s", b)
	}
}

func TestNegAndIsZero(t *testing.T) {
	m := mon(t, [2]string{"5.00", "CHF"})
	n := m.Neg()
	if n.String() != "-5.00" || m.String() != "5.00" {
		t.Errorf("Neg: %s, original %s", n, m)
	}
	zero := mon(t, [2]string{"0", "CHF"})
	if !zero.IsZero() || m.IsZero() || zero.Neg().String() != "0.00" {
		t.Errorf("zero: %s", zero.Neg())
	}
}

// String pads to the currency's decimals but never rounds an amount built by hand.
func TestStringNeverHidesDigits(t *testing.T) {
	for _, c := range [][2]string{{"5", "5.00"}, {"1.005", "1.005"}, {"1E+2", "100.00"}} {
		if got := (money.Money{Amount: dec(t, c[0]), Currency: "CHF"}).String(); got != c[1] {
			t.Errorf("String(%s) = %s, want %s", c[0], got, c[1])
		}
	}
}

func TestCurrencyTableMatchesDatabase(t *testing.T) {
	f, err := os.Open("currencies.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	records, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	var file []string
	for _, r := range records {
		file = append(file, r[0]+","+r[1])
	}
	db := testdb.New(t)
	rows, err := db.Super.Query(context.Background(), "SELECT code || ',' || decimals FROM talent.currency")
	if err != nil {
		t.Fatal(err)
	}
	var table []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		table = append(table, s)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	slices.Sort(file)
	slices.Sort(table)
	if !slices.Equal(file, table) {
		t.Errorf("currencies.csv and talent.currency differ:\nfile  %v\ntable %v", file, table)
	}
}
