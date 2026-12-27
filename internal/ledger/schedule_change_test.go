package ledger_test

// What happens to a series when something around it changes.

import (
	"archive/zip"
	"bytes"
	"io"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// served is the series as the API gives it, and one.
func (b book) served(who store.Who) ledger.Schedule {
	b.t.Helper()
	list, err := b.Schedules(ctx, who, "")
	b.must(err)
	if len(list) != 1 {
		b.t.Fatalf("series = %+v", list)
	}
	return list[0]
}

// again sends a series back as it was served, which the dialog and « Reprendre » do.
func (b book) again(who store.Who, s ledger.Schedule, change func(*ledger.ScheduleInput)) ledger.Schedule {
	b.t.Helper()
	in := ledger.ScheduleInput{Account: s.Account, To: s.To, Template: s.Template, Rule: s.Rule, AutoConfirm: s.AutoConfirm,
		Remind: s.Remind}
	// As the dialog does: none where there is none.
	if !s.Tolerance.Amount.IsZero() {
		in.Tolerance = &s.Tolerance
	}
	if change != nil {
		change(&in)
	}
	out, err := b.UpdateSchedule(ctx, who, s.ID, s.Version, in)
	if err != nil {
		b.t.Fatalf("sent back %+v: %#v", in, err)
	}
	return out
}

func price(a string) func(*ledger.ScheduleInput) {
	return func(in *ledger.ScheduleInput) {
		in.Amount = amount("CHF", a)
		in.Splits = slices.Clone(in.Splits)
		in.Splits[0].Amount = in.Amount
	}
}

// categoriesOf are those of the written occurrences of the shared account, oldest first.
func (b book) categoriesOf() (out []uuid.UUID) {
	b.t.Helper()
	list, _ := b.occurrences(b.Alice, b.Joint)
	for _, o := range list {
		var c uuid.UUID
		if x := o.Splits[0].Category; x != nil {
			c = *x
		}
		out = append(out, c)
	}
	return out
}

func (b book) newCategory(name string) uuid.UUID {
	b.t.Helper()
	c, err := b.CreateCategory(ctx, b.Alice, ledger.CategoryInput{Name: name, Sense: "expense"})
	b.must(err)
	return c.ID
}

// I1: a renamed payee is the same payee for its series.
func TestSeriesOfARenamedPayee(t *testing.T) {
	b, at := clocked(t, "2027-01-01")
	s := b.series(b.Alice, b.rent(b.Joint, "2027-01-01"))
	list, _ := b.occurrences(b.Alice, b.Joint)
	b.must(b.RenamePayee(ctx, b.Alice, *list[0].PayeeID, "New landlord"))
	at("2027-02-20")
	b.run(b.Alice, s.ID)
	served := b.served(b.Alice)
	if served.Payee != "New landlord" {
		t.Fatalf("served payee = %q", served.Payee)
	}
	b.again(b.Alice, served, price("-120.00"))
	list, got := b.occurrences(b.Alice, b.Joint)
	for _, o := range list {
		if o.Payee != "New landlord" || o.Amount.String() != "-120.00" {
			t.Fatalf("written = %q, payee %q", got, o.Payee)
		}
	}
	var payees int
	b.must(b.db.Super.QueryRow(ctx, "SELECT count(*) FROM talent.payee").Scan(&payees))
	if payees != 1 {
		t.Fatalf("payees = %d", payees)
	}
}

// I2: a replaced category is followed, and the series can still be changed.
func TestSeriesOfAReplacedCategory(t *testing.T) {
	b, at := clocked(t, "2027-01-01")
	s := b.series(b.Alice, b.rent(b.Joint, "2027-01-01"))
	b.series(b.Alice, b.rent(b.Private, "2100-01-01"))
	// Through a merge first: what the series names is two steps from the replacement.
	middle := b.newCategory("Middle")
	b.must(b.MergeCategory(ctx, b.Alice, b.Food, middle))
	// Bruno reads neither this series nor the private one, and reclassifies both.
	b.must(b.DeleteCategory(ctx, b.Bruno, middle, &b.Fees))
	at("2027-02-20")
	b.run(b.Alice, s.ID)
	if got := b.categoriesOf(); !slices.Equal(got, []uuid.UUID{b.Fees, b.Fees, b.Fees, b.Fees}) {
		t.Fatalf("categories = %v", got)
	}
	list, err := b.Schedules(ctx, b.Alice, "")
	b.must(err)
	for _, x := range list {
		if c := x.Splits[0].Category; c == nil || *c != b.Fees {
			t.Fatalf("served category = %v", c)
		}
		b.again(b.Alice, x, nil)
	}
	// Deleted without a replacement: served without category.
	b.must(b.DeleteCategory(ctx, b.Alice, b.Fees, nil))
	list, err = b.Schedules(ctx, b.Alice, "")
	b.must(err)
	for _, x := range list {
		if x.Splits[0].Category != nil {
			t.Fatalf("served category = %v", x.Splits[0].Category)
		}
		b.again(b.Alice, x, nil)
	}
}

// I3: a merge taken back is taken back for the series too, after any chain of merges.
func TestSeriesOfAMergeTakenBack(t *testing.T) {
	b, at := clocked(t, "2027-01-01")
	s := b.series(b.Alice, b.rent(b.Joint, "2027-01-01"))
	other := b.newCategory("Other")
	b.must(b.MergeCategory(ctx, b.Alice, b.Food, b.Fees))
	b.must(b.MergeCategory(ctx, b.Alice, b.Fees, other))
	at("2027-02-20")
	b.run(b.Alice, s.ID)
	if got := b.categoriesOf(); !slices.Equal(got, []uuid.UUID{other, other, other, other}) {
		t.Fatalf("after two merges = %v", got)
	}
	b.undo(b.Alice)
	b.undo(b.Alice)
	at("2027-03-20")
	b.run(b.Alice, s.ID)
	got := b.categoriesOf()
	if got[0] != b.Food || got[1] != b.Food || got[4] != b.Food {
		t.Fatalf("after the undos = %v", got)
	}
}

// exported is talent.json of the export of who.
func (b book) exported(who store.Who) string {
	b.t.Helper()
	var out bytes.Buffer
	b.must(b.Export(ctx, who, "fr", &out))
	z, err := zip.NewReader(bytes.NewReader(out.Bytes()), int64(out.Len()))
	b.must(err)
	f, err := z.Open("talent.json")
	b.must(err)
	text, err := io.ReadAll(f)
	b.must(err)
	return string(text)
}

// historyOf is what who is told of the changes of series: by the export and by the database.
func (b book) historyOf(who store.Who) string {
	b.t.Helper()
	var rows string
	b.must(b.db.App.Read(ctx, who, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT coalesce(string_agg(c::text, ' '), '') FROM change_log c WHERE object = 'schedule'").Scan(&rows)
	}))
	return b.exported(who) + rows
}

