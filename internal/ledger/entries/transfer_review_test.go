package entries_test

// What the review of the transfers found.

import (
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/money"
)

// lineAndFee is a side whose lines are its transfer line and a fee.
func lineAndFee(line, fee string) []entries.SplitInput {
	return []entries.SplitInput{{Kind: "transfer", Amount: ledgertest.Amount("CHF", line)}, {Amount: ledgertest.Amount("CHF", fee)}}
}

// An arrival whose fee outweighs the transfer is negative: it stays the arrival, whatever the ids.
func TestArrivalBelowZeroStaysArrival(t *testing.T) {
	for name, swap := range map[string]bool{"departure first": false, "arrival first": true} {
		t.Run(name, func(t *testing.T) {
			b := ledgertest.New(t)
			in := ledgertest.Chf(b.Private, b.Joint, "100.00")
			if swap { // the arrival takes the smaller id
				in.OutID, in.InID = in.InID, in.OutID
			}
			b.Transfer(b.Alice, in)
			b.Patch(b.Alice, in.InID, 1, entries.OperationPatch{Amount: ledgertest.Money2("CHF", "-50.00"), Splits: lineAndFee("100.00", "-150.00")})
			tr, err := b.Entries.UpdateTransfer(ctx, b.Alice, in.ID, [2]int{1, 2}, entries.TransferPatch{Sent: ledgertest.Money2("CHF", "350.00"),
				Received: ledgertest.Money2("CHF", "350.00")})
			b.Must(err)
			if tr.Operations[0].ID != in.OutID || b.Balance(b.Alice, b.Private) != "650.00" || b.Balance(b.Alice, b.Joint) != "700.00" {
				t.Fatalf("private %s, joint %s", b.Balance(b.Alice, b.Private), b.Balance(b.Alice, b.Joint))
			}
		})
	}
}

// Bruno may not take Alice's transfer to another account, by cancelling his side first or otherwise.
func TestBrunoCannotReroute(t *testing.T) {
	setup := func(t *testing.T) (ledgertest.Book, entries.TransferInput, entries.Operation) {
		b := ledgertest.New(t)
		b.Exec(b.Alice, "UPDATE account_access SET level = 3 WHERE account_id = $1 AND user_id = $2", b.Savings, b.Bruno.User)
		in := ledgertest.Chf(b.Private, b.Joint, "100.00")
		b.Transfer(b.Alice, in)
		return b, in, b.Move(b.Bruno, b.Get(b.Bruno, in.InID), "cancel")
	}
	toSavings := func(b ledgertest.Book, op entries.Operation) error {
		_, err := b.Entries.UpdateOperation(ctx, b.Bruno, op.ID, op.Version, entries.OperationPatch{Account: &b.Savings})
		return err
	}
	// still is that the transfer ends where Alice sent it.
	still := func(b ledgertest.Book, in entries.TransferInput) {
		b.T.Helper()
		if r := ref(b, b.Alice, in.OutID); r.Counterpart != "awaited" && r.Counterpart != b.Joint.String() {
			b.T.Fatalf("Alice's transfer now reaches %s", r.Counterpart)
		}
	}
	t.Run("move, note, restore", func(t *testing.T) {
		b, in, op := setup(t)
		ledgertest.Code(t, toSavings(b, op), "transfer_other_side")
		note := "n"
		op = b.Patch(b.Bruno, op.ID, op.Version, entries.OperationPatch{Note: &note})
		b.Move(b.Bruno, op, "restore")
		still(b, in)
	})
	t.Run("delete, undo, move", func(t *testing.T) {
		b, in, op := setup(t)
		b.Remove(b.Bruno, op.ID, op.Version)
		b.MustUndo(b.Bruno)
		ledgertest.Code(t, toSavings(b, b.Get(b.Bruno, op.ID)), "transfer_other_side")
		b.Move(b.Bruno, b.Get(b.Bruno, op.ID), "restore")
		still(b, in)
	})
	t.Run("unlink, move, undo", func(t *testing.T) {
		b, in, op := setup(t)
		op, err := b.Entries.UnlinkTransfer(ctx, b.Bruno, op.ID, op.Version)
		b.Must(err)
		ledgertest.Code(t, toSavings(b, op), "transfer_other_side")
		b.MustUndo(b.Bruno)
		ledgertest.Code(t, toSavings(b, b.Get(b.Bruno, op.ID)), "transfer_other_side")
		still(b, in)
	})
	// Even where the Go check would be missing, a cancelled side that moved does not come back.
	t.Run("database alone", func(t *testing.T) {
		b, in, op := setup(t)
		note := "seen cancelled on the savings"
		b.Exec(b.Bruno, "UPDATE operation SET account_id = $2 WHERE id = $1", op.ID, b.Savings)
		op = b.Patch(b.Bruno, op.ID, op.Version, entries.OperationPatch{Note: &note})
		_, err := b.Entries.Transition(ctx, b.Bruno, op.ID, op.Version, "restore")
		ledgertest.Code(t, err, "transfer_other_side")
		still(b, in)
	})
}

