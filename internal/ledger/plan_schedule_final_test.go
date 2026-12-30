package ledger_test

// The findings of the review of the whole lot.

import (
	"slices"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/money"
)

// next is the first day from day on that the series still asks to be paid: written and planned, else
// only computed.
func (b book) nextDue(who ledger.Schedule, day string) ledger.Date {
	b.t.Helper()
	var days []ledger.Date
	list, _ := b.occurrences(b.Alice, who.Account)
	for _, o := range list {
		if o.State == "planned" && *o.OperatedOn >= ledger.Date(day) {
			days = append(days, *o.OperatedOn)
		}
	}
	all, err := b.Schedules(ctx, b.Alice, "2029-01-01")
	b.must(err)
	for _, s := range all {
		days = append(days, s.Later...)
	}
	if len(days) == 0 {
		b.t.Fatal("nothing more to pay")
	}
	return slices.Min(days)
}

// paidUntil makes a series from start and confirms each occurrence on its day up to last.
func (b book) paidUntil(at func(string), unit string, start, last ledger.Date) ledger.Schedule {
	b.t.Helper()
	at(string(start))
	in := b.rent(b.Joint, string(start))
	in.Unit = unit
	s := b.series(b.Alice, in)
	for _, day := range in.Rule.Days(start, last) {
		at(string(day))
		b.run(b.Alice, s.ID)
		list, _ := b.occurrences(b.Alice, b.Joint)
		for _, o := range list {
			if *o.OperatedOn == day && o.State == "planned" {
				b.move(b.Alice, o, "confirm")
			}
		}
	}
	return s
}

// I1: what was paid under another step covers no day of the new one but its own.
func TestSeriesNewStepKeepsItsFirstPayment(t *testing.T) {
	step := func(every int, unit, start string) []func(*ledger.ScheduleInput) {
		return []func(*ledger.ScheduleInput){func(in *ledger.ScheduleInput) {
			in.Every, in.Unit, in.Start = every, unit, ledger.Date(start)
		}}
	}
	for name, c := range map[string]struct {
		unit, start, last, changed string
		changes                    []func(*ledger.ScheduleInput)
		want                       ledger.Date
	}{
		"monthly to yearly, first day kept": {"month", "2026-01-01", "2026-11-01", "2026-11-10", step(1, "year", "2026-01-01"), "2027-01-01"},
		"monthly to yearly":                 {"month", "2026-11-01", "2027-01-01", "2027-01-15", step(1, "year", "2027-06-01"), "2027-06-01"},
		"monthly to quarterly":              {"month", "2026-11-01", "2027-01-01", "2027-01-15", step(3, "month", "2027-02-10"), "2027-02-10"},
		"weekly to monthly":                 {"week", "2027-01-04", "2027-02-01", "2027-02-02", step(1, "month", "2027-02-25"), "2027-02-25"},
		"changed twice in a row": {"month", "2026-11-01", "2027-01-01", "2027-01-15",
			append(step(1, "year", "2027-06-01"), step(3, "month", "2027-02-10")...), "2027-02-10"},
	} {
		t.Run(name, func(t *testing.T) {
			b, at := clocked(t, c.start)
			s := b.paidUntil(at, c.unit, ledger.Date(c.start), ledger.Date(c.last))
			at(c.changed)
			for _, change := range c.changes {
				b.again(b.Alice, b.served(b.Alice), change)
			}
			if got := b.nextDue(b.served(b.Alice), c.changed); got != c.want {
				t.Fatalf("next = %s, want %s", got, c.want)
			}
			// And the run writes it when its day comes near.
			at(string(c.want))
			b.run(b.Alice, s.ID)
			_, written := b.occurrences(b.Alice, b.Joint)
			if !slices.Contains(written, string(c.want)+" planned -100.00") {
				t.Fatalf("written = %q", written)
			}
		})
	}
}

// The change of step taken back leaves the series as it was, that day included.
func TestSeriesNewStepTakenBack(t *testing.T) {
	b, at := clocked(t, "2027-01-01")
	b.paidUntil(at, "month", "2027-01-01", "2027-01-01")
	at("2027-01-15")
	b.again(b.Alice, b.served(b.Alice), func(in *ledger.ScheduleInput) { in.Every = 3 })
	var from *string
	step := func() *string {
		b.must(b.db.Super.QueryRow(ctx, "SELECT step_from::text FROM talent.schedule").Scan(&from))
		return from
	}
	if d := step(); d == nil || *d != "2027-01-15" {
		t.Fatalf("step_from = %v", d)
	}
	b.undo(b.Alice)
	if d := step(); d != nil {
		t.Fatalf("after the undo = %v", *d)
	}
	b.wantWritten(b.Joint, "2027-01-01 posted -100.00", "2027-02-01 planned -100.00")
}

