// Package money holds the money rules. web/src/money mirrors them in the browser,
// and testdata/money-cases.json checks that both agree.
package money

import (
	_ "embed"
	"encoding/json"
	jsonv2 "encoding/json/v2"
	"errors"
	"math/big"
	"regexp"
	"strconv"
	"strings"

	"github.com/cockroachdb/apd/v3"
)

// Money is an amount and its currency. No function here changes an Amount in place,
// so a Money can be passed by value.
type Money struct {
	Amount   apd.Decimal
	Currency string
}

// The message of each error is the code shared with the browser.
var (
	ErrAmount   = errors.New("amount")
	ErrCurrency = errors.New("currency")
	ErrScale    = errors.New("scale")
	ErrMismatch = errors.New("mismatch")
	ErrZero     = errors.New("zero")
)

const (
	maxInput  = 32
	maxDigits = 15 // before the point, for every Money these functions return
)

//go:embed currencies.csv
var currencyList string

var decimals = func() map[string]int {
	m := map[string]int{}
	for line := range strings.Lines(currencyList) {
		code, n, _ := strings.Cut(strings.TrimSpace(line), ",")
		d, err := strconv.Atoi(n)
		if err != nil {
			panic("currencies.csv: " + line)
		}
		m[code] = d
	}
	return m
}()

var syntax = regexp.MustCompile(`^-?[0-9]+(\.[0-9]+)?$`)

// calc is the context of all inexact arithmetic.
var calc = func() *apd.Context {
	c := apd.BaseContext.WithPrecision(38)
	c.Rounding = apd.RoundHalfEven
	return c
}()

// Parse reads an amount as the API writes it: "-48.20".
func Parse(amount, currency string) (Money, error) {
	d, ok := decimals[currency]
	if !ok {
		return Money{}, ErrCurrency
	}
	if len(amount) > maxInput || !syntax.MatchString(amount) {
		return Money{}, ErrAmount
	}
	whole, frac, _ := strings.Cut(strings.TrimPrefix(amount, "-"), ".")
	if len(whole) > maxDigits {
		return Money{}, ErrAmount
	}
	if len(frac) > d {
		return Money{}, ErrScale
	}
	u, _ := new(big.Int).SetString(whole+frac+strings.Repeat("0", d-len(frac)), 10)
	if strings.HasPrefix(amount, "-") {
		u.Neg(u)
	}
	return fromUnits(u, currency)
}

func pow10(n int) *big.Int { return new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(n)), nil) }

// fromUnits builds a Money from a count of the currency's smallest unit.
func fromUnits(u *big.Int, currency string) (Money, error) {
	d := decimals[currency]
	if u.CmpAbs(pow10(maxDigits+d)) >= 0 {
		return Money{}, ErrAmount
	}
	amount := apd.NewWithBigInt(new(apd.BigInt).SetMathBigInt(u), int32(-d))
	return Money{Amount: *amount, Currency: currency}, nil
}

// units is the reverse of fromUnits. It refuses to round.
func (m Money) units() (*big.Int, error) {
	d, ok := decimals[m.Currency]
	if !ok {
		return nil, ErrCurrency
	}
	var q apd.Decimal
	cond, err := calc.Quantize(&q, &m.Amount, int32(-d))
	if err != nil || q.Form != apd.Finite {
		return nil, ErrAmount
	}
	if cond.Inexact() {
		return nil, ErrScale
	}
	u := q.Coeff.MathBigInt()
	if q.Negative {
		u.Neg(u)
	}
	return u, nil
}

// Add refuses two different currencies.
func (m Money) Add(o Money) (Money, error) {
	if m.Currency != o.Currency {
		return Money{}, ErrMismatch
	}
	a, err := m.units()
	if err != nil {
		return Money{}, err
	}
	b, err := o.units()
	if err != nil {
		return Money{}, err
	}
	return fromUnits(a.Add(a, b), m.Currency)
}

// Neg returns the opposite amount.
func (m Money) Neg() Money {
	r := Money{Currency: m.Currency}
	r.Amount.Neg(&m.Amount)
	return r
}

// IsZero reports whether the amount is zero.
func (m Money) IsZero() bool { return m.Amount.IsZero() }

// String is the amount alone, with the decimals of the currency.
func (m Money) String() string {
	u, err := m.units()
	if err != nil {
		return m.Amount.Text('f') // show what is there rather than round it
	}
	r, err := fromUnits(u, m.Currency)
	if err != nil {
		return m.Amount.Text('f')
	}
	return r.Amount.Text('f')
}

type wire struct {
	Amount   *string `json:"amount"`
	Currency *string `json:"currency"`
}

// MarshalJSON writes {"amount": "-48.20", "currency": "CHF"}.
func (m Money) MarshalJSON() ([]byte, error) {
	amount := m.String()
	if _, err := Parse(amount, m.Currency); err != nil {
		return nil, err
	}
	return json.Marshal(wire{&amount, &m.Currency})
}

// UnmarshalJSON accepts only what MarshalJSON writes: two strings, no other member.
func (m *Money) UnmarshalJSON(b []byte) error {
	var w wire
	// v2: member names are case-sensitive and duplicates are refused.
	if err := jsonv2.Unmarshal(b, &w, jsonv2.RejectUnknownMembers(true)); err != nil || w.Amount == nil {
		return ErrAmount
	}
	if w.Currency == nil {
		return ErrCurrency
	}
	r, err := Parse(*w.Amount, *w.Currency)
	if err != nil {
		return err
	}
	*m = r
	return nil
}

// Rate is |in| ÷ |out| to 12 significant digits.
func Rate(out, in Money) (apd.Decimal, error) {
	var r apd.Decimal
	o, err := out.units()
	if err != nil {
		return r, err
	}
	i, err := in.units()
	if err != nil {
		return r, err
	}
	if o.Sign() == 0 || i.Sign() == 0 {
		return r, ErrZero
	}
	var x, y apd.Decimal
	x.Abs(&in.Amount)
	y.Abs(&out.Amount)
	c := calc.WithPrecision(12)
	if _, err := c.Quo(&r, &x, &y); err != nil {
		return apd.Decimal{}, ErrAmount
	}
	return r, nil
}

// Round rounds d half to even, to the decimals of the currency.
func Round(d apd.Decimal, currency string) (Money, error) {
	n, ok := decimals[currency]
	if !ok {
		return Money{}, ErrCurrency
	}
	var q apd.Decimal
	if _, err := calc.Quantize(&q, &d, int32(-n)); err != nil || q.Form != apd.Finite {
		return Money{}, ErrAmount
	}
	u := q.Coeff.MathBigInt()
	if q.Negative {
		u.Neg(u)
	}
	return fromUnits(u, currency)
}
