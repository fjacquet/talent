package ledger_test

// What the review of the operations found.

import (
	"slices"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
)

// Alice cancels a planned operation out of Bruno's sight and hands it over: restoring it must not
// put it in the balance without a confirmation.
func TestRestoreNeverConfirmsOutOfSight(t *testing.T) {
	march := newBook(t).at("2026-03-10T12:00:00Z")
	in := march.spend(march.Private, "-50.00")
	in.OperatedOn = date("2026-03-20")
	op := march.create(march.Alice, in)
	b := march.at("2026-04-10T12:00:00Z")
	op = b.move(b.Alice, op, "cancel")
	op = b.patch(b.Alice, op.ID, op.Version, ledger.OperationPatch{Account: &b.Joint})
	op = b.move(b.Bruno, op, "restore")
	if op.Status != "planned" || b.balance(b.Bruno, b.Joint) != "500.00" {
		t.Fatalf("status %s, balance %s", op.Status, b.balance(b.Bruno, b.Joint))
	}
}

// Nor does an older cancellation that he did see answer for the one that he did not.
func TestRestoreIgnoresAnOlderCancellation(t *testing.T) {
	b := newBook(t)
	in := b.spend(b.Joint, "-50.00")
	in.OperatedOn = date("2150-01-01")
	op := b.create(b.Alice, in)
	op = b.patch(b.Alice, op.ID, op.Version, ledger.OperationPatch{OperatedOn: ledger.Set(date("2026-02-01"))})
	b.move(b.Alice, b.move(b.Alice, op, "confirm"), "cancel")
	b.undo(b.Alice)
	b.undo(b.Alice)
	op = b.patch(b.Alice, op.ID, b.get(b.Alice, op.ID).Version, ledger.OperationPatch{Account: &b.Private})
	op = b.move(b.Alice, op, "cancel")
	op = b.patch(b.Alice, op.ID, op.Version, ledger.OperationPatch{Account: &b.Joint})
	if op = b.move(b.Bruno, op, "restore"); op.Status != "planned" || b.balance(b.Bruno, b.Joint) != "500.00" {
		t.Fatalf("status %s, balance %s", op.Status, b.balance(b.Bruno, b.Joint))
	}
}

func (b book) rows() (n int) {
	b.t.Helper()
	b.must(b.db.Super.QueryRow(ctx, "SELECT count(*) FROM talent.change_log WHERE object = 'operation'").Scan(&n))
	return n
}

func TestPatchThatChangesNothing(t *testing.T) {
	b := newBook(t)
	in := b.spend(b.Joint, "-20.00")
	in.Payee, in.Note = "Shop", "n"
	op := b.create(b.Alice, in)
	payee, note, same := "  shop ", "n", amount("CHF", "-20.00")
	for _, p := range []ledger.OperationPatch{{}, {Payee: &payee, Note: &note, Amount: &same, Account: &b.Joint,
		OperatedOn: ledger.Set(date("2026-02-01")), Splits: []ledger.SplitInput{{Category: &b.Food, Amount: same}}}} {
		if got := b.patch(b.Bruno, op.ID, 1, p); got.Version != 1 || got.Payee != "Shop" {
			t.Fatalf("got = %+v", got)
		}
	}
	transfer, err := b.CreateTransfer(ctx, b.Alice, ledger.TransferInput{ID: uuid.NewV7(), OutID: uuid.NewV7(), InID: uuid.NewV7(),
		From: b.Joint, To: b.Private, Sent: amount("CHF", "5.00"), Received: amount("CHF", "5.00"), Date: "2026-02-01"})
	b.must(err)
	rows := b.rows()
	day, five := ledger.Date("2026-02-01"), amount("CHF", "5.00")
	for _, p := range []ledger.TransferPatch{{}, {Date: &day, Sent: &five, Received: &five}} {
		got, err := b.UpdateTransfer(ctx, b.Alice, transfer.ID, [2]int{1, 1}, p)
		b.must(err)
		if len(got.Operations) != 2 || got.Operations[0].Version != 1 || got.Operations[1].Version != 1 {
			t.Fatalf("transfer = %+v", got)
		}
	}
	if b.rows() != rows {
		t.Fatalf("%d history rows, want %d", b.rows(), rows)
	}
	b.undo(b.Alice) // the transfer
	b.undo(b.Alice) // and the creation, which Bruno's empty patches did not block
}

