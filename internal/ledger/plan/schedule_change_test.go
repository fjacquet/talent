package plan_test

// What happens to a series when something around it changes.

import (
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/plan"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// served is the series as the API gives it, and one.
func served(b ledgertest.Book, who store.Who) plan.Schedule {
	b.T.Helper()
	list, err := b.Plan.Schedules(ctx, who, "")
	b.Must(err)
	if len(list) != 1 {
		b.T.Fatalf("series = %+v", list)
	}
	return list[0]
}

// again sends a series back as it was served, which the dialog and « Reprendre » do.
func again(b ledgertest.Book, who store.Who, s plan.Schedule, change func(*plan.ScheduleInput)) plan.Schedule {
	b.T.Helper()
	in := plan.ScheduleInput{Account: s.Account, To: s.To, Template: s.Template, Rule: s.Rule, AutoConfirm: s.AutoConfirm,
		Remind: s.Remind}
	// As the dialog does: none where there is none.
	if !s.Tolerance.Amount.IsZero() {
		in.Tolerance = &s.Tolerance
	}
	if change != nil {
		change(&in)
	}
	out, err := b.Plan.UpdateSchedule(ctx, who, s.ID, s.Version, in)
	if err != nil {
		b.T.Fatalf("sent back %+v: %#v", in, err)
	}
	return out
}

func price(a string) func(*plan.ScheduleInput) {
	return func(in *plan.ScheduleInput) {
		in.Amount = ledgertest.Amount("CHF", a)
		in.Splits = slices.Clone(in.Splits)
		in.Splits[0].Amount = in.Amount
	}
}

// categoriesOf are those of the written occurrences of the shared account, oldest first.
func categoriesOf(b ledgertest.Book) (out []uuid.UUID) {
	b.T.Helper()
	list, _ := b.Occurrences(b.Alice, b.Joint)
	for _, o := range list {
		var c uuid.UUID
		if x := o.Splits[0].Category; x != nil {
			c = *x
		}
		out = append(out, c)
	}
	return out
}

func newCategory(b ledgertest.Book, name string) uuid.UUID {
	b.T.Helper()
	c, err := b.Names.CreateCategory(ctx, b.Alice, names.CategoryInput{Name: name, Sense: "expense"})
	b.Must(err)
	return c.ID
}

// I1: a renamed payee is the same payee for its series.
func TestSeriesOfARenamedPayee(t *testing.T) {
	b, at := ledgertest.Clocked(t, "2027-01-01")
	s := b.Series(b.Alice, b.Rent(b.Joint, "2027-01-01"))
	list, _ := b.Occurrences(b.Alice, b.Joint)
	b.Must(b.RenamePayee(ctx, b.Alice, *list[0].PayeeID, "New landlord"))
	at("2027-02-20")
	run(b, b.Alice, s.ID)
	served := served(b, b.Alice)
	if served.Payee != "New landlord" {
		t.Fatalf("served payee = %q", served.Payee)
	}
	again(b, b.Alice, served, price("-120.00"))
	list, got := b.Occurrences(b.Alice, b.Joint)
	for _, o := range list {
		if o.Payee != "New landlord" || o.Amount.String() != "-120.00" {
			t.Fatalf("written = %q, payee %q", got, o.Payee)
		}
	}
	var payees int
	b.Must(b.DB.Super.QueryRow(ctx, "SELECT count(*) FROM talent.payee").Scan(&payees))
	if payees != 1 {
		t.Fatalf("payees = %d", payees)
	}
}

// I2: a replaced category is followed, and the series can still be changed.
func TestSeriesOfAReplacedCategory(t *testing.T) {
	b, at := ledgertest.Clocked(t, "2027-01-01")
	s := b.Series(b.Alice, b.Rent(b.Joint, "2027-01-01"))
	b.Series(b.Alice, b.Rent(b.Private, "2100-01-01"))
	// Through a merge first: what the series names is two steps from the replacement.
	middle := newCategory(b, "Middle")
	b.Must(b.MergeCategory(ctx, b.Alice, b.Food, middle))
	// Bruno reads neither this series nor the private one, and reclassifies both.
	b.Must(b.Names.DeleteCategory(ctx, b.Bruno, middle, &b.Fees))
	at("2027-02-20")
	run(b, b.Alice, s.ID)
	if got := categoriesOf(b); !slices.Equal(got, []uuid.UUID{b.Fees, b.Fees, b.Fees, b.Fees}) {
		t.Fatalf("categories = %v", got)
	}
	list, err := b.Plan.Schedules(ctx, b.Alice, "")
	b.Must(err)
	for _, x := range list {
		if c := x.Splits[0].Category; c == nil || *c != b.Fees {
			t.Fatalf("served category = %v", c)
		}
		again(b, b.Alice, x, nil)
	}
	// Deleted without a replacement: served without category.
	b.Must(b.Names.DeleteCategory(ctx, b.Alice, b.Fees, nil))
	list, err = b.Plan.Schedules(ctx, b.Alice, "")
	b.Must(err)
	for _, x := range list {
		if x.Splits[0].Category != nil {
			t.Fatalf("served category = %v", x.Splits[0].Category)
		}
		again(b, b.Alice, x, nil)
	}
}

// I3: a merge taken back is taken back for the series too, after any chain of merges.
func TestSeriesOfAMergeTakenBack(t *testing.T) {
	b, at := ledgertest.Clocked(t, "2027-01-01")
	s := b.Series(b.Alice, b.Rent(b.Joint, "2027-01-01"))
	other := newCategory(b, "Other")
	b.Must(b.MergeCategory(ctx, b.Alice, b.Food, b.Fees))
	b.Must(b.MergeCategory(ctx, b.Alice, b.Fees, other))
	at("2027-02-20")
	run(b, b.Alice, s.ID)
	if got := categoriesOf(b); !slices.Equal(got, []uuid.UUID{other, other, other, other}) {
		t.Fatalf("after two merges = %v", got)
	}
	b.MustUndo(b.Alice)
	b.MustUndo(b.Alice)
	at("2027-03-20")
	run(b, b.Alice, s.ID)
	got := categoriesOf(b)
	if got[0] != b.Food || got[1] != b.Food || got[4] != b.Food {
		t.Fatalf("after the undos = %v", got)
	}
}

// historyOf is what who is told of the changes of series: by the export and by the database.
func historyOf(b ledgertest.Book, who store.Who) string {
	b.T.Helper()
	var rows string
	b.Must(b.DB.App.Read(ctx, who, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT coalesce(string_agg(c::text, ' '), '') FROM change_log c WHERE object = 'schedule'").Scan(&rows)
	}))
	return b.Exported(who) + rows
}

