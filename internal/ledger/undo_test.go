package ledger_test

import (
	"errors"
	"sync"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/terms"
)

func TestUndoEachAction(t *testing.T) {
	b := ledgertest.New(t)
	in := b.Spend(b.Joint, "-20.00")
	in.Payee, in.Note = "Shop", "n"
	op := b.Create(b.Alice, in)
	other := ledgertest.Amount("CHF", "-30.00")
	check := func(action string, before entries.Operation, balance string) {
		t.Helper()
		if p := b.Next(b.Alice); p.Action != action || !p.Possible || p.Operation.ID != op.ID {
			t.Fatalf("preview = %+v", p)
		}
		b.MustUndo(b.Alice)
		got := b.Get(b.Alice, op.ID)
		if ledgertest.Facts(t, got) != ledgertest.Facts(t, before) || got.Version <= before.Version || b.Balance(b.Alice, b.Joint) != balance {
			t.Fatalf("after undoing %s: %s balance %s, want %s %s", action, ledgertest.Facts(t, got), b.Balance(b.Alice, b.Joint),
				ledgertest.Facts(t, before), balance)
		}
	}
	// Edit.
	current := b.Get(b.Alice, op.ID)
	empty := ""
	b.Patch(b.Alice, op.ID, current.Version, entries.OperationPatch{Amount: &other, Payee: &empty, Note: &empty})
	check("update", current, "480.00")
	// Delete: the same id, lines and dates.
	current = b.Get(b.Alice, op.ID)
	b.Remove(b.Alice, op.ID, current.Version)
	check("delete", current, "480.00")
	// Clear and cancel.
	current = b.Get(b.Alice, op.ID)
	b.Move(b.Alice, current, "clear")
	check("clear", current, "480.00")
	current = b.Get(b.Alice, op.ID)
	b.Move(b.Alice, current, "cancel")
	check("cancel", current, "480.00")
	// Move.
	current = b.Get(b.Alice, op.ID)
	b.Patch(b.Alice, op.ID, current.Version, entries.OperationPatch{Account: &b.Private})
	check("moved", current, "480.00")
	if b.Balance(b.Alice, b.Private) != "1000.00" {
		t.Fatal("private balance")
	}
	// Then the creation itself, after the others: the chain goes all the way back.
	if p := b.Next(b.Alice); p.Action != "create" {
		t.Fatalf("preview = %+v", p)
	}
	b.MustUndo(b.Alice)
	_, err := b.Entries.GetOperation(ctx, b.Alice, op.ID)
	if !errors.Is(err, terms.ErrGone) || b.Balance(b.Alice, b.Joint) != "500.00" {
		t.Fatalf("err = %v", err)
	}
	if p := b.Next(b.Alice); p.Possible || p.ActionRef != uuid.Nil() || p.Reason != "nothing" {
		t.Fatalf("preview = %+v", p)
	}
	// A retry of the creation does not bring it back.
	_, err = b.Entries.CreateOperation(ctx, b.Alice, in)
	ledgertest.Code(t, err, "gone")
}

// Two edits undone one after the other, newest first.
func TestUndoGoesBack(t *testing.T) {
	b := ledgertest.New(t)
	op := b.Create(b.Alice, b.Spend(b.Joint, "-1.00"))
	for i, a := range []string{"-2.00", "-3.00"} {
		m := ledgertest.Amount("CHF", a)
		b.Patch(b.Alice, op.ID, i+1, entries.OperationPatch{Amount: &m})
	}
	b.MustUndo(b.Alice)
	b.MustUndo(b.Alice)
	if got := b.Get(b.Alice, op.ID); got.Amount.String() != "-1.00" || got.Version != 5 {
		t.Fatalf("got = %+v", got)
	}
	b.MustUndo(b.Alice)
	if _, err := b.Entries.GetOperation(ctx, b.Alice, op.ID); !errors.Is(err, terms.ErrGone) {
		t.Fatalf("err = %v", err)
	}
}

func TestUndoSentTwice(t *testing.T) {
	b := ledgertest.New(t)
	op := b.Create(b.Alice, b.Spend(b.Joint, "-1.00"))
	m := ledgertest.Amount("CHF", "-2.00")
	b.Patch(b.Alice, op.ID, 1, entries.OperationPatch{Amount: &m})
	p := b.Next(b.Alice)
	for range 2 {
		r, err := b.Undo(ctx, b.Alice, p.ActionRef)
		b.Must(err)
		if len(r.Operations) != 1 || r.Operations[0].Version != 3 || r.Operations[0].Amount.String() != "-1.00" {
			t.Fatalf("result = %+v", r)
		}
	}
	// A reference that is neither the next one nor already undone.
	_, err := b.Undo(ctx, b.Alice, uuid.New())
	ledgertest.Code(t, err, "undo_outdated")
}