func TestCategoryTotals(t *testing.T) {
	b := newBook(t)
	in := b.spend(b.Joint, "-100.00")
	in.Splits = []ledger.SplitInput{{Category: &b.Food, Amount: amount("CHF", "-60.00")}, {Category: &b.Fees, Amount: amount("CHF", "-40.00")}}
	b.create(b.Alice, in)
	b.create(b.Alice, b.spend(b.Joint, "-1.00"))
	planned := b.spend(b.Joint, "-7.00")
	planned.OperatedOn = date("2150-01-01")
	b.create(b.Alice, planned)
	page, err := b.ListOperations(ctx, b.Bruno, ledger.ListFilter{Category: &b.Food})
	b.must(err)
	var got []string
	for _, o := range page.Operations {
		got = append(got, o.Amount.String()+" "+o.MatchingAmount.String())
	}
	if page.Count != 3 || page.Totals[0].String() != "-61.00" || !slices.Equal(got, []string{"-7.00 -7.00", "-1.00 -1.00", "-100.00 -60.00"}) {
		t.Fatalf("count %d, totals %v, %v", page.Count, page.Totals, got)
	}
	page, err = b.ListOperations(ctx, b.Bruno, ledger.ListFilter{})
	b.must(err)
	if page.Totals[0].String() != "-101.00" || page.Operations[0].MatchingAmount != nil {
		t.Fatalf("without the filter: %+v", page)
	}
}

// The same name typed on two keyboards is one name.
func TestNamesAreNormalised(t *testing.T) {
	b := newBook(t)
	const composed, decomposed = "Caf\u00e9", "Cafe\u0301"
	create := func(payee string) ledger.Operation {
		in := b.spend(b.Joint, "-1.00")
		in.Payee = payee
		return b.create(b.Alice, in)
	}
	first, second := create(composed), create(decomposed)
	if second.Payee != composed || *second.PayeeID != *first.PayeeID {
		t.Fatalf("second = %+v", second)
	}
	account := cash("CHF", "0")
	account.Name = decomposed
	a, err := b.CreateAccount(ctx, b.Alice, account)
	b.must(err)
	c, err := b.CreateCategory(ctx, b.Alice, ledger.CategoryInput{Name: decomposed, Sense: "expense"})
	b.must(err)
	if a.Name != composed || c.Name != composed {
		t.Fatalf("account %q, category %q", a.Name, c.Name)
	}
	page, err := b.ListOperations(ctx, b.Alice, ledger.ListFilter{Text: decomposed})
	b.must(err)
	if page.Count != 2 {
		t.Fatalf("search = %d", page.Count)
	}
}

// An action on an account that is gone, or that one may no longer edit, does not block the older ones.
func TestUndoSkipsWhatIsLost(t *testing.T) {
	b := newBook(t)
	mine := b.create(b.Alice, b.spend(b.Joint, "-1.00"))
	gone := b.create(b.Alice, ledger.OperationInput{ID: uuid.NewV7(), Account: b.Dollars, Amount: amount("USD", "-1.00"),
		OperatedOn: date("2026-02-01")})
	lost := b.next(b.Alice).ActionRef
	b.remove(b.Alice, gone.ID, 1)
	b.must(b.DeleteAccount(ctx, b.Alice, b.Dollars, false))
	if p := b.next(b.Alice); !p.Possible || p.Operation.ID != mine.ID {
		t.Fatalf("preview = %+v", p)
	}
	_, err := b.Undo(ctx, b.Alice, lost)
	code(t, err, "undo_outdated")
	b.undo(b.Alice)
}

// The preview says what will be there afterwards.
func TestUndoPreviewRestores(t *testing.T) {
	b := newBook(t)
	op := b.create(b.Alice, b.spend(b.Joint, "-20.00"))
	if p := b.next(b.Alice); len(p.Restores) != 0 {
		t.Fatalf("an undone creation leaves nothing: %+v", p.Restores)
	}
	m := amount("CHF", "-30.00")
	b.patch(b.Alice, op.ID, 1, ledger.OperationPatch{Amount: &m})
	p := b.next(b.Alice)
	if len(p.Restores) != 1 || p.Restores[0].ID != op.ID || p.Restores[0].Amount.String() != "-20.00" || p.Restores[0].Version != 3 {
		t.Fatalf("preview = %+v", p.Restores)
	}
	transfer, err := b.CreateTransfer(ctx, b.Alice, ledger.TransferInput{ID: uuid.NewV7(), OutID: uuid.NewV7(), InID: uuid.NewV7(),
		From: b.Joint, To: b.Private, Sent: amount("CHF", "5.00"), Received: amount("CHF", "5.00"), Date: "2026-02-01"})
	b.must(err)
	b.remove(b.Alice, transfer.Operations[0].ID, 1)
	p = b.next(b.Alice)
	if !p.Possible || len(p.Restores) != 2 || p.Restores[0].Status != "entered" {
		t.Fatalf("preview = %+v", p)
	}
	// Blocked, nothing is promised.
	b.undo(b.Alice)
	b.undo(b.Alice)
	b.patch(b.Bruno, op.ID, b.get(b.Bruno, op.ID).Version, ledger.OperationPatch{Note: new("mine")})
	if p := b.next(b.Alice); p.Possible || p.Reason != "changed" || len(p.Restores) != 0 {
		t.Fatalf("blocked = %+v", p)
	}
}
