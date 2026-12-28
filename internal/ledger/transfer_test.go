package ledger_test

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
)

func money2(currency, a string) *money.Money { m := amount(currency, a); return &m }

// chf is a CHF transfer on 2026-02-01, without fee.
func chf(from, to uuid.UUID, a string) ledger.TransferInput {
	return ledger.TransferInput{ID: uuid.NewV7(), OutID: uuid.NewV7(), InID: uuid.NewV7(), From: from, To: to,
		Sent: amount("CHF", a), Received: amount("CHF", a), Date: "2026-02-01"}
}

func (b book) transfer(who store.Who, in ledger.TransferInput) ledger.Transfer {
	b.t.Helper()
	tr, err := b.CreateTransfer(ctx, who, in)
	b.must(err)
	return tr
}

// shape is the lines of an operation as "kind amount [category]".
func (b book) shape(op ledger.Operation) string {
	var out []string
	for _, l := range op.Splits {
		s := l.Kind + " " + l.Amount.String()
		if l.Category != nil {
			s += map[uuid.UUID]string{b.Food: " food", b.Fees: " fees"}[*l.Category]
		}
		out = append(out, s)
	}
	return strings.Join(out, ", ")
}

// ref is how who sees the transfer of an operation.
func (b book) ref(who store.Who, id uuid.UUID) ledger.TransferRef {
	b.t.Helper()
	op := b.get(who, id)
	if op.Transfer == nil {
		b.t.Fatalf("%s is in no transfer: %+v", id, op)
	}
	return *op.Transfer
}

// Test 4: 1000.00 EUR of which 5.00 of fees, 1080.00 USD received.
func TestReferenceExchange(t *testing.T) {
	b := newBook(t)
	in := ledger.TransferInput{ID: uuid.NewV7(), OutID: uuid.NewV7(), InID: uuid.NewV7(), From: b.Euros, To: b.Dollars,
		Sent: amount("EUR", "1000.00"), Received: amount("USD", "1080.00"), Fee: money2("EUR", "5.00"),
		FeeCategory: &b.Fees, Date: "2026-02-01"}
	tr := b.transfer(b.Alice, in)
	if tr.ID != in.ID || tr.State != "complete" || tr.Rate != "1.08542713568" || len(tr.Operations) != 2 {
		t.Fatalf("transfer = %+v", tr)
	}
	out, arrival := b.get(b.Alice, in.OutID), b.get(b.Alice, in.InID)
	if out.Amount.String() != "-1000.00" || b.shape(out) != "transfer -995.00, category -5.00 fees" ||
		b.shape(arrival) != "transfer 1080.00" {
		t.Fatalf("sides = %q, %q", b.shape(out), b.shape(arrival))
	}
	r := *arrival.Transfer
	if r.Counterpart != b.Euros.String() || r.Rate != "1.08542713568" || r.CounterpartAmount.String() != "-995.00" {
		t.Fatalf("ref = %+v", r)
	}
	if b.balance(b.Alice, b.Euros) != "2000.00" || b.balance(b.Alice, b.Dollars) != "1080.00" {
		t.Fatal("balances")
	}
	// The transfer counts neither as spent nor received, its fee does.
	sum, err := b.Summary(ctx, b.Alice, "", "")
	b.must(err)
	if len(sum.Currencies) != 1 || sum.Currencies[0].Spent.String() != "5.00" || sum.Currencies[0].Received.String() != "0.00" {
		t.Fatalf("summary = %+v", sum)
	}
	again := b.transfer(b.Alice, in)
	if !again.Replayed() || again.Rate != tr.Rate || b.balance(b.Alice, b.Euros) != "2000.00" {
		t.Fatalf("again = %+v", again)
	}
	in.Note = "other"
	_, err = b.CreateTransfer(ctx, b.Alice, in)
	code(t, err, "id_reused")
}

