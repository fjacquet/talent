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
	r, err := b.Undo(ctx, who, p.Seq)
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
	if p := b.next(b.Alice); p.Possible || p.Seq != 0 || p.Reason != "nothing" {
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
		r, err := b.Undo(ctx, b.Alice, p.Seq)
		b.must(err)
		if len(r.Operations) != 1 || r.Operations[0].Version != 3 || r.Operations[0].Amount.String() != "-1.00" {
			t.Fatalf("result = %+v", r)
		}
	}
	// A seq that is neither the next one nor already undone.
	_, err := b.Undo(ctx, b.Alice, p.Seq+100)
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
	_, err := b.Undo(ctx, b.Alice, p.Seq)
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
	_, err := b.Undo(ctx, b.Alice, b.next(b.Bruno).Seq)
	code(t, err, "undo_outdated")
	b.undo(b.Alice)
	b.get(b.Alice, theirs.ID)
	if p := b.next(b.Chloe); p.Possible || p.Seq != 0 {
		t.Fatalf("Chloe = %+v", p)
	}
}

// A right taken away skips the actions that need it, and only those.
func TestUndoAfterAccessLost(t *testing.T) {
	b := newBook(t)
	b.must(b.SetAccess(ctx, b.Alice, b.Savings, b.Bruno.User, ledger.LevelEdit))
	older := b.create(b.Bruno, b.spend(b.Savings, "-1.00"))
	newer := b.create(b.Bruno, b.spend(b.Joint, "-20.00"))
	lost := b.next(b.Bruno).Seq
	for _, level := range []int{ledger.LevelRead, ledger.LevelNone} {
		b.must(b.SetAccess(ctx, b.Alice, b.Joint, b.Bruno.User, level))
		if p := b.next(b.Bruno); !p.Possible || p.Operation.ID != older.ID {
			t.Fatalf("level %d: %+v", level, p)
		}
		_, err := b.Undo(ctx, b.Bruno, lost)
		code(t, err, "undo_outdated")
	}
	b.must(b.SetAccess(ctx, b.Alice, b.Savings, b.Bruno.User, ledger.LevelNone))
	if p := b.next(b.Bruno); p.Possible || p.Seq != 0 || p.Reason != "nothing" {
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
		_, err := b.Undo(ctx, b.Alice, p.Seq)
		code(t, err, "undo_blocked")
	}
	t.Run("locked", func(t *testing.T) {
		b := newBook(t)
		op := b.create(b.Alice, b.spend(b.Joint, "-20.00"))
		_, err := b.db.Super.Exec(ctx, "UPDATE talent.operation SET statement_id = $1 WHERE id = $2", uuid.NewV7(), op.ID)
		b.must(err)
		blocked(t, b, "locked")
	})
	t.Run("closed", func(t *testing.T) {
		b := newBook(t)
		b.create(b.Alice, b.spend(b.Joint, "-500.00"))
		b.must(b.CloseAccount(ctx, b.Alice, b.Joint))
		blocked(t, b, "account_closed")
	})
	t.Run("category gone", func(t *testing.T) {
		b := newBook(t)
		op := b.create(b.Alice, b.spend(b.Joint, "-1.00"))
		b.patch(b.Alice, op.ID, 1, ledger.OperationPatch{Splits: []ledger.SplitInput{{Category: &b.Fees, Amount: amount("CHF", "-1.00")}}})
		b.must(b.DeleteCategory(ctx, b.Alice, b.Food, nil))
		blocked(t, b, "category_missing")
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
	twice(func() error { _, err := b.Undo(ctx, b.Alice, p.Seq); return err })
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
