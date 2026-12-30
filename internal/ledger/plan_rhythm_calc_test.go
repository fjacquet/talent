package ledger

import (
	"fmt"
	"testing"
	"uuid"

	"github.com/cockroachdb/apd/v3"
)

// Said as "currency months at-hand". The month is April 2027.
func TestRhythmReport(t *testing.T) {
	month := calcDay(t, "2027-04-01")
	account := func(kind, currency string, balance int64, total bool) *flow {
		f := &flow{kind: kind, currency: currency, inTotal: total}
		f.today.SetInt64(balance)
		return f
	}
	flows := []*flow{
		account("current", "CHF", 100, true),
		account("card", "CHF", -30, true),
		account("loan", "CHF", -900, true),
		account("savings", "CHF", 7, false),
		account("cash", "EUR", 5, true),
		account("current", "USD", 2, true),
	}
	// No more than twelve months, and none without a whole one.
	first := map[string]int{"CHF": monthNumber(month) - 40, "USD": monthNumber(month) + 1}
	got, err := rhythmReport(month, flows, first, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	var said []string
	for _, r := range got.Currencies {
		said = append(said, fmt.Sprintf("%s %d %s", r.Currency, r.Months, r.AtHand))
	}
	if want := "[CHF 12 70.00 EUR 0 5.00 USD 0 2.00]"; fmt.Sprint(said) != want {
		t.Errorf("got %v, want %s", said, want)
	}
}

// Six months, the last three against the three before.
func TestRising(t *testing.T) {
	more, most, little, steady := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	before, now := map[uuid.UUID]*apd.Decimal{}, map[uuid.UUID]*apd.Decimal{}
	for id, x := range map[uuid.UUID][2]int64{more: {300, 390}, most: {0, 600}, little: {30, 60}, steady: {3000, 3090}} {
		before[id], now[id] = apd.New(x[0], 0), apd.New(x[1], 0)
	}
	got, err := rising(before, now, 6, "CHF")
	if err != nil || len(got) != 2 || got[0].Category != most || got[1].Category != more {
		t.Fatal(got, err)
	}
	if said := fmt.Sprint(got[1].Before, " ", got[1].Now); said != "100.00 130.00" {
		t.Error(said)
	}
}