func TestTransferInput(t *testing.T) {
	b := newBook(t)
	for name, c := range map[string]struct {
		change func(*ledger.TransferInput)
		want   string
	}{
		"same account":       {func(in *ledger.TransferInput) { in.To = in.From }, "transfer_accounts"},
		"same ids":           {func(in *ledger.TransferInput) { in.InID = in.OutID }, "invalid_request"},
		"negative":           {func(in *ledger.TransferInput) { in.Sent = amount("CHF", "-1") }, "invalid_request"},
		"fee above":          {func(in *ledger.TransferInput) { in.Fee = money2("CHF", "10") }, "invalid_request"},
		"category alone":     {func(in *ledger.TransferInput) { in.FeeCategory = &b.Fees }, "invalid_request"},
		"received not sent":  {func(in *ledger.TransferInput) { in.Received = amount("CHF", "9") }, "transfer_amounts"},
		"currency":           {func(in *ledger.TransferInput) { in.Received = amount("EUR", "10") }, "currency_mismatch"},
		"hidden to nobody":   {func(in *ledger.TransferInput) { in.To = uuid.NewV7() }, "not_found"},
		"no date":            {func(in *ledger.TransferInput) { in.Date = "" }, "invalid_request"},
		"two currencies ok?": {func(in *ledger.TransferInput) { in.Received = money.Money{} }, "invalid_request"},
	} {
		t.Run(name, func(t *testing.T) {
			in := chf(b.Private, b.Joint, "10.00")
			c.change(&in)
			_, err := b.CreateTransfer(ctx, b.Alice, in)
			code(t, err, c.want)
		})
	}
	_, err := b.CreateTransfer(ctx, b.Bruno, chf(b.Joint, b.Private, "1.00"))
	code(t, err, "not_found")
	_, err = b.CreateTransfer(ctx, b.Bruno, chf(b.Joint, b.Savings, "1.00"))
	code(t, err, "forbidden")
	in := chf(b.Private, b.Joint, "1.00")
	in.Date = "2150-01-01"
	tr := b.transfer(b.Alice, in)
	if tr.Operations[0].State != "planned" || tr.Operations[1].State != "planned" || b.balance(b.Alice, b.Joint) != "500.00" {
		t.Fatalf("planned = %+v", tr)
	}
}

// Test 16: Alice moves money from her private account; Bruno sees the arrival only.
func TestPrivateToShared(t *testing.T) {
	b := newBook(t)
	in := ledger.TransferInput{ID: uuid.NewV7(), OutID: uuid.NewV7(), InID: uuid.NewV7(), From: b.Euros, To: b.Joint,
		Sent: amount("EUR", "61.77"), Received: amount("CHF", "58.19"), Fee: money2("EUR", "1.33"), Date: "2026-02-01"}
	b.transfer(b.Alice, in)
	note, payee := "secret-note", "secret-payee"
	b.patch(b.Alice, in.OutID, 1, ledger.OperationPatch{Note: &note, Payee: &payee})

	r := b.ref(b.Bruno, in.InID)
	if r.Counterpart != "not_shared" || r.State != "complete" || r.Rate != "" || r.CounterpartAmount != nil || r.ID != in.ID {
		t.Fatalf("ref = %+v", r)
	}
	page, err := b.ListOperations(ctx, b.Bruno, ledger.ListFilter{})
	b.must(err)
	history, err := b.History(ctx, b.Bruno, in.InID)
	b.must(err)
	if h := history[0].After.Transfer; h == nil || h.Counterpart != "not_shared" {
		t.Fatalf("history = %+v", history[0].After)
	}
	raw, err := json.Marshal([]any{b.get(b.Bruno, in.InID), page, history, b.accounts(b.Bruno), b.next(b.Bruno)})
	b.must(err)
	// As amounts are written, after a quote or a sign: the seconds of a time may read 11.33.
	for _, hidden := range []string{b.Euros.String(), in.OutID.String(), "Euros", "EUR", "61.77", "60.44", `"1.33`, "-1.33", `"0.9627`, "secret"} {
		if strings.Contains(string(raw), hidden) {
			t.Errorf("Bruno reads %q: %s", hidden, raw)
		}
	}
	// The snapshots keep the id of the transfer and nothing that depends on the reader.
	var n int
	b.must(b.db.Super.QueryRow(ctx, `SELECT count(*) FROM talent.change_log WHERE before ? 'transfer' OR after ? 'transfer'`).Scan(&n))
	if n != 0 {
		t.Errorf("%d snapshots hold the view of a transfer", n)
	}
}

