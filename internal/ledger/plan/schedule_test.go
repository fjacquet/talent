package plan_test

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/auth"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/imports"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/plan"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/store"
)

// ctx is the context of these tests.
var ctx = context.Background()

func wantWritten(b ledgertest.Book, account uuid.UUID, want ...string) []entries.Operation {
	b.T.Helper()
	list, got := b.Occurrences(b.Alice, account)
	if !slices.Equal(got, want) {
		b.T.Fatalf("written = %q, want %q", got, want)
	}
	return list
}

func run(b ledgertest.Book, who store.Who, id uuid.UUID) (int, int) {
	b.T.Helper()
	w, c, err := b.Plan.RunSchedule(ctx, who, id)
	b.Must(err)
	return w, c
}

// Lot 2, test 2: a term of 31 January falls at the end of February, then on 31 March.
func TestLot2Test2EndOfMonth(t *testing.T) {
	b, at := ledgertest.Clocked(t, "2027-01-20")
	s := b.Series(b.Alice, b.Rent(b.Joint, "2027-01-31"))
	wantWritten(b, b.Joint, "2027-01-31 planned -100.00", "2027-02-28 planned -100.00")
	if len(s.Later) != 0 {
		t.Fatalf("later = %v", s.Later)
	}
	at("2027-03-01")
	run(b, b.Alice, s.ID)
	wantWritten(b, b.Joint, "2027-01-31 planned -100.00", "2027-02-28 planned -100.00", "2027-03-31 planned -100.00")
	list, err := b.Plan.Schedules(ctx, b.Alice, "2027-07-01")
	b.Must(err)
	if want := []terms.Date{"2027-04-30", "2027-05-31", "2027-06-30"}; !slices.Equal(list[0].Later, want) {
		t.Fatalf("later = %v", list[0].Later)
	}
}

// Lot 2, test 3: a change of a series changes neither a confirmed occurrence nor one changed apart.
func TestLot2Test3SeriesChange(t *testing.T) {
	b, at := ledgertest.Clocked(t, "2027-01-01")
	in := b.Rent(b.Joint, "2027-01-01")
	s := b.Series(b.Alice, in)
	ops := wantWritten(b, b.Joint, "2027-01-01 planned -100.00", "2027-02-01 planned -100.00")
	b.Move(b.Alice, ops[0], "confirm")
	at("2027-01-20")
	run(b, b.Alice, s.ID)
	ops, _ = b.Occurrences(b.Alice, b.Joint)
	apartAmount := ledgertest.Amount("CHF", "-111.00")
	b.Patch(b.Alice, ops[1].ID, 1, entries.OperationPatch{Amount: &apartAmount})
	in.Amount = ledgertest.Amount("CHF", "-120.00")
	in.Splits[0].Amount = in.Amount
	_, err := b.Plan.UpdateSchedule(ctx, b.Alice, s.ID, s.Version, in)
	b.Must(err)
	got := wantWritten(b, b.Joint, "2027-01-01 posted -100.00", "2027-02-01 planned -111.00", "2027-03-01 planned -120.00")
	// The one changed apart still says which day it is.
	if r := got[1].Schedule; r == nil || r.ID != s.ID || r.Day != "2027-02-01" {
		t.Fatalf("ref = %+v", got[1].Schedule)
	}
}

// The task run twice at once, and again after, writes each day once.
func TestScheduleRunTwice(t *testing.T) {
	b, at := ledgertest.Clocked(t, "2027-01-01")
	s := b.Series(b.Alice, b.Rent(b.Joint, "2027-01-01"))
	at("2027-05-01")
	var wg sync.WaitGroup
	total := make(chan int, 4)
	for range 4 {
		wg.Go(func() {
			w, _, err := b.Plan.RunSchedule(ctx, b.Alice, s.ID)
			if err != nil {
				t.Error(err)
			}
			total <- w
		})
	}
	wg.Wait()
	close(total)
	sum := 0
	for n := range total {
		sum += n
	}
	if sum != 4 {
		t.Fatalf("written = %d", sum)
	}
	if list, _ := b.Occurrences(b.Alice, b.Joint); len(list) != 6 {
		t.Fatalf("operations = %d", len(list))
	}
	if w, c := run(b, b.Alice, s.ID); w+c != 0 {
		t.Fatal("wrote again")
	}
}

