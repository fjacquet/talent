package ledger_test

import (
	"slices"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/auth"
	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/store"
	"github.com/fjacquet/talent/internal/testdb"
)

// clocked is a book whose day the test chooses.
func clocked(t *testing.T, day string) (book, func(string)) {
	db := testdb.New(t)
	var now time.Time
	at := func(d string) {
		x, err := time.Parse(time.DateOnly, d)
		if err != nil {
			t.Fatal(err)
		}
		now = x.Add(11 * time.Hour)
	}
	at(day)
	return book{t, db, ledger.New(db.App, func() time.Time { return now }), testdb.Seed(t, db)}, at
}

// rent is a monthly series of -100 CHF in Food on account, from start.
func (b book) rent(account uuid.UUID, start string) ledger.ScheduleInput {
	return ledger.ScheduleInput{ID: uuid.NewV7(), Account: account,
		Template: ledger.Template{Amount: amount("CHF", "-100.00"), Payee: "Landlord",
			Splits: []ledger.SplitInput{{Category: &b.Food, Amount: amount("CHF", "-100.00")}}},
		Rule: ledger.Rule{Every: 1, Unit: "month", Start: ledger.Date(start)}}
}

func (b book) series(who store.Who, in ledger.ScheduleInput) ledger.Schedule {
	b.t.Helper()
	s, err := b.CreateSchedule(ctx, who, in)
	b.must(err)
	return s
}

// written are the operations of an account, oldest first, as "day state amount".
func (b book) occurrences(who store.Who, account uuid.UUID) (list []ledger.Operation, text []string) {
	b.t.Helper()
	page, err := b.ListOperations(ctx, who, ledger.ListFilter{Account: &account, Limit: 200})
	b.must(err)
	list = page.Operations
	slices.Reverse(list)
	for _, o := range list {
		text = append(text, string(*o.OperatedOn)+" "+o.State+" "+o.Amount.String())
	}
	return list, text
}

func (b book) wantWritten(account uuid.UUID, want ...string) []ledger.Operation {
	b.t.Helper()
	list, got := b.occurrences(b.Alice, account)
	if !slices.Equal(got, want) {
		b.t.Fatalf("written = %q, want %q", got, want)
	}
	return list
}

func (b book) run(who store.Who, id uuid.UUID) (int, int) {
	b.t.Helper()
	w, c, err := b.RunSchedule(ctx, who, id)
	b.must(err)
	return w, c
}

// Lot 2, test 2: a term of 31 January falls at the end of February, then on 31 March.
func TestLot2Test2EndOfMonth(t *testing.T) {
	b, at := clocked(t, "2027-01-20")
	s := b.series(b.Alice, b.rent(b.Joint, "2027-01-31"))
	b.wantWritten(b.Joint, "2027-01-31 planned -100.00", "2027-02-28 planned -100.00")
	if len(s.Later) != 0 {
		t.Fatalf("later = %v", s.Later)
	}
	at("2027-03-01")
	b.run(b.Alice, s.ID)
	b.wantWritten(b.Joint, "2027-01-31 planned -100.00", "2027-02-28 planned -100.00", "2027-03-31 planned -100.00")
	list, err := b.Schedules(ctx, b.Alice, "2027-07-01")
	b.must(err)
	if want := []ledger.Date{"2027-04-30", "2027-05-31", "2027-06-30"}; !slices.Equal(list[0].Later, want) {
		t.Fatalf("later = %v", list[0].Later)
	}
}

// Lot 2, test 3: a change of a series changes neither a confirmed occurrence nor one changed apart.
func TestLot2Test3SeriesChange(t *testing.T) {
	b, at := clocked(t, "2027-01-01")
	in := b.rent(b.Joint, "2027-01-01")
	s := b.series(b.Alice, in)
	ops := b.wantWritten(b.Joint, "2027-01-01 planned -100.00", "2027-02-01 planned -100.00")
	b.move(b.Alice, ops[0], "confirm")
	at("2027-01-20")
	b.run(b.Alice, s.ID)
	ops, _ = b.occurrences(b.Alice, b.Joint)
	apartAmount := amount("CHF", "-111.00")
	b.patch(b.Alice, ops[1].ID, 1, ledger.OperationPatch{Amount: &apartAmount})
	in.Amount = amount("CHF", "-120.00")
	in.Splits[0].Amount = in.Amount
	_, err := b.UpdateSchedule(ctx, b.Alice, s.ID, s.Version, in)
	b.must(err)
	got := b.wantWritten(b.Joint, "2027-01-01 posted -100.00", "2027-02-01 planned -111.00", "2027-03-01 planned -120.00")
	// The one changed apart still says which day it is.
	if r := got[1].Schedule; r == nil || r.ID != s.ID || r.Day != "2027-02-01" {
		t.Fatalf("ref = %+v", got[1].Schedule)
	}
}

