package ledger

import (
	"errors"
	"fmt"
	"testing"
	"time"
	"uuid"
)

// A template takes what the categories and the payee of its ids have become, and keeps its own lines.
func TestFollowedAndWithIDs(t *testing.T) {
	category, merged, payee, kept, gone := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	had := Template{Payee: "Old", PayeeID: &payee, FeeCategory: &category, Splits: []SplitInput{{Category: &category}}}
	now := followed(had, map[uuid.UUID]*uuid.UUID{category: &merged, payee: &kept}, map[uuid.UUID]string{payee: "New"})
	if now.Payee != "New" || *now.PayeeID != kept || *now.FeeCategory != merged || *now.Splits[0].Category != merged ||
		*had.Splits[0].Category != category {
		t.Error(now, had)
	}
	lost := followed(Template{Payee: "Old", PayeeID: &gone}, nil, nil)
	if lost.PayeeID != nil || lost.Payee != "Old" || lost.Splits != nil {
		t.Error(lost)
	}
	if categories, payees := namedBy([]Template{had, {}}); len(categories) != 2 || len(payees) != 1 {
		t.Error(categories, payees)
	}
	// Said as it was served: the ids it had are kept.
	said := Template{Payee: "New", FeeCategory: &merged, Splits: []SplitInput{{Category: &merged}, {Category: &gone}}}
	got := said.withIDs(had, now)
	if *got.PayeeID != payee || *got.FeeCategory != category || *got.Splits[0].Category != category ||
		*got.Splits[1].Category != gone || *said.Splits[0].Category != merged {
		t.Error(got, said)
	}
	// Another payee has none yet.
	said.Payee = "Other"
	if got := said.withIDs(had, now); got.PayeeID != nil {
		t.Error(got.PayeeID)
	}
}

// What needs no book: the code or the field refused, empty when accepted.
func TestCheckRepeat(t *testing.T) {
	ok := Rule{Every: 1, Unit: "month", Start: "2027-01-01"}
	before := Date("2026-01-01")
	for name, c := range map[string]struct {
		t      Template
		r      Rule
		remind int
		want   string
	}{
		"accepted":      {Template{}, ok, 14, ""},
		"adjustment":    {Template{Splits: []SplitInput{{Kind: "adjustment"}}}, ok, 0, "adjustment_repeated "},
		"every":         {Template{}, Rule{Unit: "month", Start: ok.Start}, 0, "invalid_request every"},
		"unit":          {Template{}, Rule{Every: 1, Unit: "hour", Start: ok.Start}, 0, "invalid_request unit"},
		"count":         {Template{}, Rule{Every: 1, Unit: "day", Start: ok.Start, Count: 1001}, 0, "invalid_request count"},
		"fee shift":     {Template{FeeShift: 2}, ok, 0, "invalid_request fee_budget_shift"},
		"remind":        {Template{}, ok, 15, "invalid_request remind_days"},
		"end too early": {Template{}, Rule{Every: 1, Unit: "day", Start: ok.Start, Until: &before}, 0, "invalid_request until"},
	} {
		got := ""
		var rule *ErrRule
		if err := checkRepeat(c.t, c.r, c.remind); errors.As(err, &rule) {
			got = rule.Code + " " + rule.Field
		} else if err != nil {
			got = err.Error()
		}
		if got != c.want {
			t.Errorf("%s: got %q, want %q", name, got, c.want)
		}
	}
}

func TestTemplateFrom(t *testing.T) {
	category := uuid.NewV7()
	line := func(kind, amount string) Split {
		s := Split{Kind: kind, Amount: calcMoney(t, amount, "CHF")}
		if kind == "category" {
			s.Category = &category
		}
		return s
	}
	op := func(amount string, lines ...Split) *Operation {
		return &Operation{Amount: calcMoney(t, amount, "CHF"), Note: amount, Splits: lines}
	}
	got, err := templateFrom([]*Operation{op("-5", line("category", "-5"))})
	if err != nil || got.Amount.String() != "-5.00" || len(got.Splits) != 1 || got.Received != nil {
		t.Fatal(got, err)
	}
	got, err = templateFrom([]*Operation{op("-102", line("transfer", "-100"), line("category", "-2")), op("90", line("transfer", "90"))})
	if err != nil || got.Amount.String() != "102.00" || got.Received.String() != "90.00" || got.Fee.String() != "2.00" ||
		*got.FeeCategory != category || got.Splits != nil || got.ReceivedNote != "90" {
		t.Fatal(got, err)
	}
	for name, ops := range map[string][]*Operation{
		"adjustment_repeated": {op("-5", line("adjustment", "-5"))},
		"transfer_lines":      {op("-5", line("transfer", "-5")), op("5", line("transfer", "5"), line("category", "0"))},
	} {
		var rule *ErrRule
		if _, err := templateFrom(ops); !errors.As(err, &rule) || rule.Code != name {
			t.Error(name, err)
		}
	}
}

