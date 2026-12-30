package ledger_test

// The limits of a series, one by one.

import (
	"slices"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
)

func TestScheduleWrites45DaysAhead(t *testing.T) {
	b, _ := clocked(t, "2027-01-01")
	b.series(b.Alice, b.rent(b.Joint, "2027-02-15"))
	b.series(b.Alice, b.rent(b.Savings, "2027-02-16"))
	b.wantWritten(b.Joint, "2027-02-15 planned -100.00")
	b.wantWritten(b.Savings)
}

// A new series reaches 31 days back and no further.
func TestScheduleBackdatesAMonth(t *testing.T) {
	b, _ := clocked(t, "2027-01-01")
	b.series(b.Alice, b.rent(b.Joint, "2026-01-01"))
	b.wantWritten(b.Joint, "2026-12-01 planned -100.00", "2027-01-01 planned -100.00", "2027-02-01 planned -100.00")
}

func TestScheduleConfirmationTurnedOnLater(t *testing.T) {
	b, at := clocked(t, "2027-01-01")
	s := b.series(b.Alice, b.rent(b.Joint, "2027-01-01"))
	at("2027-01-20")
	b.again(b.Alice, b.served(b.Alice), func(in *ledger.ScheduleInput) { in.AutoConfirm = true })
	if _, c := b.run(b.Alice, s.ID); c != 0 {
		t.Fatal("confirmed the past")
	}
}

// An occurrence that was given a day of the bank is a person's to confirm.
func TestScheduleLeavesABankDayAlone(t *testing.T) {
	b, at := clocked(t, "2027-01-01")
	in := b.rent(b.Joint, "2027-01-05")
	in.AutoConfirm = true
	s := b.series(b.Alice, in)
	list, _ := b.occurrences(b.Alice, b.Joint)
	b.patch(b.Alice, list[0].ID, 1, ledger.OperationPatch{BookedOn: ledger.Set(date("2027-01-05"))})
	at("2027-01-06")
	if _, c := b.run(b.Alice, s.ID); c != 0 {
		t.Fatal("confirmed")
	}
}

// Access removed stops the series, which then neither writes nor confirms; so does leaving the family.
func TestScheduleStopsWithoutAccess(t *testing.T) {
	for name, lose := range map[string]func(b book){
		"access removed": func(b book) {
			b.must(b.SetAccess(ctx, b.Alice, b.Joint, b.Bruno.User, ledger.LevelNone))
		},
		"member removed": func(b book) {
			if _, err := b.db.Super.Exec(ctx, "DELETE FROM talent.membership WHERE user_id = $1", b.Bruno.User); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			b, _ := clocked(t, "2027-01-01")
			b.series(b.Bruno, b.rent(b.Joint, "2027-01-01"))
			lose(b)
			if !b.served(b.Alice).Stopped {
				t.Fatal("not stopped")
			}
		})
	}
}

func TestStoppedScheduleConfirmsNothing(t *testing.T) {
	b, at := clocked(t, "2027-01-01")
	in := b.rent(b.Joint, "2027-01-05")
	in.AutoConfirm = true
	s := b.series(b.Bruno, in)
	b.must(b.SetAccess(ctx, b.Alice, b.Joint, b.Bruno.User, ledger.LevelRead))
	b.must(b.SetAccess(ctx, b.Alice, b.Joint, b.Bruno.User, ledger.LevelEdit))
	at("2027-01-06")
	if w, c := b.run(b.Bruno, s.ID); w+c != 0 {
		t.Fatalf("written %d, confirmed %d", w, c)
	}
}

// The task writes as the author and as nobody else.
func TestScheduleRunsAsItsAuthorOnly(t *testing.T) {
	b, at := clocked(t, "2027-01-01")
	s := b.series(b.Bruno, b.rent(b.Joint, "2027-01-01"))
	at("2027-03-01")
	if w, _ := b.run(b.Alice, s.ID); w != 0 {
		t.Fatal("written in another name")
	}
}

