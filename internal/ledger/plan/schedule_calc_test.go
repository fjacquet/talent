package plan

import (
	"errors"
	"fmt"
	"testing"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/terms"
)

// What needs no book: the code or the field refused, empty when accepted.
func TestCheckRepeat(t *testing.T) {
	ok := Rule{Every: 1, Unit: "month", Start: "2027-01-01"}
	before := terms.Date("2026-01-01")
	for name, c := range map[string]struct {
		t      Template
		r      Rule
		remind int
		want   string
	}{
		"accepted":      {Template{}, ok, 14, ""},
		"adjustment":    {Template{Splits: []entries.SplitInput{{Kind: "adjustment"}}}, ok, 0, "adjustment_repeated "},
		"every":         {Template{}, Rule{Unit: "month", Start: ok.Start}, 0, "invalid_request every"},
		"unit":          {Template{}, Rule{Every: 1, Unit: "hour", Start: ok.Start}, 0, "invalid_request unit"},
		"count":         {Template{}, Rule{Every: 1, Unit: "day", Start: ok.Start, Count: 1001}, 0, "invalid_request count"},
		"fee shift":     {Template{FeeShift: 2}, ok, 0, "invalid_request fee_budget_shift"},
		"remind":        {Template{}, ok, 15, "invalid_request remind_days"},
		"end too early": {Template{}, Rule{Every: 1, Unit: "day", Start: ok.Start, Until: &before}, 0, "invalid_request until"},
	} {
		got := ""
		var rule *terms.ErrRule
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
	line := func(kind, amount string) entries.Split {
		s := entries.Split{Kind: kind, Amount: calcMoney(t, amount, "CHF")}
		if kind == "category" {
			s.Category = &category
		}
		return s
	}
	op := func(amount string, lines ...entries.Split) *entries.Operation {
		return &entries.Operation{Amount: calcMoney(t, amount, "CHF"), Note: amount, Splits: lines}
	}
	got, err := templateFrom([]*entries.Operation{op("-5", line("category", "-5"))})
	if err != nil || got.Amount.String() != "-5.00" || len(got.Splits) != 1 || got.Received != nil {
		t.Fatal(got, err)
	}
	got, err = templateFrom([]*entries.Operation{op("-102", line("transfer", "-100"), line("category", "-2")), op("90", line("transfer", "90"))})
	if err != nil || got.Amount.String() != "102.00" || got.Received.String() != "90.00" || got.Fee.String() != "2.00" ||
		*got.FeeCategory != category || got.Splits != nil || got.ReceivedNote != "90" {
		t.Fatal(got, err)
	}
	for name, ops := range map[string][]*entries.Operation{
		"adjustment_repeated": {op("-5", line("adjustment", "-5"))},
		"transfer_lines":      {op("-5", line("transfer", "-5")), op("5", line("transfer", "5"), line("category", "0"))},
	} {
		var rule *terms.ErrRule
		if _, err := templateFrom(ops); !errors.As(err, &rule) || rule.Code != name {
			t.Error(name, err)
		}
	}
}

// What a changed series writes from, said as "writeFrom autoFrom", today being 10 March.
func TestTakenUp(t *testing.T) {
	month := Rule{Every: 1, Unit: "month", Start: "2027-01-15"}
	base := Series{Rule: month, WriteFrom: "2027-01-15", AutoFrom: "2027-01-15", Version: 3}
	stopped, ended, auto := base, base, base
	stopped.Stopped = new(time.Time)
	ended.Rule.Count = 1
	moved := base
	moved.Rule.Start = "2027-02-20"
	auto.Auto = true
	author := uuid.NewV7()
	for name, c := range map[string]struct {
		old, said Series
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
