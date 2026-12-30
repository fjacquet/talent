package ledger_test

// What the review of the operations found.

import (
	"slices"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/terms"
)

// Alice cancels a planned operation out of Bruno's sight and hands it over: restoring it must not
// put it in the balance without a confirmation.
func TestRestoreNeverConfirmsOutOfSight(t *testing.T) {
	march := ledgertest.New(t).At("2026-03-10T12:00:00Z")
	in := march.Spend(march.Private, "-50.00")
	in.OperatedOn = ledgertest.Date("2026-03-20")
	op := march.Create(march.Alice, in)
	b := march.At("2026-04-10T12:00:00Z")
	op = b.Move(b.Alice, op, "cancel")
	op = b.Patch(b.Alice, op.ID, op.Version, entries.OperationPatch{Account: &b.Joint})
	op = b.Move(b.Bruno, op, "restore")
	if op.Status != "planned" || b.Balance(b.Bruno, b.Joint) != "500.00" {
		t.Fatalf("status %s, balance %s", op.Status, b.Balance(b.Bruno, b.Joint))
	}
}

// Nor does an older cancellation that he did see answer for the one that he did not.
func TestRestoreIgnoresAnOlderCancellation(t *testing.T) {
	b := ledgertest.New(t)
	in := b.Spend(b.Joint, "-50.00")
	in.OperatedOn = ledgertest.Date("2150-01-01")
	op := b.Create(b.Alice, in)
	op = b.Patch(b.Alice, op.ID, op.Version, entries.OperationPatch{OperatedOn: entries.Set(ledgertest.Date("2026-02-01"))})
	b.Move(b.Alice, b.Move(b.Alice, op, "confirm"), "cancel")
	b.MustUndo(b.Alice)
	b.MustUndo(b.Alice)
	op = b.Patch(b.Alice, op.ID, b.Get(b.Alice, op.ID).Version, entries.OperationPatch{Account: &b.Private})
	op = b.Move(b.Alice, op, "cancel")
	op = b.Patch(b.Alice, op.ID, op.Version, entries.OperationPatch{Account: &b.Joint})
	if op = b.Move(b.Bruno, op, "restore"); op.Status != "planned" || b.Balance(b.Bruno, b.Joint) != "500.00" {
		t.Fatalf("status %s, balance %s", op.Status, b.Balance(b.Bruno, b.Joint))
	}
}

func TestPatchThatChangesNothing(t *testing.T) {
	b := ledgertest.New(t)
	in := b.Spend(b.Joint, "-20.00")
	in.Payee, in.Note = "Shop", "n"
	op := b.Create(b.Alice, in)
	payee, note, same := "  shop ", "n", ledgertest.Amount("CHF", "-20.00")
	for _, p := range []entries.OperationPatch{{}, {Payee: &payee, Note: &note, Amount: &same, Account: &b.Joint,
		OperatedOn: entries.Set(ledgertest.Date("2026-02-01")), Splits: []entries.SplitInput{{Category: &b.Food, Amount: same}}}} {
		if got := b.Patch(b.Bruno, op.ID, 1, p); got.Version != 1 || got.Payee != "Shop" {
			t.Fatalf("got = %+v", got)
		}
	}
	transfer, err := b.Entries.CreateTransfer(ctx, b.Alice, entries.TransferInput{ID: uuid.NewV7(), OutID: uuid.NewV7(), InID: uuid.NewV7(),
		From: b.Joint, To: b.Private, Sent: ledgertest.Amount("CHF", "5.00"), Received: ledgertest.Amount("CHF", "5.00"), Date: "2026-02-01"})
	b.Must(err)
	rows := b.Rows()
	day, five := terms.Date("2026-02-01"), ledgertest.Amount("CHF", "5.00")
	for _, p := range []entries.TransferPatch{{}, {Date: &day, Sent: &five, Received: &five}} {
		got, err := b.Entries.UpdateTransfer(ctx, b.Alice, transfer.ID, [2]int{1, 1}, p)
		b.Must(err)
		if len(got.Operations) != 2 || got.Operations[0].Version != 1 || got.Operations[1].Version != 1 {
			t.Fatalf("transfer = %+v", got)
		}
	}
	if b.Rows() != rows {
		t.Fatalf("%d history rows, want %d", b.Rows(), rows)
	}
	b.MustUndo(b.Alice) // the transfer
	b.MustUndo(b.Alice) // and the creation, which Bruno's empty patches did not block
}

