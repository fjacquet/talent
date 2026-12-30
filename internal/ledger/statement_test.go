package ledger_test

import (
	"errors"
	"math/rand/v2"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/jackc/pgx/v5"
)

func january31(a string) ledger.StatementInput {
	return ledger.StatementInput{To: "2026-01-31", Closing: amount("CHF", a)}
}

func (b book) enter(account uuid.UUID, a, operated, booked string) ledger.Operation {
	b.t.Helper()
	in := ledger.OperationInput{ID: uuid.NewV7(), Account: account, Amount: amount("CHF", a)}
	if operated != "" {
		in.OperatedOn = (*ledger.Date)(&operated)
	}
	if booked != "" {
		in.BookedOn = (*ledger.Date)(&booked)
	}
	o, err := b.CreateOperation(ctx, b.Alice, in)
	b.must(err)
	return o
}

func (b book) open(account uuid.UUID, in ledger.StatementInput) ledger.StatementView {
	b.t.Helper()
	v, err := b.OpenStatement(ctx, b.Alice, account, in)
	b.must(err)
	return v
}

// openedBefore opens a draft on an account of securities as if it had not been one yet, which is how one
// that exists got there.
func (b book) openedBefore(account uuid.UUID, in ledger.StatementInput) ledger.StatementView {
	b.t.Helper()
	b.setType(account, "current")
	v := b.open(account, in)
	b.setType(account, "invest")
	return v
}

func (b book) setType(account uuid.UUID, kind string) {
	b.t.Helper()
	_, err := b.db.Super.Exec(ctx, "UPDATE talent.account SET type = $2 WHERE id = $1", account, kind)
	b.must(err)
}

// No new check of an account of securities; one that exists is still dropped or unlocked.
func TestNoStatementForSecurities(t *testing.T) {
	for _, skip := range []bool{false, true} {
		t.Run("skip="+strconv.FormatBool(skip), func(t *testing.T) {
			b := newBook(t)
			b.SkipAccessChecks = skip
			b.setType(b.Joint, "invest")
			_, err := b.OpenStatement(ctx, b.Alice, b.Joint, january31("500.00"))
			code(t, err, "statement_securities")
			// Who may not see the account learns nothing of its type.
			b.setType(b.Private, "invest")
			_, err = b.OpenStatement(ctx, b.Bruno, b.Private, january31("0"))
			if !errors.Is(err, ledger.ErrNotFound) {
				t.Errorf("out of sight: %v", err)
			}
			v := b.openedBefore(b.Joint, january31("510.00"))
			_, err = b.AdjustStatement(ctx, b.Alice, v.ID, v.Gap)
			code(t, err, "statement_securities")
			b.must(b.DropStatement(ctx, b.Alice, v.ID))
			v = b.openedBefore(b.Joint, january31("500.00"))
			_, err = b.CloseStatement(ctx, b.Alice, v.ID)
			b.must(err)
			_, err = b.UnlockStatement(ctx, b.Alice, v.ID)
			b.must(err)
			b.must(b.DropStatement(ctx, b.Alice, v.ID))
		})
	}
}

// The joint account opens at 500.00 on 2026-01-01.
func Test19StatementWithAGapIsNotValidated(t *testing.T) {
	b := newBook(t)
	rent := b.enter(b.Joint, "-100.00", "2026-01-05", "")
	v := b.open(b.Joint, january31("390.00"))
	if v.Opening.String() != "500.00" || v.From != "2026-01-01" || v.Gap.String() != "-110.00" || len(v.Lines) != 1 || v.Lines[0].Ticked {
		t.Fatalf("draft = %+v", v)
	}
	_, err := b.CloseStatement(ctx, b.Alice, v.ID)
	code(t, err, "statement_gap")
	v, err = b.Tick(ctx, b.Alice, v.ID, []uuid.UUID{rent.ID}, true)
	b.must(err)
	if v.Gap.String() != "-10.00" {
		t.Fatalf("gap = %s", v.Gap.String())
	}
	_, err = b.CloseStatement(ctx, b.Alice, v.ID)
	code(t, err, "statement_gap")
	if o := b.get(b.Alice, rent.ID); o.Status != "entered" || o.StatementID != nil {
		t.Fatalf("a refused validation locked %+v", o)
	}
	// Only for the figure that was seen.
	_, err = b.AdjustStatement(ctx, b.Alice, v.ID, amount("CHF", "-9.00"))
	code(t, err, "statement_changed")
	v, err = b.AdjustStatement(ctx, b.Alice, v.ID, v.Gap)
	b.must(err)
	if !v.Gap.Amount.IsZero() || len(v.Lines) != 2 || v.Lines[0].Operation.Splits[0].Kind != "adjustment" {
		t.Fatalf("adjusted = %+v", v)
	}
	v, err = b.CloseStatement(ctx, b.Alice, v.ID)
	b.must(err)
	if v.State != "done" || !v.CanUnlock || b.get(b.Alice, rent.ID).Status != "locked" {
		t.Fatalf("validated = %+v", v)
	}
}