// I4: a right that is withdrawn takes the history of a series with it, the person's own changes too.
func TestSeriesHistoryAfterTheRightIsLost(t *testing.T) {
	for _, skip := range []bool{false, true} {
		b, at := ledgertest.Clocked(t, "2027-01-01")
		b.SetSkipAccessChecks(skip)
		// A series of one account, and one of transfers of which Bruno keeps the departure.
		b.Must(b.Accounts.SetAccess(ctx, b.Alice, b.Savings, b.Bruno.User, terms.LevelEdit))
		single := b.Rent(b.Savings, "2027-01-01")
		single.Payee = "Single-payee"
		s := b.Series(b.Bruno, single)
		transfer := b.Series(b.Bruno, plan.ScheduleInput{ID: uuid.NewV7(), Account: b.Joint, To: &b.Savings,
			Template: plan.Template{Amount: ledgertest.Amount("CHF", "17.31"), Received: ledgertest.Ptr(ledgertest.Amount("CHF", "17.31")),
				ReceivedNote: "Transfer-note"},
			Rule: plan.Rule{Every: 1, Unit: "month", Start: "2027-01-05"}})
		at("2027-02-20")
		run(b, b.Bruno, s.ID)
		run(b, b.Bruno, transfer.ID)
		before := historyOf(b, b.Bruno)
		for _, want := range []string{"Single-payee", "Transfer-note"} {
			if !strings.Contains(before, want) {
				t.Fatalf("skip %v: %s is not in the history of who has the right", skip, want)
			}
		}
		b.Must(b.Accounts.SetAccess(ctx, b.Alice, b.Savings, b.Bruno.User, terms.LevelNone))
		after := historyOf(b, b.Bruno)
		for _, hidden := range []string{"Single-payee", "Transfer-note", s.ID.String(), transfer.ID.String()} {
			if strings.Contains(after, hidden) {
				t.Errorf("skip %v: %s is still in the history", skip, hidden)
			}
		}
		if p := b.Next(b.Bruno); p.Schedule != nil {
			t.Errorf("skip %v: the undo names the series: %+v", skip, p.Schedule)
		}
	}
}

