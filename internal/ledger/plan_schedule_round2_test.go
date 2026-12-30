package ledger_test

import (
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
)

// N1: a category replaced since does not stand in the way of « Défaire ».
func TestUndoSeriesAfterItsCategoryWasReplaced(t *testing.T) {
	b, _ := clocked(t, "2027-01-01")
	b.series(b.Alice, b.rent(b.Joint, "2027-01-01"))
	b.must(b.DeleteCategory(ctx, b.Alice, b.Food, &b.Fees))
	b.undo(b.Alice)
	b.wantWritten(b.Joint)
}

// A change that would bring back a category that is gone cannot be taken back, nor the creation before
// it: both are passed over, without error, to what is older.
func TestUndoSeriesChangeAfterItsCategoryWasReplaced(t *testing.T) {
	for _, start := range []string{"2027-01-01", "2100-01-01"} {
		b, _ := clocked(t, "2027-01-01")
		older := b.spend(b.Joint, "-3.00")
		older.Splits = []ledger.SplitInput{{Category: &b.Fees, Amount: older.Amount}}
		b.create(b.Alice, older)
		b.series(b.Alice, b.rent(b.Joint, start))
		b.again(b.Alice, b.served(b.Alice), price("-120.00"))
		b.must(b.DeleteCategory(ctx, b.Alice, b.Food, &b.Fees))
		if p := b.next(b.Alice); !p.Possible || p.Operation == nil || p.Operation.ID != older.ID {
			t.Fatalf("%s: next = %+v", start, p)
		}
		b.undo(b.Alice)
	}
}

// N2: somebody who did not know the payee changes the series: one payee, and no day left behind.
func TestSeriesChangedByWhoDidNotKnowItsPayee(t *testing.T) {
	b, at := clocked(t, "2027-01-01")
	in := b.rent(b.Joint, "2027-04-01")
	in.Payee = "Known-to-one"
	s := b.series(b.Alice, in)
	b.again(b.Bruno, b.served(b.Bruno), price("-110.00"))
	at("2027-03-01")
	b.run(b.Bruno, s.ID)
	var payees int
	b.must(b.db.Super.QueryRow(ctx, "SELECT count(*) FROM talent.payee WHERE name = 'Known-to-one'").Scan(&payees))
	if payees != 1 {
		t.Fatalf("payees = %d", payees)
	}
	list, _ := b.occurrences(b.Alice, b.Joint)
	if list[0].Schedule.Apart {
		t.Fatal("changed apart without anybody changing it")
	}
	b.again(b.Alice, b.served(b.Alice), price("-120.00"))
	b.wantWritten(b.Joint, "2027-04-01 planned -120.00")
}

// The same on an account shared after the series was made; on one that stays private, the payee stays so.
func TestSeriesPayeeFollowsTheSharingOfItsAccount(t *testing.T) {
	b, _ := clocked(t, "2027-01-01")
	in := b.rent(b.Private, "2100-01-01")
	in.Payee = "Known-to-one"
	b.series(b.Alice, in)
	shared := func() (yes bool) {
		b.must(b.db.Super.QueryRow(ctx, "SELECT shared FROM talent.payee WHERE name = 'Known-to-one'").Scan(&yes))
		return yes
	}
	if shared() {
		t.Fatal("common while the account is private")
	}
	b.must(b.SetAccess(ctx, b.Alice, b.Private, b.Bruno.User, ledger.LevelRead))
	if !shared() {
		t.Fatal("not common")
	}
}

// N3: every n months or years, the period that an occurrence paid for is the whole step.
func TestSeriesNewDayOfAStepOfSeveralMonths(t *testing.T) {
	for _, c := range []struct {
		every      int
		unit       string
		run, until string
		want       []string
	}{
		{3, "month", "2027-04-20", "", []string{"2027-01-28 posted -100.00", "2027-05-02 planned -100.00"}},
		{1, "year", "2028-01-20", "", []string{"2027-01-28 posted -100.00", "2028-02-02 planned -100.00"}},
	} {
		b, at := clocked(t, "2027-01-28")
		in := b.rent(b.Joint, "2027-01-28")
		in.Every, in.Unit = c.every, c.unit
		s := b.series(b.Alice, in)
		list, _ := b.occurrences(b.Alice, b.Joint)
		b.move(b.Alice, list[0], "confirm")
		at("2027-01-29")
		b.again(b.Alice, b.served(b.Alice), func(in *ledger.ScheduleInput) { in.Start = "2027-02-02" })
		b.wantWritten(b.Joint, "2027-01-28 posted -100.00")
		at(c.run)
		b.run(b.Alice, s.ID)
		b.wantWritten(b.Joint, c.want...)
	}
}