func Test33EntryInAValidatedPeriod(t *testing.T) {
	b := newBook(t)
	op := b.enter(b.Joint, "-100.00", "2026-01-05", "")
	v := b.open(b.Joint, january31("400.00"))
	_, err := b.Tick(ctx, b.Alice, v.ID, []uuid.UUID{op.ID}, true)
	b.must(err)
	v, err = b.CloseStatement(ctx, b.Alice, v.ID)
	b.must(err)

	day := ledger.Date("2026-01-30")
	_, err = b.CreateOperation(ctx, b.Alice, ledger.OperationInput{ID: uuid.NewV7(), Account: b.Joint,
		Amount: amount("CHF", "-5.00"), BookedOn: &day})
	code(t, err, "period_locked")
	late := b.enter(b.Joint, "-5.00", "2026-01-30", "")
	// Its booking date cannot be put inside afterwards either, nor can one come from another account.
	_, err = b.UpdateOperation(ctx, b.Alice, late.ID, 1, ledger.OperationPatch{BookedOn: ledger.Set(&day)})
	code(t, err, "period_locked")
	other := b.enter(b.Private, "-5.00", "", "2026-01-30")
	_, err = b.UpdateOperation(ctx, b.Alice, other.ID, 1, ledger.OperationPatch{Account: &b.Joint})
	code(t, err, "period_locked")
	// The validated month has not moved, and the late one waits for the next.
	got, err := b.GetStatement(ctx, b.Alice, v.ID)
	b.must(err)
	if !got.Gap.Amount.IsZero() || got.Closing.String() != "400.00" || len(got.Lines) != 1 {
		t.Fatalf("validated = %+v", got)
	}
	next := b.open(b.Joint, ledger.StatementInput{To: "2026-02-28", Closing: amount("CHF", "395.00")})
	if next.Opening.String() != "400.00" || next.From != "2026-02-01" || len(next.Lines) != 1 || next.Lines[0].Operation.ID != late.ID {
		t.Fatalf("next = %+v", next)
	}
}

