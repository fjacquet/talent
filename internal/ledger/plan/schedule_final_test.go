package plan_test

// The findings of the review of the whole lot.

import (
	"slices"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/plan"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
)

// next is the first day from day on that the series still asks to be paid: written and planned, else
// only computed.
func nextDue(b ledgertest.Book, who plan.Schedule, day string) terms.Date {
	b.T.Helper()
	var days []terms.Date
	list, _ := b.Occurrences(b.Alice, who.Account)
	for _, o := range list {
		if o.State == "planned" && *o.OperatedOn >= terms.Date(day) {
			days = append(days, *o.OperatedOn)
		}
	}
	all, err := b.Plan.Schedules(ctx, b.Alice, "2029-01-01")
	b.Must(err)
	for _, s := range all {
		days = append(days, s.Later...)
	}
	if len(days) == 0 {
		b.T.Fatal("nothing more to pay")
	}
	return slices.Min(days)
}

// paidUntil makes a series from start and confirms each occurrence on its day up to last.
func paidUntil(b ledgertest.Book, at func(string), unit string, start, last terms.Date) plan.Schedule {
	b.T.Helper()
	at(string(start))
	in := b.Rent(b.Joint, string(start))
	in.Unit = unit
	s := b.Series(b.Alice, in)
	for _, day := range in.Rule.Days(start, last) {
		at(string(day))
		run(b, b.Alice, s.ID)
		list, _ := b.Occurrences(b.Alice, b.Joint)
		for _, o := range list {
			if *o.OperatedOn == day && o.State == "planned" {
				b.Move(b.Alice, o, "confirm")
			}
		}
	}
	return s
}

// I1: what was paid under another step covers no day of the new one but its own.
func TestSeriesNewStepKeepsItsFirstPayment(t *testing.T) {
	step := func(every int, unit, start string) []func(*plan.ScheduleInput) {
		return []func(*plan.ScheduleInput){func(in *plan.ScheduleInput) {
			in.Every, in.Unit, in.Start = every, unit, terms.Date(start)
		}}
	}
	for name, c := range map[string]struct {
		unit, start, last, changed string
		changes                    []func(*plan.ScheduleInput)
		want                       terms.Date
	}{
		"monthly to yearly, first day kept": {"month", "2026-01-01", "2026-11-01", "2026-11-10", step(1, "year", "2026-01-01"), "2027-01-01"},
		"monthly to yearly":                 {"month", "2026-11-01", "2027-01-01", "2027-01-15", step(1, "year", "2027-06-01"), "2027-06-01"},
		"monthly to quarterly":              {"month", "2026-11-01", "2027-01-01", "2027-01-15", step(3, "month", "2027-02-10"), "2027-02-10"},
		"weekly to monthly":                 {"week", "2027-01-04", "2027-02-01", "2027-02-02", step(1, "month", "2027-02-25"), "2027-02-25"},
		"changed twice in a row": {"month", "2026-11-01", "2027-01-01", "2027-01-15",
			append(step(1, "year", "2027-06-01"), step(3, "month", "2027-02-10")...), "2027-02-10"},
	} {
		t.Run(name, func(t *testing.T) {
			b, at := ledgertest.Clocked(t, c.start)
			s := paidUntil(b, at, c.unit, terms.Date(c.start), terms.Date(c.last))
			at(c.changed)
			for _, change := range c.changes {
				again(b, b.Alice, served(b, b.Alice), change)
			}
			if got := nextDue(b, served(b, b.Alice), c.changed); got != c.want {
				t.Fatalf("next = %s, want %s", got, c.want)
			}
			// And the run writes it when its day comes near.
			at(string(c.want))
			run(b, b.Alice, s.ID)
			_, written := b.Occurrences(b.Alice, b.Joint)
			if !slices.Contains(written, string(c.want)+" planned -100.00") {
				t.Fatalf("written = %q", written)
			}
		})
	}
}

// The change of step taken back leaves the series as it was, that day included.
func TestSeriesNewStepTakenBack(t *testing.T) {
	b, at := ledgertest.Clocked(t, "2027-01-01")
	paidUntil(b, at, "month", "2027-01-01", "2027-01-01")
	at("2027-01-15")
	again(b, b.Alice, served(b, b.Alice), func(in *plan.ScheduleInput) { in.Every = 3 })
	var from *string
	step := func() *string {
		b.Must(b.DB.Super.QueryRow(ctx, "SELECT step_from::text FROM talent.schedule").Scan(&from))
		return from
	}
	if d := step(); d == nil || *d != "2027-01-15" {
		t.Fatalf("step_from = %v", d)
	}
	b.MustUndo(b.Alice)
	if d := step(); d != nil {
		t.Fatalf("after the undo = %v", *d)
	}
	wantWritten(b, b.Joint, "2027-01-01 posted -100.00", "2027-02-01 planned -100.00")
}

