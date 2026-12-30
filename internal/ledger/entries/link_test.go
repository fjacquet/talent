package entries_test

import (
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/store"
)

// imported puts bank rows of January and February on the joint account and detaches them all: they
// are then the lines to link, oldest first.
func imported(b ledgertest.Book, rows ...string) []entries.OpenLine {
	b.T.Helper()
	p := b.Onto(b.Alice, b.PreviewCSV(b.Alice, ledgertest.BankCSV(rows...)), b.Joint)
	b.Commit(b.Alice, p)
	page, err := b.Entries.ListOperations(ctx, b.Alice, entries.ListFilter{Account: &b.Joint})
	b.Must(err)
	for _, o := range page.Operations {
		got := b.Get(b.Alice, o.ID)
		if got.Bank == nil {
			continue
		}
		got, err := b.Entries.Detach(ctx, b.Alice, got.ID, got.Version)
		b.Must(err)
		_, err = b.Entries.DeleteOperation(ctx, b.Alice, got.ID, got.Version)
		b.Must(err)
	}
	return openLines(b, b.Alice)
}

func openLines(b ledgertest.Book, who store.Who) []entries.OpenLine {
	b.T.Helper()
	list, err := b.Entries.BankLines(ctx, who, b.Joint)
	b.Must(err)
	return list
}

func match(b ledgertest.Book, line uuid.UUID, links ...entries.LineLink) entries.MatchResult {
	b.T.Helper()
	r, err := b.Entries.Match(ctx, b.Alice, line, links)
	b.Must(err)
	return r
}

func on(o entries.Operation, a string) entries.LineLink {
	return entries.LineLink{Operation: o.ID, Version: o.Version, Amount: ledgertest.Amount("CHF", a)}
}

func left(list []entries.OpenLine) string {
	var s []string
	for _, l := range list {
		s = append(s, l.Left.String())
	}
	return strings.Join(s, " ")
}

// The two examples of allocations.md: one line on two operations, two lines on three.
func TestLinesAndOperationsByHand(t *testing.T) {
	b := ledgertest.New(t)
	lines := imported(b, "05.01.2026;One;-150.00;CHF", "06.01.2026;Two;-90.00;CHF", "07.01.2026;Three;-60.00;CHF")
	if left(lines) != "-150.00 -90.00 -60.00" || b.Balance(b.Alice, b.Joint) != "500.00" {
		t.Fatalf("lines = %q", left(lines))
	}
	a := b.Enter(b.Joint, "-100.00", "2026-01-04", "")
	c := b.Enter(b.Joint, "-50.00", "2026-01-04", "")
	r := match(b, lines[0].ID, on(a, "-100.00"), on(c, "-50.00"))
	if r.Left.String() != "0.00" || r.Operations[0].Status != "cleared" || *r.Operations[0].BookedOn != "2026-01-05" ||
		b.Balance(b.Alice, b.Joint) != "350.00" {
		t.Fatalf("one line, two operations = %+v", r)
	}

	x := b.Enter(b.Joint, "-50.00", "2026-01-06", "")
	y := b.Enter(b.Joint, "-70.00", "2026-01-06", "")
	z := b.Enter(b.Joint, "-30.00", "2026-01-06", "")
	r = match(b, lines[1].ID, on(x, "-50.00"), on(y, "-40.00"))
	// Partly linked: not cleared, and it shows what is left.
	part := b.Get(b.Alice, y.ID)
	if part.Status != "entered" || part.Bank == nil || part.Bank.Left.String() != "-30.00" {
		t.Fatalf("partial = %+v %+v", part, part.Bank)
	}
	v, err := b.Entries.BankLine(ctx, b.Alice, lines[2].ID)
	b.Must(err)
	i := slices.IndexFunc(v.Candidates, func(c entries.Candidate) bool { return c.Operation.ID == y.ID })
	if i < 0 || v.Candidates[i].Left.String() != "-30.00" {
		t.Fatalf("candidates = %+v", v.Candidates)
	}
	// More than a line holds, or than an operation does, is refused.
	_, err = b.Entries.Match(ctx, b.Alice, lines[2].ID, []entries.LineLink{on(part, "-31.00")})
	ledgertest.Code(t, err, "allocation_sum")
	_, err = b.Entries.Match(ctx, b.Alice, lines[2].ID, []entries.LineLink{on(z, "-30.00"), on(part, "-30.00"), on(b.Enter(b.Joint, "-9.00", "2026-01-06", ""), "-9.00")})
	ledgertest.Code(t, err, "allocation_sum")
	match(b, lines[2].ID, on(part, "-30.00"), on(z, "-30.00"))
	if got := b.Get(b.Alice, y.ID); got.Status != "cleared" || len(got.Bank.Lines) != 2 || len(openLines(b, b.Alice)) != 0 {
		t.Fatalf("two lines = %+v", got.Bank)
	}

	// Each undo takes one link back, exactly.
	b.MustUndo(b.Alice)
	part = b.Get(b.Alice, y.ID)
	if left(openLines(b, b.Alice)) != "-60.00" || part.Status != "entered" || part.Bank.Left.String() != "-30.00" ||
		b.Get(b.Alice, z.ID).Bank != nil {
		t.Fatalf("after undo: %q %+v", left(openLines(b, b.Alice)), part)
	}
}