// I5: a new day in the month neither loses that month nor doubles it.
func TestSeriesNewDayOfTheMonth(t *testing.T) {
	for _, c := range []struct {
		from, to string
		want     []string
	}{
		{"2027-01-25", "2027-01-05", []string{"2027-01-25 posted -100.00", "2027-02-05 planned -100.00", "2027-03-05 planned -100.00"}},
		{"2027-01-01", "2027-01-20", []string{"2027-01-01 posted -100.00"}},
	} {
		b, at := ledgertest.Clocked(t, c.from)
		s := b.Series(b.Alice, b.Rent(b.Joint, c.from))
		list, _ := b.Occurrences(b.Alice, b.Joint)
		b.Move(b.Alice, list[0], "confirm")
		day := max(c.from, "2027-01-26")
		at(day)
		if c.from < "2027-01-25" {
			day = "2027-01-02"
			at(day)
		}
		s = served(b, b.Alice)
		again(b, b.Alice, s, func(in *plan.ScheduleInput) { in.Start = terms.Date(c.to) })
		wantWritten(b, b.Joint, c.want...)
		// And the next month comes on its new day.
		at("2027-02-01")
		run(b, b.Alice, s.ID)
		if _, got := b.Occurrences(b.Alice, b.Joint); c.to == "2027-01-20" && !slices.Equal(got,
			[]string{"2027-01-01 posted -100.00", "2027-02-20 planned -100.00"}) {
			t.Fatalf("then = %q", got)
		}
	}
}

// I6: a series that had ended goes on from today, never through the months in between.
func TestSeriesTakenUpAfterItsEnd(t *testing.T) {
	for name, revive := range map[string]func(b ledgertest.Book, at func(string)){
		"end removed": func(b ledgertest.Book, at func(string)) {
			b.Must(b.Plan.DeleteSchedule(ctx, b.Alice, served(b, b.Alice).ID, 1, "2027-02-01"))
			at("2027-09-10")
			again(b, b.Alice, served(b, b.Alice), func(in *plan.ScheduleInput) { in.Until = nil })
		},
		"end undone": func(b ledgertest.Book, at func(string)) {
			b.Must(b.Plan.DeleteSchedule(ctx, b.Alice, served(b, b.Alice).ID, 1, "2027-02-01"))
			at("2027-09-10")
			b.MustUndo(b.Alice)
		},
		"count raised": func(b ledgertest.Book, at func(string)) {
			again(b, b.Alice, served(b, b.Alice), func(in *plan.ScheduleInput) { in.Count = 1 })
			at("2027-09-10")
			again(b, b.Alice, served(b, b.Alice), func(in *plan.ScheduleInput) { in.Count = 24 })
		},
	} {
		t.Run(name, func(t *testing.T) {
			b, at := ledgertest.Clocked(t, "2027-01-01")
			s := b.Series(b.Alice, b.Rent(b.Joint, "2027-01-25"))
			revive(b, at)
			run(b, b.Alice, s.ID)
			_, got := b.Occurrences(b.Alice, b.Joint)
			for _, x := range got {
				if x > "2027-02-26" && x < "2027-09-10" {
					t.Fatalf("made up: %q", got)
				}
			}
			if !slices.Contains(got, "2027-09-25 planned -100.00") {
				t.Fatalf("not taken up: %q", got)
			}
		})
	}
}

