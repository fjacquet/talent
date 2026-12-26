package money_test

import (
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"math/rand/v2"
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
	Fn, Amount, Currency, Value, Ref, Expr, Error, FourDecimals string

	A, B, Total, Out, In, Sent, Fee, Received [2]string

	Weights []string
	Want    json.RawMessage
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

func strs(ms []money.Money) []string {
	out := make([]string, len(ms))
	for i, m := range ms {
		out[i] = m.String()
	}
	return out
}

// plain writes a decimal as decimal.js toFixed() does: no exponent, no trailing zeros.
func plain(d apd.Decimal) string {
	var r apd.Decimal
	r.Reduce(&d)
	return r.Text('f')
}

func weights(t *testing.T, s []string) []apd.Decimal {
	t.Helper()
	out := make([]apd.Decimal, len(s))
	for i, w := range s {
		out[i] = dec(t, w)
	}
	return out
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
	case "split":
		parts, err := money.Split(mon(t, c.Total), weights(t, c.Weights))
		return strs(parts), err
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
	case "exchangeCost":
		atRef, gap, cost, err := money.ExchangeCost(mon(t, c.Sent), mon(t, c.Fee), mon(t, c.Received), dec(t, c.Ref))
		return map[string][2]string{
			"atRef": {atRef.String(), atRef.Currency},
			"gap":   {gap.String(), gap.Currency},
			"cost":  {cost.String(), cost.Currency},
		}, err
	}
	t.Fatalf("unknown function %q", c.Fn)
	return nil, nil
}

func TestSharedCases(t *testing.T) {
	for i, c := range load(t).Cases {
		if c.Fn == "evaluate" { // browser only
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
		total := next() * (next()%1000 + 1)
		if next()%2 == 1 {
			total = -total
		}
		w := make([]int, next()%6+1)
		for j := range w {
			w[j] = next() % 1000
		}
		w[0]++
		ws := make([]apd.Decimal, len(w))
		for j := range w {
			ws[j] = *apd.New(int64(w[j]), 0)
		}
		parts, err := money.Split(mon(t, [2]string{format(total, d), cur}), ws)
		if err != nil {
			t.Fatal(err)
		}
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
		lines = append(lines, strings.Join([]string{cur, strings.Join(strs(parts), ","), plain(rate), rounded.String()}, ";"))
	}
	if got := fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(lines, "\n")))); got != random.SHA256 {
		t.Errorf("digest %s, want %s; first line %s", got, random.SHA256, lines[0])
	}
}

func TestSplitSumsToTotal(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for range 1000 {
		total, err := money.Round(*apd.New(r.Int64N(2e12)-1e12, -2), "CHF")
		if err != nil {
			t.Fatal(err)
		}
		ws := make([]apd.Decimal, r.IntN(8)+1)
		for i := range ws {
			ws[i] = *apd.New(r.Int64N(10000), int32(r.IntN(3))-2)
		}
		ws[0] = *apd.New(r.Int64N(100)+1, 0)
		parts, err := money.Split(total, ws)
		if err != nil {
			t.Fatal(err)
		}
		sum, _ := money.Parse("0", "CHF")
		for _, p := range parts {
			if sum, err = sum.Add(p); err != nil {
				t.Fatal(err)
			}
		}
		if sum.String() != total.String() {
			t.Fatalf("split %s by %v: parts %v sum to %s", total, ws, strs(parts), sum)
		}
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
