// Package loan computes the table of what is left to pay on a loan. It reads and writes nothing.
package loan

import (
	"errors"

	"github.com/cockroachdb/apd/v3"
	"github.com/fjacquet/talent/internal/money"
	gofinancial "github.com/razorpay/go-financial"
	"github.com/razorpay/go-financial/enums/paymentperiod"
	"github.com/shopspring/decimal"
)

// ErrNeverRepaid: an instalment does not reach beyond its interest, so the capital never falls.
var ErrNeverRepaid = errors.New("never repaid")

// Rate is the annual rate in percent from a day on, "2030-01-31". Repayment is the instalment of a
// fixed loan without insurance (zero: computed), else the capital paid back each time.
type Rate struct {
	From      string
	Rate      apd.Decimal
	Repayment apd.Decimal
}

// Terms of a loan. Fixed has the same instalment each time; otherwise interest plus a repayment.
// Rates are by their day; the first one also serves before it.
type Terms struct {
	Fixed     bool
	Every     int // months between two instalments
	Insurance apd.Decimal
	Rates     []Rate
}

// Row is one instalment; Payment is capital, interest and insurance.
type Row struct {
	Day       string      `json:"day"`
	Payment   money.Money `json:"payment"`
	Interest  money.Money `json:"interest"`
	Capital   money.Money `json:"capital"`
	Insurance money.Money `json:"insurance"`
	Remaining money.Money `json:"remaining"`
}

var calc = apd.BaseContext.WithPrecision(34)

// Table pays capital back over days, those still to come. The last day of a fixed loan takes what is
// left; it stops as soon as nothing is.
func Table(capital money.Money, t Terms, days []string) (rows []Row, err error) {
	rows = []Row{}
	insurance, err := money.Round(t.Insurance, capital.Currency)
	if err != nil {
		return nil, err
	}
	left, at := capital, -1
	var i, instalment apd.Decimal
	for n, day := range days {
		if left.Amount.Sign() <= 0 {
			break
		}
		now := 0
		for k, r := range t.Rates {
			if r.From <= day {
				now = k
			}
		}
		ed := apd.MakeErrDecimal(calc)
		if now != at {
			at = now
			// Of one period: percent a year, times the months, over twelve hundred.
			ed.Mul(&i, &t.Rates[at].Rate, apd.New(int64(t.Every), 0))
			ed.Quo(&i, &i, apd.New(1200, 0))
			instalment = t.Rates[at].Repayment
			if t.Fixed && instalment.IsZero() {
				if instalment, err = annuity(&left.Amount, &i, len(days)-n); err != nil {
					return nil, err
				}
			}
		}
		var exact apd.Decimal
		ed.Mul(&exact, &left.Amount, &i)
		if err := ed.Err(); err != nil {
			return nil, err
		}
		interest, err := money.Round(exact, capital.Currency)
		if err != nil {
			return nil, err
		}
		back, err := money.Round(instalment, capital.Currency)
		if err != nil {
			return nil, err
		}
		if t.Fixed {
			if back, err = back.Add(interest.Neg()); err != nil {
				return nil, err
			}
			if n == len(days)-1 {
				back = left
			} else if back.Amount.Sign() <= 0 {
				return nil, ErrNeverRepaid
			}
		}
		if back.Amount.Cmp(&left.Amount) > 0 {
			back = left
		}
		row := Row{Day: day, Interest: interest, Capital: back, Insurance: insurance}
		if row.Payment, err = back.Add(interest); err != nil {
			return nil, err
		}
		if row.Payment, err = row.Payment.Add(insurance); err != nil {
			return nil, err
		}
		if left, err = left.Add(back.Neg()); err != nil {
			return nil, err
		}
		row.Remaining = left
		rows = append(rows, row)
	}
	return rows, nil
}

// annuity is the constant instalment that pays p back in n times at i a period, by go-financial's Pmt
// (which answers the outgoing payment, negative). Only that formula is taken from it: its dates are wrong
// at the end of a month, and its table knows neither a change of rate nor our rounding. It panics on no
// period, so that is refused here.
func annuity(p, i *apd.Decimal, n int) (out apd.Decimal, err error) {
	if n < 1 {
		return out, errors.New("loan: no instalment left")
	}
	// The two decimal types meet as plain text, which is exact both ways.
	rate, err := decimal.NewFromString(i.Text('f'))
	if err != nil {
		return out, err
	}
	capital, err := decimal.NewFromString(p.Text('f'))
	if err != nil {
		return out, err
	}
	pmt := gofinancial.Pmt(rate, int64(n), capital, decimal.Zero, paymentperiod.ENDING).Neg()
	_, _, err = out.SetString(pmt.String())
	return out, err
}