func TestSameCurrencyAligned(t *testing.T) {
	b := newBook(t)
	in := chf(b.Private, b.Joint, "100.00")
	b.transfer(b.Alice, in)
	_, err := b.UpdateTransfer(ctx, b.Alice, in.ID, [2]int{1, 1}, ledger.TransferPatch{Sent: money2("CHF", "150.00")})
	code(t, err, "transfer_amounts")
	day := ledger.Date("2026-02-03")
	tr, err := b.UpdateTransfer(ctx, b.Alice, in.ID, [2]int{1, 1}, ledger.TransferPatch{Sent: money2("CHF", "150.00"),
		Received: money2("CHF", "148.00"), Fee: ledger.Set(money2("CHF", "2.00")), FeeCategory: ledger.Set(&b.Fees), Date: &day})
	b.must(err)
	out, arrival := tr.Operations[0], tr.Operations[1]
	if b.shape(out) != "transfer -148.00, category -2.00 fees" || b.shape(arrival) != "transfer 148.00" ||
		*out.OperatedOn != day || *arrival.OperatedOn != day || out.Version != 2 || arrival.Version != 2 ||
		b.balance(b.Alice, b.Joint) != "648.00" || b.balance(b.Alice, b.Private) != "850.00" {
		t.Fatalf("after = %q, %q", b.shape(out), b.shape(arrival))
	}
	_, err = b.UpdateTransfer(ctx, b.Alice, in.ID, [2]int{2, 1}, ledger.TransferPatch{})
	code(t, err, "version_conflict")
	// One action, undone as a whole.
	if got := b.undo(b.Alice); len(got.Operations) != 2 || b.balance(b.Alice, b.Joint) != "600.00" {
		t.Fatalf("undo = %+v", got)
	}
	// Refused as a whole when one side is cleared.
	b.move(b.Alice, b.get(b.Alice, in.InID), "clear")
	_, err = b.UpdateTransfer(ctx, b.Alice, in.ID, [2]int{3, 4}, ledger.TransferPatch{Sent: money2("CHF", "1.00"), Received: money2("CHF", "1.00")})
	code(t, err, "transfer_side_locked")
	// Who does not edit both, whether the other side exists or not.
	_, err = b.UpdateTransfer(ctx, b.Bruno, in.ID, [2]int{1, 1}, ledger.TransferPatch{})
	code(t, err, "transfer_other_side")
	_, err = b.UpdateTransfer(ctx, b.Chloe, in.ID, [2]int{1, 1}, ledger.TransferPatch{})
	code(t, err, "forbidden")
	_, err = b.UpdateTransfer(ctx, b.Bruno, uuid.NewV7(), [2]int{1, 1}, ledger.TransferPatch{})
	code(t, err, "not_found")
}

func TestNoEditOnOtherSide(t *testing.T) {
	b := newBook(t)
	in := chf(b.Private, b.Joint, "500.00")
	b.transfer(b.Alice, in)
	_, err := b.UpdateOperation(ctx, b.Bruno, in.InID, 1, ledger.OperationPatch{Amount: money2("CHF", "400.00")})
	code(t, err, "transfer_other_side")
	_, err = b.UpdateOperation(ctx, b.Bruno, in.InID, 1,
		ledger.OperationPatch{Splits: []ledger.SplitInput{{Amount: amount("CHF", "500.00")}}})
	code(t, err, "transfer_other_side")
	// The side cannot move to another account either.
	b.exec(b.Alice, `INSERT INTO account_access (space_id, account_id, user_id, level) VALUES ($1, $2, $3, 3)
		ON CONFLICT (space_id, account_id, user_id) DO UPDATE SET level = 3`, b.Alice.Space, b.Savings, b.Bruno.User)
	_, err = b.UpdateOperation(ctx, b.Bruno, in.InID, 1, ledger.OperationPatch{Account: &b.Savings})
	code(t, err, "transfer_other_side")
	// Alice, who edits both, uses the route of transfers for the amount.
	_, err = b.UpdateOperation(ctx, b.Alice, in.InID, 1, ledger.OperationPatch{Amount: money2("CHF", "400.00")})
	code(t, err, "transfer_other_side")
}

