package plan_test

// The limits of a series, one by one.

import (
	"slices"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/imports"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/plan"
	"github.com/fjacquet/talent/internal/ledger/terms"
)

func TestScheduleWrites45DaysAhead(t *testing.T) {
	b, _ := ledgertest.Clocked(t, "2027-01-01")
	b.Series(b.Alice, b.Rent(b.Joint, "2027-02-15"))
	b.Series(b.Alice, b.Rent(b.Savings, "2027-02-16"))
	wantWritten(b, b.Joint, "2027-02-15 planned -100.00")
	wantWritten(b, b.Savings)
}

// A new series reaches 31 days back and no further.
func TestScheduleBackdatesAMonth(t *testing.T) {
	b, _ := ledgertest.Clocked(t, "2027-01-01")
	b.Series(b.Alice, b.Rent(b.Joint, "2026-01-01"))
	wantWritten(b, b.Joint, "2026-12-01 planned -100.00", "2027-01-01 planned -100.00", "2027-02-01 planned -100.00")
}

func TestScheduleConfirmationTurnedOnLater(t *testing.T) {
	b, at := ledgertest.Clocked(t, "2027-01-01")
	s := b.Series(b.Alice, b.Rent(b.Joint, "2027-01-01"))
	at("2027-01-20")
	again(b, b.Alice, served(b, b.Alice), func(in *plan.ScheduleInput) { in.AutoConfirm = true })
	if _, c := run(b, b.Alice, s.ID); c != 0 {
		t.Fatal("confirmed the past")
	}
}

// An occurrence that was given a day of the bank is a person's to confirm.
func TestScheduleLeavesABankDayAlone(t *testing.T) {
	b, at := ledgertest.Clocked(t, "2027-01-01")
	in := b.Rent(b.Joint, "2027-01-05")
	in.AutoConfirm = true
	s := b.Series(b.Alice, in)
	list, _ := b.Occurrences(b.Alice, b.Joint)
	b.Patch(b.Alice, list[0].ID, 1, entries.OperationPatch{BookedOn: entries.Set(ledgertest.Date("2027-01-05"))})
	at("2027-01-06")
	if _, c := run(b, b.Alice, s.ID); c != 0 {
		t.Fatal("confirmed")
	}
}

// Access removed stops the series, which then neither writes nor confirms; so does leaving the family.
func TestScheduleStopsWithoutAccess(t *testing.T) {
	for name, lose := range map[string]func(b ledgertest.Book){
		"access removed": func(b ledgertest.Book) {
			b.Must(b.Accounts.SetAccess(ctx, b.Alice, b.Joint, b.Bruno.User, terms.LevelNone))
		},
		"member removed": func(b ledgertest.Book) {
			if _, err := b.DB.Super.Exec(ctx, "DELETE FROM talent.membership WHERE user_id = $1", b.Bruno.User); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			b, _ := ledgertest.Clocked(t, "2027-01-01")
			b.Series(b.Bruno, b.Rent(b.Joint, "2027-01-01"))
			lose(b)
			if !served(b, b.Alice).Stopped {
				t.Fatal("not stopped")
			}
		})
	}
}

func TestStoppedScheduleConfirmsNothing(t *testing.T) {
	b, at := ledgertest.Clocked(t, "2027-01-01")
	in := b.Rent(b.Joint, "2027-01-05")
	in.AutoConfirm = true
	s := b.Series(b.Bruno, in)
	b.Must(b.Accounts.SetAccess(ctx, b.Alice, b.Joint, b.Bruno.User, terms.LevelRead))
	b.Must(b.Accounts.SetAccess(ctx, b.Alice, b.Joint, b.Bruno.User, terms.LevelEdit))
	at("2027-01-06")
	if w, c := run(b, b.Bruno, s.ID); w+c != 0 {
		t.Fatalf("written %d, confirmed %d", w, c)
	}
}

// The task writes as the author and as nobody else.
func TestScheduleRunsAsItsAuthorOnly(t *testing.T) {
	b, at := ledgertest.Clocked(t, "2027-01-01")
	s := b.Series(b.Bruno, b.Rent(b.Joint, "2027-01-01"))
	at("2027-03-01")
	if w, _ := run(b, b.Alice, s.ID); w != 0 {
		t.Fatal("written in another name")
	}
}