// Nothing but a holder unlocking changes what a validated statement holds, by any path.
func TestValidatedStatementHolds(t *testing.T) {
	b := newBook(t)
	bruno := b.Bruno
	lone := b.enter(b.Joint, "-100.00", "2026-01-05", "")
	move := chf(b.Joint, b.Savings, "30.00")
	move.Date = "2026-01-06"
	_, err := b.CreateTransfer(ctx, b.Alice, move)
	b.must(err)
	v := b.open(b.Joint, january31("370.00"))
	v, err = b.Tick(ctx, b.Alice, v.ID, []uuid.UUID{lone.ID, move.OutID}, true)
	b.must(err)
	v, err = b.CloseStatement(ctx, b.Alice, v.ID)
	b.must(err)
	locked := b.get(b.Alice, lone.ID)

	bigger := amount("CHF", "-101.00")
	_, err = b.UpdateOperation(ctx, b.Alice, lone.ID, locked.Version, ledger.OperationPatch{Amount: &bigger})
	code(t, err, "operation_locked")
	day := ledger.Date("2026-01-04")
	_, err = b.UpdateOperation(ctx, b.Alice, lone.ID, locked.Version, ledger.OperationPatch{OperatedOn: ledger.Set(&day)})
	code(t, err, "operation_locked")
	for _, action := range []string{"cancel", "unclear"} {
		_, err = b.Transition(ctx, b.Alice, lone.ID, locked.Version, action)
		code(t, err, "operation_locked")
	}
	_, err = b.DeleteOperation(ctx, b.Alice, lone.ID, locked.Version)
	code(t, err, "operation_locked")
	// The other side of the transfer goes alone; the locked one keeps its figures.
	_, err = b.DeleteOperation(ctx, b.Alice, move.InID, 1)
	b.must(err)
	if o := b.get(b.Alice, move.OutID); o.Amount.String() != "-30.00" || o.StatementID == nil {
		t.Fatalf("locked side = %+v", o)
	}
	note := "still allowed"
	_, err = b.UpdateOperation(ctx, b.Alice, lone.ID, locked.Version, ledger.OperationPatch{Note: &note})
	b.must(err)

	zero := amount("CHF", "400.00")
	_, err = b.UpdateAccount(ctx, b.Alice, b.Joint, ledger.AccountPatch{OpeningBalance: &zero})
	code(t, err, "opening_locked")
	later := "2026-01-02"
	_, err = b.UpdateAccount(ctx, b.Alice, b.Joint, ledger.AccountPatch{OpeningDate: &later})
	code(t, err, "opening_locked")
	euro, eurOpening := "EUR", amount("EUR", "0")
	_, err = b.UpdateAccount(ctx, b.Alice, b.Joint, ledger.AccountPatch{Currency: &euro, OpeningBalance: &eurOpening})
	if err == nil {
		t.Fatal("the currency of a validated statement changed")
	}
	preview, err := b.NextUndo(ctx, b.Alice)
	b.must(err)
	if preview.Possible {
		_, err = b.Undo(ctx, b.Alice, preview.ActionRef)
		b.must(err)
	}

	// The database alone, for an editor who speaks SQL: no path round the holder.
	for _, sql := range []string{
		"UPDATE operation SET statement_id = NULL WHERE statement_id = $1",
		"UPDATE statement SET state = 'draft', done_at = NULL, author_done = NULL WHERE id = $1",
		"UPDATE statement SET closing = 0 WHERE id = $1",
		"DELETE FROM statement WHERE id = $1",
	} {
		if err := b.db.App.Write(ctx, bruno, sqlOf(sql, v.ID)); err == nil {
			t.Fatalf("an editor could: %s", sql)
		}
	}
	// Nor for the holder, beyond unlocking.
	for _, sql := range []string{
		"UPDATE operation SET statement_id = NULL WHERE statement_id = $1",
		"UPDATE operation SET amount = amount * 2 WHERE statement_id = $1",
		"UPDATE statement SET closing = 0 WHERE id = $1",
		"DELETE FROM statement WHERE id = $1",
	} {
		if err := b.db.App.Write(ctx, b.Alice, sqlOf(sql, v.ID)); err == nil {
			t.Fatalf("a holder could: %s", sql)
		}
	}
	_, err = b.UnlockStatement(ctx, bruno, v.ID)
	code(t, err, "forbidden")
	got, err := b.GetStatement(ctx, b.Alice, v.ID)
	b.must(err)
	if !got.Gap.Amount.IsZero() || len(got.Lines) != 2 || got.State != "done" {
		t.Fatalf("validated = %+v", got)
	}

	// Latest first, then what was ticked is ticked again, and pointed.
	second := b.open(b.Joint, ledger.StatementInput{To: "2026-02-28", Closing: amount("CHF", "370.00")})
	second, err = b.CloseStatement(ctx, b.Alice, second.ID)
	b.must(err)
	_, err = b.UnlockStatement(ctx, b.Alice, v.ID)
	code(t, err, "statement_not_last")
	_, err = b.UnlockStatement(ctx, b.Alice, second.ID)
	b.must(err)
	_, err = b.UnlockStatement(ctx, b.Alice, v.ID)
	code(t, err, "statement_draft")
	b.must(b.DropStatement(ctx, b.Alice, second.ID))
	draft, err := b.UnlockStatement(ctx, b.Alice, v.ID)
	b.must(err)
	if draft.State != "draft" || !draft.Gap.Amount.IsZero() || b.get(b.Alice, lone.ID).Status != "cleared" {
		t.Fatalf("unlocked = %+v, %+v", draft, b.get(b.Alice, lone.ID))
	}
}