func TestFeeOnArrival(t *testing.T) {
	b := newBook(t)
	in := chf(b.Private, b.Joint, "500.00")
	b.transfer(b.Alice, in)
	before := facts(t, b.get(b.Alice, in.OutID))
	payee := "Bank"
	op := b.patch(b.Bruno, in.InID, 1, ledger.OperationPatch{Amount: money2("CHF", "495.00"), Payee: &payee,
		Splits: []ledger.SplitInput{{Kind: "transfer", Amount: amount("CHF", "500.00")},
			{Category: &b.Fees, Amount: amount("CHF", "-5.00")}}})
	if b.shape(op) != "transfer 500.00, category -5.00 fees" || op.Transfer.State != "complete" ||
		b.balance(b.Alice, b.Joint) != "995.00" || facts(t, b.get(b.Alice, in.OutID)) != before {
		t.Fatalf("op = %+v", op)
	}
	// And again, on the fee alone.
	b.patch(b.Bruno, in.InID, 2, ledger.OperationPatch{Splits: []ledger.SplitInput{{Kind: "transfer", Amount: amount("CHF", "500.00")},
		{Amount: amount("CHF", "-5.00")}}})
	// The route of transfers keeps the lines of the arrival.
	tr, err := b.UpdateTransfer(ctx, b.Alice, in.ID, [2]int{1, 3}, ledger.TransferPatch{Sent: money2("CHF", "600.00"),
		Received: money2("CHF", "600.00")})
	b.must(err)
	if b.shape(tr.Operations[1]) != "transfer 600.00, category -5.00" || tr.Operations[1].Amount.String() != "595.00" {
		t.Fatalf("after = %q", b.shape(tr.Operations[1]))
	}
}

func TestUnlinkKeepsAmounts(t *testing.T) {
	b := newBook(t)
	in := chf(b.Private, b.Joint, "100.00")
	b.transfer(b.Alice, in)
	hidden := b.get(b.Alice, in.OutID)
	op, err := b.UnlinkTransfer(ctx, b.Bruno, in.InID, 1)
	b.must(err)
	if op.Version != 2 || op.Transfer.ID == in.ID || op.Transfer.State != "awaiting" || op.Transfer.Counterpart != "awaited" ||
		b.shape(op) != "transfer 100.00" {
		t.Fatalf("op = %+v %+v", op, op.Transfer)
	}
	other := b.get(b.Alice, in.OutID)
	if other.Version != 1 || other.Transfer.ID != in.ID || other.Transfer.State != "awaiting" ||
		other.Splits[0].ID != hidden.Splits[0].ID || b.balance(b.Alice, b.Private) != "900.00" || b.balance(b.Alice, b.Joint) != "600.00" {
		t.Fatalf("other = %+v", other)
	}
	var n int
	b.must(b.db.Super.QueryRow(ctx, "SELECT count(*) FROM talent.change_log WHERE object_id = $1", in.OutID).Scan(&n))
	if n != 1 {
		t.Errorf("%d rows of history on the hidden side, want its creation alone", n)
	}
	// Bruno takes it back.
	b.undo(b.Bruno)
	if r := b.ref(b.Alice, in.OutID); r.State != "complete" {
		t.Fatalf("after undo = %+v", r)
	}
	// An operation in no transfer.
	plain := b.create(b.Alice, b.spend(b.Joint, "-1.00"))
	_, err = b.UnlinkTransfer(ctx, b.Alice, plain.ID, 1)
	code(t, err, "invalid_state")
}

func TestAwaitingBackToOrdinary(t *testing.T) {
	b := newBook(t)
	in := chf(b.Private, b.Joint, "100.00")
	b.transfer(b.Alice, in)
	_, err := b.UnlinkTransfer(ctx, b.Bruno, in.InID, 1)
	b.must(err)
	op := b.patch(b.Bruno, in.InID, 2, ledger.OperationPatch{Splits: []ledger.SplitInput{{Category: &b.Food, Amount: amount("CHF", "100.00")}}})
	if op.Transfer != nil || b.shape(op) != "category 100.00 food" {
		t.Fatalf("op = %+v", op)
	}
	b.undo(b.Bruno)
	if got := b.get(b.Bruno, in.InID); b.shape(got) != "transfer 100.00" {
		t.Fatalf("after undo = %+v", got)
	}
}

