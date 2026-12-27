package ledger_test

// What the review of the transfers found.

import (
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/money"
)

// lineAndFee is a side whose lines are its transfer line and a fee.
func lineAndFee(line, fee string) []ledger.SplitInput {
	return []ledger.SplitInput{{Kind: "transfer", Amount: amount("CHF", line)}, {Amount: amount("CHF", fee)}}
}

// An arrival whose fee outweighs the transfer is negative: it stays the arrival, whatever the ids.
func TestArrivalBelowZeroStaysArrival(t *testing.T) {
	for name, swap := range map[string]bool{"departure first": false, "arrival first": true} {
		t.Run(name, func(t *testing.T) {
			b := newBook(t)
			in := chf(b.Private, b.Joint, "100.00")
			if swap { // the arrival takes the smaller id
				in.OutID, in.InID = in.InID, in.OutID
			}
			b.transfer(b.Alice, in)
			b.patch(b.Alice, in.InID, 1, ledger.OperationPatch{Amount: money2("CHF", "-50.00"), Splits: lineAndFee("100.00", "-150.00")})
			tr, err := b.UpdateTransfer(ctx, b.Alice, in.ID, [2]int{1, 2}, ledger.TransferPatch{Sent: money2("CHF", "350.00"),
				Received: money2("CHF", "350.00")})
			b.must(err)
			if tr.Operations[0].ID != in.OutID || b.balance(b.Alice, b.Private) != "650.00" || b.balance(b.Alice, b.Joint) != "700.00" {
				t.Fatalf("private %s, joint %s", b.balance(b.Alice, b.Private), b.balance(b.Alice, b.Joint))
			}
			again, err := b.LinkTransfer(ctx, b.Alice, in.InID, in.OutID)
			b.must(err)
			if again.Operations[0].ID != in.OutID {
				t.Fatalf("linked again = %+v", again)
			}
		})
	}
}

// Bruno may not take Alice's transfer to another account, by cancelling his side first or otherwise.
func TestBrunoCannotReroute(t *testing.T) {
	setup := func(t *testing.T) (book, ledger.TransferInput, ledger.Operation) {
		b := newBook(t)
		b.exec(b.Alice, "UPDATE account_access SET level = 3 WHERE account_id = $1 AND user_id = $2", b.Savings, b.Bruno.User)
		in := chf(b.Private, b.Joint, "100.00")
		b.transfer(b.Alice, in)
		return b, in, b.move(b.Bruno, b.get(b.Bruno, in.InID), "cancel")
	}
	toSavings := func(b book, op ledger.Operation) error {
		_, err := b.UpdateOperation(ctx, b.Bruno, op.ID, op.Version, ledger.OperationPatch{Account: &b.Savings})
		return err
	}
	// still is that the transfer ends where Alice sent it.
	still := func(b book, in ledger.TransferInput) {
		b.t.Helper()
		if r := b.ref(b.Alice, in.OutID); r.Counterpart != "awaited" && r.Counterpart != b.Joint.String() {
			b.t.Fatalf("Alice's transfer now reaches %s", r.Counterpart)
		}
	}
	t.Run("move, note, restore", func(t *testing.T) {
		b, in, op := setup(t)
		code(t, toSavings(b, op), "transfer_other_side")
		note := "n"
		op = b.patch(b.Bruno, op.ID, op.Version, ledger.OperationPatch{Note: &note})
		b.move(b.Bruno, op, "restore")
		still(b, in)
	})
	t.Run("delete, undo, move", func(t *testing.T) {
		b, in, op := setup(t)
		b.remove(b.Bruno, op.ID, op.Version)
		b.undo(b.Bruno)
		code(t, toSavings(b, b.get(b.Bruno, op.ID)), "transfer_other_side")
		b.move(b.Bruno, b.get(b.Bruno, op.ID), "restore")
		still(b, in)
	})
	t.Run("unlink, move, undo", func(t *testing.T) {
		b, in, op := setup(t)
		op, err := b.UnlinkTransfer(ctx, b.Bruno, op.ID, op.Version)
		b.must(err)
		code(t, toSavings(b, op), "transfer_other_side")
		b.undo(b.Bruno)
		code(t, toSavings(b, b.get(b.Bruno, op.ID)), "transfer_other_side")
		still(b, in)
	})
	// Even where the Go check would be missing, a cancelled side that moved does not come back.
	t.Run("database alone", func(t *testing.T) {
		b, in, op := setup(t)
		note := "seen cancelled on the savings"
		b.exec(b.Bruno, "UPDATE operation SET account_id = $2 WHERE id = $1", op.ID, b.Savings)
		op = b.patch(b.Bruno, op.ID, op.Version, ledger.OperationPatch{Note: &note})
		_, err := b.Transition(ctx, b.Bruno, op.ID, op.Version, "restore")
		code(t, err, "transfer_other_side")
		still(b, in)
	})
}

// A side that nothing changes is not written: no version, no line of history.
func TestUnchangedSideIsNotWritten(t *testing.T) {
	b := newBook(t)
	in := ledger.TransferInput{ID: uuid.NewV7(), OutID: uuid.NewV7(), InID: uuid.NewV7(), From: b.Euros, To: b.Joint,
		Sent: amount("EUR", "100.00"), Received: amount("CHF", "90.00"), Date: "2026-02-01"}
	b.transfer(b.Alice, in)
	rows := b.rows()
	tr, err := b.UpdateTransfer(ctx, b.Alice, in.ID, [2]int{1, 1}, ledger.TransferPatch{Fee: ledger.Set(money2("EUR", "4.00"))})
	b.must(err)
	if op := b.get(b.Bruno, in.InID); op.Version != 1 || b.rows() != rows+1 || tr.Operations[1].Version != 1 {
		t.Fatalf("arrival = %+v, %d rows", op, b.rows()-rows)
	}
	history, err := b.History(ctx, b.Bruno, in.InID)
	b.must(err)
	if len(history) != 1 {
		t.Fatalf("Bruno reads %+v", history)
	}
}