func TestUndoBlockedByOther(t *testing.T) {
	b := ledgertest.New(t)
	op := b.Create(b.Alice, b.Spend(b.Joint, "-20.00"))
	m := ledgertest.Amount("CHF", "-21.00")
	b.Patch(b.Bruno, op.ID, 1, entries.OperationPatch{Amount: &m})
	p := b.Next(b.Alice)
	if p.Possible || p.Reason != "changed" {
		t.Fatalf("preview = %+v", p)
	}
	_, err := b.Undo(ctx, b.Alice, p.ActionRef)
	ledgertest.Code(t, err, "undo_blocked")
	if got := b.Get(b.Alice, op.ID); got.Version != 2 || got.Amount.String() != "-21.00" {
		t.Fatalf("changed: %+v", got)
	}
	// Bruno takes his change back: nothing differs from what Alice left.
	b.MustUndo(b.Bruno)
	b.MustUndo(b.Alice)
}

func TestUndoIsOwn(t *testing.T) {
	b := ledgertest.New(t)
	mine := b.Create(b.Alice, b.Spend(b.Joint, "-20.00"))
	theirs := b.Create(b.Bruno, b.Spend(b.Joint, "-1.00"))
	if p := b.Next(b.Alice); p.Operation.ID != mine.ID {
		t.Fatalf("preview = %+v", p)
	}
	_, err := b.Undo(ctx, b.Alice, b.Next(b.Bruno).ActionRef)
	ledgertest.Code(t, err, "undo_outdated")
	b.MustUndo(b.Alice)
	b.Get(b.Alice, theirs.ID)
	if p := b.Next(b.Chloe); p.Possible || p.ActionRef != uuid.Nil() {
		t.Fatalf("Chloe = %+v", p)
	}
}

// A right taken away skips the actions that need it, and only those.
func TestUndoAfterAccessLost(t *testing.T) {
	b := ledgertest.New(t)
	b.Must(b.Accounts.SetAccess(ctx, b.Alice, b.Savings, b.Bruno.User, terms.LevelEdit))
	older := b.Create(b.Bruno, b.Spend(b.Savings, "-1.00"))
	newer := b.Create(b.Bruno, b.Spend(b.Joint, "-20.00"))
	lost := b.Next(b.Bruno).ActionRef
	for _, level := range []int{terms.LevelRead, terms.LevelNone} {
		b.Must(b.Accounts.SetAccess(ctx, b.Alice, b.Joint, b.Bruno.User, level))
		if p := b.Next(b.Bruno); !p.Possible || p.Operation.ID != older.ID {
			t.Fatalf("level %d: %+v", level, p)
		}
		_, err := b.Undo(ctx, b.Bruno, lost)
		ledgertest.Code(t, err, "undo_outdated")
	}
	b.Must(b.Accounts.SetAccess(ctx, b.Alice, b.Savings, b.Bruno.User, terms.LevelNone))
	if p := b.Next(b.Bruno); p.Possible || p.ActionRef != uuid.Nil() || p.Reason != "nothing" {
		t.Fatalf("nothing left: %+v", p)
	}
	b.Get(b.Alice, newer.ID)
}

func TestUndoBlockedReasons(t *testing.T) {
	blocked := func(t *testing.T, b ledgertest.Book, want string) {
		t.Helper()
		p := b.Next(b.Alice)
		if p.Possible || p.Reason != want {
			t.Fatalf("preview = %+v, want %s", p, want)
		}
		_, err := b.Undo(ctx, b.Alice, p.ActionRef)
		ledgertest.Code(t, err, "undo_blocked")
	}
	t.Run("locked", func(t *testing.T) {
		b := ledgertest.New(t)
		op := b.Create(b.Alice, b.Spend(b.Joint, "-20.00"))
		b.DB.Lock(t, op.ID)
		blocked(t, b, "locked")
	})
	t.Run("closed", func(t *testing.T) {
		b := ledgertest.New(t)
		b.Create(b.Alice, b.Spend(b.Joint, "-500.00"))
		b.Must(b.Accounts.CloseAccount(ctx, b.Alice, b.Joint))
		blocked(t, b, "account_closed")
	})
	// Moved out of sight by someone else: the same words as any change.
	t.Run("moved away", func(t *testing.T) {
		b := ledgertest.New(t)
		op := b.Create(b.Bruno, b.Spend(b.Joint, "-1.00"))
		b.Patch(b.Alice, op.ID, 1, entries.OperationPatch{Account: &b.Private})
		p := b.Next(b.Bruno)
		if p.Possible || p.Reason != "changed" || p.Operation.Account != b.Joint {
			t.Fatalf("preview = %+v", p)
		}
	})
}