func TestDetachAndUndo(t *testing.T) {
	b := ledgertest.New(t)
	lines := imported(b, "05.01.2026;Shop;-20.00;CHF")
	op, err := b.Entries.OperationFromLine(ctx, b.Alice, lines[0].ID, entries.FromLineInput{Category: &b.Food, Payee: "Shop"})
	b.Must(err)
	if op.Status != "cleared" || b.Balance(b.Alice, b.Joint) != "480.00" || len(openLines(b, b.Alice)) != 0 {
		t.Fatalf("from line = %+v", op)
	}
	_, err = b.Entries.OperationFromLine(ctx, b.Alice, lines[0].ID, entries.FromLineInput{})
	ledgertest.Code(t, err, "line_linked")
	// Undoing the creation removes the operation and frees the line; again after it.
	b.MustUndo(b.Alice)
	if len(openLines(b, b.Alice)) != 1 || b.Balance(b.Alice, b.Joint) != "500.00" {
		t.Fatal("creation not undone")
	}
	op, err = b.Entries.OperationFromLine(ctx, b.Alice, lines[0].ID, entries.FromLineInput{})
	b.Must(err)

	_, err = b.Entries.Detach(ctx, b.Chloe, op.ID, op.Version)
	ledgertest.Code(t, err, "forbidden")
	got, err := b.Entries.Detach(ctx, b.Bruno, op.ID, op.Version)
	b.Must(err)
	if got.Status != "entered" || len(openLines(b, b.Alice)) != 1 || b.Balance(b.Alice, b.Joint) != "480.00" {
		t.Fatalf("detached = %+v", got)
	}
	b.MustUndo(b.Bruno)
	if now := b.Get(b.Alice, op.ID); now.Status != "cleared" || now.Bank == nil || len(openLines(b, b.Alice)) != 0 {
		t.Fatalf("back = %+v", now)
	}
}