// The task run twice at once, and again after, writes each day once.
func TestScheduleRunTwice(t *testing.T) {
	b, at := clocked(t, "2027-01-01")
	s := b.series(b.Alice, b.rent(b.Joint, "2027-01-01"))
	at("2027-05-01")
	var wg sync.WaitGroup
	total := make(chan int, 4)
	for range 4 {
		wg.Go(func() {
			w, _, err := b.RunSchedule(ctx, b.Alice, s.ID)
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
	if list, _ := b.occurrences(b.Alice, b.Joint); len(list) != 6 {
		t.Fatalf("operations = %d", len(list))
	}
	if w, c := b.run(b.Alice, s.ID); w+c != 0 {
		t.Fatal("wrote again")
	}
}

// A series of a person who lost the right writes nothing, and another editor takes it up.
func TestScheduleOfSomebodyWhoLeft(t *testing.T) {
	b, at := clocked(t, "2027-01-01")
	in := b.rent(b.Joint, "2027-01-01")
	s := b.series(b.Bruno, in)
	b.must(b.SetAccess(ctx, b.Alice, b.Joint, b.Bruno.User, ledger.LevelRead))
	at("2027-06-10")
	if _, _, err := b.RunSchedule(ctx, b.Bruno, s.ID); err == nil {
		t.Fatal("ran without the right")
	}
	// Given back, it stays stopped until somebody takes it up.
	b.must(b.SetAccess(ctx, b.Alice, b.Joint, b.Bruno.User, ledger.LevelEdit))
	if w, _ := b.run(b.Bruno, s.ID); w != 0 {
		t.Fatal("ran while stopped")
	}
	list, err := b.Schedules(ctx, b.Alice, "")
	b.must(err)
	if !list[0].Stopped || len(list[0].Later) != 0 {
		t.Fatalf("list = %+v", list[0])
	}
	taken, err := b.UpdateSchedule(ctx, b.Alice, s.ID, list[0].Version, in)
	b.must(err)
	if taken.Stopped {
		t.Fatal("still stopped")
	}
	// What was missed is not made up; January and February had been written before.
	b.wantWritten(b.Joint, "2027-01-01 planned -100.00", "2027-02-01 planned -100.00",
		"2027-07-01 planned -100.00")
}

// An occurrence deleted is never written again, and « Défaire » brings it back as the same one.
func TestScheduleDeletedOccurrence(t *testing.T) {
	b, _ := clocked(t, "2027-01-01")
	s := b.series(b.Alice, b.rent(b.Joint, "2027-01-01"))
	ops, _ := b.occurrences(b.Alice, b.Joint)
	b.remove(b.Alice, ops[1].ID, 1)
	if w, _ := b.run(b.Alice, s.ID); w != 0 {
		t.Fatal("written again")
	}
	b.undo(b.Alice)
	got := b.wantWritten(b.Joint, "2027-01-01 planned -100.00", "2027-02-01 planned -100.00")
	if got[1].Schedule == nil {
		t.Fatal("no longer an occurrence")
	}
}

// This and the following; confirmed ones stay.
func TestScheduleDeleteFollowing(t *testing.T) {
	b, _ := clocked(t, "2027-01-01")
	s := b.series(b.Alice, b.rent(b.Joint, "2027-01-01"))
	ops, _ := b.occurrences(b.Alice, b.Joint)
	b.move(b.Alice, ops[0], "confirm")
	b.must(b.DeleteSchedule(ctx, b.Alice, s.ID, s.Version, "2027-01-01"))
	b.wantWritten(b.Joint, "2027-01-01 posted -100.00")
	if w, _ := b.run(b.Alice, s.ID); w != 0 {
		t.Fatal("written again")
	}
}

func TestScheduleConfirmsItself(t *testing.T) {
	b, at := clocked(t, "2027-01-10")
	in := b.rent(b.Joint, "2027-01-01")
	in.AutoConfirm = true
	s := b.series(b.Alice, in)
	// The one that was already past when the series began waits for a person.
	if _, c := b.run(b.Alice, s.ID); c != 0 {
		t.Fatal("confirmed the past")
	}
	at("2027-02-01")
	if _, c := b.run(b.Alice, s.ID); c != 1 {
		t.Fatal("not confirmed")
	}
	b.wantWritten(b.Joint, "2027-01-01 planned -100.00", "2027-02-01 posted -100.00", "2027-03-01 planned -100.00")
}

// A series of transfers is seen by who reads both accounts alone.
func TestScheduleOfTransfers(t *testing.T) {
	b, _ := clocked(t, "2027-01-01")
	in := ledger.ScheduleInput{ID: uuid.NewV7(), Account: b.Private, To: &b.Joint,
		Template: ledger.Template{Amount: amount("CHF", "50.00"), Received: ptr(amount("CHF", "50.00"))},
		Rule:     ledger.Rule{Every: 1, Unit: "month", Start: "2027-01-05", Count: 2}}
	s := b.series(b.Alice, in)
	b.wantWritten(b.Private, "2027-01-05 planned -50.00", "2027-02-05 planned -50.00")
	b.wantWritten(b.Joint, "2027-01-05 planned 50.00", "2027-02-05 planned 50.00")
	list, err := b.Schedules(ctx, b.Bruno, "")
	b.must(err)
	ops, _ := b.occurrences(b.Bruno, b.Joint)
	if len(list) != 0 || ops[0].Schedule != nil {
		t.Fatalf("seen through one side: %+v %+v", list, ops[0].Schedule)
	}
	_, err = b.UpdateSchedule(ctx, b.Bruno, s.ID, 1, in)
	code(t, err, "not_found")
	in.Amount, in.Received = amount("CHF", "60.00"), ptr(amount("CHF", "60.00"))
	_, err = b.UpdateSchedule(ctx, b.Alice, s.ID, 1, in)
	b.must(err)
	b.wantWritten(b.Joint, "2027-01-05 planned 60.00", "2027-02-05 planned 60.00")
}

// A series made from an operation starts after it, and never writes what is past.
func TestScheduleFromOperation(t *testing.T) {
	b, _ := clocked(t, "2027-03-10")
	op := b.spend(b.Joint, "-30.00")
	op.OperatedOn = date("2027-01-25")
	b.create(b.Alice, op)
	in := ledger.ScheduleInput{ID: uuid.NewV7(), From: &op.ID, Rule: ledger.Rule{Every: 1, Unit: "month"}}
	s := b.series(b.Alice, in)
	got := b.wantWritten(b.Joint, "2027-01-25 posted -30.00", "2027-03-25 planned -30.00")
	if got[0].Schedule == nil || s.Start != "2027-01-25" || s.Account != b.Joint {
		t.Fatalf("series = %+v", s)
	}
	in.ID = uuid.NewV7()
	_, err := b.CreateSchedule(ctx, b.Alice, in)
	code(t, err, "already_repeated")
}

// A new day for the series does not write twice the month that is paid.
func TestScheduleNewDay(t *testing.T) {
	b, _ := clocked(t, "2027-01-01")
	in := b.rent(b.Joint, "2027-01-01")
	s := b.series(b.Alice, in)
	ops, _ := b.occurrences(b.Alice, b.Joint)
	b.move(b.Alice, ops[0], "confirm")
	in.Start = "2027-01-05"
	_, err := b.UpdateSchedule(ctx, b.Alice, s.ID, s.Version, in)
	b.must(err)
	b.wantWritten(b.Joint, "2027-01-01 posted -100.00", "2027-02-05 planned -100.00")
}

func TestUndoSchedule(t *testing.T) {
	b, at := clocked(t, "2027-01-01")
	in := b.rent(b.Joint, "2027-01-01")
	s := b.series(b.Alice, in)
	in.Amount, in.Splits[0].Amount = amount("CHF", "-150.00"), amount("CHF", "-150.00")
	s, err := b.UpdateSchedule(ctx, b.Alice, s.ID, s.Version, in)
	b.must(err)
	// What the server writes in her name is not hers to take back.
	at("2027-02-20")
	b.run(b.Alice, s.ID)
	p := b.next(b.Alice)
	if p.Schedule == nil || p.Schedule.Action != "update" {
		t.Fatalf("next = %+v", p)
	}
	b.undo(b.Alice)
	b.wantWritten(b.Joint, "2027-01-01 planned -100.00", "2027-02-01 planned -100.00", "2027-03-01 planned -100.00",
		"2027-04-01 planned -100.00")
	// Then the creation: everything still planned goes, what the task wrote included.
	b.undo(b.Alice)
	b.wantWritten(b.Joint)
	list, err := b.Schedules(ctx, b.Alice, "")
	b.must(err)
	if len(list) != 0 {
		t.Fatalf("list = %+v", list)
	}
}

func TestUndoEndOfSchedule(t *testing.T) {
	b, _ := clocked(t, "2027-01-01")
	s := b.series(b.Alice, b.rent(b.Joint, "2027-01-01"))
	b.must(b.DeleteSchedule(ctx, b.Alice, s.ID, s.Version, "2027-01-01"))
	b.wantWritten(b.Joint)
	b.undo(b.Alice)
	b.wantWritten(b.Joint, "2027-01-01 planned -100.00", "2027-02-01 planned -100.00")
	// An end far ahead writes no operation, and can still be taken back.
	list, err := b.Schedules(ctx, b.Alice, "")
	b.must(err)
	b.must(b.DeleteSchedule(ctx, b.Alice, s.ID, list[0].Version, "2027-08-01"))
	p := b.next(b.Alice)
	if p.Schedule == nil || p.Operation != nil {
		t.Fatalf("next = %+v", p)
	}
	b.undo(b.Alice)
	list, err = b.Schedules(ctx, b.Alice, "")
	b.must(err)
	if list[0].Until != nil {
		t.Fatalf("until = %v", *list[0].Until)
	}
}

func TestConfirmWithAnotherAmount(t *testing.T) {
	b, _ := clocked(t, "2027-01-01")
	b.series(b.Alice, b.rent(b.Joint, "2027-01-01"))
	ops, _ := b.occurrences(b.Alice, b.Joint)
	paid := amount("CHF", "-104.50")
	op, err := b.Confirm(ctx, b.Alice, ops[0].ID, 1, &paid)
	b.must(err)
	if op.State != "posted" || op.Amount.String() != "-104.50" || op.Splits[0].Amount.String() != "-104.50" {
		t.Fatalf("op = %+v", op)
	}
	// One « Défaire » takes back both.
	b.undo(b.Alice)
	b.wantWritten(b.Joint, "2027-01-01 planned -100.00", "2027-02-01 planned -100.00")
}

// The daily task finds the series of every family and writes each as its author.
func TestRunSchedules(t *testing.T) {
	b, at := clocked(t, "2027-01-01")
	signer, err := auth.New(b.db.Auth, "http://localhost", time.Now)
	b.must(err)
	b.series(b.Alice, b.rent(b.Joint, "2027-01-01"))
	stopped := b.series(b.Bruno, b.rent(b.Joint, "2027-01-02"))
	b.must(b.SetAccess(ctx, b.Alice, b.Joint, b.Bruno.User, ledger.LevelRead))
	at("2027-03-01")
	w, c, err := b.RunSchedules(ctx, signer)
	b.must(err)
	if w != 2 || c != 0 {
		t.Fatalf("written = %d, confirmed = %d", w, c)
	}
	list, _ := b.occurrences(b.Alice, b.Joint)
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
	b, _ := clocked(t, "2026-01-10")
	in := b.rent(b.Joint, "2026-01-05")
	in.Tolerance, in.Count = ptr(amount("CHF", "10.00")), 1
	b.series(b.Alice, in)
	for i, c := range []struct {
		cents  int
		reason string
	}{{-15000, ""}, {-10400, "about_amount"}} {
		p := b.onto(b.Alice, b.preview(b.Alice, camt(ibanJoint, 50000, 1, 31, []bankEntry{{day: 6, cents: c.cents, ref: francs(c.cents)}})), b.Joint)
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
		p = b.choose(b.Alice, ledger.RowChoice{Position: row.Position, Choice: ledger.Choice{Link: row.Targets[0].Operation}})
		b.commit(b.Alice, p)
	}
	got := b.wantWritten(b.Joint, "2026-01-05 posted -104.00")
	b.undo(b.Alice)
	got = b.wantWritten(b.Joint, "2026-01-05 planned -100.00")
	if got[0].Schedule == nil {
		t.Fatal("no longer an occurrence")
	}
}

// A merged category leaves its series the target; a closed account stops its series.
func TestScheduleFollowsMergeAndClosing(t *testing.T) {
	b, at := clocked(t, "2027-01-01")
	s := b.series(b.Alice, b.rent(b.Joint, "2027-01-01"))
	b.must(b.MergeCategory(ctx, b.Alice, b.Food, b.Fees))
	at("2027-02-20")
	b.run(b.Alice, s.ID)
	list, _ := b.occurrences(b.Alice, b.Joint)
	last := list[len(list)-1]
	if len(list) != 4 || last.Splits[0].Category == nil || *last.Splits[0].Category != b.Fees {
		t.Fatalf("written = %+v", list)
	}
	idle := b.rent(b.Euros, "2100-01-01")
	idle.Amount, idle.Splits = amount("EUR", "-1.00"), nil
	b.series(b.Alice, idle)
	b.exec(b.Alice, "UPDATE account SET closed_at = now() WHERE id = $1", b.Euros)
	all, err := b.Schedules(ctx, b.Alice, "")
	b.must(err)
	for _, x := range all {
		if x.Stopped != (x.Account == b.Euros) {
			t.Fatalf("stopped = %+v", x)
		}
	}
}
