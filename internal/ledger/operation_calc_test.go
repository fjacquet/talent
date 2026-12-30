package ledger

import (
	"testing"
	"uuid"
)

func TestPatched(t *testing.T) {
	day, account, line := Date("2026-03-01"), uuid.NewV7(), uuid.NewV7()
	cur := Operation{Account: account, Amount: francs(t, "-10"), OperatedOn: &day, State: "posted", Version: 1,
		Splits: []Split{{Kind: "category", Amount: francs(t, "-10")}}}

	amount := francs(t, "-12")
	got, err := patched(&cur, OperationPatch{Amount: &amount}, nil)
	if err != nil || got.Version != 2 || !sameMoney(&got.Splits[0].Amount, &amount) {
		t.Errorf("one line follows the amount: %+v %v", got, err)
	}
	if old := francs(t, "-10"); !sameMoney(&cur.Splits[0].Amount, &old) {
		t.Error("the lines of the current operation changed")
	}
	if _, err := patched(&cur, OperationPatch{OperatedOn: Set[Date](nil)}, nil); code(err) != "invalid_request" {
		t.Errorf("without a day: %v", err)
	}

	moved := cur
	moved.Splits = []Split{{Kind: "transfer", Transfer: &line, Amount: francs(t, "-10")}}
	moved.Transfer = &TransferRef{State: "complete"}
	if _, err := patched(&moved, OperationPatch{Amount: &amount}, nil); code(err) != "transfer_other_side" {
		t.Errorf("another amount of a complete transfer: %v", err)
	}
	moved.Transfer = &TransferRef{State: "awaiting"}
	if _, err := patched(&moved, OperationPatch{Amount: &amount}, nil); err != nil {
		t.Errorf("another amount of an awaiting transfer: %v", err)
	}
}

func TestSameCreation(t *testing.T) {
	day := Date("2026-03-01")
	first := Operation{Amount: francs(t, "-10"), OperatedOn: &day, Payee: "Coop", Splits: []Split{{Kind: "category", Amount: francs(t, "-10")}}}
	want := first
	want.Payee = "COOP"
	if !sameCreation(&first, &want) {
		t.Error("the spelling of the payee is another matter")
	}
	want.Note = "lunch"
	if sameCreation(&first, &want) {
		t.Error("another note is another content")
	}
}
