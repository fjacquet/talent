package ledger

import (
	"testing"
	"time"

	"github.com/cockroachdb/apd/v3"
)

func TestLineRunning(t *testing.T) {
	b := &budgetRow{Currency: "CHF", lines: []budgetLine{monthlyLine(t)}}
	entries := []budgetEntry{{spent: true, day: day("2026-02-03"), value: dec("30")}}
	out, err := lineRunning(b, 0, nil, entries, day("2026-02-01"), day("2026-02-05"))
	if err != nil || out.From != "2026-02-01" || out.To != "2026-02-05" || len(out.Points) != 5 || out.Planned == nil {
		t.Fatalf("%+v %v", out, err)
	}
	// A period that has not begun has no day to show.
	if out, err = lineRunning(b, 0, nil, entries, day("2026-04-01"), day("2026-02-05")); err != nil || out.Points == nil || len(out.Points) != 0 {
		t.Errorf("%+v %v", out, err)
	}
}

func TestDaysRunning(t *testing.T) {
	value := dec("2")
	byDay := map[time.Time]*apd.Decimal{day("2026-03-02"): &value}
	out := daysRunning(byDay, "", day("2026-03-04"), "CHF")
	if out.From != "2026-03-02" || len(out.Points) != 3 || len(out.Months) != 1 {
		t.Errorf("%+v", out)
	}
	if out = daysRunning(nil, "2026-03-09", day("2026-03-04"), "CHF"); out.To != "2026-03-09" || out.Points == nil || out.Months != nil {
		t.Errorf("%+v", out)
	}
}