// I3: a history file names a starting category in any language.
func TestHistoryFindsAStartingCategoryByEitherName(t *testing.T) {
	b := newBook(t)
	// As a family made in English holds it.
	b.newCategory("Groceries")
	ids := map[string]uuid.UUID{"Courant": b.bankAccount("Joint", ibanJoint, 0, "2025-12-01")}
	p := b.into(b.Alice, b.historyPreview(b.Alice, history([]past{
		{date: "2026-01-06", cents: -3000, label: "Market", category: "Courses"},
		{date: "2026-01-07", cents: -900, label: "Market", category: "Groceries"},
		{date: "2026-01-08", cents: -800, label: "Market", category: "Einkäufe"},
		{date: "2026-01-09", cents: -700, label: "Market", category: "Spesa"}})), ids)
	for _, c := range p.Categories {
		if c.New {
			t.Fatalf("categories = %+v", p.Categories)
		}
	}
}

// M2: the undo of a merge says the names of the starting categories in each language.
func TestUndoOfAMergeNamesBothLanguages(t *testing.T) {
	b := newBook(t)
	// As a family made in English holds it.
	b.newCategory("Groceries")
	list, err := b.Categories(ctx, b.Alice)
	b.must(err)
	named := func(name string) uuid.UUID {
		return list[slices.IndexFunc(list, func(c ledger.Category) bool { return c.Name == name })].ID
	}
	b.must(b.MergeCategory(ctx, b.Alice, named("Groceries"), b.Food))
	p := b.next(b.Alice)
	if p.Merge == nil || p.Merge.FromNames["fr"] != "Courses" || p.Merge.IntoNames["fr"] != "Alimentation" {
		t.Fatalf("merge = %+v", p.Merge)
	}
}

// M3: an account that changes currency stops the series that would write in the old one.
func TestScheduleStopsOnAnotherCurrency(t *testing.T) {
	b, _ := clocked(t, "2027-01-01")
	account, err := b.CreateAccount(ctx, b.Alice, cash("CHF", "0"))
	b.must(err)
	b.series(b.Alice, b.rent(account.ID, "2100-01-01"))
	euro := "EUR"
	_, err = b.UpdateAccount(ctx, b.Alice, account.ID, ledger.AccountPatch{Currency: &euro,
		OpeningBalance: ptr(money.Money{Currency: "EUR"})})
	b.must(err)
	if !b.served(b.Alice).Stopped {
		t.Fatal("not stopped")
	}
}

// M4: a merge taken back is not followed any more.
func TestSeriesDoesNotFollowAMergeTakenBack(t *testing.T) {
	b, _ := clocked(t, "2027-01-01")
	b.series(b.Alice, b.rent(b.Joint, "2100-01-01"))
	b.must(b.MergeCategory(ctx, b.Alice, b.Food, b.Fees))
	b.undo(b.Alice)
	b.must(b.DeleteCategory(ctx, b.Alice, b.Food, &b.Fees))
	if p := b.next(b.Alice); !p.Possible || p.Schedule == nil {
		t.Fatalf("next = %+v", p)
	}
}