// A different amount is corrected in the same action, and a transfer keeps its other side.
func TestLinkWithAnotherAmount(t *testing.T) {
	b := ledgertest.New(t)
	move := ledgertest.Chf(b.Savings, b.Joint, "500.00")
	move.Date = "2026-01-04"
	_, err := b.Entries.CreateTransfer(ctx, b.Alice, move)
	b.Must(err)
	lines := imported(b, "05.01.2026;Wire;495.00;CHF")
	in := b.Get(b.Alice, move.InID)
	// Changing what the other account sends is refused: the fee is a line of its own.
	_, err = b.Entries.Match(ctx, b.Alice, lines[0].ID, []entries.LineLink{{Operation: in.ID, Version: in.Version, Amount: ledgertest.Amount("CHF", "495.00"),
		Correct: &entries.Correction{Amount: ledgertest.Amount("CHF", "495.00")}}})
	ledgertest.Code(t, err, "transfer_other_side")
	savings := b.Balance(b.Alice, b.Savings)
	link := entries.LineLink{Operation: in.ID, Version: in.Version, Amount: ledgertest.Amount("CHF", "495.00"),
		Correct: &entries.Correction{Amount: ledgertest.Amount("CHF", "495.00"), Splits: []entries.SplitInput{
			{Kind: "transfer", Amount: ledgertest.Amount("CHF", "500.00")}, {Category: &b.Fees, Amount: ledgertest.Amount("CHF", "-5.00")}}}}
	r := match(b, lines[0].ID, link)
	if r.Operations[0].Status != "cleared" || b.Balance(b.Alice, b.Joint) != "995.00" || b.Balance(b.Alice, b.Savings) != savings {
		t.Fatalf("corrected = %+v", r)
	}
	b.MustUndo(b.Alice)
	if b.Balance(b.Alice, b.Joint) != "1000.00" || len(openLines(b, b.Alice)) != 1 || b.Get(b.Alice, in.ID).Bank != nil {
		t.Fatal(b.Balance(b.Alice, b.Joint))
	}
}

// An operation on two statements is separated in two, each part with its line; no balance moves.
func TestSplitInTwo(t *testing.T) {
	b := ledgertest.New(t)
	lines := imported(b, "30.01.2026;Rent;-150.00;CHF", "02.02.2026;Rent;-150.00;CHF")
	in := entries.OperationInput{ID: uuid.NewV7(), Account: b.Joint, Amount: ledgertest.Amount("CHF", "-300.00"), OperatedOn: ledgertest.Date("2026-01-30"),
		Splits: []entries.SplitInput{{Category: &b.Food, Amount: ledgertest.Amount("CHF", "-200.00")}, {Category: &b.Fees, Amount: ledgertest.Amount("CHF", "-100.00")}}}
	op := b.Create(b.Alice, in)
	match(b, lines[0].ID, on(op, "-150.00"))
	op = b.Get(b.Alice, op.ID)
	match(b, lines[1].ID, on(op, "-150.00"))
	op = b.Get(b.Alice, op.ID)
	_, err := b.Entries.SplitOperation(ctx, b.Alice, op.ID, op.Version, []uuid.UUID{lines[0].ID, lines[1].ID})
	ledgertest.Code(t, err, "invalid_request")

	parts, err := b.Entries.SplitOperation(ctx, b.Alice, op.ID, op.Version, []uuid.UUID{lines[1].ID})
	b.Must(err)
	first, second := b.Get(b.Alice, parts[0].ID), b.Get(b.Alice, parts[1].ID)
	if first.Amount.String() != "-150.00" || second.Amount.String() != "-150.00" || first.Status != "cleared" ||
		second.Status != "cleared" || *first.BookedOn != "2026-01-30" || *second.BookedOn != "2026-02-02" ||
		len(first.Splits) != 1 || first.Splits[0].Amount.String() != "-150.00" || len(second.Splits) != 2 ||
		b.Balance(b.Alice, b.Joint) != "200.00" {
		t.Fatalf("parts = %+v %+v", first, second)
	}
	// January can now close.
	v := b.Open(b.Joint, ledgertest.January31("350.00"))
	if len(v.Lines) != 1 || v.Lines[0].Partial {
		t.Fatalf("statement = %+v", v)
	}
	b.Must(b.Entries.DropStatement(ctx, b.Alice, v.ID))
	_, err = b.Entries.Detach(ctx, b.Alice, first.ID, first.Version)
	b.Must(err)
	b.MustUndo(b.Alice)
	if p := b.Next(b.Alice); p.Action != "split" || !p.Possible {
		t.Fatalf("after undoing the detachment, next = %+v", p)
	}
	b.MustUndo(b.Alice)
	back := b.Get(b.Alice, op.ID)
	_, err = b.Entries.GetOperation(ctx, b.Alice, second.ID)
	if err == nil || back.Amount.String() != "-300.00" || len(back.Splits) != 2 || len(back.Bank.Lines) != 2 ||
		b.Balance(b.Alice, b.Joint) != "200.00" {
		t.Fatalf("back = %+v %+v", back, back.Bank)
	}
}