func TestLinkRules(t *testing.T) {
	b := newBook(t)
	op := func(account uuid.UUID, a string) uuid.UUID { return b.create(b.Alice, b.spend(account, a)).ID }
	out, arrival := op(b.Private, "-10.00"), op(b.Joint, "10.00")
	two := b.spend(b.Joint, "10.00")
	two.Splits = []ledger.SplitInput{{Amount: amount("CHF", "4.00")}, {Amount: amount("CHF", "6.00")}}
	euro := b.create(b.Alice, ledger.OperationInput{ID: uuid.NewV7(), Account: b.Euros, Amount: amount("EUR", "9.00"),
		OperatedOn: date("2026-02-01")}).ID
	for name, c := range map[string]struct {
		a, b uuid.UUID
		want string
	}{
		"signs":    {out, op(b.Joint, "-10.00"), "transfer_signs"},
		"accounts": {out, op(b.Private, "10.00"), "transfer_accounts"},
		"itself":   {out, out, "transfer_accounts"},
		"amounts":  {out, op(b.Joint, "11.00"), "transfer_amounts"},
		"lines":    {out, b.create(b.Alice, two).ID, "transfer_lines"},
		"missing":  {out, uuid.NewV7(), "not_found"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := b.LinkTransfer(ctx, b.Alice, c.a, c.b)
			code(t, err, c.want)
		})
	}
	_, err := b.LinkTransfer(ctx, b.Bruno, out, arrival)
	code(t, err, "not_found")
	saving := op(b.Savings, "-10.00")
	_, err = b.LinkTransfer(ctx, b.Bruno, arrival, saving)
	code(t, err, "not_found") // the balance level shows no operation

	tr, err := b.LinkTransfer(ctx, b.Alice, arrival, out)
	b.must(err)
	if tr.State != "complete" || tr.Rate != "" || b.shape(tr.Operations[0]) != "transfer -10.00" ||
		b.shape(tr.Operations[1]) != "transfer 10.00" {
		t.Fatalf("linked = %+v", tr)
	}
	// Sent twice.
	again, err := b.LinkTransfer(ctx, b.Alice, out, arrival)
	b.must(err)
	if again.ID != tr.ID {
		t.Fatalf("again = %+v", again)
	}
	_, err = b.LinkTransfer(ctx, b.Alice, out, op(b.Joint, "10.00"))
	code(t, err, "transfer_linked")
	// The undo gives the categories back.
	b.undo(b.Alice) // the operation just entered
	b.undo(b.Alice) // the link
	for _, id := range []uuid.UUID{out, arrival} {
		if got := b.get(b.Alice, id); got.Transfer != nil || got.Splits[0].Category == nil || *got.Splits[0].Category != b.Food {
			t.Fatalf("after undo = %+v", got)
		}
	}
	tr, err = b.LinkTransfer(ctx, b.Alice, out, euro)
	b.must(err)
	if tr.Rate != "0.9" {
		t.Fatalf("exchange = %+v", tr)
	}
}

func TestDeleteWithHiddenSide(t *testing.T) {
	b := newBook(t)
	in := chf(b.Private, b.Joint, "100.00")
	b.transfer(b.Alice, in)
	before := facts(t, b.get(b.Alice, in.OutID))
	ids, err := b.Deletion(ctx, b.Bruno, in.InID)
	b.must(err)
	deleted, err := b.DeleteOperation(ctx, b.Bruno, in.InID, 1)
	b.must(err)
	if !slices.Equal(ids, []uuid.UUID{in.InID}) || !slices.Equal(deleted, ids) {
		t.Fatalf("ids = %v, deleted = %v", ids, deleted)
	}
	other := b.get(b.Alice, in.OutID)
	if other.Transfer.State != "awaiting" || other.Transfer.Counterpart != "awaited" || other.Version != 1 ||
		b.balance(b.Alice, b.Joint) != "500.00" || b.balance(b.Alice, b.Private) != "900.00" {
		t.Fatalf("other = %+v", other)
	}
	// His own action, taken back: the two sides are one transfer again.
	b.undo(b.Bruno)
	if r := b.ref(b.Bruno, in.InID); r.State != "complete" || r.Counterpart != "not_shared" {
		t.Fatalf("after undo = %+v", r)
	}
	if facts(t, b.get(b.Alice, in.OutID)) != before {
		t.Fatal("the hidden side changed")
	}
}

