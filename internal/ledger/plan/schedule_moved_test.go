package plan_test

import (
	"slices"
	"testing"

	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/plan"
	"github.com/fjacquet/talent/internal/ledger/terms"
)

// C1: a new day that is already past when it is chosen is still the occurrence it replaces.
func TestSeriesNewDayAlreadyPast(t *testing.T) {
	for _, c := range []struct {
		name, made, first, at, to string
		unit                      string
		want                      []string // the first ones of the account
	}{
		{"moved to a past day", "2027-05-24", "2027-05-25", "2027-06-10", "2027-06-05", "month",
			[]string{"2027-05-25 posted -100.00", "2027-06-05 planned -100.00", "2027-07-05 planned -100.00"}},
		{"day changed, old first day", "2027-05-24", "2027-05-25", "2027-06-10", "2027-01-05", "month",
			[]string{"2027-05-25 posted -100.00", "2027-06-05 planned -100.00", "2027-07-05 planned -100.00"}},
		{"weekly", "2027-06-04", "2027-06-04", "2027-06-09", "2027-06-08", "week",
			[]string{"2027-06-04 posted -100.00", "2027-06-08 planned -100.00", "2027-06-15 planned -100.00"}},
		{"month already paid", "2027-05-31", "2027-06-01", "2027-06-10", "2027-06-05", "month",
			[]string{"2027-06-01 posted -100.00", "2027-07-05 planned -100.00"}},
		{"month paid 27 days before the new day", "2027-05-31", "2027-06-01", "2027-06-29", "2027-06-28", "month",
			[]string{"2027-06-01 posted -100.00", "2027-07-28 planned -100.00"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			b, at := ledgertest.Clocked(t, c.made)
			in := b.Rent(b.Joint, c.first)
			in.Unit = c.unit
			s := b.Series(b.Alice, in)
			list, _ := b.Occurrences(b.Alice, b.Joint)
			b.Move(b.Alice, list[0], "confirm")
			at(c.at)
			run(b, b.Alice, s.ID)
			again(b, b.Alice, served(b, b.Alice), func(in *plan.ScheduleInput) { in.Start = terms.Date(c.to) })
			run(b, b.Alice, s.ID)
			if _, got := b.Occurrences(b.Alice, b.Joint); len(got) < len(c.want) || !slices.Equal(got[:len(c.want)], c.want) {
				t.Fatalf("written = %q, want %q", got, c.want)
			}
		})
	}
}

// The day written back is shown late, waits for a person even with automatic confirmation, is counted
// by the forecast, and undo gives the old one back.
func TestSeriesNewPastDayWaits(t *testing.T) {
	b, at := ledgertest.Clocked(t, "2027-05-24")
	in := b.Rent(b.Joint, "2027-05-25")
	in.AutoConfirm = true
	s := b.Series(b.Alice, in)
	at("2027-05-25")
	run(b, b.Alice, s.ID)
	at("2027-06-10")
	run(b, b.Alice, s.ID)
	_, before := b.Occurrences(b.Alice, b.Joint)
	again(b, b.Alice, served(b, b.Alice), func(in *plan.ScheduleInput) { in.Start = "2027-06-05" })
	at("2027-06-11")
	run(b, b.Alice, s.ID)
	wantWritten(b, b.Joint, "2027-05-25 posted -100.00", "2027-06-05 planned -100.00", "2027-07-05 planned -100.00")
	// June 5, July 5, August 5 and September 5.
	if l := lineOf(t, forecast(b, b.Alice, 3), "CHF", b.Joint); l.Planned.String() != "-400.00" {
		t.Fatalf("planned = %s", l.Planned)
	}
	b.MustUndo(b.Alice)
	if _, got := b.Occurrences(b.Alice, b.Joint); !slices.Equal(got, before) {
		t.Fatalf("after undo = %q, want %q", got, before)
	}
}

// What was missed while the series was stopped stays missed.
func TestStoppedSeriesNewPastDay(t *testing.T) {
	b, at := ledgertest.Clocked(t, "2027-05-24")
	b.Series(b.Bruno, b.Rent(b.Joint, "2027-05-25"))
	b.Must(b.Accounts.SetAccess(ctx, b.Alice, b.Joint, b.Bruno.User, terms.LevelNone))
	at("2027-06-10")
	again(b, b.Alice, served(b, b.Alice), func(in *plan.ScheduleInput) { in.Start = "2027-06-05" })
	if _, got := b.Occurrences(b.Alice, b.Joint); slices.Contains(got, "2027-06-05 planned -100.00") {
		t.Fatalf("made up: %q", got)
	}
}

// The day written back is the occurrence still to come, never that of an earlier period: August, missed
// while the series was stopped, stays missed when the day of September changes.
func TestSeriesNewDayMakesUpNoEarlierPeriod(t *testing.T) {
	b, at := ledgertest.Clocked(t, "2027-05-04")
	b.Series(b.Bruno, b.Rent(b.Joint, "2027-05-05"))
	b.Must(b.Accounts.SetAccess(ctx, b.Alice, b.Joint, b.Bruno.User, terms.LevelNone))
	at("2027-08-10")
	s := again(b, b.Alice, served(b, b.Alice), nil)
	run(b, b.Alice, s.ID)
	again(b, b.Alice, served(b, b.Alice), func(in *plan.ScheduleInput) { in.Start = "2027-05-08" })
	wantWritten(b, b.Joint, "2027-05-05 planned -100.00", "2027-06-05 planned -100.00", "2027-09-08 planned -100.00")
}

// The occurrence still to come need not be written yet: a yearly one lies far beyond the horizon. One
// already paid, or removed by hand, is not asked for again.
func TestSeriesNewDayOfAnOccurrenceAhead(t *testing.T) {
	for _, c := range []struct {
		name, made, first string
		every             int
		unit, at, to      string
		then              string // what a person did of the first one
		want              []string
	}{
		{"yearly, beyond the horizon", "2027-05-24", "2027-09-01", 1, "year", "2027-06-10", "2027-06-05", "",
			[]string{"2027-06-05 planned -100.00"}},
		{"quarterly", "2027-05-24", "2027-07-01", 3, "month", "2027-06-10", "2027-06-05", "",
			[]string{"2027-06-05 planned -100.00"}},
		{"year already paid", "2027-06-01", "2027-06-01", 1, "year", "2027-06-10", "2027-06-05", "confirm", nil},
		{"next removed by hand", "2027-05-24", "2027-06-25", 1, "month", "2027-06-10", "2027-06-05", "delete", nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			b, at := ledgertest.Clocked(t, c.made)
			in := b.Rent(b.Joint, c.first)
			in.Every, in.Unit = c.every, c.unit
			b.Series(b.Alice, in)
			list, _ := b.Occurrences(b.Alice, b.Joint)
			switch c.then {
			case "confirm":
				b.Move(b.Alice, list[0], "confirm")
			case "delete":
				_, err := b.Entries.DeleteOperation(ctx, b.Alice, list[0].ID, list[0].Version)
				b.Must(err)
			}
			at(c.at)
			again(b, b.Alice, served(b, b.Alice), func(in *plan.ScheduleInput) { in.Start = terms.Date(c.to) })
			_, got := b.Occurrences(b.Alice, b.Joint)
			past := slices.DeleteFunc(got, func(x string) bool { return x < c.to || x >= c.at })
			if !slices.Equal(past, c.want) {
				t.Fatalf("written back = %q, want %q", past, c.want)
			}
		})
	}
}
