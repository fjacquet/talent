package ledger_test

import (
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/store"
)

// imported puts bank rows of January and February on the joint account and detaches them all: they
// are then the lines to link, oldest first.
func (b book) imported(rows ...string) []ledger.OpenLine {
	b.t.Helper()
	p := b.onto(b.Alice, b.previewCSV(b.Alice, bankCSV(rows...)), b.Joint)
	b.commit(b.Alice, p)
	page, err := b.ListOperations(ctx, b.Alice, ledger.ListFilter{Account: &b.Joint})
	b.must(err)
	for _, o := range page.Operations {
		got := b.get(b.Alice, o.ID)
		if got.Bank == nil {
			continue
		}
		got, err := b.Detach(ctx, b.Alice, got.ID, got.Version)
		b.must(err)
		_, err = b.DeleteOperation(ctx, b.Alice, got.ID, got.Version)
		b.must(err)
	}
	return b.lines(b.Alice)
}

func (b book) lines(who store.Who) []ledger.OpenLine {
	b.t.Helper()
	list, err := b.BankLines(ctx, who, b.Joint)
	b.must(err)
	return list
}

func (b book) match(line uuid.UUID, links ...ledger.LineLink) ledger.MatchResult {
	b.t.Helper()
	r, err := b.Match(ctx, b.Alice, line, links)
	b.must(err)
	return r
}

func on(o ledger.Operation, a string) ledger.LineLink {
	return ledger.LineLink{Operation: o.ID, Version: o.Version, Amount: amount("CHF", a)}
}

func left(list []ledger.OpenLine) string {
	var s []string
	for _, l := range list {
		s = append(s, l.Left.String())
	}
	return strings.Join(s, " ")
}

// The two examples of allocations.md: one line on two operations, two lines on three.
func TestLinesAndOperationsByHand(t *testing.T) {
	b := newBook(t)
	lines := b.imported("05.01.2026;One;-150.00;CHF", "06.01.2026;Two;-90.00;CHF", "07.01.2026;Three;-60.00;CHF")
	if left(lines) != "-150.00 -90.00 -60.00" || b.balance(b.Alice, b.Joint) != "500.00" {
		t.Fatalf("lines = %q", left(lines))
	}
	a := b.enter(b.Joint, "-100.00", "2026-01-04", "")
	c := b.enter(b.Joint, "-50.00", "2026-01-04", "")
	r := b.match(lines[0].ID, on(a, "-100.00"), on(c, "-50.00"))
	if r.Left.String() != "0.00" || r.Operations[0].Status != "cleared" || *r.Operations[0].BookedOn != "2026-01-05" ||
		b.balance(b.Alice, b.Joint) != "350.00" {
		t.Fatalf("one line, two operations = %+v", r)
	}

	x := b.enter(b.Joint, "-50.00", "2026-01-06", "")
	y := b.enter(b.Joint, "-70.00", "2026-01-06", "")
	z := b.enter(b.Joint, "-30.00", "2026-01-06", "")
	r = b.match(lines[1].ID, on(x, "-50.00"), on(y, "-40.00"))
	// Partly linked: not cleared, and it shows what is left.
	part := b.get(b.Alice, y.ID)
	if part.Status != "entered" || part.Bank == nil || part.Bank.Left.String() != "-30.00" {
		t.Fatalf("partial = %+v %+v", part, part.Bank)
	}
	v, err := b.BankLine(ctx, b.Alice, lines[2].ID)
	b.must(err)
	i := slices.IndexFunc(v.Candidates, func(c ledger.Candidate) bool { return c.Operation.ID == y.ID })
	if i < 0 || v.Candidates[i].Left.String() != "-30.00" {
		t.Fatalf("candidates = %+v", v.Candidates)
	}
	// More than a line holds, or than an operation does, is refused.
	_, err = b.Match(ctx, b.Alice, lines[2].ID, []ledger.LineLink{on(part, "-31.00")})
	code(t, err, "allocation_sum")
	_, err = b.Match(ctx, b.Alice, lines[2].ID, []ledger.LineLink{on(z, "-30.00"), on(part, "-30.00"), on(b.enter(b.Joint, "-9.00", "2026-01-06", ""), "-9.00")})
	code(t, err, "allocation_sum")
	b.match(lines[2].ID, on(part, "-30.00"), on(z, "-30.00"))
	if got := b.get(b.Alice, y.ID); got.Status != "cleared" || len(got.Bank.Lines) != 2 || len(b.lines(b.Alice)) != 0 {
		t.Fatalf("two lines = %+v", got.Bank)
	}

	// Each undo takes one link back, exactly.
	b.undo(b.Alice)
	part = b.get(b.Alice, y.ID)
	if left(b.lines(b.Alice)) != "-60.00" || part.Status != "entered" || part.Bank.Left.String() != "-30.00" ||
		b.get(b.Alice, z.ID).Bank != nil {
		t.Fatalf("after undo: %q %+v", left(b.lines(b.Alice)), part)
	}
}

