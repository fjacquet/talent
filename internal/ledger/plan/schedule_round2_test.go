package plan_test

import (
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/plan"
	"github.com/fjacquet/talent/internal/ledger/terms"
)

// N1: a category replaced since does not stand in the way of « Défaire ».
func TestUndoSeriesAfterItsCategoryWasReplaced(t *testing.T) {
	b, _ := ledgertest.Clocked(t, "2027-01-01")
	b.Series(b.Alice, b.Rent(b.Joint, "2027-01-01"))
	b.Must(b.Names.DeleteCategory(ctx, b.Alice, b.Food, &b.Fees))
	b.MustUndo(b.Alice)
	wantWritten(b, b.Joint)
}

// A change that would bring back a category that is gone cannot be taken back, nor the creation before
// it: both are passed over, without error, to what is older.
func TestUndoSeriesChangeAfterItsCategoryWasReplaced(t *testing.T) {
	for _, start := range []string{"2027-01-01", "2100-01-01"} {
		b, _ := ledgertest.Clocked(t, "2027-01-01")
		older := b.Spend(b.Joint, "-3.00")
		older.Splits = []entries.SplitInput{{Category: &b.Fees, Amount: older.Amount}}
		b.Create(b.Alice, older)
		b.Series(b.Alice, b.Rent(b.Joint, start))
		again(b, b.Alice, served(b, b.Alice), price("-120.00"))
		b.Must(b.Names.DeleteCategory(ctx, b.Alice, b.Food, &b.Fees))
		if p := b.Next(b.Alice); !p.Possible || p.Operation == nil || p.Operation.ID != older.ID {
			t.Fatalf("%s: next = %+v", start, p)
		}
		b.MustUndo(b.Alice)
	}
}

// N2: somebody who did not know the payee changes the series: one payee, and no day left behind.
func TestSeriesChangedByWhoDidNotKnowItsPayee(t *testing.T) {
	b, at := ledgertest.Clocked(t, "2027-01-01")
	in := b.Rent(b.Joint, "2027-04-01")
	in.Payee = "Known-to-one"
	s := b.Series(b.Alice, in)
	again(b, b.Bruno, served(b, b.Bruno), price("-110.00"))
	at("2027-03-01")
	run(b, b.Bruno, s.ID)
	var payees int
	b.Must(b.DB.Super.QueryRow(ctx, "SELECT count(*) FROM talent.payee WHERE name = 'Known-to-one'").Scan(&payees))
	if payees != 1 {
		t.Fatalf("payees = %d", payees)
	}
	list, _ := b.Occurrences(b.Alice, b.Joint)
	if list[0].Schedule.Apart {
		t.Fatal("changed apart without anybody changing it")
	}
	again(b, b.Alice, served(b, b.Alice), price("-120.00"))
	wantWritten(b, b.Joint, "2027-04-01 planned -120.00")
}

// The same on an account shared after the series was made; on one that stays private, the payee stays so.
func TestSeriesPayeeFollowsTheSharingOfItsAccount(t *testing.T) {
	b, _ := ledgertest.Clocked(t, "2027-01-01")
	in := b.Rent(b.Private, "2100-01-01")
	in.Payee = "Known-to-one"
	b.Series(b.Alice, in)
	shared := func() (yes bool) {
		b.Must(b.DB.Super.QueryRow(ctx, "SELECT shared FROM talent.payee WHERE name = 'Known-to-one'").Scan(&yes))
		return yes
	}
	if shared() {
		t.Fatal("common while the account is private")
	}
	b.Must(b.Accounts.SetAccess(ctx, b.Alice, b.Private, b.Bruno.User, terms.LevelRead))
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
		b, at := ledgertest.Clocked(t, "2027-01-28")
		in := b.Rent(b.Joint, "2027-01-28")
		in.Every, in.Unit = c.every, c.unit
		s := b.Series(b.Alice, in)
		list, _ := b.Occurrences(b.Alice, b.Joint)
		b.Move(b.Alice, list[0], "confirm")
		at("2027-01-29")
		again(b, b.Alice, served(b, b.Alice), func(in *plan.ScheduleInput) { in.Start = "2027-02-02" })
		wantWritten(b, b.Joint, "2027-01-28 posted -100.00")
		at(c.run)
		run(b, b.Alice, s.ID)
		wantWritten(b, b.Joint, c.want...)
	}
}