// A series of a person who lost the right writes nothing, and another editor takes it up.
func TestScheduleOfSomebodyWhoLeft(t *testing.T) {
	b, at := ledgertest.Clocked(t, "2027-01-01")
	in := b.Rent(b.Joint, "2027-01-01")
	s := b.Series(b.Bruno, in)
	b.Must(b.Accounts.SetAccess(ctx, b.Alice, b.Joint, b.Bruno.User, terms.LevelRead))
	at("2027-06-10")
	if _, _, err := b.Plan.RunSchedule(ctx, b.Bruno, s.ID); err == nil {
		t.Fatal("ran without the right")
	}
	// Given back, it stays stopped until somebody takes it up.
	b.Must(b.Accounts.SetAccess(ctx, b.Alice, b.Joint, b.Bruno.User, terms.LevelEdit))
	if w, _ := run(b, b.Bruno, s.ID); w != 0 {
		t.Fatal("ran while stopped")
	}
	list, err := b.Plan.Schedules(ctx, b.Alice, "")
	b.Must(err)
	if !list[0].Stopped || len(list[0].Later) != 0 {
		t.Fatalf("list = %+v", list[0])
	}
	taken, err := b.Plan.UpdateSchedule(ctx, b.Alice, s.ID, list[0].Version, in)
	b.Must(err)
	if taken.Stopped {
		t.Fatal("still stopped")
	}
	// What was missed is not made up; January and February had been written before.
	wantWritten(b, b.Joint, "2027-01-01 planned -100.00", "2027-02-01 planned -100.00",
		"2027-07-01 planned -100.00")
}

// An occurrence deleted is never written again, and « Défaire » brings it back as the same one.
func TestScheduleDeletedOccurrence(t *testing.T) {
	b, _ := ledgertest.Clocked(t, "2027-01-01")
	s := b.Series(b.Alice, b.Rent(b.Joint, "2027-01-01"))
	ops, _ := b.Occurrences(b.Alice, b.Joint)
	b.Remove(b.Alice, ops[1].ID, 1)
	if w, _ := run(b, b.Alice, s.ID); w != 0 {
		t.Fatal("written again")
	}
	b.MustUndo(b.Alice)
	got := wantWritten(b, b.Joint, "2027-01-01 planned -100.00", "2027-02-01 planned -100.00")
	if got[1].Schedule == nil {
		t.Fatal("no longer an occurrence")
	}
}

// This and the following; confirmed ones stay.
func TestScheduleDeleteFollowing(t *testing.T) {
	b, _ := ledgertest.Clocked(t, "2027-01-01")
	s := b.Series(b.Alice, b.Rent(b.Joint, "2027-01-01"))
	ops, _ := b.Occurrences(b.Alice, b.Joint)
	b.Move(b.Alice, ops[0], "confirm")
	b.Must(b.Plan.DeleteSchedule(ctx, b.Alice, s.ID, s.Version, "2027-01-01"))
	wantWritten(b, b.Joint, "2027-01-01 posted -100.00")
	if w, _ := run(b, b.Alice, s.ID); w != 0 {
		t.Fatal("written again")
	}
}

func TestScheduleConfirmsItself(t *testing.T) {
	b, at := ledgertest.Clocked(t, "2027-01-10")
	in := b.Rent(b.Joint, "2027-01-01")
	in.AutoConfirm = true
	s := b.Series(b.Alice, in)
	// The one that was already past when the series began waits for a person.
	if _, c := run(b, b.Alice, s.ID); c != 0 {
		t.Fatal("confirmed the past")
	}
	at("2027-02-01")
	if _, c := run(b, b.Alice, s.ID); c != 1 {
		t.Fatal("not confirmed")
	}
	wantWritten(b, b.Joint, "2027-01-01 planned -100.00", "2027-02-01 posted -100.00", "2027-03-01 planned -100.00")
}

// A series of transfers is seen by who reads both accounts alone.
func TestScheduleOfTransfers(t *testing.T) {
	b, _ := ledgertest.Clocked(t, "2027-01-01")
	in := plan.ScheduleInput{ID: uuid.NewV7(), Account: b.Private, To: &b.Joint,
		Template: plan.Template{Amount: ledgertest.Amount("CHF", "50.00"), Received: ledgertest.Ptr(ledgertest.Amount("CHF", "50.00"))},
		Rule:     plan.Rule{Every: 1, Unit: "month", Start: "2027-01-05", Count: 2}}
	s := b.Series(b.Alice, in)
	wantWritten(b, b.Private, "2027-01-05 planned -50.00", "2027-02-05 planned -50.00")
	wantWritten(b, b.Joint, "2027-01-05 planned 50.00", "2027-02-05 planned 50.00")
	list, err := b.Plan.Schedules(ctx, b.Bruno, "")
	b.Must(err)
	ops, _ := b.Occurrences(b.Bruno, b.Joint)
	if len(list) != 0 || ops[0].Schedule != nil {
		t.Fatalf("seen through one side: %+v %+v", list, ops[0].Schedule)
	}
	_, err = b.Plan.UpdateSchedule(ctx, b.Bruno, s.ID, 1, in)
	ledgertest.Code(t, err, "not_found")
	in.Amount, in.Received = ledgertest.Amount("CHF", "60.00"), ledgertest.Ptr(ledgertest.Amount("CHF", "60.00"))
	_, err = b.Plan.UpdateSchedule(ctx, b.Alice, s.ID, 1, in)
	b.Must(err)
	wantWritten(b, b.Joint, "2027-01-05 planned 60.00", "2027-02-05 planned 60.00")
}