func TestDetachAndUndo(t *testing.T) {
	b := newBook(t)
	lines := b.imported("05.01.2026;Shop;-20.00;CHF")
	op, err := b.OperationFromLine(ctx, b.Alice, lines[0].ID, ledger.FromLineInput{Category: &b.Food, Payee: "Shop"})
	b.must(err)
	if op.Status != "cleared" || b.balance(b.Alice, b.Joint) != "480.00" || len(b.lines(b.Alice)) != 0 {
		t.Fatalf("from line = %+v", op)
	}
	_, err = b.OperationFromLine(ctx, b.Alice, lines[0].ID, ledger.FromLineInput{})
	code(t, err, "line_linked")
	// Undoing the creation removes the operation and frees the line; again after it.
	b.undo(b.Alice)
	if len(b.lines(b.Alice)) != 1 || b.balance(b.Alice, b.Joint) != "500.00" {
		t.Fatal("creation not undone")
	}
	op, err = b.OperationFromLine(ctx, b.Alice, lines[0].ID, ledger.FromLineInput{})
	b.must(err)

	_, err = b.Detach(ctx, b.Chloe, op.ID, op.Version)
	code(t, err, "forbidden")
	got, err := b.Detach(ctx, b.Bruno, op.ID, op.Version)
	b.must(err)
	if got.Status != "entered" || len(b.lines(b.Alice)) != 1 || b.balance(b.Alice, b.Joint) != "480.00" {
		t.Fatalf("detached = %+v", got)
	}
	b.undo(b.Bruno)
	if now := b.get(b.Alice, op.ID); now.Status != "cleared" || now.Bank == nil || len(b.lines(b.Alice)) != 0 {
		t.Fatalf("back = %+v", now)
	}
}

// A different amount is corrected in the same action, and a transfer keeps its other side.
func TestLinkWithAnotherAmount(t *testing.T) {
	b := newBook(t)
	move := chf(b.Savings, b.Joint, "500.00")
	move.Date = "2026-01-04"
	_, err := b.CreateTransfer(ctx, b.Alice, move)
	b.must(err)
	lines := b.imported("05.01.2026;Wire;495.00;CHF")
	in := b.get(b.Alice, move.InID)
	// Changing what the other account sends is refused: the fee is a line of its own.
	_, err = b.Match(ctx, b.Alice, lines[0].ID, []ledger.LineLink{{Operation: in.ID, Version: in.Version, Amount: amount("CHF", "495.00"),
		Correct: &ledger.Correction{Amount: amount("CHF", "495.00")}}})
	code(t, err, "transfer_other_side")
	savings := b.balance(b.Alice, b.Savings)
	link := ledger.LineLink{Operation: in.ID, Version: in.Version, Amount: amount("CHF", "495.00"),
		Correct: &ledger.Correction{Amount: amount("CHF", "495.00"), Splits: []ledger.SplitInput{
			{Kind: "transfer", Amount: amount("CHF", "500.00")}, {Category: &b.Fees, Amount: amount("CHF", "-5.00")}}}}
	r := b.match(lines[0].ID, link)
	if r.Operations[0].Status != "cleared" || b.balance(b.Alice, b.Joint) != "995.00" || b.balance(b.Alice, b.Savings) != savings {
		t.Fatalf("corrected = %+v", r)
	}
	b.undo(b.Alice)
	if b.balance(b.Alice, b.Joint) != "1000.00" || len(b.lines(b.Alice)) != 1 || b.get(b.Alice, in.ID).Bank != nil {
		t.Fatal(b.balance(b.Alice, b.Joint))
	}
}