// Locked, closed and out of reach: nothing moves.
func TestLinkRefusals(t *testing.T) {
	b := ledgertest.New(t)
	lines := imported(b, "05.01.2026;Shop;-20.00;CHF")
	_, err := b.Entries.BankLines(ctx, b.David, b.Joint)
	ledgertest.Code(t, err, "not_found")
	_, err = b.Entries.OperationFromLine(ctx, b.Chloe, lines[0].ID, entries.FromLineInput{})
	ledgertest.Code(t, err, "forbidden")
	other := b.Enter(b.Private, "-20.00", "2026-01-05", "")
	_, err = b.Entries.Match(ctx, b.Alice, lines[0].ID, []entries.LineLink{on(other, "-20.00")})
	ledgertest.Code(t, err, "not_found")
	op := b.Enter(b.Joint, "-20.00", "2026-01-05", "")
	match(b, lines[0].ID, on(op, "-20.00"))
	v := b.Open(b.Joint, ledgertest.January31("480.00"))
	_, err = b.Entries.CloseStatement(ctx, b.Alice, v.ID)
	b.Must(err)
	op = b.Get(b.Alice, op.ID)
	_, err = b.Entries.Detach(ctx, b.Alice, op.ID, op.Version)
	ledgertest.Code(t, err, "operation_locked")
	_, err = b.Entries.SplitOperation(ctx, b.Alice, op.ID, op.Version, []uuid.UUID{lines[0].ID})
	ledgertest.Code(t, err, "operation_locked")
	p, err := b.NextUndo(ctx, b.Alice)
	b.Must(err)
	if p.Possible {
		t.Fatalf("a locked link is undone: %+v", p)
	}
}

// A side that awaits its other half is separated, each part its own transfer.
func TestSplitAnAwaitedTransfer(t *testing.T) {
	b := ledgertest.New(t)
	lines := imported(b, "30.01.2026;Wire;-150.00;CHF", "02.02.2026;Wire;-150.00;CHF")
	move := ledgertest.Chf(b.Joint, b.Savings, "300.00")
	move.Date = "2026-01-30"
	b.Transfer(b.Alice, move)
	for _, l := range lines {
		match(b, l.ID, on(b.Get(b.Alice, move.OutID), "-150.00"))
	}
	out := b.Get(b.Alice, move.OutID)
	_, err := b.Entries.SplitOperation(ctx, b.Alice, out.ID, out.Version, []uuid.UUID{lines[1].ID})
	ledgertest.Code(t, err, "split_transfer")
	out, err = b.Entries.UnlinkTransfer(ctx, b.Alice, out.ID, out.Version)
	b.Must(err)
	parts, err := b.Entries.SplitOperation(ctx, b.Alice, out.ID, out.Version, []uuid.UUID{lines[1].ID})
	b.Must(err)
	first, second := b.Get(b.Alice, parts[0].ID), b.Get(b.Alice, parts[1].ID)
	if first.Amount.String() != "-150.00" || second.Amount.String() != "-150.00" || second.Transfer == nil ||
		second.Transfer.State != "awaiting" || second.Transfer.ID == first.Transfer.ID {
		t.Fatalf("parts = %+v %+v", first, second)
	}
	v := b.Open(b.Joint, ledgertest.January31("350.00"))
	if len(v.Lines) != 1 || v.Lines[0].Partial {
		t.Fatalf("statement = %+v", v)
	}
	b.Must(b.Entries.DropStatement(ctx, b.Alice, v.ID))
	b.MustUndo(b.Alice)
	if got := b.Get(b.Alice, out.ID); got.Amount.String() != "-300.00" || len(got.Bank.Lines) != 2 {
		t.Fatalf("back = %+v", got)
	}
}

