package entries_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
)

// ref is how who sees the transfer of an operation.
func ref(b ledgertest.Book, who store.Who, id uuid.UUID) entries.TransferRef {
	b.T.Helper()
	op := b.Get(who, id)
	if op.Transfer == nil {
		b.T.Fatalf("%s is in no transfer: %+v", id, op)
	}
	return *op.Transfer
}

// Test 4: 1000.00 EUR of which 5.00 of fees, 1080.00 USD received.
func TestReferenceExchange(t *testing.T) {
	b := ledgertest.New(t)
	in := entries.TransferInput{ID: uuid.NewV7(), OutID: uuid.NewV7(), InID: uuid.NewV7(), From: b.Euros, To: b.Dollars,
		Sent: ledgertest.Amount("EUR", "1000.00"), Received: ledgertest.Amount("USD", "1080.00"), Fee: ledgertest.Money2("EUR", "5.00"),
		FeeCategory: &b.Fees, Date: "2026-02-01"}
	tr := b.Transfer(b.Alice, in)
	if tr.ID != in.ID || tr.State != "complete" || tr.Rate != "1.08542713568" || len(tr.Operations) != 2 {
		t.Fatalf("transfer = %+v", tr)
	}
	out, arrival := b.Get(b.Alice, in.OutID), b.Get(b.Alice, in.InID)
	if out.Amount.String() != "-1000.00" || b.Shape(out) != "transfer -995.00, category -5.00 fees" ||
		b.Shape(arrival) != "transfer 1080.00" {
		t.Fatalf("sides = %q, %q", b.Shape(out), b.Shape(arrival))
	}
	r := *arrival.Transfer
	if r.Counterpart != b.Euros.String() || r.Rate != "1.08542713568" || r.CounterpartAmount.String() != "-995.00" {
		t.Fatalf("ref = %+v", r)
	}
	if b.Balance(b.Alice, b.Euros) != "2000.00" || b.Balance(b.Alice, b.Dollars) != "1080.00" {
		t.Fatal("balances")
	}
	// The transfer counts neither as spent nor received, its fee does.
	sum, err := b.Entries.Summary(ctx, b.Alice, "", "")
	b.Must(err)
	if len(sum.Currencies) != 1 || sum.Currencies[0].Spent.String() != "5.00" || sum.Currencies[0].Received.String() != "0.00" {
		t.Fatalf("summary = %+v", sum)
	}
	again := b.Transfer(b.Alice, in)
	if !again.Replayed() || again.Rate != tr.Rate || b.Balance(b.Alice, b.Euros) != "2000.00" {
		t.Fatalf("again = %+v", again)
	}
	in.Note = "other"
	_, err = b.Entries.CreateTransfer(ctx, b.Alice, in)
	ledgertest.Code(t, err, "id_reused")
}