// An operation booked in a validated period and left out of the statement could neither come back nor
// be entered again: it does not go either, short of unlocking.
func TestNothingLeavesAValidatedPeriod(t *testing.T) {
	b := newBook(t)
	day := ledger.Date("2026-01-10")
	in := b.spend(b.Joint, "-20.00")
	in.OperatedOn, in.BookedOn = &day, &day
	left := b.create(b.Alice, in)
	v := b.open(b.Joint, january31("500.00"))
	_, err := b.CloseStatement(ctx, b.Alice, v.ID)
	b.must(err)
	_, err = b.DeleteOperation(ctx, b.Alice, left.ID, 1)
	code(t, err, "operation_locked")
	_, err = b.Transition(ctx, b.Alice, left.ID, 1, "cancel")
	code(t, err, "operation_locked")
	_, err = b.UnlockStatement(ctx, b.Alice, v.ID)
	b.must(err)
	_, err = b.DeleteOperation(ctx, b.Alice, left.ID, 1)
	b.must(err)
}

func TestAccountWithStatements(t *testing.T) {
	b := newBook(t)
	a, err := b.CreateAccount(ctx, b.Alice, cash("CHF", "0"))
	b.must(err)
	b.open(a.ID, january31("0"))
	b.must(b.DeleteAccount(ctx, b.Alice, a.ID, false)) // a draft goes with it
	a, err = b.CreateAccount(ctx, b.Alice, cash("CHF", "0"))
	b.must(err)
	v := b.open(a.ID, january31("0"))
	_, err = b.CloseStatement(ctx, b.Alice, v.ID)
	b.must(err)
	code(t, b.DeleteAccount(ctx, b.Alice, a.ID, false), "account_in_use")
	b.must(b.CloseAccount(ctx, b.Alice, a.ID))
	_, err = b.UnlockStatement(ctx, b.Alice, v.ID)
	code(t, err, "account_closed")
	_, err = b.OpenStatement(ctx, b.Alice, a.ID, ledger.StatementInput{To: "2026-02-28", Closing: amount("CHF", "0")})
	code(t, err, "account_closed")
	b.must(b.DeleteAccount(ctx, b.Alice, a.ID, true)) // closed and validated: force takes both

	// Several validated statements, with operations in them.
	left := b.enter(b.Joint, "-20.00", "2026-01-10", "2026-01-10")
	v = b.open(b.Joint, january31("480.00"))
	_, err = b.Tick(ctx, b.Alice, v.ID, []uuid.UUID{left.ID}, true)
	b.must(err)
	_, err = b.CloseStatement(ctx, b.Alice, v.ID)
	b.must(err)
	v = b.open(b.Joint, ledger.StatementInput{To: "2026-02-28", Closing: amount("CHF", "480.00")})
	_, err = b.CloseStatement(ctx, b.Alice, v.ID)
	b.must(err)
	b.must(b.DeleteAccount(ctx, b.Alice, b.Joint, true))
}

// Cash is counted: every entry up to the day is in the count, and the gap is an adjustment.
func TestCountedCash(t *testing.T) {
	b := newBook(t)
	a, err := b.CreateAccount(ctx, b.Alice, cash("CHF", "100.00"))
	b.must(err)
	b.enter(a.ID, "-30.00", "2026-01-10", "")
	v := b.open(a.ID, january31("65.00"))
	if v.Gap.String() != "-5.00" || !v.Lines[0].Ticked {
		t.Fatalf("count = %+v", v)
	}
	v, err = b.AdjustStatement(ctx, b.Alice, v.ID, v.Gap)
	b.must(err)
	_, err = b.CloseStatement(ctx, b.Alice, v.ID)
	b.must(err)
	if got := b.balance(b.Alice, a.ID); got != "65.00" {
		t.Fatalf("balance = %s", got)
	}
}