// I3: a history file names a starting category in any language.
func TestHistoryFindsAStartingCategoryByEitherName(t *testing.T) {
	b := ledgertest.New(t)
	// As a family made in English holds it.
	newCategory(b, "Groceries")
	ids := map[string]uuid.UUID{"Courant": b.BankAccount("Joint", ledgertest.IbanJoint, 0, "2025-12-01")}
	p := b.Into(b.Alice, b.HistoryPreview(b.Alice, ledgertest.HistoryFile([]ledgertest.Past{
		{Date: "2026-01-06", Cents: -3000, Label: "Market", Category: "Courses"},
		{Date: "2026-01-07", Cents: -900, Label: "Market", Category: "Groceries"},
		{Date: "2026-01-08", Cents: -800, Label: "Market", Category: "Einkäufe"},
		{Date: "2026-01-09", Cents: -700, Label: "Market", Category: "Spesa"}})), ids)
	for _, c := range p.Categories {
		if c.New {
			t.Fatalf("categories = %+v", p.Categories)
		}
	}
}

// M2: the undo of a merge says the names of the starting categories in each language.
func TestUndoOfAMergeNamesBothLanguages(t *testing.T) {
	b := ledgertest.New(t)
	// As a family made in English holds it.
	newCategory(b, "Groceries")
	list, err := b.Names.Categories(ctx, b.Alice)
	b.Must(err)
	named := func(name string) uuid.UUID {
		return list[slices.IndexFunc(list, func(c names.Category) bool { return c.Name == name })].ID
	}
	b.Must(b.MergeCategory(ctx, b.Alice, named("Groceries"), b.Food))
	p := b.Next(b.Alice)
	if p.Merge == nil || p.Merge.FromNames["fr"] != "Courses" || p.Merge.IntoNames["fr"] != "Alimentation" {
		t.Fatalf("merge = %+v", p.Merge)
	}
}

// M3: an account that changes currency stops the series that would write in the old one.
func TestScheduleStopsOnAnotherCurrency(t *testing.T) {
	b, _ := ledgertest.Clocked(t, "2027-01-01")
	account, err := b.Accounts.CreateAccount(ctx, b.Alice, ledgertest.Cash("CHF", "0"))
	b.Must(err)
	b.Series(b.Alice, b.Rent(account.ID, "2100-01-01"))
	euro := "EUR"
	_, err = b.Accounts.UpdateAccount(ctx, b.Alice, account.ID, accounts.AccountPatch{Currency: &euro,
		OpeningBalance: ledgertest.Ptr(money.Money{Currency: "EUR"})})
	b.Must(err)
	if !served(b, b.Alice).Stopped {
		t.Fatal("not stopped")
	}
}

// M4: a merge taken back is not followed any more.
func TestSeriesDoesNotFollowAMergeTakenBack(t *testing.T) {
	b, _ := ledgertest.Clocked(t, "2027-01-01")
	b.Series(b.Alice, b.Rent(b.Joint, "2100-01-01"))
	b.Must(b.MergeCategory(ctx, b.Alice, b.Food, b.Fees))
	b.MustUndo(b.Alice)
	b.Must(b.Names.DeleteCategory(ctx, b.Alice, b.Food, &b.Fees))
	if p := b.Next(b.Alice); !p.Possible || p.Schedule == nil {
		t.Fatalf("next = %+v", p)
	}
}

