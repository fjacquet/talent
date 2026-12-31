package imports

import (
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/statement"
)

func francs(t *testing.T, amount, currency string) *money.Money {
	t.Helper()
	m, err := money.Parse(amount, currency)
	if err != nil {
		t.Fatal(err)
	}
	return &m
}

func TestSameMoment(t *testing.T) {
	for _, x := range []struct {
		at      string
		seconds []string
		want    bool
	}{
		{"2026-01-05T10:00:00", []string{"2026-01-05T10:00:00"}, true},
		{"2026-01-05T10:00:00", []string{"2026-01-04T08:00:00", "2026-01-05T10:00:02"}, true},
		{"2026-01-05T10:00:00", []string{"2026-01-05T10:00:03"}, false},
		{"2026-01-05T23:59:59", []string{"2026-01-06T00:00:01"}, true},
		{"", []string{""}, false},
		{"2026-01-05T10:00:00", nil, false},
	} {
		if got := sameMoment(x.at, x.seconds); got != x.want {
			t.Errorf("sameMoment(%q, %q) = %v", x.at, x.seconds, got)
		}
	}
}

// half is a new row of a file that the bank marks as one side of a transfer.
func half(t *testing.T, account uuid.UUID, amount, currency, at string) *importRow {
	t.Helper()
	m := francs(t, amount, currency)
	return &importRow{account: account, amount: m, moved: m, decision: "new", day: dayNumber(at[:10]),
		data: storedRow{Row: &statement.Row{Kind: "transfer", OperatedOn: at[:10], At: at}}}
}

func TestPocketsPairByTheirSecond(t *testing.T) {
	current, savings := uuid.NewV7(), uuid.NewV7()
	d := &importDraft{rows: []*importRow{
		half(t, current, "-1", "CHF", "2026-01-05T10:00:00"), half(t, savings, "1", "CHF", "2026-01-06T11:00:00"),
		half(t, current, "-1", "CHF", "2026-01-06T11:00:00"), half(t, savings, "1", "CHF", "2026-01-05T10:00:00"),
	}}
	halvesInFile(d)
	for i, want := range []int{3, 2, 1, 0} {
		if d.rows[i].pair != d.rows[want] {
			t.Errorf("row %d is not paired with row %d", i, want)
		}
	}
}

func TestInvestmentTransferAcrossCurrencies(t *testing.T) {
	pocket, broker, other := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	const at = "2026-01-05T10:00:00"
	from := func(account uuid.UUID, amount, currency, second string) *candidate {
		m := francs(t, amount, currency)
		return &candidate{id: uuid.NewV7(), account: account, amount: *m, transferred: *m, awaiting: true, state: "posted",
			day: dayNumber(second[:10]), seconds: []string{second}}
	}
	for name, x := range map[string]struct {
		list             []*candidate
		decision, reason string
		targets          int
	}{
		"another currency":     {[]*candidate{from(pocket, "-100", "CHF", at)}, "new", "other_half", 1},
		"three seconds":        {[]*candidate{from(pocket, "-100", "CHF", "2026-01-05T10:00:03")}, "new", "", 0},
		"another broker":       {[]*candidate{from(other, "-100", "CHF", at)}, "new", "", 0},
		"the same way":         {[]*candidate{from(pocket, "100", "CHF", at)}, "new", "", 0},
		"other sum of dollars": {[]*candidate{from(pocket, "-100", "USD", at)}, "new", "", 0},
		"two of them":          {[]*candidate{from(pocket, "-100", "CHF", at), from(pocket, "-90", "EUR", at)}, "check", "several_halves", 2},
	} {
		r := half(t, broker, "110", "USD", at)
		d := &importDraft{rows: []*importRow{r}, editable: map[uuid.UUID]editableAccount{
			pocket: {currency: "CHF"}, broker: {currency: "USD", invest: true}, other: {currency: "CHF", invest: true}}}
		halves(d, x.list, map[uuid.UUID]bool{})
		if r.decision != x.decision || r.reason != x.reason || len(r.targets) != x.targets {
			t.Errorf("%s: %s, %q, %d targets", name, r.decision, r.reason, len(r.targets))
		}
	}
}