func TestStatementAndBank(t *testing.T) {
	b := newBook(t)
	p, _ := b.load(b.Alice, camt(ibanJoint, 100000, 1, 31, january))
	account := *p.Accounts[0].Account
	list, err := b.Statements(ctx, b.Alice, account)
	b.must(err)
	if list.Proposal == nil || list.Proposal.To != "2026-01-31" || list.Proposal.Closing.String() != "1150.00" || list.Proposal.Missing {
		t.Fatalf("proposal = %+v", list.Proposal)
	}
	v := b.open(account, ledger.StatementInput{To: "2026-01-31", Closing: list.Proposal.Closing})
	// What the bank links is ticked.
	if !v.Gap.Amount.IsZero() || len(v.Lines) != 3 || !v.Lines[0].Ticked || len(v.Unlinked) != 0 {
		t.Fatalf("draft = %+v", v)
	}
	// Each operation comes with the lines of the bank on it, for the two to be shown side by side.
	for _, i := range v.Lines {
		if len(i.Lines) != 1 || i.Lines[0].Amount.String() != i.Operation.Amount.String() ||
			i.Lines[0].Total.String() != i.Operation.Amount.String() {
			t.Fatalf("lines of the bank = %+v", i)
		}
	}
	// A line no operation accounts for blocks, whatever the gap.
	b.exec(b.Alice, "DELETE FROM allocation WHERE operation_id = $1", v.Lines[0].Operation.ID)
	v, err = b.GetStatement(ctx, b.Alice, v.ID)
	b.must(err)
	v, err = b.Tick(ctx, b.Alice, v.ID, []uuid.UUID{v.Lines[0].Operation.ID}, true)
	b.must(err)
	if len(v.Unlinked) != 1 || v.Unlinked[0].ID == uuid.Nil() || v.Unlinked[0].Left.String() != v.Unlinked[0].Amount.String() {
		t.Fatalf("unlinked = %+v", v.Unlinked)
	}
	_, err = b.CloseStatement(ctx, b.Alice, v.ID)
	code(t, err, "statement_lines")
	// A part link blocks too.
	b.exec(b.Alice, `INSERT INTO allocation (space_id, line_id, operation_id, account_id, currency, amount, method, author)
		SELECT l.space_id, l.id, $1, l.account_id, l.currency, round(l.amount / 2, 2), 'manual', $2 FROM bank_line l WHERE l.amount = 300`,
		v.Lines[0].Operation.ID, b.Alice.User)
	_, err = b.CloseStatement(ctx, b.Alice, v.ID)
	code(t, err, "statement_partial")

	b = newBook(t)
	p, r := b.load(b.Alice, camt(ibanJoint, 100000, 1, 31, january))
	account = *p.Accounts[0].Account
	v = b.open(account, ledger.StatementInput{To: "2026-01-31", Closing: amount("CHF", "1150.00")})
	_, err = b.CloseStatement(ctx, b.Alice, v.ID)
	b.must(err)
	code(t, b.UndoImport(ctx, b.Alice, r.ID), "undo_locked")
	// A later file that books something inside the validated period: that row alone is refused.
	more := append(slices.Clone(january), bankEntry{15, -700, "R9", "LATE"})
	again := b.preview(b.Alice, camt(ibanJoint, 100000, 1, 31, more))
	want(t, decisions(again), "known", "known", "known", "rejected:period_locked")
	b.commit(b.Alice, again)
	if b.balance(b.Alice, account) != "1150.00" {
		t.Fatal("the validated period moved")
	}
	// A file that does not start where the last statement ended.
	feb := []byte(strings.NewReplacer("2026-01-", "2026-02-").Replace(string(camt(ibanJoint, 200000, 1, 28, []bankEntry{{3, -100, "F1", "X"}}))))
	b.commit(b.Alice, b.preview(b.Alice, feb))
	list, err = b.Statements(ctx, b.Alice, account)
	b.must(err)
	if list.Proposal == nil || !list.Proposal.Missing {
		t.Fatalf("proposal = %+v", list.Proposal)
	}
}

