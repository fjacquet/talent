package ledger

import (
	"github.com/cockroachdb/apd/v3"

	"github.com/fjacquet/talent/internal/money"
)

// sum is the context of the additions of amounts: exact, whatever their number, so that what it returns
// besides the result says nothing.
var sum = apd.BaseContext.WithPrecision(60)

// exact is the context of what is read from the database and of what is divided.
var exact = apd.BaseContext.WithPrecision(38)

// apdSum adds up amounts exactly, so that only the result has to fit.
type apdSum struct{ sum apd.Decimal }

func (x *apdSum) add(m money.Money) { _, _ = sum.Add(&x.sum, &x.sum, &m.Amount) }

func (x *apdSum) money(currency string) (money.Money, bool) {
	m, err := money.Parse(x.sum.Text('f'), currency)
	return m, err == nil
}

// addTo adds v to the sum at key.
func addTo[K comparable](into map[K]*apd.Decimal, key K, v *apd.Decimal) {
	if into[key] == nil {
		into[key] = new(apd.Decimal)
	}
	_, _ = sum.Add(into[key], into[key], v)
}

// valueOf is a copy of the sum at key, zero without one.
func valueOf[K comparable](from map[K]*apd.Decimal, key K) (out apd.Decimal) {
	if v := from[key]; v != nil {
		out.Set(v)
	}
	return out
}