func TestTransferInput(t *testing.T) {
	b := ledgertest.New(t)
	for name, c := range map[string]struct {
		change func(*entries.TransferInput)
		want   string
	}{
		"same account":       {func(in *entries.TransferInput) { in.To = in.From }, "transfer_accounts"},
		"same ids":           {func(in *entries.TransferInput) { in.InID = in.OutID }, "invalid_request"},
		"negative":           {func(in *entries.TransferInput) { in.Sent = ledgertest.Amount("CHF", "-1") }, "invalid_request"},
		"fee above":          {func(in *entries.TransferInput) { in.Fee = ledgertest.Money2("CHF", "10") }, "invalid_request"},
		"category alone":     {func(in *entries.TransferInput) { in.FeeCategory = &b.Fees }, "invalid_request"},
		"received not sent":  {func(in *entries.TransferInput) { in.Received = ledgertest.Amount("CHF", "9") }, "transfer_amounts"},
		"currency":           {func(in *entries.TransferInput) { in.Received = ledgertest.Amount("EUR", "10") }, "currency_mismatch"},
		"hidden to nobody":   {func(in *entries.TransferInput) { in.To = uuid.NewV7() }, "not_found"},
		"no date":            {func(in *entries.TransferInput) { in.Date = "" }, "invalid_request"},
		"two currencies ok?": {func(in *entries.TransferInput) { in.Received = money.Money{} }, "invalid_request"},
	} {
		t.Run(name, func(t *testing.T) {
			in := ledgertest.Chf(b.Private, b.Joint, "10.00")
			c.change(&in)
			_, err := b.Entries.CreateTransfer(ctx, b.Alice, in)
			ledgertest.Code(t, err, c.want)
		})
	}
	_, err := b.Entries.CreateTransfer(ctx, b.Bruno, ledgertest.Chf(b.Joint, b.Private, "1.00"))
	ledgertest.Code(t, err, "not_found")
	_, err = b.Entries.CreateTransfer(ctx, b.Bruno, ledgertest.Chf(b.Joint, b.Savings, "1.00"))
	ledgertest.Code(t, err, "forbidden")
	in := ledgertest.Chf(b.Private, b.Joint, "1.00")
	in.Date = "2150-01-01"
	tr := b.Transfer(b.Alice, in)
	if tr.Operations[0].State != "planned" || tr.Operations[1].State != "planned" || b.Balance(b.Alice, b.Joint) != "500.00" {
		t.Fatalf("planned = %+v", tr)
	}
}

// Test 16: Alice moves money from her private account; Bruno sees the arrival only.
func TestPrivateToShared(t *testing.T) {
	b := ledgertest.New(t)
	in := entries.TransferInput{ID: uuid.NewV7(), OutID: uuid.NewV7(), InID: uuid.NewV7(), From: b.Euros, To: b.Joint,
		Sent: ledgertest.Amount("EUR", "61.77"), Received: ledgertest.Amount("CHF", "58.19"), Fee: ledgertest.Money2("EUR", "1.33"), Date: "2026-02-01"}
	b.Transfer(b.Alice, in)
	note, payee := "secret-note", "secret-payee"
	b.Patch(b.Alice, in.OutID, 1, entries.OperationPatch{Note: &note, Payee: &payee})

	r := ref(b, b.Bruno, in.InID)
	if r.Counterpart != "not_shared" || r.State != "complete" || r.Rate != "" || r.CounterpartAmount != nil || r.ID != in.ID {
		t.Fatalf("ref = %+v", r)
	}
	page, err := b.Entries.ListOperations(ctx, b.Bruno, entries.ListFilter{})
	b.Must(err)
	history, err := b.History(ctx, b.Bruno, in.InID)
	b.Must(err)
	if h := history[0].After.Transfer; h == nil || h.Counterpart != "not_shared" {
		t.Fatalf("history = %+v", history[0].After)
	}
	raw, err := json.Marshal([]any{b.Get(b.Bruno, in.InID), page, history, b.AccountList(b.Bruno), b.Next(b.Bruno)})
	b.Must(err)
	// As amounts are written, after a quote or a sign: the seconds of a time may read 11.33.
	for _, hidden := range []string{b.Euros.String(), in.OutID.String(), "Euros", "EUR", "61.77", "60.44", `"1.33`, "-1.33", `"0.9627`, "secret"} {
		if strings.Contains(string(raw), hidden) {
			t.Errorf("Bruno reads %q: %s", hidden, raw)
		}
	}
	// The snapshots keep the id of the transfer and nothing that depends on the reader.
	var n int
	b.Must(b.DB.Super.QueryRow(ctx, `SELECT count(*) FROM talent.change_log WHERE before ? 'transfer' OR after ? 'transfer'`).Scan(&n))
	if n != 0 {
		t.Errorf("%d snapshots hold the view of a transfer", n)
	}
}