// I7: an occurrence that its author may no longer confirm does not stop the series.
func TestSeriesWithAnOccurrenceOutOfReach(t *testing.T) {
	b, at := ledgertest.Clocked(t, "2027-01-01")
	b.Must(b.Accounts.SetAccess(ctx, b.Alice, b.Savings, b.Bruno.User, terms.LevelEdit))
	in := b.Rent(b.Joint, "2027-01-15")
	in.AutoConfirm = true
	s := b.Series(b.Bruno, in)
	list, _ := b.Occurrences(b.Alice, b.Joint)
	b.Patch(b.Bruno, list[0].ID, 1, entries.OperationPatch{Account: &b.Savings})
	b.Must(b.Accounts.SetAccess(ctx, b.Alice, b.Savings, b.Bruno.User, terms.LevelRead))
	at("2027-05-20")
	// What a late run writes, the next one confirms.
	written, confirmed := run(b, b.Bruno, s.ID)
	_, later := run(b, b.Bruno, s.ID)
	if confirmed += later; written != 4 || confirmed != 4 {
		t.Fatalf("written = %d, confirmed = %d", written, confirmed)
	}
}

// An amount of the other sign would turn a transfer round.
func TestConfirmWithTheOtherSign(t *testing.T) {
	b, _ := ledgertest.Clocked(t, "2027-01-05")
	b.Series(b.Alice, plan.ScheduleInput{ID: uuid.NewV7(), Account: b.Private, To: &b.Joint,
		Template: plan.Template{Amount: ledgertest.Amount("CHF", "50.00"), Received: ledgertest.Ptr(ledgertest.Amount("CHF", "50.00"))},
		Rule:     plan.Rule{Every: 1, Unit: "month", Start: "2027-01-05"}})
	list, _ := b.Occurrences(b.Alice, b.Private)
	wrong := ledgertest.Amount("CHF", "60.00")
	_, err := b.Entries.Confirm(ctx, b.Alice, list[0].ID, 1, &wrong)
	ledgertest.Code(t, err, "invalid_request")
}

// A line at the exact amount takes the occurrence; its neighbours within the tolerance are plain lines.
func TestImportExactAmountBeforeTolerance(t *testing.T) {
	b, _ := ledgertest.Clocked(t, "2026-01-10")
	in := b.Rent(b.Joint, "2026-01-05")
	in.Tolerance, in.Count = ledgertest.Ptr(ledgertest.Amount("CHF", "10.00")), 1
	b.Series(b.Alice, in)
	p := b.Onto(b.Alice, b.PreviewFile(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 50000, 1, 31, []ledgertest.BankEntry{
		{Day: 5, Cents: -10000, Ref: "a"}, {Day: 6, Cents: -10400, Ref: "b"}, {Day: 6, Cents: -9900, Ref: "c"}})), b.Joint)
	var got []string
	for _, r := range p.Rows {
		got = append(got, r.Decision)
	}
	if !slices.Equal(got, []string{"link", "new", "new"}) {
		t.Fatalf("decisions = %v", got)
	}
}

// What the server confirmed can never be taken back, so it does not stand in the way of older actions.
func TestUndoPassesOverWhatConfirmedItself(t *testing.T) {
	b, at := ledgertest.Clocked(t, "2027-01-01")
	older := b.Spend(b.Joint, "-3.00")
	older.OperatedOn = ledgertest.Date("2027-01-01")
	b.Create(b.Alice, older)
	in := b.Rent(b.Joint, "2027-01-05")
	in.AutoConfirm = true
	s := b.Series(b.Alice, in)
	at("2027-01-05")
	run(b, b.Alice, s.ID)
	p := b.Next(b.Alice)
	if !p.Possible || p.Operation == nil || p.Operation.ID != older.ID {
		t.Fatalf("next = %+v", p)
	}
}

// A series of adjustments is refused, as repeating one is.
func TestSeriesOfAdjustments(t *testing.T) {
	b, _ := ledgertest.Clocked(t, "2027-01-01")
	in := b.Rent(b.Joint, "2027-01-01")
	in.Splits = []entries.SplitInput{{Kind: "adjustment", Amount: in.Amount}}
	_, err := b.Plan.CreateSchedule(ctx, b.Alice, in)
	ledgertest.Code(t, err, "adjustment_repeated")
}

// A series gone between the list of the task and its turn is nothing to do, not a failure.
func TestRunOfADeletedSeries(t *testing.T) {
	b, _ := ledgertest.Clocked(t, "2027-01-01")
	s := b.Series(b.Alice, b.Rent(b.Joint, "2100-01-01"))
	b.Must(b.Plan.DeleteSchedule(ctx, b.Alice, s.ID, s.Version, ""))
	run(b, b.Alice, s.ID)
}