// History added before the opening, with a statement validated, keeps what the statement starts from.
func TestHistoryBeforeAValidatedStatement(t *testing.T) {
	b := newBook(t)
	later := []bankEntry{{3, -1000, "A", "EARLY"}, {20, -2000, "B", "LATE"}}
	p, _ := b.load(b.Alice, camt(ibanJoint, 100000, 15, 31, later))
	account := *p.Accounts[0].Account
	v := b.open(account, ledger.StatementInput{To: "2026-01-31", Closing: amount("CHF", "970.00")})
	_, err := b.CloseStatement(ctx, b.Alice, v.ID)
	b.must(err)
	_, r := b.load(b.Alice, camt(ibanJoint, 100000, 1, 14, later))
	if a := find(t, b.accounts(b.Alice), account); r.Added != 1 || a.OpeningDate != "2026-01-01" || a.Balance.String() != "970.00" {
		t.Fatalf("history = %+v, %+v", r, a)
	}
	got, err := b.GetStatement(ctx, b.Alice, v.ID)
	b.must(err)
	if got.Opening.String() != "990.00" || !got.Gap.Amount.IsZero() {
		t.Fatalf("validated = %+v", got)
	}
	// What was added before is what the statement starts from: it cannot be removed or changed.
	page, err := b.ListOperations(ctx, b.Alice, ledger.ListFilter{Account: &account, To: "2026-01-14"})
	b.must(err)
	old := page.Operations[0]
	bigger := amount("CHF", "-11.00")
	b.exec(b.Alice, "DELETE FROM allocation WHERE operation_id = $1", old.ID)
	_, err = b.UpdateOperation(ctx, b.Alice, old.ID, old.Version, ledger.OperationPatch{Amount: &bigger})
	code(t, err, "period_locked")
}

func TestTwoValidateAtOnce(t *testing.T) {
	b := newBook(t)
	v := b.open(b.Joint, january31("500.00"))
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = b.CloseStatement(ctx, b.Alice, v.ID)
		}()
	}
	wg.Wait()
	if (errs[0] == nil) == (errs[1] == nil) {
		t.Fatalf("errors = %v", errs)
	}
	for _, err := range errs {
		if err != nil {
			code(t, err, "statement_done")
		}
	}
}