func TestSameCurrencyAligned(t *testing.T) {
	b := ledgertest.New(t)
	in := ledgertest.Chf(b.Private, b.Joint, "100.00")
	b.Transfer(b.Alice, in)
	_, err := b.Entries.UpdateTransfer(ctx, b.Alice, in.ID, [2]int{1, 1}, entries.TransferPatch{Sent: ledgertest.Money2("CHF", "150.00")})
	ledgertest.Code(t, err, "transfer_amounts")
	day := terms.Date("2026-02-03")
	tr, err := b.Entries.UpdateTransfer(ctx, b.Alice, in.ID, [2]int{1, 1}, entries.TransferPatch{Sent: ledgertest.Money2("CHF", "150.00"),
		Received: ledgertest.Money2("CHF", "148.00"), Fee: entries.Set(ledgertest.Money2("CHF", "2.00")), FeeCategory: entries.Set(&b.Fees), Date: &day})
	b.Must(err)
	out, arrival := tr.Operations[0], tr.Operations[1]
	if b.Shape(out) != "transfer -148.00, category -2.00 fees" || b.Shape(arrival) != "transfer 148.00" ||
		*out.OperatedOn != day || *arrival.OperatedOn != day || out.Version != 2 || arrival.Version != 2 ||
		b.Balance(b.Alice, b.Joint) != "648.00" || b.Balance(b.Alice, b.Private) != "850.00" {
		t.Fatalf("after = %q, %q", b.Shape(out), b.Shape(arrival))
	}
	_, err = b.Entries.UpdateTransfer(ctx, b.Alice, in.ID, [2]int{2, 1}, entries.TransferPatch{})
	ledgertest.Code(t, err, "version_conflict")
	// One action, undone as a whole.
	if got := b.MustUndo(b.Alice); len(got.Operations) != 2 || b.Balance(b.Alice, b.Joint) != "600.00" {
		t.Fatalf("undo = %+v", got)
	}
	// Refused as a whole when one side is cleared.
	b.Move(b.Alice, b.Get(b.Alice, in.InID), "clear")
	_, err = b.Entries.UpdateTransfer(ctx, b.Alice, in.ID, [2]int{3, 4}, entries.TransferPatch{Sent: ledgertest.Money2("CHF", "1.00"), Received: ledgertest.Money2("CHF", "1.00")})
	ledgertest.Code(t, err, "transfer_side_locked")
	// Who does not edit both, whether the other side exists or not.
	_, err = b.Entries.UpdateTransfer(ctx, b.Bruno, in.ID, [2]int{1, 1}, entries.TransferPatch{})
	ledgertest.Code(t, err, "transfer_other_side")
	_, err = b.Entries.UpdateTransfer(ctx, b.Chloe, in.ID, [2]int{1, 1}, entries.TransferPatch{})
	ledgertest.Code(t, err, "forbidden")
	_, err = b.Entries.UpdateTransfer(ctx, b.Bruno, uuid.NewV7(), [2]int{1, 1}, entries.TransferPatch{})
	ledgertest.Code(t, err, "not_found")
}

func TestNoEditOnOtherSide(t *testing.T) {
	b := ledgertest.New(t)
	in := ledgertest.Chf(b.Private, b.Joint, "500.00")
	b.Transfer(b.Alice, in)
	_, err := b.Entries.UpdateOperation(ctx, b.Bruno, in.InID, 1, entries.OperationPatch{Amount: ledgertest.Money2("CHF", "400.00")})
	ledgertest.Code(t, err, "transfer_other_side")
	_, err = b.Entries.UpdateOperation(ctx, b.Bruno, in.InID, 1,
		entries.OperationPatch{Splits: []entries.SplitInput{{Amount: ledgertest.Amount("CHF", "500.00")}}})
	ledgertest.Code(t, err, "transfer_other_side")
	// The side cannot move to another account either.
	b.Exec(b.Alice, `INSERT INTO account_access (space_id, account_id, user_id, level) VALUES ($1, $2, $3, 3)
		ON CONFLICT (space_id, account_id, user_id) DO UPDATE SET level = 3`, b.Alice.Space, b.Savings, b.Bruno.User)
	_, err = b.Entries.UpdateOperation(ctx, b.Bruno, in.InID, 1, entries.OperationPatch{Account: &b.Savings})
	ledgertest.Code(t, err, "transfer_other_side")
	// Alice, who edits both, uses the route of transfers for the amount.
	_, err = b.Entries.UpdateOperation(ctx, b.Alice, in.InID, 1, entries.OperationPatch{Amount: ledgertest.Money2("CHF", "400.00")})
	ledgertest.Code(t, err, "transfer_other_side")
}