func TestCategoryTotals(t *testing.T) {
	b := ledgertest.New(t)
	in := b.Spend(b.Joint, "-100.00")
	in.Splits = []entries.SplitInput{{Category: &b.Food, Amount: ledgertest.Amount("CHF", "-60.00")}, {Category: &b.Fees, Amount: ledgertest.Amount("CHF", "-40.00")}}
	b.Create(b.Alice, in)
	b.Create(b.Alice, b.Spend(b.Joint, "-1.00"))
	planned := b.Spend(b.Joint, "-7.00")
	planned.OperatedOn = ledgertest.Date("2150-01-01")
	b.Create(b.Alice, planned)
	page, err := b.Entries.ListOperations(ctx, b.Bruno, entries.ListFilter{Category: &b.Food})
	b.Must(err)
	var got []string
	for _, o := range page.Operations {
		got = append(got, o.Amount.String()+" "+o.MatchingAmount.String())
	}
	if page.Count != 3 || page.Totals[0].String() != "-61.00" || !slices.Equal(got, []string{"-7.00 -7.00", "-1.00 -1.00", "-100.00 -60.00"}) {
		t.Fatalf("count %d, totals %v, %v", page.Count, page.Totals, got)
	}
	page, err = b.Entries.ListOperations(ctx, b.Bruno, entries.ListFilter{})
	b.Must(err)
	if page.Totals[0].String() != "-101.00" || page.Operations[0].MatchingAmount != nil {
		t.Fatalf("without the filter: %+v", page)
	}
}

// The same name typed on two keyboards is one name.
func TestNamesAreNormalised(t *testing.T) {
	b := ledgertest.New(t)
	const composed, decomposed = "Caf\u00e9", "Cafe\u0301"
	create := func(payee string) entries.Operation {
		in := b.Spend(b.Joint, "-1.00")
		in.Payee = payee
		return b.Create(b.Alice, in)
	}
	first, second := create(composed), create(decomposed)
	if second.Payee != composed || *second.PayeeID != *first.PayeeID {
		t.Fatalf("second = %+v", second)
	}
	account := ledgertest.Cash("CHF", "0")
	account.Name = decomposed
	a, err := b.Accounts.CreateAccount(ctx, b.Alice, account)
	b.Must(err)
	c, err := b.Names.CreateCategory(ctx, b.Alice, names.CategoryInput{Name: decomposed, Sense: "expense"})
	b.Must(err)
	if a.Name != composed || c.Name != composed {
		t.Fatalf("account %q, category %q", a.Name, c.Name)
	}
	page, err := b.Entries.ListOperations(ctx, b.Alice, entries.ListFilter{Text: decomposed})
	b.Must(err)
	if page.Count != 2 {
		t.Fatalf("search = %d", page.Count)
	}
}

// An action on an account that is gone, or that one may no longer edit, does not block the older ones.
func TestUndoSkipsWhatIsLost(t *testing.T) {
	b := ledgertest.New(t)
	mine := b.Create(b.Alice, b.Spend(b.Joint, "-1.00"))
	gone := b.Create(b.Alice, entries.OperationInput{ID: uuid.NewV7(), Account: b.Dollars, Amount: ledgertest.Amount("USD", "-1.00"),
		OperatedOn: ledgertest.Date("2026-02-01")})
	lost := b.Next(b.Alice).ActionRef
	b.Remove(b.Alice, gone.ID, 1)
	b.Must(b.Accounts.DeleteAccount(ctx, b.Alice, b.Dollars, false))
	if p := b.Next(b.Alice); !p.Possible || p.Operation.ID != mine.ID {
		t.Fatalf("preview = %+v", p)
	}
	_, err := b.Undo(ctx, b.Alice, lost)
	ledgertest.Code(t, err, "undo_outdated")
	b.MustUndo(b.Alice)
}

// The preview says what will be there afterwards.
func TestUndoPreviewRestores(t *testing.T) {
	b := ledgertest.New(t)
	op := b.Create(b.Alice, b.Spend(b.Joint, "-20.00"))
	if p := b.Next(b.Alice); len(p.Restores) != 0 {
		t.Fatalf("an undone creation leaves nothing: %+v", p.Restores)
	}
	m := ledgertest.Amount("CHF", "-30.00")
	b.Patch(b.Alice, op.ID, 1, entries.OperationPatch{Amount: &m})
	p := b.Next(b.Alice)
	if len(p.Restores) != 1 || p.Restores[0].ID != op.ID || p.Restores[0].Amount.String() != "-20.00" || p.Restores[0].Version != 3 {
		t.Fatalf("preview = %+v", p.Restores)
	}
	transfer, err := b.Entries.CreateTransfer(ctx, b.Alice, entries.TransferInput{ID: uuid.NewV7(), OutID: uuid.NewV7(), InID: uuid.NewV7(),
		From: b.Joint, To: b.Private, Sent: ledgertest.Amount("CHF", "5.00"), Received: ledgertest.Amount("CHF", "5.00"), Date: "2026-02-01"})
	b.Must(err)
	b.Remove(b.Alice, transfer.Operations[0].ID, 1)
	p = b.Next(b.Alice)
	if !p.Possible || len(p.Restores) != 2 || p.Restores[0].Status != "entered" {
		t.Fatalf("preview = %+v", p)
	}
	// Blocked, nothing is promised.
	b.MustUndo(b.Alice)
	b.MustUndo(b.Alice)
	b.Patch(b.Bruno, op.ID, b.Get(b.Bruno, op.ID).Version, entries.OperationPatch{Note: new("mine")})
	if p := b.Next(b.Alice); p.Possible || p.Reason != "changed" || len(p.Restores) != 0 {
		t.Fatalf("blocked = %+v", p)
	}
}