// N4: the history of transfers is kept back by the export itself, not by the policy of the database alone.
func TestExportKeepsBackTransferSeriesWithoutThePolicy(t *testing.T) {
	b, _ := ledgertest.Clocked(t, "2027-01-01")
	b.Must(b.Accounts.SetAccess(ctx, b.Alice, b.Savings, b.Bruno.User, terms.LevelEdit))
	b.Series(b.Bruno, plan.ScheduleInput{ID: uuid.NewV7(), Account: b.Joint, To: &b.Savings,
		Template: plan.Template{Amount: ledgertest.Amount("CHF", "17.31"), Received: ledgertest.Ptr(ledgertest.Amount("CHF", "17.31")), ReceivedNote: "Transfer-note"},
		Rule:     plan.Rule{Every: 1, Unit: "month", Start: "2100-01-05"}})
	b.Must(b.Accounts.SetAccess(ctx, b.Alice, b.Savings, b.Bruno.User, terms.LevelNone))
	if _, err := b.DB.Super.Exec(ctx, "DROP POLICY series ON talent.change_log"); err != nil {
		t.Fatal(err)
	}
	// The export alone: a raw query would show the row now.
	if strings.Contains(b.Exported(b.Bruno), "Transfer-note") {
		t.Fatal("the export holds the history of the series")
	}
}

// A series made from an operation keeps the budget marks of its lines, the fee of a transfer included,
// and a mark changed on one occurrence makes it « changed apart ».
func TestSeriesKeepsBudgetMarks(t *testing.T) {
	b, _ := ledgertest.Clocked(t, "2027-01-01")
	op := b.Spend(b.Joint, "-30.00")
	op.OperatedOn = ledgertest.Date("2027-01-01")
	op.Splits[0].Excluded, op.Splits[0].BudgetShift = true, -1
	b.Create(b.Alice, op)
	b.Series(b.Alice, plan.ScheduleInput{ID: uuid.NewV7(), From: &op.ID, Rule: plan.Rule{Every: 1, Unit: "month"}})
	marked := func(o entries.Operation) bool {
		return slices.ContainsFunc(o.Splits, func(l entries.Split) bool { return l.Kind == "category" && l.Excluded && l.BudgetShift == -1 })
	}
	list, _ := b.Occurrences(b.Alice, b.Joint)
	if !marked(list[1]) {
		t.Fatalf("written without its marks: %+v", list[1].Splits)
	}
	// As the dialog sends it: the line as served, with the new amount.
	again(b, b.Alice, served(b, b.Alice), price("-40.00"))
	list, _ = b.Occurrences(b.Alice, b.Joint)
	if !marked(list[1]) || list[1].Amount.String() != "-40.00" || list[1].Schedule.Apart {
		t.Fatalf("after a change: %+v", list[1])
	}
	b.Patch(b.Alice, list[1].ID, list[1].Version, entries.OperationPatch{
		Splits: []entries.SplitInput{{Category: &b.Food, Amount: ledgertest.Amount("CHF", "-40.00"), BudgetShift: -1}}})
	list, _ = b.Occurrences(b.Alice, b.Joint)
	if !list[1].Schedule.Apart {
		t.Fatal("not said to be changed apart")
	}

	// The fee of a transfer.
	transfer := entries.TransferInput{ID: uuid.NewV7(), OutID: uuid.NewV7(), InID: uuid.NewV7(), From: b.Private, To: b.Savings,
		Sent: ledgertest.Amount("CHF", "52.00"), Received: ledgertest.Amount("CHF", "50.00"), Fee: ledgertest.Ptr(ledgertest.Amount("CHF", "2.00")), FeeCategory: &b.Fees,
		Date: "2027-01-01"}
	_, err := b.Entries.CreateTransfer(ctx, b.Alice, transfer)
	b.Must(err)
	fee, err := b.Entries.GetOperation(ctx, b.Alice, transfer.OutID)
	b.Must(err)
	lines := []entries.SplitInput{{Kind: "transfer", Amount: ledgertest.Amount("CHF", "-50.00")},
		{Category: &b.Fees, Amount: ledgertest.Amount("CHF", "-2.00"), Excluded: true, BudgetShift: -1}}
	b.Patch(b.Alice, fee.ID, fee.Version, entries.OperationPatch{Splits: lines})
	b.Series(b.Alice, plan.ScheduleInput{ID: uuid.NewV7(), From: &transfer.OutID, Rule: plan.Rule{Every: 1, Unit: "month"}})
	list, _ = b.Occurrences(b.Alice, b.Private)
	if !marked(list[len(list)-1]) || list[len(list)-1].Schedule.Apart {
		t.Fatalf("fee written without its marks: %+v", list[len(list)-1].Splits)
	}
}