func TestFeeOnArrival(t *testing.T) {
	b := ledgertest.New(t)
	in := ledgertest.Chf(b.Private, b.Joint, "500.00")
	b.Transfer(b.Alice, in)
	before := ledgertest.Facts(t, b.Get(b.Alice, in.OutID))
	payee := "Bank"
	op := b.Patch(b.Bruno, in.InID, 1, entries.OperationPatch{Amount: ledgertest.Money2("CHF", "495.00"), Payee: &payee,
		Splits: []entries.SplitInput{{Kind: "transfer", Amount: ledgertest.Amount("CHF", "500.00")},
			{Category: &b.Fees, Amount: ledgertest.Amount("CHF", "-5.00")}}})
	if b.Shape(op) != "transfer 500.00, category -5.00 fees" || op.Transfer.State != "complete" ||
		b.Balance(b.Alice, b.Joint) != "995.00" || ledgertest.Facts(t, b.Get(b.Alice, in.OutID)) != before {
		t.Fatalf("op = %+v", op)
	}
	// And again, on the fee alone.
	b.Patch(b.Bruno, in.InID, 2, entries.OperationPatch{Splits: []entries.SplitInput{{Kind: "transfer", Amount: ledgertest.Amount("CHF", "500.00")},
		{Amount: ledgertest.Amount("CHF", "-5.00")}}})
	// The route of transfers keeps the lines of the arrival.
	tr, err := b.Entries.UpdateTransfer(ctx, b.Alice, in.ID, [2]int{1, 3}, entries.TransferPatch{Sent: ledgertest.Money2("CHF", "600.00"),
		Received: ledgertest.Money2("CHF", "600.00")})
	b.Must(err)
	if b.Shape(tr.Operations[1]) != "transfer 600.00, category -5.00" || tr.Operations[1].Amount.String() != "595.00" {
		t.Fatalf("after = %q", b.Shape(tr.Operations[1]))
	}
}

func TestUnlinkKeepsAmounts(t *testing.T) {
	b := ledgertest.New(t)
	in := ledgertest.Chf(b.Private, b.Joint, "100.00")
	b.Transfer(b.Alice, in)
	hidden := b.Get(b.Alice, in.OutID)
	op, err := b.Entries.UnlinkTransfer(ctx, b.Bruno, in.InID, 1)
	b.Must(err)
	if op.Version != 2 || op.Transfer.ID == in.ID || op.Transfer.State != "awaiting" || op.Transfer.Counterpart != "awaited" ||
		b.Shape(op) != "transfer 100.00" {
		t.Fatalf("op = %+v %+v", op, op.Transfer)
	}
	other := b.Get(b.Alice, in.OutID)
	if other.Version != 1 || other.Transfer.ID != in.ID || other.Transfer.State != "awaiting" ||
		other.Splits[0].ID != hidden.Splits[0].ID || b.Balance(b.Alice, b.Private) != "900.00" || b.Balance(b.Alice, b.Joint) != "600.00" {
		t.Fatalf("other = %+v", other)
	}
	var n int
	b.Must(b.DB.Super.QueryRow(ctx, "SELECT count(*) FROM talent.change_log WHERE object_id = $1", in.OutID).Scan(&n))
	if n != 1 {
		t.Errorf("%d rows of history on the hidden side, want its creation alone", n)
	}
	// Bruno takes it back.
	b.MustUndo(b.Bruno)
	if r := ref(b, b.Alice, in.OutID); r.State != "complete" {
		t.Fatalf("after undo = %+v", r)
	}
	// An operation in no transfer.
	plain := b.Create(b.Alice, b.Spend(b.Joint, "-1.00"))
	_, err = b.Entries.UnlinkTransfer(ctx, b.Alice, plain.ID, 1)
	ledgertest.Code(t, err, "invalid_state")
}