// Bruno deletes what Alice entered and takes it back: it stays hers.
func TestUndoRestoresAuthor(t *testing.T) {
	b := ledgertest.New(t)
	op := b.Create(b.Alice, b.Spend(b.Joint, "-1.00"))
	b.Remove(b.Bruno, op.ID, 1)
	b.MustUndo(b.Bruno)
	if got := b.Get(b.Bruno, op.ID); got.CreatedBy != b.Alice.User || got.Version != 3 {
		t.Fatalf("got = %+v", got)
	}
}

// A phone that sends twice at once: one write, two good answers.
func TestSentTwiceAtOnce(t *testing.T) {
	b := ledgertest.New(t)
	in := b.Spend(b.Joint, "-1.00")
	in.Payee = "Twice"
	twice := func(f func() error) {
		t.Helper()
		var wg sync.WaitGroup
		var errs [2]error
		for i := range errs {
			wg.Go(func() { errs[i] = f() })
		}
		wg.Wait()
		b.Must(errors.Join(errs[:]...))
	}
	twice(func() error { _, err := b.Entries.CreateOperation(ctx, b.Alice, in); return err })
	p := b.Next(b.Alice)
	twice(func() error { _, err := b.Undo(ctx, b.Alice, p.ActionRef); return err })
	var operations, rows int
	b.Must(b.DB.Super.QueryRow(ctx, `SELECT (SELECT count(*) FROM talent.operation),
		(SELECT count(*) FROM talent.change_log WHERE object = 'operation')`).Scan(&operations, &rows))
	if operations != 0 || rows != 2 {
		t.Fatalf("%d operations, %d history rows", operations, rows)
	}
}

// sendThenLose: Alice sends 5.00 from her private account to the shared one, Bruno deletes the
// arrival, and Alice changes her departure, which no restored arrival would match any more.
func sendThenLose(b ledgertest.Book) (departure uuid.UUID) {
	b.T.Helper()
	in := entries.TransferInput{ID: uuid.NewV7(), OutID: uuid.NewV7(), InID: uuid.NewV7(), From: b.Private, To: b.Joint,
		Sent: ledgertest.Amount("CHF", "5.00"), Received: ledgertest.Amount("CHF", "5.00"), Date: "2026-02-01"}
	b.Transfer(b.Alice, in)
	b.Remove(b.Bruno, in.InID, 1)
	m := ledgertest.Amount("CHF", "-6.00")
	b.Patch(b.Alice, in.OutID, 1, entries.OperationPatch{Amount: &m})
	return in.OutID
}

// written is what a preview must leave as it was.
func written(b ledgertest.Book) (state string) {
	b.T.Helper()
	b.Must(b.DB.Super.QueryRow(ctx, `SELECT concat((SELECT sum(last_seq) FROM talent.space),
		' ', (SELECT count(*) FROM talent.change_log), ' ', (SELECT count(*) FROM talent.operation))`).Scan(&state))
	return state
}

// The preview runs what the undo runs, the checks on the side that the caller does not see included.
func TestUndoPreviewTriesTheUndo(t *testing.T) {
	b := ledgertest.New(t)
	departure := sendThenLose(b)
	before := written(b)
	p := b.Next(b.Bruno)
	if p.Possible || p.Reason != "changed" || p.Action != "delete" || p.Restores != nil {
		t.Fatalf("preview = %+v", p)
	}
	if after := written(b); after != before {
		t.Fatalf("the preview wrote: %s, then %s", before, after)
	}
	_, err := b.Undo(ctx, b.Bruno, p.ActionRef)
	ledgertest.Code(t, err, "undo_blocked")
	// Alice takes her change back: the same action can be undone again.
	b.MustUndo(b.Alice)
	if again := b.Next(b.Bruno); !again.Possible || again.ActionRef != p.ActionRef {
		t.Fatalf("preview = %+v", again)
	}
	b.MustUndo(b.Bruno)
	if got := b.Get(b.Alice, departure); got.Transfer == nil || got.Transfer.State != "complete" {
		t.Fatalf("departure = %+v", got)
	}
}

