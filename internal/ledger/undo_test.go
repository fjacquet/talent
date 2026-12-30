package ledger_test

import (
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/store"
)

func (b book) next(who store.Who) ledger.UndoPreview {
	b.t.Helper()
	p, err := b.NextUndo(ctx, who)
	b.must(err)
	return p
}

func (b book) undo(who store.Who) ledger.UndoResult {
	b.t.Helper()
	p := b.next(who)
	if !p.Possible {
		b.t.Fatalf("undo not possible: %+v", p)
	}
	r, err := b.Undo(ctx, who, p.ActionRef)
	b.must(err)
	return r
}

// facts is an operation without its version, which only goes up.
func facts(t *testing.T, op ledger.Operation) string {
	t.Helper()
	op.Version, op.Transfer = 0, nil
	out, err := json.Marshal(op)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestUndoEachAction(t *testing.T) {
	b := newBook(t)
	in := b.spend(b.Joint, "-20.00")
	in.Payee, in.Note = "Shop", "n"
	op := b.create(b.Alice, in)
	other := amount("CHF", "-30.00")
	check := func(action string, before ledger.Operation, balance string) {
		t.Helper()
		if p := b.next(b.Alice); p.Action != action || !p.Possible || p.Operation.ID != op.ID {
			t.Fatalf("preview = %+v", p)
		}
		b.undo(b.Alice)
		got := b.get(b.Alice, op.ID)
		if facts(t, got) != facts(t, before) || got.Version <= before.Version || b.balance(b.Alice, b.Joint) != balance {
			t.Fatalf("after undoing %s: %s balance %s, want %s %s", action, facts(t, got), b.balance(b.Alice, b.Joint),
				facts(t, before), balance)
		}
	}
	// Edit.
	current := b.get(b.Alice, op.ID)
	empty := ""
	b.patch(b.Alice, op.ID, current.Version, ledger.OperationPatch{Amount: &other, Payee: &empty, Note: &empty})
	check("update", current, "480.00")
	// Delete: the same id, lines and dates.
	current = b.get(b.Alice, op.ID)
	b.remove(b.Alice, op.ID, current.Version)
	check("delete", current, "480.00")
	// Clear and cancel.
	current = b.get(b.Alice, op.ID)
	b.move(b.Alice, current, "clear")
	check("clear", current, "480.00")
	current = b.get(b.Alice, op.ID)
	b.move(b.Alice, current, "cancel")
	check("cancel", current, "480.00")
	// Move.
	current = b.get(b.Alice, op.ID)
	b.patch(b.Alice, op.ID, current.Version, ledger.OperationPatch{Account: &b.Private})
	check("moved", current, "480.00")
	if b.balance(b.Alice, b.Private) != "1000.00" {
		t.Fatal("private balance")
	}
	// Then the creation itself, after the others: the chain goes all the way back.
	if p := b.next(b.Alice); p.Action != "create" {
		t.Fatalf("preview = %+v", p)
	}
	b.undo(b.Alice)
	_, err := b.GetOperation(ctx, b.Alice, op.ID)
	if !errors.Is(err, ledger.ErrGone) || b.balance(b.Alice, b.Joint) != "500.00" {
		t.Fatalf("err = %v", err)
	}
	if p := b.next(b.Alice); p.Possible || p.ActionRef != uuid.Nil() || p.Reason != "nothing" {
		t.Fatalf("preview = %+v", p)
	}
	// A retry of the creation does not bring it back.
	_, err = b.CreateOperation(ctx, b.Alice, in)
	code(t, err, "gone")
}

// Two edits undone one after the other, newest first.
func TestUndoGoesBack(t *testing.T) {
	b := newBook(t)
	op := b.create(b.Alice, b.spend(b.Joint, "-1.00"))
	for i, a := range []string{"-2.00", "-3.00"} {
		m := amount("CHF", a)
		b.patch(b.Alice, op.ID, i+1, ledger.OperationPatch{Amount: &m})
	}
	b.undo(b.Alice)
	b.undo(b.Alice)
	if got := b.get(b.Alice, op.ID); got.Amount.String() != "-1.00" || got.Version != 5 {
		t.Fatalf("got = %+v", got)
	}
	b.undo(b.Alice)
	if _, err := b.GetOperation(ctx, b.Alice, op.ID); !errors.Is(err, ledger.ErrGone) {
		t.Fatalf("err = %v", err)
	}
}

func TestUndoSentTwice(t *testing.T) {
	b := newBook(t)
	op := b.create(b.Alice, b.spend(b.Joint, "-1.00"))
	m := amount("CHF", "-2.00")
	b.patch(b.Alice, op.ID, 1, ledger.OperationPatch{Amount: &m})
	p := b.next(b.Alice)
	for range 2 {
		r, err := b.Undo(ctx, b.Alice, p.ActionRef)
		b.must(err)
		if len(r.Operations) != 1 || r.Operations[0].Version != 3 || r.Operations[0].Amount.String() != "-1.00" {
			t.Fatalf("result = %+v", r)
		}
	}
	// A reference that is neither the next one nor already undone.
	_, err := b.Undo(ctx, b.Alice, uuid.New())
	code(t, err, "undo_outdated")
}

func TestUndoBlockedByOther(t *testing.T) {
	b := newBook(t)
	op := b.create(b.Alice, b.spend(b.Joint, "-20.00"))
	m := amount("CHF", "-21.00")
	b.patch(b.Bruno, op.ID, 1, ledger.OperationPatch{Amount: &m})
	p := b.next(b.Alice)
	if p.Possible || p.Reason != "changed" {
		t.Fatalf("preview = %+v", p)
	}
	_, err := b.Undo(ctx, b.Alice, p.ActionRef)
	code(t, err, "undo_blocked")
	if got := b.get(b.Alice, op.ID); got.Version != 2 || got.Amount.String() != "-21.00" {
		t.Fatalf("changed: %+v", got)
	}
	// Bruno takes his change back: nothing differs from what Alice left.
	b.undo(b.Bruno)
	b.undo(b.Alice)
}

func TestUndoIsOwn(t *testing.T) {
	b := newBook(t)
	mine := b.create(b.Alice, b.spend(b.Joint, "-20.00"))
	theirs := b.create(b.Bruno, b.spend(b.Joint, "-1.00"))
	if p := b.next(b.Alice); p.Operation.ID != mine.ID {
		t.Fatalf("preview = %+v", p)
	}
	_, err := b.Undo(ctx, b.Alice, b.next(b.Bruno).ActionRef)
	code(t, err, "undo_outdated")
	b.undo(b.Alice)
	b.get(b.Alice, theirs.ID)
	if p := b.next(b.Chloe); p.Possible || p.ActionRef != uuid.Nil() {
		t.Fatalf("Chloe = %+v", p)
	}
}

// A right taken away skips the actions that need it, and only those.
func TestUndoAfterAccessLost(t *testing.T) {
	b := newBook(t)
	b.must(b.SetAccess(ctx, b.Alice, b.Savings, b.Bruno.User, ledger.LevelEdit))
	older := b.create(b.Bruno, b.spend(b.Savings, "-1.00"))
	newer := b.create(b.Bruno, b.spend(b.Joint, "-20.00"))
	lost := b.next(b.Bruno).ActionRef
	for _, level := range []int{ledger.LevelRead, ledger.LevelNone} {
		b.must(b.SetAccess(ctx, b.Alice, b.Joint, b.Bruno.User, level))
		if p := b.next(b.Bruno); !p.Possible || p.Operation.ID != older.ID {
			t.Fatalf("level %d: %+v", level, p)
		}
		_, err := b.Undo(ctx, b.Bruno, lost)
		code(t, err, "undo_outdated")
	}
	b.must(b.SetAccess(ctx, b.Alice, b.Savings, b.Bruno.User, ledger.LevelNone))
	if p := b.next(b.Bruno); p.Possible || p.ActionRef != uuid.Nil() || p.Reason != "nothing" {
		t.Fatalf("nothing left: %+v", p)
	}
	b.get(b.Alice, newer.ID)
}

func TestUndoBlockedReasons(t *testing.T) {
	blocked := func(t *testing.T, b book, want string) {
		t.Helper()
		p := b.next(b.Alice)
		if p.Possible || p.Reason != want {
			t.Fatalf("preview = %+v, want %s", p, want)
		}
		_, err := b.Undo(ctx, b.Alice, p.ActionRef)
		code(t, err, "undo_blocked")
	}
	t.Run("locked", func(t *testing.T) {
		b := newBook(t)
		op := b.create(b.Alice, b.spend(b.Joint, "-20.00"))
		b.db.Lock(t, op.ID)
		blocked(t, b, "locked")
	})
	t.Run("closed", func(t *testing.T) {
		b := newBook(t)
		b.create(b.Alice, b.spend(b.Joint, "-500.00"))
		b.must(b.CloseAccount(ctx, b.Alice, b.Joint))
		blocked(t, b, "account_closed")
	})
	// Moved out of sight by someone else: the same words as any change.
	t.Run("moved away", func(t *testing.T) {
		b := newBook(t)
		op := b.create(b.Bruno, b.spend(b.Joint, "-1.00"))
		b.patch(b.Alice, op.ID, 1, ledger.OperationPatch{Account: &b.Private})
		p := b.next(b.Bruno)
		if p.Possible || p.Reason != "changed" || p.Operation.Account != b.Joint {
			t.Fatalf("preview = %+v", p)
		}
	})
}

// Bruno deletes what Alice entered and takes it back: it stays hers.
func TestUndoRestoresAuthor(t *testing.T) {
	b := newBook(t)
	op := b.create(b.Alice, b.spend(b.Joint, "-1.00"))
	b.remove(b.Bruno, op.ID, 1)
	b.undo(b.Bruno)
	if got := b.get(b.Bruno, op.ID); got.CreatedBy != b.Alice.User || got.Version != 3 {
		t.Fatalf("got = %+v", got)
	}
}

// A phone that sends twice at once: one write, two good answers.
func TestSentTwiceAtOnce(t *testing.T) {
	b := newBook(t)
	in := b.spend(b.Joint, "-1.00")
	in.Payee = "Twice"
	twice := func(f func() error) {
		t.Helper()
		var wg sync.WaitGroup
		var errs [2]error
		for i := range errs {
			wg.Go(func() { errs[i] = f() })
		}
		wg.Wait()
		b.must(errors.Join(errs[:]...))
	}
	twice(func() error { _, err := b.CreateOperation(ctx, b.Alice, in); return err })
	p := b.next(b.Alice)
	twice(func() error { _, err := b.Undo(ctx, b.Alice, p.ActionRef); return err })
	var operations, rows int
	b.must(b.db.Super.QueryRow(ctx, `SELECT (SELECT count(*) FROM talent.operation),
		(SELECT count(*) FROM talent.change_log WHERE object = 'operation')`).Scan(&operations, &rows))
	if operations != 0 || rows != 2 {
		t.Fatalf("%d operations, %d history rows", operations, rows)
	}
}

func (b book) remove(who store.Who, id uuid.UUID, version int) {
	b.t.Helper()
	_, err := b.DeleteOperation(ctx, who, id, version)
	b.must(err)
}

// drop is the refusal of a deletion.
func (b book) drop(who store.Who, id uuid.UUID, version int) error {
	_, err := b.DeleteOperation(ctx, who, id, version)
	return err
}

// sendThenLose: Alice sends 5.00 from her private account to the shared one, Bruno deletes the
// arrival, and Alice changes her departure, which no restored arrival would match any more.
func (b book) sendThenLose() (departure uuid.UUID) {
	b.t.Helper()
	in := ledger.TransferInput{ID: uuid.NewV7(), OutID: uuid.NewV7(), InID: uuid.NewV7(), From: b.Private, To: b.Joint,
		Sent: amount("CHF", "5.00"), Received: amount("CHF", "5.00"), Date: "2026-02-01"}
	b.transfer(b.Alice, in)
	b.remove(b.Bruno, in.InID, 1)
	m := amount("CHF", "-6.00")
	b.patch(b.Alice, in.OutID, 1, ledger.OperationPatch{Amount: &m})
	return in.OutID
}

// written is what a preview must leave as it was.
func (b book) written() (state string) {
	b.t.Helper()
	b.must(b.db.Super.QueryRow(ctx, `SELECT concat((SELECT sum(last_seq) FROM talent.space),
		' ', (SELECT count(*) FROM talent.change_log), ' ', (SELECT count(*) FROM talent.operation))`).Scan(&state))
	return state
}

// The preview runs what the undo runs, the checks on the side that the caller does not see included.
func TestUndoPreviewTriesTheUndo(t *testing.T) {
	b := newBook(t)
	departure := b.sendThenLose()
	before := b.written()
	p := b.next(b.Bruno)
	if p.Possible || p.Reason != "changed" || p.Action != "delete" || p.Restores != nil {
		t.Fatalf("preview = %+v", p)
	}
	if after := b.written(); after != before {
		t.Fatalf("the preview wrote: %s, then %s", before, after)
	}
	_, err := b.Undo(ctx, b.Bruno, p.ActionRef)
	code(t, err, "undo_blocked")
	// Alice takes her change back: the same action can be undone again.
	b.undo(b.Alice)
	if again := b.next(b.Bruno); !again.Possible || again.ActionRef != p.ActionRef {
		t.Fatalf("preview = %+v", again)
	}
	b.undo(b.Bruno)
	if got := b.get(b.Alice, departure); got.Transfer == nil || got.Transfer.State != "complete" {
		t.Fatalf("departure = %+v", got)
	}
}

// What the other side of a transfer refuses does not hold the older actions back.
func TestUndoPassesOverRefusedTransfer(t *testing.T) {
	b := newBook(t)
	older := b.create(b.Bruno, b.spend(b.Joint, "-1.00"))
	b.sendThenLose()
	p := b.next(b.Bruno)
	if !p.Possible || p.Operation.ID != older.ID {
		t.Fatalf("preview = %+v", p)
	}
	b.undo(b.Bruno)
	// Nothing older is left: the refused one shows, with its reason.
	if p := b.next(b.Bruno); p.Possible || p.Reason != "changed" || p.Action != "delete" {
		t.Fatalf("preview = %+v", p)
	}
}

// Moved away, deleted there, and that account deleted: nothing brings the operation back.
func TestUndoPassesOverDeletedElsewhere(t *testing.T) {
	b := newBook(t)
	older := b.create(b.Bruno, b.spend(b.Joint, "-1.00"))
	op := b.create(b.Bruno, b.spend(b.Joint, "-2.00"))
	account, err := b.CreateAccount(ctx, b.Alice, ledger.AccountInput{Name: "Short lived", Type: "cash", Currency: "CHF",
		OpeningBalance: amount("CHF", "0"), OpeningDate: "2026-01-01"})
	b.must(err)
	b.patch(b.Alice, op.ID, 1, ledger.OperationPatch{Account: &account.ID})
	b.remove(b.Alice, op.ID, 2)
	// While the account is there, the deletion can still be undone, and so can the move.
	if p := b.next(b.Bruno); p.Possible || p.Reason != "changed" || p.Operation.ID != op.ID {
		t.Fatalf("preview = %+v", p)
	}
	b.must(b.DeleteAccount(ctx, b.Alice, account.ID, false))
	if p := b.next(b.Bruno); !p.Possible || p.Operation.ID != older.ID {
		t.Fatalf("preview = %+v", p)
	}
}

// No category comes back under its id: an action that would need one is passed over, and so are the
// older ones on that operation, which only its undo would have freed.
func TestUndoPassesOverMissingCategory(t *testing.T) {
	b := newBook(t)
	older := b.create(b.Alice, b.spend(b.Joint, "-9.00"))
	b.patch(b.Alice, older.ID, 1, ledger.OperationPatch{Splits: []ledger.SplitInput{{Category: &b.Fees, Amount: amount("CHF", "-9.00")}}})
	b.undo(b.Alice)
	in := b.spend(b.Joint, "-1.00")
	in.Splits = []ledger.SplitInput{{Category: &b.Fees, Amount: amount("CHF", "-1.00")}}
	op := b.create(b.Alice, in)
	b.patch(b.Alice, op.ID, 1, ledger.OperationPatch{Splits: []ledger.SplitInput{{Category: &b.Food, Amount: amount("CHF", "-1.00")}}})
	b.patch(b.Alice, op.ID, 2, ledger.OperationPatch{Splits: []ledger.SplitInput{{Category: &b.Fees, Amount: amount("CHF", "-1.00")}}})
	b.must(b.DeleteCategory(ctx, b.Alice, b.Food, nil))
	if p := b.next(b.Alice); !p.Possible || p.Operation.ID != older.ID {
		t.Fatalf("preview = %+v", p)
	}
}

// validate puts op into a statement of its account and unlocks it: the mark of the statement
// stays, without any new version.
func (b book) validate(op ledger.Operation) {
	b.t.Helper()
	v := b.open(op.Account, january31("0"))
	_, err := b.Tick(ctx, b.Alice, v.ID, []uuid.UUID{op.ID}, true)
	b.must(err)
	v, err = b.GetStatement(ctx, b.Alice, v.ID)
	b.must(err)
	closing, err := amount("CHF", "0").Add(v.Gap.Neg())
	b.must(err)
	b.must(b.DropStatement(ctx, b.Alice, v.ID))
	v = b.open(op.Account, january31(closing.String()))
	_, err = b.Tick(ctx, b.Alice, v.ID, []uuid.UUID{op.ID}, true)
	b.must(err)
	_, err = b.CloseStatement(ctx, b.Alice, v.ID)
	b.must(err)
	_, err = b.UnlockStatement(ctx, b.Alice, v.ID)
	b.must(err)
}

func (b book) refusesUndo() {
	b.t.Helper()
	p := b.next(b.Alice)
	if p.Possible || p.Reason != "changed" {
		b.t.Fatalf("preview = %+v", p)
	}
	_, err := b.Undo(ctx, b.Alice, p.ActionRef)
	code(b.t, err, "undo_blocked")
}

// olderSpend is an action of Alice that nothing later touches.
func (b book) olderSpend() ledger.Operation {
	b.t.Helper()
	return b.create(b.Alice, b.spend(b.Joint, "-1.00"))
}

// passesTo checks that what a statement cleared for good is passed over for older.
func (b book) passesTo(older ledger.Operation) {
	b.t.Helper()
	if p := b.next(b.Alice); !p.Possible || p.Operation == nil || p.Operation.ID != older.ID {
		b.t.Fatalf("preview = %+v", p)
	}
	b.undo(b.Alice)
}

// What a statement has cleared since the action is not taken back, as it cannot be deleted: nothing
// brings such an action back, so the one before is offered.
func TestUndoAfterStatementCleared(t *testing.T) {
	in := func(b book) ledger.OperationInput {
		in := b.spend(b.Joint, "-10.00")
		in.BookedOn, in.OperatedOn = date("2026-01-10"), date("2026-01-10")
		return in
	}
	t.Run("operation", func(t *testing.T) {
		b := newBook(t)
		older := b.olderSpend()
		op := b.create(b.Alice, in(b))
		b.validate(op)
		b.passesTo(older)
		// With nothing older left, it shows with its reason.
		b.refusesUndo()
	})
	// Behind an edit that the mark refuses, the creation cannot come back either.
	t.Run("edited", func(t *testing.T) {
		b := newBook(t)
		older := b.olderSpend()
		op := b.create(b.Alice, in(b))
		payee := "Shop"
		op = b.patch(b.Alice, op.ID, op.Version, ledger.OperationPatch{Payee: &payee})
		b.validate(op)
		b.passesTo(older)
	})
	// A move writes two rows of one version: the mark still shows after the one it arrived by.
	t.Run("moved", func(t *testing.T) {
		b := newBook(t)
		older := b.olderSpend()
		op := b.create(b.Alice, in(b))
		op = b.patch(b.Alice, op.ID, op.Version, ledger.OperationPatch{Account: &b.Savings})
		b.validate(op)
		b.passesTo(older)
	})
	// Unmarked by hand and the unmarking undone, the mark is back.
	t.Run("unmarked", func(t *testing.T) {
		b := newBook(t)
		older := b.olderSpend()
		op := b.create(b.Alice, in(b))
		b.validate(op)
		b.move(b.Alice, b.get(b.Alice, op.ID), "unclear")
		b.undo(b.Alice)
		b.passesTo(older)
	})
	t.Run("movement", func(t *testing.T) {
		b, h := investBook(t)
		older := b.olderSpend()
		buy := b.trade(b.Alice, deal(h, "2026-01-10", "buy", "10", "105.00", ""))
		// Validated before securities lost their check: what is locked so still holds the undo.
		b.setType(b.Joint, "current")
		b.validate(b.get(b.Alice, *buy.Operation))
		b.setType(b.Joint, "invest")
		b.passesTo(older)
	})
	// The side of a planned transfer that an import confirms has no bank line of its own.
	t.Run("import", func(t *testing.T) {
		b := newBook(t)
		older := b.olderSpend()
		move := chf(b.Joint, b.Savings, "300.00")
		move.Date = "2026-01-05"
		b.at("2026-01-02T10:00:00Z").transfer(b.Alice, move)
		b.commit(b.Alice, b.onto(b.Alice, b.previewCSV(b.Alice, bankCSV("05.01.2026;Wire;-300.00;CHF")), b.Joint))
		other := b.get(b.Alice, move.InID)
		if other.State != "posted" || other.ClearedBy != nil {
			t.Fatalf("other = %+v", other)
		}
		b.validate(other)
		b.passesTo(older)
	})
}

// Cleared by the action itself, it is taken back whole.
func TestUndoOfAClearingAfterStatement(t *testing.T) {
	b := newBook(t)
	in := b.spend(b.Joint, "-10.00")
	in.BookedOn, in.OperatedOn = date("2026-01-10"), date("2026-01-10")
	op := b.move(b.Alice, b.create(b.Alice, in), "clear")
	b.validate(op)
	b.undo(b.Alice)
	if got := b.get(b.Alice, op.ID); got.ClearedBy != nil {
		t.Fatalf("got = %+v", got)
	}
}