func TestAwaitingBackToOrdinary(t *testing.T) {
	b := ledgertest.New(t)
	in := ledgertest.Chf(b.Private, b.Joint, "100.00")
	b.Transfer(b.Alice, in)
	_, err := b.Entries.UnlinkTransfer(ctx, b.Bruno, in.InID, 1)
	b.Must(err)
	op := b.Patch(b.Bruno, in.InID, 2, entries.OperationPatch{Splits: []entries.SplitInput{{Category: &b.Food, Amount: ledgertest.Amount("CHF", "100.00")}}})
	if op.Transfer != nil || b.Shape(op) != "category 100.00 food" {
		t.Fatalf("op = %+v", op)
	}
	b.MustUndo(b.Bruno)
	if got := b.Get(b.Bruno, in.InID); b.Shape(got) != "transfer 100.00" {
		t.Fatalf("after undo = %+v", got)
	}
}

func TestDeleteWithHiddenSide(t *testing.T) {
	b := ledgertest.New(t)
	in := ledgertest.Chf(b.Private, b.Joint, "100.00")
	b.Transfer(b.Alice, in)
	before := ledgertest.Facts(t, b.Get(b.Alice, in.OutID))
	ids, err := b.Entries.Deletion(ctx, b.Bruno, in.InID)
	b.Must(err)
	deleted, err := b.Entries.DeleteOperation(ctx, b.Bruno, in.InID, 1)
	b.Must(err)
	if !slices.Equal(ids, []uuid.UUID{in.InID}) || !slices.Equal(deleted, ids) {
		t.Fatalf("ids = %v, deleted = %v", ids, deleted)
	}
	other := b.Get(b.Alice, in.OutID)
	if other.Transfer.State != "awaiting" || other.Transfer.Counterpart != "awaited" || other.Version != 1 ||
		b.Balance(b.Alice, b.Joint) != "500.00" || b.Balance(b.Alice, b.Private) != "900.00" {
		t.Fatalf("other = %+v", other)
	}
	// His own action, taken back: the two sides are one transfer again.
	b.MustUndo(b.Bruno)
	if r := ref(b, b.Bruno, in.InID); r.State != "complete" || r.Counterpart != "not_shared" {
		t.Fatalf("after undo = %+v", r)
	}
	if ledgertest.Facts(t, b.Get(b.Alice, in.OutID)) != before {
		t.Fatal("the hidden side changed")
	}
}

// One side is cancelled and restored alone, hidden other side or not.
func TestCancelOneSide(t *testing.T) {
	b := ledgertest.New(t)
	in := ledgertest.Chf(b.Private, b.Joint, "100.00")
	b.Transfer(b.Alice, in)
	op := b.Move(b.Bruno, b.Get(b.Bruno, in.InID), "cancel")
	if op.Transfer.State != "awaiting" || ref(b, b.Alice, in.OutID).State != "awaiting" {
		t.Fatalf("op = %+v", op.Transfer)
	}
	// The amount of a cancelled side stays: it could come back into the transfer.
	_, err := b.Entries.UpdateOperation(ctx, b.Bruno, op.ID, op.Version, entries.OperationPatch{Amount: ledgertest.Money2("CHF", "1.00")})
	ledgertest.Code(t, err, "transfer_other_side")
	op = b.Move(b.Bruno, op, "restore")
	if op.Transfer.State != "complete" {
		t.Fatalf("restored = %+v", op.Transfer)
	}
	op = b.Move(b.Bruno, op, "cancel")
	b.MustUndo(b.Bruno)
	if r := ref(b, b.Bruno, in.InID); r.State != "complete" {
		t.Fatalf("after undo = %+v", r)
	}
	// Meanwhile Alice changes her side: Bruno can no longer come back, and is told nothing more.
	op = b.Move(b.Bruno, b.Get(b.Bruno, in.InID), "cancel")
	b.Patch(b.Alice, in.OutID, 1, entries.OperationPatch{Splits: []entries.SplitInput{
		{Kind: "transfer", Amount: ledgertest.Amount("CHF", "-90.00")}, {Amount: ledgertest.Amount("CHF", "-10.00")}}})
	_, err = b.Entries.Transition(ctx, b.Bruno, op.ID, op.Version, "restore")
	ledgertest.Code(t, err, "transfer_other_side")
}