// What the other side of a transfer refuses does not hold the older actions back.
func TestUndoPassesOverRefusedTransfer(t *testing.T) {
	b := ledgertest.New(t)
	older := b.Create(b.Bruno, b.Spend(b.Joint, "-1.00"))
	sendThenLose(b)
	p := b.Next(b.Bruno)
	if !p.Possible || p.Operation.ID != older.ID {
		t.Fatalf("preview = %+v", p)
	}
	b.MustUndo(b.Bruno)
	// Nothing older is left: the refused one shows, with its reason.
	if p := b.Next(b.Bruno); p.Possible || p.Reason != "changed" || p.Action != "delete" {
		t.Fatalf("preview = %+v", p)
	}
}

// Moved away, deleted there, and that account deleted: nothing brings the operation back.
func TestUndoPassesOverDeletedElsewhere(t *testing.T) {
	b := ledgertest.New(t)
	older := b.Create(b.Bruno, b.Spend(b.Joint, "-1.00"))
	op := b.Create(b.Bruno, b.Spend(b.Joint, "-2.00"))
	account, err := b.Accounts.CreateAccount(ctx, b.Alice, accounts.AccountInput{Name: "Short lived", Type: "cash", Currency: "CHF",
		OpeningBalance: ledgertest.Amount("CHF", "0"), OpeningDate: "2026-01-01"})
	b.Must(err)
	b.Patch(b.Alice, op.ID, 1, entries.OperationPatch{Account: &account.ID})
	b.Remove(b.Alice, op.ID, 2)
	// While the account is there, the deletion can still be undone, and so can the move.
	if p := b.Next(b.Bruno); p.Possible || p.Reason != "changed" || p.Operation.ID != op.ID {
		t.Fatalf("preview = %+v", p)
	}
	b.Must(b.Accounts.DeleteAccount(ctx, b.Alice, account.ID, false))
	if p := b.Next(b.Bruno); !p.Possible || p.Operation.ID != older.ID {
		t.Fatalf("preview = %+v", p)
	}
}

// No category comes back under its id: an action that would need one is passed over, and so are the
// older ones on that operation, which only its undo would have freed.
func TestUndoPassesOverMissingCategory(t *testing.T) {
	b := ledgertest.New(t)
	older := b.Create(b.Alice, b.Spend(b.Joint, "-9.00"))
	b.Patch(b.Alice, older.ID, 1, entries.OperationPatch{Splits: []entries.SplitInput{{Category: &b.Fees, Amount: ledgertest.Amount("CHF", "-9.00")}}})
	b.MustUndo(b.Alice)
	in := b.Spend(b.Joint, "-1.00")
	in.Splits = []entries.SplitInput{{Category: &b.Fees, Amount: ledgertest.Amount("CHF", "-1.00")}}
	op := b.Create(b.Alice, in)
	b.Patch(b.Alice, op.ID, 1, entries.OperationPatch{Splits: []entries.SplitInput{{Category: &b.Food, Amount: ledgertest.Amount("CHF", "-1.00")}}})
	b.Patch(b.Alice, op.ID, 2, entries.OperationPatch{Splits: []entries.SplitInput{{Category: &b.Fees, Amount: ledgertest.Amount("CHF", "-1.00")}}})
	b.Must(b.Names.DeleteCategory(ctx, b.Alice, b.Food, nil))
	if p := b.Next(b.Alice); !p.Possible || p.Operation.ID != older.ID {
		t.Fatalf("preview = %+v", p)
	}
}

// validate puts op into a statement of its account and unlocks it: the mark of the statement
// stays, without any new version.
func validate(b ledgertest.Book, op entries.Operation) {
	b.T.Helper()
	v := b.Open(op.Account, ledgertest.January31("0"))
	_, err := b.Entries.Tick(ctx, b.Alice, v.ID, []uuid.UUID{op.ID}, true)
	b.Must(err)
	v, err = b.Entries.GetStatement(ctx, b.Alice, v.ID)
	b.Must(err)
	closing, err := ledgertest.Amount("CHF", "0").Add(v.Gap.Neg())
	b.Must(err)
	b.Must(b.Entries.DropStatement(ctx, b.Alice, v.ID))
	v = b.Open(op.Account, ledgertest.January31(closing.String()))
	_, err = b.Entries.Tick(ctx, b.Alice, v.ID, []uuid.UUID{op.ID}, true)
	b.Must(err)
	_, err = b.Entries.CloseStatement(ctx, b.Alice, v.ID)
	b.Must(err)
	_, err = b.Entries.UnlockStatement(ctx, b.Alice, v.ID)
	b.Must(err)
}

func refusesUndo(b ledgertest.Book) {
	b.T.Helper()
	p := b.Next(b.Alice)
	if p.Possible || p.Reason != "changed" {
		b.T.Fatalf("preview = %+v", p)
	}
	_, err := b.Undo(ctx, b.Alice, p.ActionRef)
	ledgertest.Code(b.T, err, "undo_blocked")
}