// W1: an occurrence ahead, skipped or changed apart before the step changes, is one of the old step
// too: it does not take the first payment of the new one.
func TestSeriesNewStepAfterOneSkippedOrChangedAhead(t *testing.T) {
	yearly := func(in *ledger.ScheduleInput) { in.Every, in.Unit, in.Start = 1, "year", "2027-06-01" }
	quarterly := func(in *ledger.ScheduleInput) { in.Every, in.Unit, in.Start = 3, "month", "2027-03-10" }
	for name, touch := range map[string]func(b book, o ledger.Operation){
		"skipped": func(b book, o ledger.Operation) { b.remove(b.Alice, o.ID, o.Version) },
		"changed": func(b book, o ledger.Operation) {
			other := amount("CHF", "-111.00")
			b.patch(b.Alice, o.ID, o.Version, ledger.OperationPatch{Amount: &other})
		},
	} {
		t.Run(name, func(t *testing.T) {
			b, at := clocked(t, "2026-11-01")
			b.paidUntil(at, "month", "2026-11-01", "2027-01-01")
			at("2027-01-15")
			list, _ := b.occurrences(b.Alice, b.Joint)
			for _, o := range list {
				if o.State == "planned" {
					touch(b, o)
				}
			}
			b.again(b.Alice, b.served(b.Alice), yearly)
			want := func(day ledger.Date) {
				t.Helper()
				all, err := b.Schedules(ctx, b.Alice, "2029-01-01")
				b.must(err)
				if len(all[0].Later) == 0 || all[0].Later[0] != day {
					t.Fatalf("later = %v, want first %s", all[0].Later, day)
				}
			}
			want("2027-06-01")
			// A second change of step, the same day.
			b.again(b.Alice, b.served(b.Alice), quarterly)
			want("2027-03-10")
			// Taken back, the yearly step still has its first payment.
			b.undo(b.Alice)
			want("2027-06-01")
		})
	}
}

// W2: a tolerance with decimals on a series of a currency that the account no longer has hides nothing.
func TestSchedulesAfterACurrencyWithoutDecimals(t *testing.T) {
	b, _ := clocked(t, "2027-01-01")
	account, err := b.CreateAccount(ctx, b.Alice, cash("CHF", "0"))
	b.must(err)
	in := b.rent(account.ID, "2100-01-01")
	in.Tolerance = ptr(amount("CHF", "5.50"))
	b.series(b.Alice, in)
	yen := "JPY"
	_, err = b.UpdateAccount(ctx, b.Alice, account.ID, ledger.AccountPatch{Currency: &yen,
		OpeningBalance: ptr(money.Money{Currency: "JPY"})})
	b.must(err)
	if s := b.served(b.Alice); !s.Stopped || s.Tolerance.Currency != "CHF" {
		t.Fatalf("series = %+v", s)
	}
}

// An occurrence ahead that the new step has too belongs to it: paid, it still stands for the day that
// a later move of the start alone gives it.
func TestSeriesNewStepKeepsAnOccurrenceAheadAsItsOwn(t *testing.T) {
	b, at := clocked(t, "2027-01-01")
	s := b.paidUntil(at, "month", "2027-01-01", "2027-01-01")
	at("2027-01-15")
	b.again(b.Alice, b.served(b.Alice), func(in *ledger.ScheduleInput) { in.Every, in.Start = 2, "2027-02-01" })
	at("2027-02-01")
	b.payPlanned("2027-02-01")
	at("2027-02-02")
	b.again(b.Alice, b.served(b.Alice), func(in *ledger.ScheduleInput) { in.Start = "2027-02-10" })
	b.run(b.Alice, s.ID)
	if got := b.nextDue(b.served(b.Alice), "2027-02-02"); got != "2027-04-10" {
		t.Fatalf("next = %s", got)
	}
}

// Paid ahead of its day, an occurrence is not asked again when the new step begins a few days beside it.
func TestSeriesNewStepBesideAnOccurrencePaidAhead(t *testing.T) {
	b, at := clocked(t, "2027-01-01")
	s := b.paidUntil(at, "month", "2027-01-01", "2027-01-01")
	at("2027-01-15")
	list, _ := b.occurrences(b.Alice, b.Joint)
	next := list[len(list)-1]
	b.patch(b.Alice, next.ID, next.Version, ledger.OperationPatch{OperatedOn: ledger.Set(date("2027-01-15"))})
	b.payPlanned("2027-01-15")
	b.again(b.Alice, b.served(b.Alice), func(in *ledger.ScheduleInput) { in.Every, in.Start = 3, "2027-02-03" })
	b.run(b.Alice, s.ID)
	if got := b.nextDue(b.served(b.Alice), "2027-01-15"); got != "2027-05-03" {
		t.Fatalf("next = %s", got)
	}
}

// payPlanned confirms the occurrence planned on day.
func (b book) payPlanned(day ledger.Date) {
	b.t.Helper()
	list, _ := b.occurrences(b.Alice, b.Joint)
	for _, o := range list {
		if o.State == "planned" && *o.OperatedOn == day {
			b.move(b.Alice, o, "confirm")
			return
		}
	}
	b.t.Fatalf("nothing planned on %s", day)
}
