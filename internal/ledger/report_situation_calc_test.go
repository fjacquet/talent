package ledger

import (
	"math/big"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/invest"
)

func TestSituationSince(t *testing.T) {
	for _, c := range []struct{ today, first, want string }{
		{"2026-03-31", "2020-01-01", "2026-02-28"},
		{"2026-03-31", "2026-03-10", "2026-03-10"},
		{"2026-03-31", "2026-04-05", "2026-03-31"},
	} {
		if got := situationSince(day(c.today), day(c.first)); !got.Equal(day(c.want)) {
			t.Errorf("%s, opened %s: %s", c.today, c.first, got)
		}
	}
}

func TestHoldingParts(t *testing.T) {
	kept, gone := uuid.NewV7(), uuid.NewV7()
	h := &held{currency: "CHF", trades: []invest.Trade{{ID: "buy", Day: "2026-03-02", Kind: "buy", Quantity: big.NewRat(2, 1), Amount: new(big.Rat), Fee: new(big.Rat)}}}
	now, then := holdingParts(
		map[uuid.UUID][2]string{kept: {"2026-01-01", ""}, gone: {"2026-01-01", "2026-03-01"}},
		map[uuid.UUID][]*held{kept: {h}, gone: {h}},
		map[uuid.UUID]string{kept: "EUR"},
		map[string]movement{"buy": {money: new(dec("-20"))}},
		[]string{"2026-03-01", "2026-04-01"}, "2026-04-01")
	// Bought since: it was not there then, and the account closed by the first day has no part.
	if len(now) != 1 || len(then) != 0 || now[0].paidIn != "EUR" || now[0].money.String() != "-20" || now[0].amount != nil {
		t.Errorf("%+v %+v", now, then)
	}
}