// Entries, imports, ticks, validations and unlockings in any order: every validated statement keeps
// the golden rule, and they follow each other from the opening.
func TestRandomStatements(t *testing.T) {
	seed := rand.Uint64()
	if s, err := strconv.ParseUint(os.Getenv("TALENT_SEED"), 10, 64); err == nil {
		seed = s
	}
	t.Logf("TALENT_SEED=%d", seed)
	r := rand.New(rand.NewPCG(seed, 0))
	b := newBook(t)
	day := func() string { return "2026-0" + strconv.Itoa(1+r.IntN(4)) + "-" + strconv.Itoa(10+r.IntN(18)) }
	var ids, statements []uuid.UUID
	validated, unlocked, refs := 0, 0, 0
	for step := range 600 {
		pick := func(list []uuid.UUID) uuid.UUID {
			if len(list) == 0 {
				return uuid.Nil()
			}
			return list[r.IntN(len(list))]
		}
		draft, last := uuid.Nil(), uuid.Nil()
		list, err := b.Statements(ctx, b.Alice, b.Joint)
		b.must(err)
		for _, s := range list.Statements {
			if s.State == "draft" {
				draft = s.ID
			} else if last == uuid.Nil() {
				last = s.ID
			}
		}
		value := amount("CHF", strconv.Itoa(r.IntN(100)-50)+".00")
		switch kind := r.IntN(12); kind {
		case 0, 1:
			booked, operated := ledger.Date(day()), ledger.Date(day())
			in := ledger.OperationInput{ID: uuid.NewV7(), Account: b.Joint, Amount: value, OperatedOn: &operated}
			if r.IntN(2) == 0 {
				in.BookedOn = &booked
			}
			var o ledger.Operation
			if o, err = b.CreateOperation(ctx, b.Alice, in); err == nil {
				ids = append(ids, o.ID)
			}
		case 2, 3:
			var o ledger.Operation
			if o, err = b.GetOperation(ctx, b.Alice, pick(ids)); err != nil {
				continue
			}
			switch r.IntN(4) {
			case 0:
				_, err = b.UpdateOperation(ctx, b.Alice, o.ID, o.Version, ledger.OperationPatch{Amount: &value})
			case 1:
				d := ledger.Date(day())
				_, err = b.UpdateOperation(ctx, b.Alice, o.ID, o.Version, ledger.OperationPatch{BookedOn: ledger.Set(&d)})
			case 2:
				_, err = b.DeleteOperation(ctx, b.Alice, o.ID, o.Version)
			default:
				_, err = b.Transition(ctx, b.Alice, o.ID, o.Version, []string{"cancel", "restore", "clear", "unclear"}[r.IntN(4)])
			}
		case 4:
			if next, e := b.NextUndo(ctx, b.Alice); e == nil && next.Possible {
				_, err = b.Undo(ctx, b.Alice, next.ActionRef)
			}
		case 5:
			// A bank file of a month, with its own balances: an import moves the opening back or not.
			month := "2026-0" + strconv.Itoa(1+r.IntN(4)) + "-"
			file := []byte(strings.ReplaceAll(string(camt(ibanJoint, 50000, 1, 28,
				[]bankEntry{{10 + r.IntN(18), r.IntN(2000) - 1000, "S" + strconv.Itoa(refs), "X"}})), "2026-01-", month))
			refs++
			b.exec(b.Alice, "UPDATE account_private SET iban = $2 WHERE account_id = $1", b.Joint, ibanJoint)
			p := b.preview(b.Alice, file)
			_, err = b.CommitImport(ctx, b.Alice, p.Digest)
		case 6, 7:
			if draft == uuid.Nil() {
				_, err = b.OpenStatement(ctx, b.Alice, b.Joint, ledger.StatementInput{To: day(), Closing: value})
				break
			}
			var v ledger.StatementView
			if v, err = b.GetStatement(ctx, b.Alice, draft); err != nil {
				break
			}
			if len(v.Lines) > 0 && r.IntN(3) > 0 {
				_, err = b.Tick(ctx, b.Alice, draft, []uuid.UUID{v.Lines[r.IntN(len(v.Lines))].Operation.ID}, r.IntN(3) > 0)
			} else if !v.Gap.Amount.IsZero() {
				var o ledger.StatementView
				o, err = b.AdjustStatement(ctx, b.Alice, draft, v.Gap)
				if err == nil {
					ids = append(ids, o.Lines[0].Operation.ID)
				}
			}
		case 8, 9:
			if draft != uuid.Nil() {
				if _, err = b.CloseStatement(ctx, b.Alice, draft); err == nil {
					validated++
					statements = append(statements, draft)
				}
			}
		case 10:
			id := last
			if r.IntN(2) == 0 && len(statements) > 0 {
				id = pick(statements)
			}
			if id != uuid.Nil() {
				if _, err = b.UnlockStatement(ctx, b.Alice, id); err == nil {
					unlocked++
				}
			}
		case 11:
			if draft != uuid.Nil() && r.IntN(3) == 0 {
				err = b.DropStatement(ctx, b.Alice, draft)
			}
		}
		// A refusal is fine; a failure without a code is not.
		if err != nil && strings.Contains(err.Error(), " ") {
			t.Fatalf("step %d: %v", step, err)
		}
		var broken int
		b.must(b.db.Super.QueryRow(ctx, `SELECT count(*) FROM (
			SELECT s.*, lag(closing) OVER (ORDER BY to_on) AS previous, min(from_on) OVER () AS first
			FROM talent.statement s WHERE account_id = $1 AND state = 'done') s
			WHERE closing <> opening + coalesce((SELECT sum(amount) FROM talent.operation WHERE statement_id = s.id), 0)
			OR opening <> coalesce(previous, (SELECT opening_balance + coalesce((SELECT sum(amount) FROM talent.operation
				WHERE account_id = $1 AND state = 'posted' AND booked_on < s.first), 0)
				FROM talent.account_private WHERE account_id = $1))`, b.Joint).Scan(&broken))
		if broken != 0 {
			t.Fatalf("step %d: %d validated statements no longer hold", step, broken)
		}
	}
	t.Logf("%d validated, %d unlocked", validated, unlocked)
	if validated < 3 || unlocked < 1 {
		t.Fatalf("too little happened: %d validated, %d unlocked", validated, unlocked)
	}
}

func sqlOf(sql string, args ...any) func(pgx.Tx) error {
	return func(tx pgx.Tx) error { _, err := tx.Exec(ctx, sql, args...); return err }
}