// An operation on two statements is separated in two, each part with its line; no balance moves.
func TestSplitInTwo(t *testing.T) {
	b := newBook(t)
	lines := b.imported("30.01.2026;Rent;-150.00;CHF", "02.02.2026;Rent;-150.00;CHF")
	in := ledger.OperationInput{ID: uuid.NewV7(), Account: b.Joint, Amount: amount("CHF", "-300.00"), OperatedOn: date("2026-01-30"),
		Splits: []ledger.SplitInput{{Category: &b.Food, Amount: amount("CHF", "-200.00")}, {Category: &b.Fees, Amount: amount("CHF", "-100.00")}}}
	op := b.create(b.Alice, in)
	b.match(lines[0].ID, on(op, "-150.00"))
	op = b.get(b.Alice, op.ID)
	b.match(lines[1].ID, on(op, "-150.00"))
	op = b.get(b.Alice, op.ID)
	_, err := b.SplitOperation(ctx, b.Alice, op.ID, op.Version, []uuid.UUID{lines[0].ID, lines[1].ID})
	code(t, err, "invalid_request")

	parts, err := b.SplitOperation(ctx, b.Alice, op.ID, op.Version, []uuid.UUID{lines[1].ID})
	b.must(err)
	first, second := b.get(b.Alice, parts[0].ID), b.get(b.Alice, parts[1].ID)
	if first.Amount.String() != "-150.00" || second.Amount.String() != "-150.00" || first.Status != "cleared" ||
		second.Status != "cleared" || *first.BookedOn != "2026-01-30" || *second.BookedOn != "2026-02-02" ||
		len(first.Splits) != 1 || first.Splits[0].Amount.String() != "-150.00" || len(second.Splits) != 2 ||
		b.balance(b.Alice, b.Joint) != "200.00" {
		t.Fatalf("parts = %+v %+v", first, second)
	}
	// January can now close.
	v := b.open(b.Joint, january31("350.00"))
	if len(v.Lines) != 1 || v.Lines[0].Partial {
		t.Fatalf("statement = %+v", v)
	}
	b.must(b.DropStatement(ctx, b.Alice, v.ID))
	_, err = b.Detach(ctx, b.Alice, first.ID, first.Version)
	b.must(err)
	b.undo(b.Alice)
	if p := b.next(b.Alice); p.Action != "split" || !p.Possible {
		t.Fatalf("after undoing the detachment, next = %+v", p)
	}
	b.undo(b.Alice)
	back := b.get(b.Alice, op.ID)
	_, err = b.GetOperation(ctx, b.Alice, second.ID)
	if err == nil || back.Amount.String() != "-300.00" || len(back.Splits) != 2 || len(back.Bank.Lines) != 2 ||
		b.balance(b.Alice, b.Joint) != "200.00" {
		t.Fatalf("back = %+v %+v", back, back.Bank)
	}
}

// Locked, closed and out of reach: nothing moves.
func TestLinkRefusals(t *testing.T) {
	b := newBook(t)
	lines := b.imported("05.01.2026;Shop;-20.00;CHF")
	_, err := b.BankLines(ctx, b.David, b.Joint)
	code(t, err, "not_found")
	_, err = b.OperationFromLine(ctx, b.Chloe, lines[0].ID, ledger.FromLineInput{})
	code(t, err, "forbidden")
	other := b.enter(b.Private, "-20.00", "2026-01-05", "")
	_, err = b.Match(ctx, b.Alice, lines[0].ID, []ledger.LineLink{on(other, "-20.00")})
	code(t, err, "not_found")
	op := b.enter(b.Joint, "-20.00", "2026-01-05", "")
	b.match(lines[0].ID, on(op, "-20.00"))
	v := b.open(b.Joint, january31("480.00"))
	_, err = b.CloseStatement(ctx, b.Alice, v.ID)
	b.must(err)
	op = b.get(b.Alice, op.ID)
	_, err = b.Detach(ctx, b.Alice, op.ID, op.Version)
	code(t, err, "operation_locked")
	_, err = b.SplitOperation(ctx, b.Alice, op.ID, op.Version, []uuid.UUID{lines[0].ID})
	code(t, err, "operation_locked")
	p, err := b.NextUndo(ctx, b.Alice)
	b.must(err)
	if p.Possible {
		t.Fatalf("a locked link is undone: %+v", p)
	}
}