// A detached line is asked about when a file of another layout brings the movement again.
func TestDetachedLineAndAnotherLayout(t *testing.T) {
	b := ledgertest.New(t)
	imported(b, "02.01.2026;Shop One;-50.00;CHF")
	other := []byte("Datum;Buchung;Betrag;Währung\n02.01.2026;SHOP ONE AG;-50.00;CHF\n")
	p := b.Onto(b.Alice, b.PreviewCSV(b.Alice, other), b.Joint)
	ledgertest.Want(t, ledgertest.Decisions(p), "check:other_source")
}

// The mark that came from links that added up goes when they no longer do; a manual one stays.
func TestCorrectionTakesTheBankMarkAway(t *testing.T) {
	b := ledgertest.New(t)
	lines := imported(b, "30.01.2026;A;-100.00;CHF", "31.01.2026;B;-30.00;CHF", "31.01.2026;C;-20.00;CHF")
	op := b.Create(b.Alice, b.Spend(b.Joint, "-100.00"))
	op = match(b, lines[0].ID, on(op, "-100.00")).Operations[0]
	more := func(o entries.Operation, line int, a, to string) entries.Operation {
		l := on(o, a)
		l.Correct = &entries.Correction{Amount: ledgertest.Amount("CHF", to)}
		match(b, lines[line].ID, l)
		return b.Get(b.Alice, o.ID)
	}
	got := more(op, 1, "-30.00", "-150.00")
	if got.Status != "entered" || got.ClearedBy != nil || got.ClearedAt != nil || got.Bank.Left.String() != "-20.00" {
		t.Fatalf("got = %+v %+v", got, got.Bank)
	}
	b.MustUndo(b.Alice)
	if back := b.Get(b.Alice, op.ID); back.Status != "cleared" || back.Amount.String() != "-100.00" {
		t.Fatalf("back = %+v", back)
	}
	manual := b.Move(b.Alice, b.Create(b.Alice, b.Spend(b.Joint, "-20.00")), "clear")
	if got := more(manual, 2, "-20.00", "-50.00"); got.Status != "cleared" || got.Bank.Left.String() != "-30.00" {
		t.Fatalf("manual = %+v %+v", got, got.Bank)
	}
}

// A correction through the bank may change a side that waits for its other half.
func TestMatchCorrectsAwaitingSide(t *testing.T) {
	b := ledgertest.New(t)
	lines := imported(b, "30.01.2026;Wire;-310.00;CHF")
	move := ledgertest.Chf(b.Joint, b.Savings, "300.00")
	b.Transfer(b.Alice, move)
	out := b.Get(b.Alice, move.OutID)
	correction := func() entries.LineLink {
		l := on(out, "-310.00")
		l.Correct = &entries.Correction{Amount: ledgertest.Amount("CHF", "-310.00")}
		return l
	}
	_, err := b.Entries.Match(ctx, b.Alice, lines[0].ID, []entries.LineLink{correction()})
	ledgertest.Code(t, err, "transfer_other_side")
	out, err = b.Entries.UnlinkTransfer(ctx, b.Alice, out.ID, out.Version)
	b.Must(err)
	got := match(b, lines[0].ID, correction()).Operations[0]
	if b.Shape(got) != "transfer -310.00" || got.Status != "cleared" || got.Transfer.State != "awaiting" {
		t.Fatalf("got = %+v %q", got, b.Shape(got))
	}
}