func TestConfirmBothSides(t *testing.T) {
	b := ledgertest.New(t)
	planned := func() entries.TransferInput {
		in := ledgertest.Chf(b.Private, b.Joint, "1.00")
		in.Date = "2150-01-01"
		b.Transfer(b.Alice, in)
		for _, id := range []uuid.UUID{in.OutID, in.InID} {
			b.Patch(b.Alice, id, 1, entries.OperationPatch{OperatedOn: entries.Set(ledgertest.Date("2026-02-01"))})
		}
		return in
	}
	in := planned()
	b.Move(b.Alice, b.Get(b.Alice, in.InID), "confirm")
	if b.Get(b.Alice, in.OutID).State != "posted" || b.Get(b.Alice, in.InID).State != "posted" {
		t.Fatal("not both")
	}
	if got := b.MustUndo(b.Alice); len(got.Operations) != 2 {
		t.Fatalf("undo = %+v", got)
	}
	in = planned()
	b.Move(b.Bruno, b.Get(b.Bruno, in.InID), "confirm")
	if b.Get(b.Alice, in.OutID).State != "planned" || b.Get(b.Alice, in.InID).State != "posted" {
		t.Fatal("Bruno confirmed what he does not see")
	}
}

func TestDeleteBothSides(t *testing.T) {
	b := ledgertest.New(t)
	in := ledgertest.Chf(b.Private, b.Joint, "100.00")
	b.Transfer(b.Alice, in)
	ids, err := b.Entries.Deletion(ctx, b.Alice, in.InID)
	b.Must(err)
	deleted, err := b.Entries.DeleteOperation(ctx, b.Alice, in.InID, 1)
	b.Must(err)
	if !slices.Equal(deleted, []uuid.UUID{in.InID, in.OutID}) || !slices.Equal(ids, deleted) ||
		b.Balance(b.Alice, b.Private) != "1000.00" || b.Balance(b.Alice, b.Joint) != "500.00" {
		t.Fatalf("deleted = %v", deleted)
	}
	if got := b.MustUndo(b.Alice); len(got.Operations) != 2 || ref(b, b.Alice, in.OutID).State != "complete" {
		t.Fatalf("undo = %+v", got)
	}
	// A cleared other side stays.
	b.Move(b.Alice, b.Get(b.Alice, in.OutID), "clear")
	deleted, err = b.Entries.DeleteOperation(ctx, b.Alice, in.InID, b.Get(b.Alice, in.InID).Version)
	b.Must(err)
	if !slices.Equal(deleted, []uuid.UUID{in.InID}) {
		t.Fatalf("deleted = %v", deleted)
	}
}

// An id of a transfer is never used again, seen or not.
func TestTransferIDTaken(t *testing.T) {
	b := ledgertest.New(t)
	in := ledgertest.Chf(b.Private, b.Joint, "1.00")
	b.Transfer(b.Alice, in)
	_, err := b.Entries.DeleteOperation(ctx, b.Bruno, in.InID, 1)
	b.Must(err)
	other := ledgertest.Chf(b.Private, b.Joint, "1.00")
	other.ID = in.ID
	_, err = b.Entries.CreateTransfer(ctx, b.Alice, other)
	ledgertest.Code(t, err, "id_reused")
	_, err = b.Entries.DeleteOperation(ctx, b.Alice, in.OutID, 1)
	b.Must(err)
	_, err = b.Entries.CreateTransfer(ctx, b.Alice, other)
	ledgertest.Code(t, err, "id_reused")
}