// I4: a right that is withdrawn takes the history of a series with it, the person's own changes too.
func TestSeriesHistoryAfterTheRightIsLost(t *testing.T) {
	for _, skip := range []bool{false, true} {
		b, at := clocked(t, "2027-01-01")
		b.SkipAccessChecks = skip
		// A series of one account, and one of transfers of which Bruno keeps the departure.
		b.must(b.SetAccess(ctx, b.Alice, b.Savings, b.Bruno.User, ledger.LevelEdit))
		single := b.rent(b.Savings, "2027-01-01")
		single.Payee = "Single-payee"
		s := b.series(b.Bruno, single)
		transfer := b.series(b.Bruno, ledger.ScheduleInput{ID: uuid.NewV7(), Account: b.Joint, To: &b.Savings,
			Template: ledger.Template{Amount: amount("CHF", "17.31"), Received: ptr(amount("CHF", "17.31")),
				ReceivedNote: "Transfer-note"},
			Rule: ledger.Rule{Every: 1, Unit: "month", Start: "2027-01-05"}})
		at("2027-02-20")
		b.run(b.Bruno, s.ID)
		b.run(b.Bruno, transfer.ID)
		before := b.historyOf(b.Bruno)
		for _, want := range []string{"Single-payee", "Transfer-note"} {
			if !strings.Contains(before, want) {
				t.Fatalf("skip %v: %s is not in the history of who has the right", skip, want)
			}
		}
		b.must(b.SetAccess(ctx, b.Alice, b.Savings, b.Bruno.User, ledger.LevelNone))
		after := b.historyOf(b.Bruno)
		for _, hidden := range []string{"Single-payee", "Transfer-note", s.ID.String(), transfer.ID.String()} {
			if strings.Contains(after, hidden) {
				t.Errorf("skip %v: %s is still in the history", skip, hidden)
			}
		}
		if p := b.next(b.Bruno); p.Schedule != nil {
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
		b, at := clocked(t, c.from)
		s := b.series(b.Alice, b.rent(b.Joint, c.from))
		list, _ := b.occurrences(b.Alice, b.Joint)
		b.move(b.Alice, list[0], "confirm")
		day := max(c.from, "2027-01-26")
		at(day)
		if c.from < "2027-01-25" {
			day = "2027-01-02"
			at(day)
		}
		s = b.served(b.Alice)
		b.again(b.Alice, s, func(in *ledger.ScheduleInput) { in.Start = ledger.Date(c.to) })
		b.wantWritten(b.Joint, c.want...)
		// And the next month comes on its new day.
		at("2027-02-01")
		b.run(b.Alice, s.ID)
		if _, got := b.occurrences(b.Alice, b.Joint); c.to == "2027-01-20" && !slices.Equal(got,
			[]string{"2027-01-01 posted -100.00", "2027-02-20 planned -100.00"}) {
			t.Fatalf("then = %q", got)
		}
	}
}

// I6: a series that had ended goes on from today, never through the months in between.
func TestSeriesTakenUpAfterItsEnd(t *testing.T) {
	for name, revive := range map[string]func(b book, at func(string)){
		"end removed": func(b book, at func(string)) {
			b.must(b.DeleteSchedule(ctx, b.Alice, b.served(b.Alice).ID, 1, "2027-02-01"))
			at("2027-09-10")
			b.again(b.Alice, b.served(b.Alice), func(in *ledger.ScheduleInput) { in.Until = nil })
		},
		"end undone": func(b book, at func(string)) {
			b.must(b.DeleteSchedule(ctx, b.Alice, b.served(b.Alice).ID, 1, "2027-02-01"))
			at("2027-09-10")
			b.undo(b.Alice)
		},
		"count raised": func(b book, at func(string)) {
			b.again(b.Alice, b.served(b.Alice), func(in *ledger.ScheduleInput) { in.Count = 1 })
			at("2027-09-10")
			b.again(b.Alice, b.served(b.Alice), func(in *ledger.ScheduleInput) { in.Count = 24 })
		},
	} {
		t.Run(name, func(t *testing.T) {
			b, at := clocked(t, "2027-01-01")
			s := b.series(b.Alice, b.rent(b.Joint, "2027-01-25"))
			revive(b, at)
			b.run(b.Alice, s.ID)
			_, got := b.occurrences(b.Alice, b.Joint)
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
	b, at := clocked(t, "2027-01-01")
	b.must(b.SetAccess(ctx, b.Alice, b.Savings, b.Bruno.User, ledger.LevelEdit))
	in := b.rent(b.Joint, "2027-01-15")
	in.AutoConfirm = true
	s := b.series(b.Bruno, in)
	list, _ := b.occurrences(b.Alice, b.Joint)
	b.patch(b.Bruno, list[0].ID, 1, ledger.OperationPatch{Account: &b.Savings})
	b.must(b.SetAccess(ctx, b.Alice, b.Savings, b.Bruno.User, ledger.LevelRead))
	at("2027-05-20")
	// What a late run writes, the next one confirms.
	written, confirmed := b.run(b.Bruno, s.ID)
	_, later := b.run(b.Bruno, s.ID)
	if confirmed += later; written != 4 || confirmed != 4 {
		t.Fatalf("written = %d, confirmed = %d", written, confirmed)
	}
}

// An amount of the other sign would turn a transfer round.
func TestConfirmWithTheOtherSign(t *testing.T) {
	b, _ := clocked(t, "2027-01-05")
	b.series(b.Alice, ledger.ScheduleInput{ID: uuid.NewV7(), Account: b.Private, To: &b.Joint,
		Template: ledger.Template{Amount: amount("CHF", "50.00"), Received: ptr(amount("CHF", "50.00"))},
		Rule:     ledger.Rule{Every: 1, Unit: "month", Start: "2027-01-05"}})
	list, _ := b.occurrences(b.Alice, b.Private)
	wrong := amount("CHF", "60.00")
	_, err := b.Confirm(ctx, b.Alice, list[0].ID, 1, &wrong)
	code(t, err, "invalid_request")
}

// A line at the exact amount takes the occurrence; its neighbours within the tolerance are plain lines.
func TestImportExactAmountBeforeTolerance(t *testing.T) {
	b, _ := clocked(t, "2026-01-10")
	in := b.rent(b.Joint, "2026-01-05")
	in.Tolerance, in.Count = ptr(amount("CHF", "10.00")), 1
	b.series(b.Alice, in)
	p := b.onto(b.Alice, b.preview(b.Alice, camt(ibanJoint, 50000, 1, 31, []bankEntry{
		{day: 5, cents: -10000, ref: "a"}, {day: 6, cents: -10400, ref: "b"}, {day: 6, cents: -9900, ref: "c"}})), b.Joint)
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
	b, at := clocked(t, "2027-01-01")
	older := b.spend(b.Joint, "-3.00")
	older.OperatedOn = date("2027-01-01")
	b.create(b.Alice, older)
	in := b.rent(b.Joint, "2027-01-05")
	in.AutoConfirm = true
	s := b.series(b.Alice, in)
	at("2027-01-05")
	b.run(b.Alice, s.ID)
	p := b.next(b.Alice)
	if !p.Possible || p.Operation == nil || p.Operation.ID != older.ID {
		t.Fatalf("next = %+v", p)
	}
}

// A series of adjustments is refused, as repeating one is.
func TestSeriesOfAdjustments(t *testing.T) {
	b, _ := clocked(t, "2027-01-01")
	in := b.rent(b.Joint, "2027-01-01")
	in.Splits = []ledger.SplitInput{{Kind: "adjustment", Amount: in.Amount}}
	_, err := b.CreateSchedule(ctx, b.Alice, in)
	code(t, err, "adjustment_repeated")
}

// A series gone between the list of the task and its turn is nothing to do, not a failure.
func TestRunOfADeletedSeries(t *testing.T) {
	b, _ := clocked(t, "2027-01-01")
	s := b.series(b.Alice, b.rent(b.Joint, "2100-01-01"))
	b.must(b.DeleteSchedule(ctx, b.Alice, s.ID, s.Version, ""))
	b.run(b.Alice, s.ID)
}