// An occurrence planned changed apart says so; a series whose rule has no day left too.
func TestScheduleSaysApartAndEnded(t *testing.T) {
	b, _ := clocked(t, "2027-01-01")
	s := b.series(b.Alice, b.rent(b.Joint, "2027-01-01"))
	list, _ := b.occurrences(b.Alice, b.Joint)
	other := amount("CHF", "-111.00")
	b.patch(b.Alice, list[1].ID, 1, ledger.OperationPatch{Amount: &other})
	list, _ = b.occurrences(b.Alice, b.Joint)
	if list[0].Schedule.Apart || !list[1].Schedule.Apart {
		t.Fatalf("apart = %v, %v", list[0].Schedule.Apart, list[1].Schedule.Apart)
	}
	if b.served(b.Alice).Ended {
		t.Fatal("ended")
	}
	b.must(b.DeleteSchedule(ctx, b.Alice, s.ID, s.Version, "2027-01-01"))
	b.series(b.Alice, ledger.ScheduleInput{ID: uuid.NewV7(), Account: b.Joint, Template: b.rent(b.Joint, "2027-01-01").Template,
		Rule: ledger.Rule{Every: 1, Unit: "month", Start: "2026-12-01", Count: 1}})
	if !b.served(b.Alice).Ended {
		t.Fatal("not ended")
	}
}

// Within the tolerance: never the other sense, never an occurrence already linked, and two lines for
// one occurrence are asked as such.
func TestImportTolerance(t *testing.T) {
	setup := func(t *testing.T, small ...string) book {
		b, _ := clocked(t, "2026-01-10")
		in := b.rent(b.Joint, "2026-01-05")
		for _, a := range small {
			price(a)(&in)
		}
		in.Tolerance, in.Count = ptr(amount("CHF", "10.00")), 1
		b.series(b.Alice, in)
		return b
	}
	rows := func(b book, entries ...bankEntry) ledger.Preview {
		return b.onto(b.Alice, b.preview(b.Alice, camt(ibanJoint, 50000, 1, 31, entries)), b.Joint)
	}
	t.Run("income", func(t *testing.T) {
		// Small enough that only the sense tells them apart.
		b := setup(t, "-5.00")
		if r := rows(b, bankEntry{day: 6, cents: 400, ref: "a"}).Rows[0]; r.Decision != "new" || len(r.Targets) != 0 {
			t.Fatalf("row = %+v", r)
		}
	})
	t.Run("linked already", func(t *testing.T) {
		b := setup(t)
		b.commit(b.Alice, rows(b, bankEntry{day: 5, cents: -10000, ref: "a"}))
		p := b.preview(b.Alice, camt(ibanJoint, 50000, 1, 31, []bankEntry{{day: 6, cents: -10400, ref: "b"}}))
		if r := p.Rows[0]; slices.ContainsFunc(r.Targets, func(x ledger.ImportTarget) bool { return x.Kind == "link" }) {
			t.Fatalf("row = %+v", r)
		}
	})
	t.Run("series now in another currency", func(t *testing.T) {
		b := setup(t)
		_, err := b.db.Super.Exec(ctx, `UPDATE talent.schedule SET tolerance = 5.505,
			template = jsonb_set(template, '{amount,currency}', '"TND"')`)
		b.must(err)
		// That tolerance says nothing of these francs.
		if r := rows(b, bankEntry{day: 6, cents: -10400, ref: "a"}).Rows[0]; r.Decision != "new" || len(r.Targets) != 0 {
			t.Fatalf("row = %+v", r)
		}
	})
	t.Run("two rows", func(t *testing.T) {
		b := setup(t)
		for _, r := range rows(b, bankEntry{day: 6, cents: -10400, ref: "a"}, bankEntry{day: 6, cents: -9800, ref: "b"}).Rows {
			if r.Decision != "check" || r.Reason != "shared_target" {
				t.Fatalf("row = %+v", r)
			}
		}
	})
}

// Another amount of a transfer goes to both sides.
func TestConfirmTransferAtAnotherAmount(t *testing.T) {
	b, _ := clocked(t, "2027-01-05")
	b.series(b.Alice, ledger.ScheduleInput{ID: uuid.NewV7(), Account: b.Private, To: &b.Joint,
		Template: ledger.Template{Amount: amount("CHF", "50.00"), Received: ptr(amount("CHF", "50.00"))},
		Rule:     ledger.Rule{Every: 1, Unit: "month", Start: "2027-01-05"}})
	list, _ := b.occurrences(b.Alice, b.Private)
	paid := amount("CHF", "-60.00")
	_, err := b.Confirm(ctx, b.Alice, list[0].ID, 1, &paid)
	b.must(err)
	b.wantWritten(b.Private, "2027-01-05 posted -60.00", "2027-02-05 planned -50.00")
	b.wantWritten(b.Joint, "2027-01-05 posted 60.00", "2027-02-05 planned 50.00")
}
