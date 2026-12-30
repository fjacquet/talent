package ledger

import (
	"slices"
	"testing"
	"uuid"
)

// monthlyLine allows 100 a month from January 2026, and keeps what is left.
func monthlyLine(t *testing.T) budgetLine {
	t.Helper()
	return budgetLine{ID: uuid.NewV7(), Side: "spent", Every: 1, Unit: "month", Carry: true, starts: day("2026-01-01"),
		amounts: []budgetAmount{{day("2026-01-01"), dec("100")}}}
}

func TestWithFigures(t *testing.T) {
	lines := []budgetLine{monthlyLine(t)}
	entry := func(on, value string) budgetEntry { return budgetEntry{spent: true, day: day(on), value: dec(value)} }
	got, err := Budget{Currency: "CHF"}.withFigures(lines, nil,
		[]budgetEntry{entry("2026-01-10", "40"), entry("2026-02-10", "30")}, []budgetEntry{entry("2026-02-20", "5")}, day("2026-02-15"))
	if err != nil || len(got.Lines) != 1 {
		t.Fatalf("%+v %v", got, err)
	}
	l := got.Lines[0]
	for _, c := range []struct{ name, got, want string }{
		{"carried", l.Carried.String(), "60"}, {"spent", l.Spent.String(), "30"}, {"left", l.Left.String(), "130"},
		{"planned", l.Planned.String(), "5"}, {"month left", got.Month.Left.String(), "125"}, {"outside", got.Outside.String(), "0"},
	} {
		if a, b := francs(t, c.got), francs(t, c.want); !sameMoney(&a, &b) {
			t.Errorf("%s: %s, want %s", c.name, c.got, c.want)
		}
	}
	if none, err := (Budget{Currency: "CHF"}).withFigures(nil, nil, nil, nil, day("2026-02-15")); err != nil || none.Lines == nil {
		t.Errorf("without a line the list is empty: %+v %v", none, err)
	}
}

func TestSplitsCounted(t *testing.T) {
	lines := []budgetLine{monthlyLine(t)}
	a, b, c := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	entries := []budgetEntry{{spent: true, day: day("2026-02-01")}, {spent: true, day: day("2026-01-31")}, {day: day("2026-02-02")}}
	if got := splitsCounted(lines, nil, entries, []uuid.UUID{a, b, c}, 0, day("2026-02-15")); !slices.Equal(got, []uuid.UUID{a}) {
		t.Errorf("%v", got)
	}
	// What no line takes: nothing here, as an empty list.
	if got := splitsCounted(lines, nil, entries, []uuid.UUID{a, b, c}, -1, day("2026-02-15")); got == nil || len(got) != 0 {
		t.Errorf("%v", got)
	}
}

func TestLineCheck(t *testing.T) {
	good := LineInput{Side: "spent", Every: 1, Unit: "month", Amount: francs(t, "1"), Starts: "2026-01-01"}
	for _, c := range []struct {
		change  func(*LineInput)
		refused string
	}{
		{func(*LineInput) {}, ""},
		{func(in *LineInput) { in.Side = "both" }, "invalid_request"},
		{func(in *LineInput) { in.Every = 121 }, "invalid_request"},
		{func(in *LineInput) { in.Unit = "day" }, "invalid_request"},
		{func(in *LineInput) { in.Amount = francs(t, "-1") }, "invalid_request"},
		{func(in *LineInput) { in.Ends = new(Date("2025-12-31")) }, "invalid_request"},
	} {
		in := good
		c.change(&in)
		if _, _, err := in.check("CHF"); code(err) != c.refused {
			t.Errorf("%+v: %v", in, err)
		}
	}
}

func TestAmountsAfter(t *testing.T) {
	l := monthlyLine(t)
	amount, was := francs(t, "80"), francs(t, "100")
	got, changed, err := amountsAfter(l, 1, LinePatch{Amount: &amount, Was: &was, Scope: "from"}, "CHF")
	if err != nil || len(got) != 2 || len(changed.Previous) != 1 || len(changed.Amounts) != 2 || len(l.amounts) != 1 {
		t.Fatalf("%v %+v %v", got, changed, err)
	}
	if got, changed, err := amountsAfter(l, 1, LinePatch{}, "CHF"); got != nil || changed != nil || err != nil {
		t.Errorf("a patch without amounts leaves them: %v %v %v", got, changed, err)
	}
	p := LinePatch{Amounts: changed.Previous, Replacing: changed.Amounts}
	if _, _, err := amountsAfter(l, 1, p, "CHF"); code(err) != "version_conflict" {
		t.Errorf("another list than the one held: %v", err)
	}
}

func TestProposalFigures(t *testing.T) {
	for _, c := range []struct {
		first string
		want  int
	}{{"2026-01-01", 3}, {"2026-01-02", 2}, {"2020-05-01", 12}, {"2026-03-02", 0}} {
		if got := wholeMonths(day(c.first), day("2026-04-01")); got != c.want {
			t.Errorf("since %s: %d, want %d", c.first, got, c.want)
		}
	}
	got, err := monthlyAverage(dec("100"), 3, "CHF")
	if want := francs(t, "33.33"); err != nil || !sameMoney(&got, &want) {
		t.Errorf("%s %v", got, err)
	}
}