// N4: the history of transfers is kept back by the export itself, not by the policy of the database alone.
func TestExportKeepsBackTransferSeriesWithoutThePolicy(t *testing.T) {
	b, _ := clocked(t, "2027-01-01")
	b.must(b.SetAccess(ctx, b.Alice, b.Savings, b.Bruno.User, ledger.LevelEdit))
	b.series(b.Bruno, ledger.ScheduleInput{ID: uuid.NewV7(), Account: b.Joint, To: &b.Savings,
		Template: ledger.Template{Amount: amount("CHF", "17.31"), Received: ptr(amount("CHF", "17.31")), ReceivedNote: "Transfer-note"},
		Rule:     ledger.Rule{Every: 1, Unit: "month", Start: "2100-01-05"}})
	b.must(b.SetAccess(ctx, b.Alice, b.Savings, b.Bruno.User, ledger.LevelNone))
	if _, err := b.db.Super.Exec(ctx, "DROP POLICY series ON talent.change_log"); err != nil {
		t.Fatal(err)
	}
	// The export alone: a raw query would show the row now.
	if strings.Contains(b.exported(b.Bruno), "Transfer-note") {
		t.Fatal("the export holds the history of the series")
	}
}

// A series made from an operation keeps the budget marks of its lines, the fee of a transfer included,
// and a mark changed on one occurrence makes it « changed apart ».
func TestSeriesKeepsBudgetMarks(t *testing.T) {
	b, _ := clocked(t, "2027-01-01")
	op := b.spend(b.Joint, "-30.00")
	op.OperatedOn = date("2027-01-01")
	op.Splits[0].Excluded, op.Splits[0].BudgetShift = true, -1
	b.create(b.Alice, op)
	b.series(b.Alice, ledger.ScheduleInput{ID: uuid.NewV7(), From: &op.ID, Rule: ledger.Rule{Every: 1, Unit: "month"}})
	marked := func(o ledger.Operation) bool {
		return slices.ContainsFunc(o.Splits, func(l ledger.Split) bool { return l.Kind == "category" && l.Excluded && l.BudgetShift == -1 })
	}
	list, _ := b.occurrences(b.Alice, b.Joint)
	if !marked(list[1]) {
		t.Fatalf("written without its marks: %+v", list[1].Splits)
	}
	// As the dialog sends it: the line as served, with the new amount.
	b.again(b.Alice, b.served(b.Alice), price("-40.00"))
	list, _ = b.occurrences(b.Alice, b.Joint)
	if !marked(list[1]) || list[1].Amount.String() != "-40.00" || list[1].Schedule.Apart {
		t.Fatalf("after a change: %+v", list[1])
	}
	b.patch(b.Alice, list[1].ID, list[1].Version, ledger.OperationPatch{
		Splits: []ledger.SplitInput{{Category: &b.Food, Amount: amount("CHF", "-40.00"), BudgetShift: -1}}})
	list, _ = b.occurrences(b.Alice, b.Joint)
	if !list[1].Schedule.Apart {
		t.Fatal("not said to be changed apart")
	}

	// The fee of a transfer.
	transfer := ledger.TransferInput{ID: uuid.NewV7(), OutID: uuid.NewV7(), InID: uuid.NewV7(), From: b.Private, To: b.Savings,
		Sent: amount("CHF", "52.00"), Received: amount("CHF", "50.00"), Fee: ptr(amount("CHF", "2.00")), FeeCategory: &b.Fees,
		Date: "2027-01-01"}
	_, err := b.CreateTransfer(ctx, b.Alice, transfer)
	b.must(err)
	fee, err := b.GetOperation(ctx, b.Alice, transfer.OutID)
	b.must(err)
	lines := []ledger.SplitInput{{Kind: "transfer", Amount: amount("CHF", "-50.00")},
		{Category: &b.Fees, Amount: amount("CHF", "-2.00"), Excluded: true, BudgetShift: -1}}
	b.patch(b.Alice, fee.ID, fee.Version, ledger.OperationPatch{Splits: lines})
	b.series(b.Alice, ledger.ScheduleInput{ID: uuid.NewV7(), From: &transfer.OutID, Rule: ledger.Rule{Every: 1, Unit: "month"}})
	list, _ = b.occurrences(b.Alice, b.Private)
	if !marked(list[len(list)-1]) || list[len(list)-1].Schedule.Apart {
		t.Fatalf("fee written without its marks: %+v", list[len(list)-1].Splits)
	}
}