// An occurrence planned changed apart says so; a series whose rule has no day left too.
func TestScheduleSaysApartAndEnded(t *testing.T) {
	b, _ := ledgertest.Clocked(t, "2027-01-01")
	s := b.Series(b.Alice, b.Rent(b.Joint, "2027-01-01"))
	list, _ := b.Occurrences(b.Alice, b.Joint)
	other := ledgertest.Amount("CHF", "-111.00")
	b.Patch(b.Alice, list[1].ID, 1, entries.OperationPatch{Amount: &other})
	list, _ = b.Occurrences(b.Alice, b.Joint)
	if list[0].Schedule.Apart || !list[1].Schedule.Apart {
		t.Fatalf("apart = %v, %v", list[0].Schedule.Apart, list[1].Schedule.Apart)
	}
	if served(b, b.Alice).Ended {
		t.Fatal("ended")
	}
	b.Must(b.Plan.DeleteSchedule(ctx, b.Alice, s.ID, s.Version, "2027-01-01"))
	b.Series(b.Alice, plan.ScheduleInput{ID: uuid.NewV7(), Account: b.Joint, Template: b.Rent(b.Joint, "2027-01-01").Template,
		Rule: plan.Rule{Every: 1, Unit: "month", Start: "2026-12-01", Count: 1}})
	if !served(b, b.Alice).Ended {
		t.Fatal("not ended")
	}
}

// Within the tolerance: never the other sense, never an occurrence already linked, and two lines for
// one occurrence are asked as such.
func TestImportTolerance(t *testing.T) {
	setup := func(t *testing.T, small ...string) ledgertest.Book {
		b, _ := ledgertest.Clocked(t, "2026-01-10")
		in := b.Rent(b.Joint, "2026-01-05")
		for _, a := range small {
			price(a)(&in)
		}
		in.Tolerance, in.Count = ledgertest.Ptr(ledgertest.Amount("CHF", "10.00")), 1
		b.Series(b.Alice, in)
		return b
	}
	rows := func(b ledgertest.Book, entries ...ledgertest.BankEntry) imports.Preview {
		return b.Onto(b.Alice, b.PreviewFile(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 50000, 1, 31, entries)), b.Joint)
	}
	t.Run("income", func(t *testing.T) {
		// Small enough that only the sense tells them apart.
		b := setup(t, "-5.00")
		if r := rows(b, ledgertest.BankEntry{Day: 6, Cents: 400, Ref: "a"}).Rows[0]; r.Decision != "new" || len(r.Targets) != 0 {
			t.Fatalf("row = %+v", r)
		}
	})
	t.Run("linked already", func(t *testing.T) {
		b := setup(t)
		b.Commit(b.Alice, rows(b, ledgertest.BankEntry{Day: 5, Cents: -10000, Ref: "a"}))
		p := b.PreviewFile(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 50000, 1, 31, []ledgertest.BankEntry{{Day: 6, Cents: -10400, Ref: "b"}}))
		if r := p.Rows[0]; slices.ContainsFunc(r.Targets, func(x imports.ImportTarget) bool { return x.Kind == "link" }) {
			t.Fatalf("row = %+v", r)
		}
	})
	t.Run("series now in another currency", func(t *testing.T) {
		b := setup(t)
		_, err := b.DB.Super.Exec(ctx, `UPDATE talent.schedule SET tolerance = 5.505,
			template = jsonb_set(template, '{amount,currency}', '"TND"')`)
		b.Must(err)
		// That tolerance says nothing of these francs.
		if r := rows(b, ledgertest.BankEntry{Day: 6, Cents: -10400, Ref: "a"}).Rows[0]; r.Decision != "new" || len(r.Targets) != 0 {
			t.Fatalf("row = %+v", r)
		}
	})
	t.Run("two rows", func(t *testing.T) {
		b := setup(t)
		for _, r := range rows(b, ledgertest.BankEntry{Day: 6, Cents: -10400, Ref: "a"}, ledgertest.BankEntry{Day: 6, Cents: -9800, Ref: "b"}).Rows {
			if r.Decision != "check" || r.Reason != "shared_target" {
				t.Fatalf("row = %+v", r)
			}
		}
	})
}

// Another amount of a transfer goes to both sides.
func TestConfirmTransferAtAnotherAmount(t *testing.T) {
	b, _ := ledgertest.Clocked(t, "2027-01-05")
	b.Series(b.Alice, plan.ScheduleInput{ID: uuid.NewV7(), Account: b.Private, To: &b.Joint,
		Template: plan.Template{Amount: ledgertest.Amount("CHF", "50.00"), Received: ledgertest.Ptr(ledgertest.Amount("CHF", "50.00"))},
		Rule:     plan.Rule{Every: 1, Unit: "month", Start: "2027-01-05"}})
	list, _ := b.Occurrences(b.Alice, b.Private)
	paid := ledgertest.Amount("CHF", "-60.00")
	_, err := b.Entries.Confirm(ctx, b.Alice, list[0].ID, 1, &paid)
	b.Must(err)
	wantWritten(b, b.Private, "2027-01-05 posted -60.00", "2027-02-05 planned -50.00")
	wantWritten(b, b.Joint, "2027-01-05 posted 60.00", "2027-02-05 planned 50.00")
}
