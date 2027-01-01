package securities

import (
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/terms"
)

func TestAsSource(t *testing.T) {
	split, buy, from := uuid.NewV7(), uuid.NewV7(), terms.Date("2025-12-30")
	trades := []Trade{{ID: buy, Day: "2025-02-02", Kind: "buy"}, {ID: split, Day: "2026-01-02", Kind: "split"}}
	got := AsSource(trades, []SplitFact{{trade: &split, from: &from}, {}})
	if got[0].Day != "2025-02-02" || got[1].Day != from || trades[1].Day != "2026-01-02" {
		t.Errorf("%+v, from %+v", got, trades)
	}
}