// One side is cancelled and restored alone, hidden other side or not.
func TestCancelOneSide(t *testing.T) {
	b := newBook(t)
	in := chf(b.Private, b.Joint, "100.00")
	b.transfer(b.Alice, in)
	op := b.move(b.Bruno, b.get(b.Bruno, in.InID), "cancel")
	if op.Transfer.State != "awaiting" || b.ref(b.Alice, in.OutID).State != "awaiting" {
		t.Fatalf("op = %+v", op.Transfer)
	}
	// The amount of a cancelled side stays: it could come back into the transfer.
	_, err := b.UpdateOperation(ctx, b.Bruno, op.ID, op.Version, ledger.OperationPatch{Amount: money2("CHF", "1.00")})
	code(t, err, "transfer_other_side")
	op = b.move(b.Bruno, op, "restore")
	if op.Transfer.State != "complete" {
		t.Fatalf("restored = %+v", op.Transfer)
	}
	op = b.move(b.Bruno, op, "cancel")
	b.undo(b.Bruno)
	if r := b.ref(b.Bruno, in.InID); r.State != "complete" {
		t.Fatalf("after undo = %+v", r)
	}
	// Meanwhile Alice changes her side: Bruno can no longer come back, and is told nothing more.
	op = b.move(b.Bruno, b.get(b.Bruno, in.InID), "cancel")
	b.patch(b.Alice, in.OutID, 1, ledger.OperationPatch{Splits: []ledger.SplitInput{
		{Kind: "transfer", Amount: amount("CHF", "-90.00")}, {Amount: amount("CHF", "-10.00")}}})
	_, err = b.Transition(ctx, b.Bruno, op.ID, op.Version, "restore")
	code(t, err, "transfer_other_side")
}

func TestConfirmBothSides(t *testing.T) {
	b := newBook(t)
	planned := func() ledger.TransferInput {
		in := chf(b.Private, b.Joint, "1.00")
		in.Date = "2150-01-01"
		b.transfer(b.Alice, in)
		for _, id := range []uuid.UUID{in.OutID, in.InID} {
			b.patch(b.Alice, id, 1, ledger.OperationPatch{OperatedOn: ledger.Set(date("2026-02-01"))})
		}
		return in
	}
	in := planned()
	b.move(b.Alice, b.get(b.Alice, in.InID), "confirm")
	if b.get(b.Alice, in.OutID).State != "posted" || b.get(b.Alice, in.InID).State != "posted" {
		t.Fatal("not both")
	}
	if got := b.undo(b.Alice); len(got.Operations) != 2 {
		t.Fatalf("undo = %+v", got)
	}
	in = planned()
	b.move(b.Bruno, b.get(b.Bruno, in.InID), "confirm")
	if b.get(b.Alice, in.OutID).State != "planned" || b.get(b.Alice, in.InID).State != "posted" {
		t.Fatal("Bruno confirmed what he does not see")
	}
}

func TestDeleteBothSides(t *testing.T) {
	b := newBook(t)
	in := chf(b.Private, b.Joint, "100.00")
	b.transfer(b.Alice, in)
	ids, err := b.Deletion(ctx, b.Alice, in.InID)
	b.must(err)
	deleted, err := b.DeleteOperation(ctx, b.Alice, in.InID, 1)
	b.must(err)
	if !slices.Equal(deleted, []uuid.UUID{in.InID, in.OutID}) || !slices.Equal(ids, deleted) ||
		b.balance(b.Alice, b.Private) != "1000.00" || b.balance(b.Alice, b.Joint) != "500.00" {
		t.Fatalf("deleted = %v", deleted)
	}
	if got := b.undo(b.Alice); len(got.Operations) != 2 || b.ref(b.Alice, in.OutID).State != "complete" {
		t.Fatalf("undo = %+v", got)
	}
	// A cleared other side stays.
	b.move(b.Alice, b.get(b.Alice, in.OutID), "clear")
	deleted, err = b.DeleteOperation(ctx, b.Alice, in.InID, b.get(b.Alice, in.InID).Version)
	b.must(err)
	if !slices.Equal(deleted, []uuid.UUID{in.InID}) {
		t.Fatalf("deleted = %v", deleted)
	}
}