// A series made from an operation starts after it, and never writes what is past.
func TestScheduleFromOperation(t *testing.T) {
	b, _ := ledgertest.Clocked(t, "2027-03-10")
	op := b.Spend(b.Joint, "-30.00")
	op.OperatedOn = ledgertest.Date("2027-01-25")
	b.Create(b.Alice, op)
	in := plan.ScheduleInput{ID: uuid.NewV7(), From: &op.ID, Rule: plan.Rule{Every: 1, Unit: "month"}}
	s := b.Series(b.Alice, in)
	got := wantWritten(b, b.Joint, "2027-01-25 posted -30.00", "2027-03-25 planned -30.00")
	if got[0].Schedule == nil || s.Start != "2027-01-25" || s.Account != b.Joint {
		t.Fatalf("series = %+v", s)
	}
	in.ID = uuid.NewV7()
	_, err := b.Plan.CreateSchedule(ctx, b.Alice, in)
	ledgertest.Code(t, err, "already_repeated")
}

// A new day for the series does not write twice the month that is paid.
func TestScheduleNewDay(t *testing.T) {
	b, _ := ledgertest.Clocked(t, "2027-01-01")
	in := b.Rent(b.Joint, "2027-01-01")
	s := b.Series(b.Alice, in)
	ops, _ := b.Occurrences(b.Alice, b.Joint)
	b.Move(b.Alice, ops[0], "confirm")
	in.Start = "2027-01-05"
	_, err := b.Plan.UpdateSchedule(ctx, b.Alice, s.ID, s.Version, in)
	b.Must(err)
	wantWritten(b, b.Joint, "2027-01-01 posted -100.00", "2027-02-05 planned -100.00")
}

func TestUndoSchedule(t *testing.T) {
	b, at := ledgertest.Clocked(t, "2027-01-01")
	in := b.Rent(b.Joint, "2027-01-01")
	s := b.Series(b.Alice, in)
	in.Amount, in.Splits[0].Amount = ledgertest.Amount("CHF", "-150.00"), ledgertest.Amount("CHF", "-150.00")
	s, err := b.Plan.UpdateSchedule(ctx, b.Alice, s.ID, s.Version, in)
	b.Must(err)
	// What the server writes in her name is not hers to take back.
	at("2027-02-20")
	run(b, b.Alice, s.ID)
	p := b.Next(b.Alice)
	if p.Schedule == nil || p.Schedule.Action != "update" {
		t.Fatalf("next = %+v", p)
	}
	b.MustUndo(b.Alice)
	wantWritten(b, b.Joint, "2027-01-01 planned -100.00", "2027-02-01 planned -100.00", "2027-03-01 planned -100.00",
		"2027-04-01 planned -100.00")
	// Then the creation: everything still planned goes, what the task wrote included.
	b.MustUndo(b.Alice)
	wantWritten(b, b.Joint)
	list, err := b.Plan.Schedules(ctx, b.Alice, "")
	b.Must(err)
	if len(list) != 0 {
		t.Fatalf("list = %+v", list)
	}
}

func TestUndoEndOfSchedule(t *testing.T) {
	b, _ := ledgertest.Clocked(t, "2027-01-01")
	s := b.Series(b.Alice, b.Rent(b.Joint, "2027-01-01"))
	b.Must(b.Plan.DeleteSchedule(ctx, b.Alice, s.ID, s.Version, "2027-01-01"))
	wantWritten(b, b.Joint)
	b.MustUndo(b.Alice)
	wantWritten(b, b.Joint, "2027-01-01 planned -100.00", "2027-02-01 planned -100.00")
	// An end far ahead writes no operation, and can still be taken back.
	list, err := b.Plan.Schedules(ctx, b.Alice, "")
	b.Must(err)
	b.Must(b.Plan.DeleteSchedule(ctx, b.Alice, s.ID, list[0].Version, "2027-08-01"))
	p := b.Next(b.Alice)
	if p.Schedule == nil || p.Operation != nil {
		t.Fatalf("next = %+v", p)
	}
	b.MustUndo(b.Alice)
	list, err = b.Plan.Schedules(ctx, b.Alice, "")
	b.Must(err)
	if list[0].Until != nil {
		t.Fatalf("until = %v", *list[0].Until)
	}
}