// W1: an occurrence ahead, skipped or changed apart before the step changes, is one of the old step
// too: it does not take the first payment of the new one.
func TestSeriesNewStepAfterOneSkippedOrChangedAhead(t *testing.T) {
	yearly := func(in *plan.ScheduleInput) { in.Every, in.Unit, in.Start = 1, "year", "2027-06-01" }
	quarterly := func(in *plan.ScheduleInput) { in.Every, in.Unit, in.Start = 3, "month", "2027-03-10" }
	for name, touch := range map[string]func(b ledgertest.Book, o entries.Operation){
		"skipped": func(b ledgertest.Book, o entries.Operation) { b.Remove(b.Alice, o.ID, o.Version) },
		"changed": func(b ledgertest.Book, o entries.Operation) {
			other := ledgertest.Amount("CHF", "-111.00")
			b.Patch(b.Alice, o.ID, o.Version, entries.OperationPatch{Amount: &other})
		},
	} {
		t.Run(name, func(t *testing.T) {
			b, at := ledgertest.Clocked(t, "2026-11-01")
			paidUntil(b, at, "month", "2026-11-01", "2027-01-01")
			at("2027-01-15")
			list, _ := b.Occurrences(b.Alice, b.Joint)
			for _, o := range list {
				if o.State == "planned" {
					touch(b, o)
				}
			}
			again(b, b.Alice, served(b, b.Alice), yearly)
			want := func(day terms.Date) {
				t.Helper()
				all, err := b.Plan.Schedules(ctx, b.Alice, "2029-01-01")
				b.Must(err)
				if len(all[0].Later) == 0 || all[0].Later[0] != day {
					t.Fatalf("later = %v, want first %s", all[0].Later, day)
				}
			}
			want("2027-06-01")
			// A second change of step, the same day.
			again(b, b.Alice, served(b, b.Alice), quarterly)
			want("2027-03-10")
			// Taken back, the yearly step still has its first payment.
			b.MustUndo(b.Alice)
			want("2027-06-01")
		})
	}
}

// W2: a tolerance with decimals on a series of a currency that the account no longer has hides nothing.
func TestSchedulesAfterACurrencyWithoutDecimals(t *testing.T) {
	b, _ := ledgertest.Clocked(t, "2027-01-01")
	account, err := b.Accounts.CreateAccount(ctx, b.Alice, ledgertest.Cash("CHF", "0"))
	b.Must(err)
	in := b.Rent(account.ID, "2100-01-01")
	in.Tolerance = ledgertest.Ptr(ledgertest.Amount("CHF", "5.50"))
	b.Series(b.Alice, in)
	yen := "JPY"
	_, err = b.Accounts.UpdateAccount(ctx, b.Alice, account.ID, accounts.AccountPatch{Currency: &yen,
		OpeningBalance: ledgertest.Ptr(money.Money{Currency: "JPY"})})
	b.Must(err)
	if s := served(b, b.Alice); !s.Stopped || s.Tolerance.Currency != "CHF" {
		t.Fatalf("series = %+v", s)
	}
}

// An occurrence ahead that the new step has too belongs to it: paid, it still stands for the day that
// a later move of the start alone gives it.
func TestSeriesNewStepKeepsAnOccurrenceAheadAsItsOwn(t *testing.T) {
	b, at := ledgertest.Clocked(t, "2027-01-01")
	s := paidUntil(b, at, "month", "2027-01-01", "2027-01-01")
	at("2027-01-15")
	again(b, b.Alice, served(b, b.Alice), func(in *plan.ScheduleInput) { in.Every, in.Start = 2, "2027-02-01" })
	at("2027-02-01")
	payPlanned(b, "2027-02-01")
	at("2027-02-02")
	again(b, b.Alice, served(b, b.Alice), func(in *plan.ScheduleInput) { in.Start = "2027-02-10" })
	run(b, b.Alice, s.ID)
	if got := nextDue(b, served(b, b.Alice), "2027-02-02"); got != "2027-04-10" {
		t.Fatalf("next = %s", got)
	}
}

// Paid ahead of its day, an occurrence is not asked again when the new step begins a few days beside it.
func TestSeriesNewStepBesideAnOccurrencePaidAhead(t *testing.T) {
	b, at := ledgertest.Clocked(t, "2027-01-01")
	s := paidUntil(b, at, "month", "2027-01-01", "2027-01-01")
	at("2027-01-15")
	list, _ := b.Occurrences(b.Alice, b.Joint)
	next := list[len(list)-1]
	b.Patch(b.Alice, next.ID, next.Version, entries.OperationPatch{OperatedOn: entries.Set(ledgertest.Date("2027-01-15"))})
	payPlanned(b, "2027-01-15")
	again(b, b.Alice, served(b, b.Alice), func(in *plan.ScheduleInput) { in.Every, in.Start = 3, "2027-02-03" })
	run(b, b.Alice, s.ID)
	if got := nextDue(b, served(b, b.Alice), "2027-01-15"); got != "2027-05-03" {
		t.Fatalf("next = %s", got)
	}
}

// payPlanned confirms the occurrence planned on day.
func payPlanned(b ledgertest.Book, day terms.Date) {
	b.T.Helper()
	list, _ := b.Occurrences(b.Alice, b.Joint)
	for _, o := range list {
		if o.State == "planned" && *o.OperatedOn == day {
			b.Move(b.Alice, o, "confirm")
			return
		}
	}
	b.T.Fatalf("nothing planned on %s", day)
}