// An id of a transfer is never used again, seen or not.
func TestTransferIDTaken(t *testing.T) {
	b := newBook(t)
	in := chf(b.Private, b.Joint, "1.00")
	b.transfer(b.Alice, in)
	_, err := b.DeleteOperation(ctx, b.Bruno, in.InID, 1)
	b.must(err)
	other := chf(b.Private, b.Joint, "1.00")
	other.ID = in.ID
	_, err = b.CreateTransfer(ctx, b.Alice, other)
	code(t, err, "id_reused")
	_, err = b.DeleteOperation(ctx, b.Alice, in.OutID, 1)
	b.must(err)
	_, err = b.CreateTransfer(ctx, b.Alice, other)
	code(t, err, "id_reused")
}

// A side that the bank holds a part of stays, and the link is broken.
func TestDeleteWithPartlyLinkedSide(t *testing.T) {
	b := newBook(t)
	lines := b.imported("30.01.2026;Wire;-100.00;CHF")
	move := chf(b.Joint, b.Savings, "300.00")
	move.Date = "2026-01-30"
	b.transfer(b.Alice, move)
	b.match(lines[0].ID, on(b.get(b.Alice, move.OutID), "-100.00"))
	out, in := b.get(b.Alice, move.OutID), b.get(b.Alice, move.InID)
	ids, err := b.Deletion(ctx, b.Alice, in.ID)
	b.must(err)
	deleted, err := b.DeleteOperation(ctx, b.Alice, in.ID, in.Version)
	b.must(err)
	if !slices.Equal(ids, []uuid.UUID{in.ID}) || !slices.Equal(deleted, ids) {
		t.Fatalf("ids = %v, deleted = %v", ids, deleted)
	}
	if got := b.get(b.Alice, out.ID); got.Transfer.State != "awaiting" || got.Version != out.Version ||
		got.Bank == nil || got.Bank.Left.String() != "-200.00" {
		t.Fatalf("other = %+v", got)
	}
	b.undo(b.Alice)
	if b.ref(b.Alice, in.ID).State != "complete" || facts(t, b.get(b.Alice, in.ID)) != facts(t, in) ||
		facts(t, b.get(b.Alice, out.ID)) != facts(t, out) {
		t.Fatal("not back as it was")
	}
}

// The same when the partly linked side is out of sight: the answer is that of any hidden side.
func TestDeleteWithHiddenPartlyLinkedSide(t *testing.T) {
	b := newBook(t)
	lines := b.imported("30.01.2026;Wire;-100.00;CHF")
	move := chf(b.Joint, b.Savings, "300.00")
	move.Date = "2026-01-30"
	b.transfer(b.Alice, move)
	b.match(lines[0].ID, on(b.get(b.Alice, move.OutID), "-100.00"))
	b.must(b.SetAccess(ctx, b.Alice, b.Savings, b.Bruno.User, 3))
	b.must(b.SetAccess(ctx, b.Alice, b.Joint, b.Bruno.User, 0))
	ids, err := b.Deletion(ctx, b.Bruno, move.InID)
	b.must(err)
	deleted, err := b.DeleteOperation(ctx, b.Bruno, move.InID, b.get(b.Bruno, move.InID).Version)
	b.must(err)
	if !slices.Equal(ids, []uuid.UUID{move.InID}) || !slices.Equal(deleted, ids) {
		t.Fatalf("ids = %v, deleted = %v", ids, deleted)
	}
}