// olderSpend is an action of Alice that nothing later touches.
func olderSpend(b ledgertest.Book) entries.Operation {
	b.T.Helper()
	return b.Create(b.Alice, b.Spend(b.Joint, "-1.00"))
}

// passesTo checks that what a statement cleared for good is passed over for older.
func passesTo(b ledgertest.Book, older entries.Operation) {
	b.T.Helper()
	if p := b.Next(b.Alice); !p.Possible || p.Operation == nil || p.Operation.ID != older.ID {
		b.T.Fatalf("preview = %+v", p)
	}
	b.MustUndo(b.Alice)
}

// What a statement has cleared since the action is not taken back, as it cannot be deleted: nothing
// brings such an action back, so the one before is offered.
func TestUndoAfterStatementCleared(t *testing.T) {
	in := func(b ledgertest.Book) entries.OperationInput {
		in := b.Spend(b.Joint, "-10.00")
		in.BookedOn, in.OperatedOn = ledgertest.Date("2026-01-10"), ledgertest.Date("2026-01-10")
		return in
	}
	t.Run("operation", func(t *testing.T) {
		b := ledgertest.New(t)
		older := olderSpend(b)
		op := b.Create(b.Alice, in(b))
		validate(b, op)
		passesTo(b, older)
		// With nothing older left, it shows with its reason.
		refusesUndo(b)
	})
	// Behind an edit that the mark refuses, the creation cannot come back either.
	t.Run("edited", func(t *testing.T) {
		b := ledgertest.New(t)
		older := olderSpend(b)
		op := b.Create(b.Alice, in(b))
		payee := "Shop"
		op = b.Patch(b.Alice, op.ID, op.Version, entries.OperationPatch{Payee: &payee})
		validate(b, op)
		passesTo(b, older)
	})
	// A move writes two rows of one version: the mark still shows after the one it arrived by.
	t.Run("moved", func(t *testing.T) {
		b := ledgertest.New(t)
		older := olderSpend(b)
		op := b.Create(b.Alice, in(b))
		op = b.Patch(b.Alice, op.ID, op.Version, entries.OperationPatch{Account: &b.Savings})
		validate(b, op)
		passesTo(b, older)
	})
	// Unmarked by hand and the unmarking undone, the mark is back.
	t.Run("unmarked", func(t *testing.T) {
		b := ledgertest.New(t)
		older := olderSpend(b)
		op := b.Create(b.Alice, in(b))
		validate(b, op)
		b.Move(b.Alice, b.Get(b.Alice, op.ID), "unclear")
		b.MustUndo(b.Alice)
		passesTo(b, older)
	})
	t.Run("movement", func(t *testing.T) {
		b, h := ledgertest.InvestBook(t)
		older := olderSpend(b)
		buy := b.Trade(b.Alice, ledgertest.Deal(h, "2026-01-10", "buy", "10", "105.00", ""))
		// Validated before securities lost their check: what is locked so still holds the undo.
		b.SetType(b.Joint, "current")
		validate(b, b.Get(b.Alice, *buy.Operation))
		b.SetType(b.Joint, "invest")
		passesTo(b, older)
	})
	// The side of a planned transfer that an import confirms has no bank line of its own.
	t.Run("import", func(t *testing.T) {
		b := ledgertest.New(t)
		older := olderSpend(b)
		move := ledgertest.Chf(b.Joint, b.Savings, "300.00")
		move.Date = "2026-01-05"
		b.At("2026-01-02T10:00:00Z").Transfer(b.Alice, move)
		b.Commit(b.Alice, b.Onto(b.Alice, b.PreviewCSV(b.Alice, ledgertest.BankCSV("05.01.2026;Wire;-300.00;CHF")), b.Joint))
		other := b.Get(b.Alice, move.InID)
		if other.State != "posted" || other.ClearedBy != nil {
			t.Fatalf("other = %+v", other)
		}
		validate(b, other)
		passesTo(b, older)
	})
}

// Cleared by the action itself, it is taken back whole.
func TestUndoOfAClearingAfterStatement(t *testing.T) {
	b := ledgertest.New(t)
	in := b.Spend(b.Joint, "-10.00")
	in.BookedOn, in.OperatedOn = ledgertest.Date("2026-01-10"), ledgertest.Date("2026-01-10")
	op := b.Move(b.Alice, b.Create(b.Alice, in), "clear")
	validate(b, op)
	b.MustUndo(b.Alice)
	if got := b.Get(b.Alice, op.ID); got.ClearedBy != nil {
		t.Fatalf("got = %+v", got)
	}
}
