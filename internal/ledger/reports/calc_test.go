package reports

import (
	"math/big"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/invest"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/securities"
)

func TestGrouped(t *testing.T) {
	top, sub := uuid.NewV7(), uuid.NewV7()
	parents, children, bad, err := grouped([]spendingRow{
		{currency: "CHF", spent: true, top: &top, whole: true, total: "12", n: 2},
		{currency: "CHF", spent: true, top: &top, sub: &top, total: "5"},
		{currency: "CHF", spent: true, top: &top, sub: &sub, total: "7"},
		{currency: "EUR", top: &top, whole: true, total: "1" + strings.Repeat("0", 40)},
	})
	if err != nil {
		t.Fatal(err)
	}
	k := spendingKey{currency: "CHF", spent: true, top: top}
	if len(parents) != 1 || parents[k].Count != 2 || len(children[k]) != 2 || !children[k][0].Direct || children[k][1].Direct || !bad["EUR"] {
		t.Errorf("%+v %+v %v", parents, children, bad)
	}
}

func TestValuationsAndPoints(t *testing.T) {
	account := uuid.NewV7()
	h := &securities.Held{Name: "ACME", Currency: "CHF", Trades: []invest.Trade{{Day: "2026-01-02", Kind: "in", Quantity: big.NewRat(2, 1), Amount: new(big.Rat), Fee: new(big.Rat)}}}
	points := netPointsOf(nil, valuations(map[uuid.UUID][]*securities.Held{account: {h}},
		map[uuid.UUID][2]string{account: {"2026-01-01", "2026-01-04"}},
		[]string{"2026-01-01", "2026-01-03", "2026-01-04"}, "2026-01-04"), false)
	// Not held yet on the first day, without a price on the second, the account closed on the third.
	if len(points["CHF"]) != 1 || !slices.Equal(points["CHF"]["2026-01-03"].unpriced, []string{"ACME"}) {
		t.Errorf("%+v", points["CHF"])
	}

	value, cash := francs(t, "3"), dec("10")
	p := netPointsOf([]cashSum{{"CHF", "2026-01-03", &cash}}, []valuation{{currency: "CHF", day: "2026-01-03", value: &value}}, false)["CHF"]["2026-01-03"]
	total, _ := p.sum.Money("CHF")
	part, _ := p.securities.Money("CHF")
	thirteen := francs(t, "13")
	if !p.known || !p.valued || !base.SameMoney(&total, &thirteen) || !base.SameMoney(&part, &value) {
		t.Errorf("%s of which %s", total, part)
	}
}
