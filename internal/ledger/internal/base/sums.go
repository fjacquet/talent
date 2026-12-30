package base

import (
	"github.com/cockroachdb/apd/v3"

	"github.com/fjacquet/talent/internal/money"
)

// Sum is the context of the additions of amounts: exact, whatever their number, so that what it returns
// besides the result says nothing.
var Sum = apd.BaseContext.WithPrecision(60)

// Exact is the context of what is read from the database and of what is divided.
var Exact = apd.BaseContext.WithPrecision(38)

// ApdSum adds up amounts exactly, so that only the result has to fit.
type ApdSum struct{ Sum apd.Decimal }

// Add adds the amount of m, whatever its currency.
func (x *ApdSum) Add(m money.Money) { _, _ = Sum.Add(&x.Sum, &x.Sum, &m.Amount) }

// Money is the sum in currency, false when it does not fit an amount.
func (x *ApdSum) Money(currency string) (money.Money, bool) {
	m, err := money.Parse(x.Sum.Text('f'), currency)
	return m, err == nil
}

// AddTo adds v to the sum at key.
func AddTo[K comparable](into map[K]*apd.Decimal, key K, v *apd.Decimal) {
	if into[key] == nil {
		into[key] = new(apd.Decimal)
	}
	_, _ = Sum.Add(into[key], into[key], v)
}

// ValueOf is a copy of the sum at key, zero without one.
func ValueOf[K comparable](from map[K]*apd.Decimal, key K) (out apd.Decimal) {
	if v := from[key]; v != nil {
		out.Set(v)
	}
	return out
}