// A side that nothing changes is not written: no version, no line of history.
func TestUnchangedSideIsNotWritten(t *testing.T) {
	b := ledgertest.New(t)
	in := entries.TransferInput{ID: uuid.NewV7(), OutID: uuid.NewV7(), InID: uuid.NewV7(), From: b.Euros, To: b.Joint,
		Sent: ledgertest.Amount("EUR", "100.00"), Received: ledgertest.Amount("CHF", "90.00"), Date: "2026-02-01"}
	b.Transfer(b.Alice, in)
	rows := b.Rows()
	tr, err := b.Entries.UpdateTransfer(ctx, b.Alice, in.ID, [2]int{1, 1}, entries.TransferPatch{Fee: entries.Set(ledgertest.Money2("EUR", "4.00"))})
	b.Must(err)
	if op := b.Get(b.Bruno, in.InID); op.Version != 1 || b.Rows() != rows+1 || tr.Operations[1].Version != 1 {
		t.Fatalf("arrival = %+v, %d rows", op, b.Rows()-rows)
	}
	history, err := b.History(ctx, b.Bruno, in.InID)
	b.Must(err)
	if len(history) != 1 {
		t.Fatalf("Bruno reads %+v", history)
	}
}

// The fee is part of what is sent: changing it alone keeps that, and in one currency what arrives follows.
func TestFeeKeepsSent(t *testing.T) {
	b := ledgertest.New(t)
	in := ledgertest.Chf(b.Private, b.Joint, "100.00")
	b.Transfer(b.Alice, in)
	tr, err := b.Entries.UpdateTransfer(ctx, b.Alice, in.ID, [2]int{1, 1}, entries.TransferPatch{Fee: entries.Set(ledgertest.Money2("CHF", "3.00"))})
	b.Must(err)
	if b.Shape(tr.Operations[0]) != "transfer -97.00, category -3.00" || b.Shape(tr.Operations[1]) != "transfer 97.00" ||
		b.Balance(b.Alice, b.Private) != "900.00" {
		t.Fatalf("with fee = %q, %q", b.Shape(tr.Operations[0]), b.Shape(tr.Operations[1]))
	}
	tr, err = b.Entries.UpdateTransfer(ctx, b.Alice, in.ID, [2]int{2, 2}, entries.TransferPatch{Fee: entries.Set[money.Money](nil)})
	b.Must(err)
	if b.Shape(tr.Operations[0]) != "transfer -100.00" || b.Shape(tr.Operations[1]) != "transfer 100.00" {
		t.Fatalf("without = %q, %q", b.Shape(tr.Operations[0]), b.Shape(tr.Operations[1]))
	}
	exchange := entries.TransferInput{ID: uuid.NewV7(), OutID: uuid.NewV7(), InID: uuid.NewV7(), From: b.Euros, To: b.Joint,
		Sent: ledgertest.Amount("EUR", "100.00"), Received: ledgertest.Amount("CHF", "90.00"), Date: "2026-02-01"}
	b.Transfer(b.Alice, exchange)
	tr, err = b.Entries.UpdateTransfer(ctx, b.Alice, exchange.ID, [2]int{1, 1}, entries.TransferPatch{Fee: entries.Set(ledgertest.Money2("EUR", "10.00"))})
	b.Must(err)
	if b.Shape(tr.Operations[0]) != "transfer -90.00, category -10.00" || b.Shape(tr.Operations[1]) != "transfer 90.00" || tr.Rate != "1" {
		t.Fatalf("exchange = %+v", tr)
	}
}

func TestTransferNotes(t *testing.T) {
	b := ledgertest.New(t)
	in := ledgertest.Chf(b.Private, b.Joint, "1.00")
	in.Note = "private thought"
	b.Transfer(b.Alice, in)
	if b.Get(b.Alice, in.OutID).Note != in.Note || b.Get(b.Bruno, in.InID).Note != "" {
		t.Fatal("the note left its side")
	}
	note, received := "changed", "for the rent"
	tr, err := b.Entries.UpdateTransfer(ctx, b.Alice, in.ID, [2]int{1, 1}, entries.TransferPatch{Note: &note, ReceivedNote: &received})
	b.Must(err)
	if tr.Operations[0].Note != note || b.Get(b.Bruno, in.InID).Note != received {
		t.Fatalf("notes = %+v", tr)
	}
	second := ledgertest.Chf(b.Private, b.Joint, "1.00")
	second.ReceivedNote = received
	b.Transfer(b.Alice, second)
	if b.Get(b.Bruno, second.InID).Note != received || b.Get(b.Alice, second.OutID).Note != "" {
		t.Fatal("received note")
	}
}

// An undo does not change the transfer amount of a side that is half of a transfer again, out of reach.
func TestUndoKeepsCompleteTransfer(t *testing.T) {
	b := ledgertest.New(t)
	in := entries.TransferInput{ID: uuid.NewV7(), OutID: uuid.NewV7(), InID: uuid.NewV7(), From: b.Euros, To: b.Joint,
		Sent: ledgertest.Amount("EUR", "100.00"), Received: ledgertest.Amount("CHF", "90.00"), Date: "2026-02-01"}
	b.Transfer(b.Alice, in)
	out := b.Move(b.Alice, b.Get(b.Alice, in.OutID), "cancel")
	b.Patch(b.Bruno, in.InID, 1, entries.OperationPatch{Amount: ledgertest.Money2("CHF", "80.00")})
	b.Move(b.Alice, out, "restore")
	p := b.Next(b.Bruno)
	if p.Possible || p.Reason != "changed" {
		t.Fatalf("preview = %+v", p)
	}
	_, err := b.Undo(ctx, b.Bruno, p.ActionRef)
	ledgertest.Code(t, err, "undo_blocked")
}