// A side that awaits its other half is separated, each part its own transfer.
func TestSplitAnAwaitedTransfer(t *testing.T) {
	b := newBook(t)
	lines := b.imported("30.01.2026;Wire;-150.00;CHF", "02.02.2026;Wire;-150.00;CHF")
	move := chf(b.Joint, b.Savings, "300.00")
	move.Date = "2026-01-30"
	b.transfer(b.Alice, move)
	for _, l := range lines {
		b.match(l.ID, on(b.get(b.Alice, move.OutID), "-150.00"))
	}
	out := b.get(b.Alice, move.OutID)
	_, err := b.SplitOperation(ctx, b.Alice, out.ID, out.Version, []uuid.UUID{lines[1].ID})
	code(t, err, "split_transfer")
	out, err = b.UnlinkTransfer(ctx, b.Alice, out.ID, out.Version)
	b.must(err)
	parts, err := b.SplitOperation(ctx, b.Alice, out.ID, out.Version, []uuid.UUID{lines[1].ID})
	b.must(err)
	first, second := b.get(b.Alice, parts[0].ID), b.get(b.Alice, parts[1].ID)
	if first.Amount.String() != "-150.00" || second.Amount.String() != "-150.00" || second.Transfer == nil ||
		second.Transfer.State != "awaiting" || second.Transfer.ID == first.Transfer.ID {
		t.Fatalf("parts = %+v %+v", first, second)
	}
	v := b.open(b.Joint, january31("350.00"))
	if len(v.Lines) != 1 || v.Lines[0].Partial {
		t.Fatalf("statement = %+v", v)
	}
	b.must(b.DropStatement(ctx, b.Alice, v.ID))
	b.undo(b.Alice)
	if got := b.get(b.Alice, out.ID); got.Amount.String() != "-300.00" || len(got.Bank.Lines) != 2 {
		t.Fatalf("back = %+v", got)
	}
}

// A detached line is asked about when a file of another layout brings the movement again.
func TestDetachedLineAndAnotherLayout(t *testing.T) {
	b := newBook(t)
	b.imported("02.01.2026;Shop One;-50.00;CHF")
	other := []byte("Datum;Buchung;Betrag;Währung\n02.01.2026;SHOP ONE AG;-50.00;CHF\n")
	p := b.onto(b.Alice, b.previewCSV(b.Alice, other), b.Joint)
	want(t, decisions(p), "check:other_source")
}

// The mark that came from links that added up goes when they no longer do; a manual one stays.
func TestCorrectionTakesTheBankMarkAway(t *testing.T) {
	b := newBook(t)
	lines := b.imported("30.01.2026;A;-100.00;CHF", "31.01.2026;B;-30.00;CHF", "31.01.2026;C;-20.00;CHF")
	op := b.create(b.Alice, b.spend(b.Joint, "-100.00"))
	op = b.match(lines[0].ID, on(op, "-100.00")).Operations[0]
	more := func(o ledger.Operation, line int, a, to string) ledger.Operation {
		l := on(o, a)
		l.Correct = &ledger.Correction{Amount: amount("CHF", to)}
		b.match(lines[line].ID, l)
		return b.get(b.Alice, o.ID)
	}
	got := more(op, 1, "-30.00", "-150.00")
	if got.Status != "entered" || got.ClearedBy != nil || got.ClearedAt != nil || got.Bank.Left.String() != "-20.00" {
		t.Fatalf("got = %+v %+v", got, got.Bank)
	}
	b.undo(b.Alice)
	if back := b.get(b.Alice, op.ID); back.Status != "cleared" || back.Amount.String() != "-100.00" {
		t.Fatalf("back = %+v", back)
	}
	manual := b.move(b.Alice, b.create(b.Alice, b.spend(b.Joint, "-20.00")), "clear")
	if got := more(manual, 2, "-20.00", "-50.00"); got.Status != "cleared" || got.Bank.Left.String() != "-30.00" {
		t.Fatalf("manual = %+v %+v", got, got.Bank)
	}
}

// A correction through the bank may change a side that waits for its other half.
func TestMatchCorrectsAwaitingSide(t *testing.T) {
	b := newBook(t)
	lines := b.imported("30.01.2026;Wire;-310.00;CHF")
	move := chf(b.Joint, b.Savings, "300.00")
	b.transfer(b.Alice, move)
	out := b.get(b.Alice, move.OutID)
	correction := func() ledger.LineLink {
		l := on(out, "-310.00")
		l.Correct = &ledger.Correction{Amount: amount("CHF", "-310.00")}
		return l
	}
	_, err := b.Match(ctx, b.Alice, lines[0].ID, []ledger.LineLink{correction()})
	code(t, err, "transfer_other_side")
	out, err = b.UnlinkTransfer(ctx, b.Alice, out.ID, out.Version)
	b.must(err)
	got := b.match(lines[0].ID, correction()).Operations[0]
	if b.shape(got) != "transfer -310.00" || got.Status != "cleared" || got.Transfer.State != "awaiting" {
		t.Fatalf("got = %+v %q", got, b.shape(got))
	}
}