// The note and nothing else is free on a side that is checked or locked (transitions.md).
func TestNoteOfTransferWithCheckedSide(t *testing.T) {
	for _, locked := range []bool{false, true} {
		b := newBook(t)
		move := chf(b.Private, b.Joint, "30.00")
		b.transfer(b.Alice, move)
		out := b.move(b.Alice, b.get(b.Alice, move.OutID), "clear")
		if locked {
			b.db.Lock(t, out.ID)
		}
		note := "x"
		got, err := b.UpdateTransfer(ctx, b.Alice, move.ID, [2]int{out.Version, 1}, ledger.TransferPatch{ReceivedNote: &note})
		b.must(err)
		if got.Operations[1].Note != "x" || got.Operations[0].Version != out.Version {
			t.Fatalf("locked %v: %+v", locked, got.Operations)
		}
		got, err = b.UpdateTransfer(ctx, b.Alice, move.ID, [2]int{out.Version, 2}, ledger.TransferPatch{Note: &note})
		b.must(err)
		if got.Operations[0].Note != "x" {
			t.Fatalf("locked %v: %+v", locked, got.Operations[0])
		}
		day := ledger.Date("2026-02-02")
		for _, p := range []ledger.TransferPatch{{Sent: money2("CHF", "31.00")}, {Received: money2("CHF", "31.00")},
			{Fee: ledger.Set(money2("CHF", "1.00"))}, {Date: &day}} {
			_, err = b.UpdateTransfer(ctx, b.Alice, move.ID, [2]int{out.Version + 1, 2}, p)
			code(t, err, "transfer_side_locked")
		}
		// Bruno does not see the checked side: the answer of any side out of his reach.
		_, err = b.UpdateTransfer(ctx, b.Bruno, move.ID, [2]int{out.Version + 1, 2}, ledger.TransferPatch{ReceivedNote: &note})
		code(t, err, "transfer_other_side")
	}
}

// A side cleared by its bank link takes a note too.
func TestNoteOfTransferWithLinkedSide(t *testing.T) {
	b := newBook(t)
	lines := b.imported("30.01.2026;Wire;-30.00;CHF")
	move := chf(b.Joint, b.Savings, "30.00")
	move.Date = "2026-01-30"
	b.transfer(b.Alice, move)
	b.match(lines[0].ID, on(b.get(b.Alice, move.OutID), "-30.00"))
	out, in := b.get(b.Alice, move.OutID), b.get(b.Alice, move.InID)
	note := "x"
	_, err := b.UpdateTransfer(ctx, b.Alice, move.ID, [2]int{out.Version, in.Version}, ledger.TransferPatch{Note: &note})
	b.must(err)
	if got := b.get(b.Alice, out.ID); got.Note != "x" || got.Status != "cleared" || got.Bank == nil {
		t.Fatalf("got = %+v", got)
	}
}

// What was really paid may differ on a side that waits for its other half, as with any change.
func TestConfirmAwaitingSideWithAmount(t *testing.T) {
	b := newBook(t)
	move := chf(b.Joint, b.Savings, "300.00")
	move.Date = "2150-01-01"
	b.transfer(b.Alice, move)
	out := b.get(b.Alice, move.OutID)
	out, err := b.UnlinkTransfer(ctx, b.Alice, out.ID, out.Version)
	b.must(err)
	day := ledger.Date("2026-02-01")
	out = b.patch(b.Alice, out.ID, out.Version, ledger.OperationPatch{OperatedOn: ledger.Set(&day)})
	got, err := b.Confirm(ctx, b.Alice, out.ID, out.Version, money2("CHF", "-310.00"))
	b.must(err)
	if got.State != "posted" || b.shape(got) != "transfer -310.00" || got.Transfer.State != "awaiting" {
		t.Fatalf("got = %+v %q", got, b.shape(got))
	}
}

// A complete transfer whose other side is out of sight keeps its amount.
func TestConfirmWithAmountAndHiddenSide(t *testing.T) {
	b := newBook(t)
	move := chf(b.Private, b.Joint, "300.00")
	move.Date = "2150-01-01"
	b.transfer(b.Alice, move)
	day := ledger.Date("2026-02-01")
	in := b.patch(b.Bruno, move.InID, 1, ledger.OperationPatch{OperatedOn: ledger.Set(&day)})
	_, err := b.Confirm(ctx, b.Bruno, in.ID, in.Version, money2("CHF", "310.00"))
	code(t, err, "transfer_other_side")
}