// What a changed series writes from, said as "writeFrom autoFrom", today being 10 March.
func TestTakenUp(t *testing.T) {
	month := Rule{Every: 1, Unit: "month", Start: "2027-01-15"}
	base := series{Rule: month, WriteFrom: "2027-01-15", AutoFrom: "2027-01-15", Version: 3}
	stopped, ended, auto := base, base, base
	stopped.Stopped = new(time.Time)
	ended.Rule.Count = 1
	moved := base
	moved.Rule.Start = "2027-02-20"
	auto.Auto = true
	author := uuid.NewV7()
	for name, c := range map[string]struct {
		old, said series
		want      string
	}{
		"unchanged":      {base, base, "2027-01-15 2027-01-15"},
		"taken up":       {stopped, stopped, "2027-03-10 2027-03-10"},
		"made automatic": {base, auto, "2027-01-15 2027-03-10"},
		"after its end":  {ended, base, "2027-03-10 2027-01-15"},
		"moved":          {base, moved, "2027-03-10 2027-01-15"},
	} {
		got := c.said.takenUp(&c.old, author, "2027-03-10")
		if said := fmt.Sprint(got.WriteFrom, " ", got.AutoFrom); said != c.want {
			t.Errorf("%s: got %s, want %s", name, said, c.want)
		}
		if got.Version != 4 || got.Author != author || got.Stopped != nil || c.said.Version != 3 {
			t.Error(name, got)
		}
	}
}

func TestStepFromAndEndedBefore(t *testing.T) {
	old := Rule{Every: 1, Unit: "month", Start: "2027-01-15"}
	rule := Rule{Every: 1, Unit: "year", Start: "2027-04-15"}
	marks := []mark{{Day: "2027-01-15"}, {Day: "2027-03-15"}, {Day: "2027-04-15"}}
	if got := stepFrom(rule, old, marks, "2027-03-10"); got != "2027-03-16" {
		t.Error(got)
	}
	if got := stepFrom(rule, old, nil, "2027-03-10"); got != "2027-03-10" {
		t.Error(got)
	}
	until := Date("2027-02-28")
	for name, c := range map[string]struct {
		had  *Date
		from Date
		want string
	}{
		"ends the day before":  {nil, "2027-03-10", "2027-03-09 2027-03-09"},
		"an earlier end stays": {&until, "2027-03-10", "2027-03-09 2027-02-28"},
		"before the start":     {nil, "2027-01-01", "2026-12-31 2027-01-14"},
		"on the day of start":  {nil, "2027-01-15", "2027-01-14 2027-01-14"},
	} {
		se := series{Rule: old, Version: 1}
		se.Rule.Until = c.had
		cur, last := se.endedBefore(c.from, uuid.Nil())
		if got := fmt.Sprint(last, " ", *cur.Rule.Until); got != c.want || cur.Version != 2 || se.Rule.Until != c.had {
			t.Errorf("%s: got %s, want %s", name, got, c.want)
		}
	}
}

// The days grouped, then what is said of each: changed apart, rewritten, set apart, to confirm.
func TestOccurrences(t *testing.T) {
	account, other := uuid.NewV7(), uuid.NewV7()
	day := Date("2027-03-15")
	wrote := &Operation{Account: account, Amount: calcMoney(t, "-5", "CHF"), OperatedOn: &day, Note: "a", State: "planned", Version: 1}
	op := *wrote
	op.ID = uuid.NewV7()
	days := byDay([]mark{{day, account, op.ID}, {day, other, uuid.NewV7()}, {"2027-04-15", account, uuid.NewV7()}},
		[]Operation{op})
	if len(days) != 2 || len(days[0].ops) != 2 || days[0].ops[1] != nil || days[0].planned() {
		t.Fatal(days)
	}
	one := occurrence{day: day, marks: []mark{{day, account, op.ID}}, ops: []*Operation{&op}}
	changed := *wrote
	changed.Note = "b"
	if one.changedApart([]*Operation{wrote}) || !one.changedApart([]*Operation{&changed}) || !one.changedApart(nil) {
		t.Error("changedApart")
	}
	next := rewritten(&op, &changed)
	if next.ID != op.ID || next.Version != 2 || next.Note != "b" || op.Note != "a" {
		t.Error(next)
	}
	// The written one carries the day of the rule, whatever the draft says.
	undated := *wrote
	undated.OperatedOn = nil
	if setApart(&op, []*Operation{&undated}, day) || !setApart(&op, []*Operation{&changed}, day) ||
		setApart(&op, nil, day) || !setApart(&op, []*Operation{}, day) || undated.OperatedOn != nil {
		t.Error("setApart")
	}
	booked := op
	booked.BookedOn = &day
	for name, c := range map[string]struct {
		op          *Operation
		from, today Date
		want        bool
	}{
		"due":         {&op, day, day, true},
		"not yet":     {&op, day, "2027-03-14", false},
		"before auto": {&op, "2027-03-16", "2027-03-20", false},
		"of the bank": {&booked, day, day, false},
		"gone":        {nil, day, day, false},
	} {
		if got := confirmsItself(c.op, c.from, c.today); got != c.want {
			t.Error(name, got)
		}
	}
}

func TestSeriesUnheld(t *testing.T) {
	se := series{WriteFrom: "2027-02-01", Rule: Rule{Every: 1, Unit: "month", Start: "2027-01-15"}}
	got := se.unheld([]mark{{Day: "2027-03-15"}}, "2027-01-01", "2027-04-30")
	if fmt.Sprint(got) != "[2027-02-15 2027-04-15]" {
		t.Error(got)
	}
}
