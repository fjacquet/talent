package entries

import (
	"slices"
	"time"
	"uuid"

	"github.com/cockroachdb/apd/v3"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/money"
)

// Whether two operations of the books are the two sides of one transfer. An import searches for itself
// (imports/decide.go), as a file is not the books, and shares the days and the moment.

// Moment is how a row of a file and a bank line say their time, without a zone.
const Moment = "2006-01-02T15:04:05"

// How many seconds apart two files of Revolut say one moment: a pocket and its trades of crypto, then an account
// of money and a broker, whose automatic top-ups come six or seven seconds after the bank line.
const (
	NearSeconds   = 2
	BrokerSeconds = 8
)

// Around are the seconds that count as the moment at: by at most on either side.
func Around(at string, by int) (out []string) {
	t, err := time.Parse(Moment, at)
	if err != nil {
		return nil
	}
	for off := -by; off <= by; off++ {
		out = append(out, t.Add(time.Duration(off)*time.Second).Format(Moment))
	}
	return out
}

// SameMoment reports that one of seconds is the moment at.
func SameMoment(at string, seconds []string, by int) bool {
	return slices.ContainsFunc(Around(at, by), func(second string) bool { return slices.Contains(seconds, second) })
}

// NearDays is how far apart two banks may book the sides of one transfer.
const NearDays = 3

// Side is what an operation says of itself as one side of a transfer.
type Side struct {
	ID, Account uuid.UUID
	Day         int
	// Moved is what the transfer moves on this side, its fee aside.
	Moved money.Money
	// Of its bank lines: their seconds, and the kinds of file they come from.
	Seconds, Sources []string
	// Invest: its account holds securities. Awaiting: it is a transfer already, or its bank says so.
	Invest, Awaiting bool
}

// Fit is how two sides go together, the surest last.
type Fit int

// The fits. NoFit: they are not two sides of one transfer.
const (
	NoFit     Fit = iota
	FitDay        // a broker and an account of money, two currencies, one day
	FitFee        // what is missing on arrival may be a fee
	FitAmount     // opposite amounts, a few days apart
	FitMoment     // one moment
)

// FitOf tells how a and b go together, whichever comes first.
func FitOf(a, b Side) Fit {
	if a.Account == b.Account || a.Moved.Amount.Sign()*b.Moved.Amount.Sign() >= 0 || base.Apart(a.Day, b.Day) > NearDays {
		return NoFit
	}
	by := NearSeconds
	if a.Invest != b.Invest {
		by = BrokerSeconds
	}
	moment := slices.ContainsFunc(a.Seconds, func(at string) bool { return SameMoment(at, b.Seconds, by) })
	// Two rows of one kind of file have one clock: another second is another movement.
	if !moment && len(a.Seconds) > 0 && len(b.Seconds) > 0 && slices.ContainsFunc(a.Sources, func(s string) bool { return slices.Contains(b.Sources, s) }) {
		return NoFit
	}
	if a.Moved.Currency != b.Moved.Currency {
		switch {
		case !a.Awaiting || !b.Awaiting:
			return NoFit
		case moment:
			return FitMoment
		case a.Invest != b.Invest && a.Day == b.Day:
			return FitDay
		}
		return NoFit
	}
	opposite := b.Moved.Neg()
	switch {
	case base.SameMoney(&a.Moved, &opposite) && moment:
		return FitMoment
	case base.SameMoney(&a.Moved, &opposite):
		return FitAmount
	case (a.Awaiting || b.Awaiting) && lost(a.Moved, b.Moved) != nil:
		return FitFee
	}
	return NoFit
}

// lost is what is missing on arrival of a and b, one currency and two signs, when it may be a fee: 2 in a
// hundred and 10 units at most. Nil otherwise.
func lost(a, b money.Money) *money.Money {
	sent, got := a, b
	if sent.Amount.Sign() > 0 {
		sent, got = b, a
	}
	gap, err := sent.Neg().Add(got.Neg())
	if err != nil || gap.Amount.Sign() <= 0 || gap.Amount.Cmp(apd.New(10, 0)) > 0 {
		return nil
	}
	var fifty apd.Decimal
	if _, err := base.Sum.Mul(&fifty, &gap.Amount, apd.New(50, 0)); err != nil {
		return nil
	}
	if left := sent.Neg(); fifty.Cmp(&left.Amount) > 0 {
		return nil
	}
	return &gap
}

// Lost is the fee that two sides say of one another, nil when their amounts are opposite or too far apart.
func Lost(a, b Side) *money.Money {
	if FitOf(a, b) != FitFee {
		return nil
	}
	return lost(a.Moved, b.Moved)
}

// AsTransfer gives o, of one line of a category, the line of the transfer id: nothing of the category stays.
func AsTransfer(o Operation, id uuid.UUID) Operation {
	l := o.Splits[0]
	l.Kind, l.Category, l.Transfer, l.Refund, l.Excluded, l.BudgetShift = "transfer", nil, &id, false, false, 0
	o.Splits = []Split{l}
	return o
}