// A side that the bank holds a part of stays, and the link is broken.
func TestDeleteWithPartlyLinkedSide(t *testing.T) {
	b := ledgertest.New(t)
	lines := imported(b, "30.01.2026;Wire;-100.00;CHF")
	move := ledgertest.Chf(b.Joint, b.Savings, "300.00")
	move.Date = "2026-01-30"
	b.Transfer(b.Alice, move)
	match(b, lines[0].ID, on(b.Get(b.Alice, move.OutID), "-100.00"))
	out, in := b.Get(b.Alice, move.OutID), b.Get(b.Alice, move.InID)
	ids, err := b.Entries.Deletion(ctx, b.Alice, in.ID)
	b.Must(err)
	deleted, err := b.Entries.DeleteOperation(ctx, b.Alice, in.ID, in.Version)
	b.Must(err)
	if !slices.Equal(ids, []uuid.UUID{in.ID}) || !slices.Equal(deleted, ids) {
		t.Fatalf("ids = %v, deleted = %v", ids, deleted)
	}
	if got := b.Get(b.Alice, out.ID); got.Transfer.State != "awaiting" || got.Version != out.Version ||
		got.Bank == nil || got.Bank.Left.String() != "-200.00" {
		t.Fatalf("other = %+v", got)
	}
	b.MustUndo(b.Alice)
	if ref(b, b.Alice, in.ID).State != "complete" || ledgertest.Facts(t, b.Get(b.Alice, in.ID)) != ledgertest.Facts(t, in) ||
		ledgertest.Facts(t, b.Get(b.Alice, out.ID)) != ledgertest.Facts(t, out) {
		t.Fatal("not back as it was")
	}
}

// The same when the partly linked side is out of sight: the answer is that of any hidden side.
func TestDeleteWithHiddenPartlyLinkedSide(t *testing.T) {
	b := ledgertest.New(t)
	lines := imported(b, "30.01.2026;Wire;-100.00;CHF")
	move := ledgertest.Chf(b.Joint, b.Savings, "300.00")
	move.Date = "2026-01-30"
	b.Transfer(b.Alice, move)
	match(b, lines[0].ID, on(b.Get(b.Alice, move.OutID), "-100.00"))
	b.Must(b.Accounts.SetAccess(ctx, b.Alice, b.Savings, b.Bruno.User, 3))
	b.Must(b.Accounts.SetAccess(ctx, b.Alice, b.Joint, b.Bruno.User, 0))
	ids, err := b.Entries.Deletion(ctx, b.Bruno, move.InID)
	b.Must(err)
	deleted, err := b.Entries.DeleteOperation(ctx, b.Bruno, move.InID, b.Get(b.Bruno, move.InID).Version)
	b.Must(err)
	if !slices.Equal(ids, []uuid.UUID{move.InID}) || !slices.Equal(deleted, ids) {
		t.Fatalf("ids = %v, deleted = %v", ids, deleted)
	}
}