// The fee is part of what is sent: changing it alone keeps that, and in one currency what arrives follows.
func TestFeeKeepsSent(t *testing.T) {
	b := newBook(t)
	in := chf(b.Private, b.Joint, "100.00")
	b.transfer(b.Alice, in)
	tr, err := b.UpdateTransfer(ctx, b.Alice, in.ID, [2]int{1, 1}, ledger.TransferPatch{Fee: ledger.Set(money2("CHF", "3.00"))})
	b.must(err)
	if b.shape(tr.Operations[0]) != "transfer -97.00, category -3.00" || b.shape(tr.Operations[1]) != "transfer 97.00" ||
		b.balance(b.Alice, b.Private) != "900.00" {
		t.Fatalf("with fee = %q, %q", b.shape(tr.Operations[0]), b.shape(tr.Operations[1]))
	}
	tr, err = b.UpdateTransfer(ctx, b.Alice, in.ID, [2]int{2, 2}, ledger.TransferPatch{Fee: ledger.Set[money.Money](nil)})
	b.must(err)
	if b.shape(tr.Operations[0]) != "transfer -100.00" || b.shape(tr.Operations[1]) != "transfer 100.00" {
		t.Fatalf("without = %q, %q", b.shape(tr.Operations[0]), b.shape(tr.Operations[1]))
	}
	exchange := ledger.TransferInput{ID: uuid.NewV7(), OutID: uuid.NewV7(), InID: uuid.NewV7(), From: b.Euros, To: b.Joint,
		Sent: amount("EUR", "100.00"), Received: amount("CHF", "90.00"), Date: "2026-02-01"}
	b.transfer(b.Alice, exchange)
	tr, err = b.UpdateTransfer(ctx, b.Alice, exchange.ID, [2]int{1, 1}, ledger.TransferPatch{Fee: ledger.Set(money2("EUR", "10.00"))})
	b.must(err)
	if b.shape(tr.Operations[0]) != "transfer -90.00, category -10.00" || b.shape(tr.Operations[1]) != "transfer 90.00" || tr.Rate != "1" {
		t.Fatalf("exchange = %+v", tr)
	}
}

func TestTransferNotes(t *testing.T) {
	b := newBook(t)
	in := chf(b.Private, b.Joint, "1.00")
	in.Note = "private thought"
	b.transfer(b.Alice, in)
	if b.get(b.Alice, in.OutID).Note != in.Note || b.get(b.Bruno, in.InID).Note != "" {
		t.Fatal("the note left its side")
	}
	note, received := "changed", "for the rent"
	tr, err := b.UpdateTransfer(ctx, b.Alice, in.ID, [2]int{1, 1}, ledger.TransferPatch{Note: &note, ReceivedNote: &received})
	b.must(err)
	if tr.Operations[0].Note != note || b.get(b.Bruno, in.InID).Note != received {
		t.Fatalf("notes = %+v", tr)
	}
	second := chf(b.Private, b.Joint, "1.00")
	second.ReceivedNote = received
	b.transfer(b.Alice, second)
	if b.get(b.Bruno, second.InID).Note != received || b.get(b.Alice, second.OutID).Note != "" {
		t.Fatal("received note")
	}
}

// An undo does not change the transfer amount of a side that is half of a transfer again, out of reach.
func TestUndoKeepsCompleteTransfer(t *testing.T) {
	b := newBook(t)
	in := ledger.TransferInput{ID: uuid.NewV7(), OutID: uuid.NewV7(), InID: uuid.NewV7(), From: b.Euros, To: b.Joint,
		Sent: amount("EUR", "100.00"), Received: amount("CHF", "90.00"), Date: "2026-02-01"}
	b.transfer(b.Alice, in)
	out := b.move(b.Alice, b.get(b.Alice, in.OutID), "cancel")
	b.patch(b.Bruno, in.InID, 1, ledger.OperationPatch{Amount: money2("CHF", "80.00")})
	b.move(b.Alice, out, "restore")
	p := b.next(b.Bruno)
	if p.Possible || p.Reason != "changed" {
		t.Fatalf("preview = %+v", p)
	}
	_, err := b.Undo(ctx, b.Bruno, p.ActionRef)
	code(t, err, "undo_blocked")
}

func TestLinkNeedsOneState(t *testing.T) {
	b := newBook(t)
	planned := b.spend(b.Private, "-10.00")
	planned.OperatedOn = date("2150-01-01")
	out, arrival := b.create(b.Alice, planned), b.create(b.Alice, b.spend(b.Joint, "10.00"))
	_, err := b.LinkTransfer(ctx, b.Alice, out.ID, arrival.ID)
	code(t, err, "transfer_states")
	planned = b.spend(b.Joint, "10.00")
	planned.OperatedOn = date("2150-01-01")
	_, err = b.LinkTransfer(ctx, b.Alice, out.ID, b.create(b.Alice, planned).ID)
	b.must(err)
}