func TestConfirmWithAnotherAmount(t *testing.T) {
	b, _ := ledgertest.Clocked(t, "2027-01-01")
	b.Series(b.Alice, b.Rent(b.Joint, "2027-01-01"))
	ops, _ := b.Occurrences(b.Alice, b.Joint)
	paid := ledgertest.Amount("CHF", "-104.50")
	op, err := b.Entries.Confirm(ctx, b.Alice, ops[0].ID, 1, &paid)
	b.Must(err)
	if op.State != "posted" || op.Amount.String() != "-104.50" || op.Splits[0].Amount.String() != "-104.50" {
		t.Fatalf("op = %+v", op)
	}
	// One « Défaire » takes back both.
	b.MustUndo(b.Alice)
	wantWritten(b, b.Joint, "2027-01-01 planned -100.00", "2027-02-01 planned -100.00")
}

// The daily task finds the series of every family and writes each as its author.
func TestRunSchedules(t *testing.T) {
	b, at := ledgertest.Clocked(t, "2027-01-01")
	signer, err := auth.New(b.DB.Auth, "http://localhost", time.Now)
	b.Must(err)
	b.Series(b.Alice, b.Rent(b.Joint, "2027-01-01"))
	stopped := b.Series(b.Bruno, b.Rent(b.Joint, "2027-01-02"))
	b.Must(b.Accounts.SetAccess(ctx, b.Alice, b.Joint, b.Bruno.User, terms.LevelRead))
	at("2027-03-01")
	w, c, err := b.Plan.RunSchedules(ctx, signer)
	b.Must(err)
	if w != 2 || c != 0 {
		t.Fatalf("written = %d, confirmed = %d", w, c)
	}
	list, _ := b.Occurrences(b.Alice, b.Joint)
	for _, o := range list {
		if o.Schedule.ID == stopped.ID && *o.OperatedOn > "2027-02-02" {
			t.Fatalf("written for who lost the right: %+v", o)
		}
		if o.Schedule.ID != stopped.ID && o.CreatedBy != b.Alice.User {
			t.Fatalf("written by %v", o.CreatedBy)
		}
	}
}

// A planned occurrence is matched like any planned operation; within its tolerance it is asked about,
// and linking it confirms it at the bank's amount, without a second one.
func TestImportMeetsSchedule(t *testing.T) {
	b, _ := ledgertest.Clocked(t, "2026-01-10")
	in := b.Rent(b.Joint, "2026-01-05")
	in.Tolerance, in.Count = ledgertest.Ptr(ledgertest.Amount("CHF", "10.00")), 1
	b.Series(b.Alice, in)
	for i, c := range []struct {
		cents  int
		reason string
	}{{-15000, ""}, {-10400, "about_amount"}} {
		p := b.Onto(b.Alice, b.PreviewFile(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 50000, 1, 31, []ledgertest.BankEntry{{Day: 6, Cents: c.cents, Ref: ledgertest.Francs(c.cents)}})), b.Joint)
		row := p.Rows[0]
		if i == 0 {
			if row.Decision != "new" || len(row.Targets) != 0 {
				t.Fatalf("out of tolerance: %+v", row)
			}
			continue
		}
		if row.Decision != "check" || row.Reason != c.reason || len(row.Targets) != 1 {
			t.Fatalf("row = %+v", row)
		}
		p = b.Choose(b.Alice, imports.RowChoice{Position: row.Position, Choice: imports.Choice{Link: row.Targets[0].Operation}})
		b.Commit(b.Alice, p)
	}
	wantWritten(b, b.Joint, "2026-01-05 posted -104.00")
	b.MustUndo(b.Alice)
	got := wantWritten(b, b.Joint, "2026-01-05 planned -100.00")
	if got[0].Schedule == nil {
		t.Fatal("no longer an occurrence")
	}
}

// A merged category leaves its series the target; a closed account stops its series.
func TestScheduleFollowsMergeAndClosing(t *testing.T) {
	b, at := ledgertest.Clocked(t, "2027-01-01")
	s := b.Series(b.Alice, b.Rent(b.Joint, "2027-01-01"))
	b.Must(b.MergeCategory(ctx, b.Alice, b.Food, b.Fees))
	at("2027-02-20")
	run(b, b.Alice, s.ID)
	list, _ := b.Occurrences(b.Alice, b.Joint)
	last := list[len(list)-1]
	if len(list) != 4 || last.Splits[0].Category == nil || *last.Splits[0].Category != b.Fees {
		t.Fatalf("written = %+v", list)
	}
	idle := b.Rent(b.Euros, "2100-01-01")
	idle.Amount, idle.Splits = ledgertest.Amount("EUR", "-1.00"), nil
	b.Series(b.Alice, idle)
	b.Exec(b.Alice, "UPDATE account SET closed_at = now() WHERE id = $1", b.Euros)
	all, err := b.Plan.Schedules(ctx, b.Alice, "")
	b.Must(err)
	for _, x := range all {
		if x.Stopped != (x.Account == b.Euros) {
			t.Fatalf("stopped = %+v", x)
		}
	}
}