// The note and nothing else is free on a side that is checked or locked (transitions.md).
func TestNoteOfTransferWithCheckedSide(t *testing.T) {
	for _, locked := range []bool{false, true} {
		b := ledgertest.New(t)
		move := ledgertest.Chf(b.Private, b.Joint, "30.00")
		b.Transfer(b.Alice, move)
		out := b.Move(b.Alice, b.Get(b.Alice, move.OutID), "clear")
		if locked {
			b.DB.Lock(t, out.ID)
		}
		note := "x"
		got, err := b.Entries.UpdateTransfer(ctx, b.Alice, move.ID, [2]int{out.Version, 1}, entries.TransferPatch{ReceivedNote: &note})
		b.Must(err)
		if got.Operations[1].Note != "x" || got.Operations[0].Version != out.Version {
			t.Fatalf("locked %v: %+v", locked, got.Operations)
		}
		got, err = b.Entries.UpdateTransfer(ctx, b.Alice, move.ID, [2]int{out.Version, 2}, entries.TransferPatch{Note: &note})
		b.Must(err)
		if got.Operations[0].Note != "x" {
			t.Fatalf("locked %v: %+v", locked, got.Operations[0])
		}
		day := terms.Date("2026-02-02")
		for _, p := range []entries.TransferPatch{{Sent: ledgertest.Money2("CHF", "31.00")}, {Received: ledgertest.Money2("CHF", "31.00")},
			{Fee: entries.Set(ledgertest.Money2("CHF", "1.00"))}, {Date: &day}} {
			_, err = b.Entries.UpdateTransfer(ctx, b.Alice, move.ID, [2]int{out.Version + 1, 2}, p)
			ledgertest.Code(t, err, "transfer_side_locked")
		}
		// Bruno does not see the checked side: the answer of any side out of his reach.
		_, err = b.Entries.UpdateTransfer(ctx, b.Bruno, move.ID, [2]int{out.Version + 1, 2}, entries.TransferPatch{ReceivedNote: &note})
		ledgertest.Code(t, err, "transfer_other_side")
	}
}

// A side cleared by its bank link takes a note too.
func TestNoteOfTransferWithLinkedSide(t *testing.T) {
	b := ledgertest.New(t)
	lines := imported(b, "30.01.2026;Wire;-30.00;CHF")
	move := ledgertest.Chf(b.Joint, b.Savings, "30.00")
	move.Date = "2026-01-30"
	b.Transfer(b.Alice, move)
	match(b, lines[0].ID, on(b.Get(b.Alice, move.OutID), "-30.00"))
	out, in := b.Get(b.Alice, move.OutID), b.Get(b.Alice, move.InID)
	note := "x"
	_, err := b.Entries.UpdateTransfer(ctx, b.Alice, move.ID, [2]int{out.Version, in.Version}, entries.TransferPatch{Note: &note})
	b.Must(err)
	if got := b.Get(b.Alice, out.ID); got.Note != "x" || got.Status != "cleared" || got.Bank == nil {
		t.Fatalf("got = %+v", got)
	}
}

// What was really paid may differ on a side that waits for its other half, as with any change.
func TestConfirmAwaitingSideWithAmount(t *testing.T) {
	b := ledgertest.New(t)
	move := ledgertest.Chf(b.Joint, b.Savings, "300.00")
	move.Date = "2150-01-01"
	b.Transfer(b.Alice, move)
	out := b.Get(b.Alice, move.OutID)
	out, err := b.Entries.UnlinkTransfer(ctx, b.Alice, out.ID, out.Version)
	b.Must(err)
	day := terms.Date("2026-02-01")
	out = b.Patch(b.Alice, out.ID, out.Version, entries.OperationPatch{OperatedOn: entries.Set(&day)})
	got, err := b.Entries.Confirm(ctx, b.Alice, out.ID, out.Version, ledgertest.Money2("CHF", "-310.00"))
	b.Must(err)
	if got.State != "posted" || b.Shape(got) != "transfer -310.00" || got.Transfer.State != "awaiting" {
		t.Fatalf("got = %+v %q", got, b.Shape(got))
	}
}

// A complete transfer whose other side is out of sight keeps its amount.
func TestConfirmWithAmountAndHiddenSide(t *testing.T) {
	b := ledgertest.New(t)
	move := ledgertest.Chf(b.Private, b.Joint, "300.00")
	move.Date = "2150-01-01"
	b.Transfer(b.Alice, move)
	day := terms.Date("2026-02-01")
	in := b.Patch(b.Bruno, move.InID, 1, entries.OperationPatch{OperatedOn: entries.Set(&day)})
	_, err := b.Entries.Confirm(ctx, b.Bruno, in.ID, in.Version, ledgertest.Money2("CHF", "310.00"))
	ledgertest.Code(t, err, "transfer_other_side")
}
