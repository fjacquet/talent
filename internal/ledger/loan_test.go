package ledger_test

import (
	"errors"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/store"
)

// loan opens a loan of 10 000 CHF of Alice, 12 % in ten monthly instalments from February 2026.
func (b book) loan(paying *uuid.UUID) uuid.UUID {
	b.t.Helper()
	a, err := b.CreateAccount(ctx, b.Alice, ledger.AccountInput{Name: "Loan", Type: "loan", Currency: "CHF",
		OpeningBalance: amount("CHF", "-10000.00"), OpeningDate: "2026-01-15"})
	b.must(err)
	b.must(b.SetLoan(ctx, b.Alice, a.ID, ledger.LoanInput{Kind: "fixed", Every: 1, FirstOn: "2026-02-01", Count: 10,
		Insurance: amount("CHF", "5.00"), Rates: []ledger.LoanRate{{From: "2026-01-01", Rate: "12"}},
		InterestCategory: &b.Fees, Paying: ledger.Set(paying)}))
	return a.ID
}

func (b book) loanView(who store.Who, id uuid.UUID) ledger.LoanView {
	b.t.Helper()
	v, err := b.Loan(ctx, who, id)
	b.must(err)
	return v
}

func (b book) due(who store.Who) []ledger.LoanDue {
	b.t.Helper()
	todo, err := b.Todo(ctx, who)
	b.must(err)
	return todo.Loans
}

// instalment is the first one, as the table proposes it.
func instalment(from uuid.UUID, v ledger.LoanView) ledger.InstalmentInput {
	r := v.Rows[0]
	return ledger.InstalmentInput{Day: ledger.Date(r.Day), Date: ledger.Date(r.Day), Paid: r.Payment, Interest: r.Interest,
		Insurance: r.Insurance, ExpenseID: uuid.NewV7(), ID: uuid.NewV7(), OutID: uuid.NewV7(), InID: uuid.NewV7(), From: from}
}

func TestInstalmentRecordedUndoneDeleted(t *testing.T) {
	b := newBook(t)
	id := b.loan(&b.Joint)
	v := b.loanView(b.Alice, id)
	// 10000 at 1 % a month over 10: 1055.82, plus 5 of insurance.
	if v.Capital.String() != "10000.00" || len(v.Rows) != 10 || v.Rows[0].Payment.String() != "1060.82" ||
		v.EndOn != "2026-11-01" || v.InterestLeft == nil || *v.Terms.Paying != b.Joint {
		t.Fatalf("view = %+v", v)
	}
	if due := b.due(b.Alice); len(due) != 1 || due[0].Day != "2026-02-01" {
		t.Fatalf("due = %+v", due)
	}
	in := instalment(b.Joint, v)
	got, err := b.RecordInstalment(ctx, b.Alice, id, in)
	b.must(err)
	if len(got.Operations) != 3 || b.shape(got.Operations[2]) != "category -100.00 fees, category -5.00" {
		t.Fatalf("recorded = %+v", got)
	}
	after := b.loanView(b.Alice, id)
	// The capital paid back is what remains of the instalment.
	if after.Capital.String() != "9044.18" || len(after.Rows) != 9 || after.Rows[0].Day != "2026-03-01" {
		t.Fatalf("after = %+v", after)
	}
	// Sent again: nothing more is written. Other ids for the same day are refused.
	again, err := b.RecordInstalment(ctx, b.Alice, id, in)
	b.must(err)
	if !again.Replayed() || b.loanView(b.Alice, id).Capital.String() != "9044.18" {
		t.Fatal("sent again")
	}
	var clash *ledger.ErrConflict
	if _, err := b.RecordInstalment(ctx, b.Alice, id, instalment(b.Joint, v)); !errors.As(err, &clash) || clash.Code != "loan_recorded" {
		t.Fatalf("twice: %v", err)
	}
	// One undo takes all three back, and the instalment is due again.
	b.undo(b.Alice)
	if x := b.loanView(b.Alice, id); x.Capital.String() != "10000.00" || len(x.Rows) != 10 {
		t.Fatalf("undone = %+v", x)
	}

	// Deleting the transfer makes it due again; recording again does not spend the interest twice.
	in = instalment(b.Joint, v)
	got, err = b.RecordInstalment(ctx, b.Alice, id, in)
	b.must(err)
	_, err = b.DeleteOperation(ctx, b.Alice, in.InID, 1)
	b.must(err)
	x := b.loanView(b.Alice, id)
	if len(x.Rows) != 10 {
		t.Fatalf("deleted = %+v", x)
	}
	_, err = b.RecordInstalment(ctx, b.Alice, id, instalment(b.Joint, v))
	b.must(err)
	if c := b.loanView(b.Alice, id).Capital.String(); c != "9044.18" {
		t.Fatal(c)
	}
}

// The bank has brought the transfer already: only the interest is written, and undone.
func TestInstalmentOfATransferThatExists(t *testing.T) {
	b := newBook(t)
	id := b.loan(nil)
	tr := b.transfer(b.Alice, chf(b.Joint, id, "1060.82"))
	arrival := tr.Operations[1].ID
	v := b.loanView(b.Alice, id)
	if len(v.Transfers) != 1 || v.Transfers[0].ID != arrival {
		t.Fatalf("transfers = %+v", v.Transfers)
	}
	in := ledger.InstalmentInput{Day: "2026-02-01", Date: "2026-02-01", Paid: amount("CHF", "0.00"),
		Interest: amount("CHF", "100.00"), Insurance: amount("CHF", "5.00"), ExpenseID: uuid.NewV7(), Existing: arrival}
	got, err := b.RecordInstalment(ctx, b.Alice, id, in)
	b.must(err)
	if len(got.Operations) != 2 {
		t.Fatalf("recorded = %+v", got)
	}
	if x := b.loanView(b.Alice, id); x.Capital.String() != "9044.18" || len(x.Rows) != 9 || len(x.Transfers) != 0 {
		t.Fatalf("after = %+v", x)
	}
	b.undo(b.Alice)
	if x := b.loanView(b.Alice, id); x.Capital.String() != "8939.18" || len(x.Rows) != 10 {
		t.Fatalf("undone = %+v", x)
	}
}

func TestLoanAndThePayingAccountOutOfSight(t *testing.T) {
	for _, skip := range []bool{false, true} {
		b := newBook(t)
		b.SkipAccessChecks = skip
		id := b.loan(&b.Private)
		b.must(b.SetAccess(ctx, b.Alice, id, b.Bruno.User, ledger.LevelHolder))
		v := b.loanView(b.Bruno, id)
		if v.Terms == nil || v.Terms.Paying != nil {
			t.Fatalf("%v: paying = %v", skip, v.Terms)
		}
		// Recording from an account that one does not see answers as if it did not exist.
		if _, err := b.RecordInstalment(ctx, b.Bruno, id, instalment(b.Private, v)); !errors.Is(err, ledger.ErrNotFound) {
			t.Fatalf("%v: %v", skip, err)
		}
		// Saving the terms, with an account of one's own or with none, leaves that of another alone.
		input := ledger.LoanInput{Kind: "interest", Every: 1, FirstOn: "2026-02-01", Insurance: amount("CHF", "0.00"),
			Rates: []ledger.LoanRate{{From: "2026-01-01", Rate: "2"}}}
		for _, payer := range []ledger.Nullable[uuid.UUID]{ledger.Set[uuid.UUID](nil), ledger.Set(&b.Joint), ledger.Set[uuid.UUID](nil)} {
			input.Paying = payer
			b.must(b.SetLoan(ctx, b.Bruno, id, input))
		}
		if p := b.loanView(b.Alice, id).Terms.Paying; p == nil || *p != b.Private {
			t.Fatalf("%v: Alice's = %v", skip, p)
		}
		// Changing needs what changing the account needs.
		if err := b.SetLoan(ctx, b.Chloe, id, input); !errors.Is(err, ledger.ErrNotFound) {
			t.Fatalf("%v: %v", skip, err)
		}
	}
}

func TestLoanTermsGoWithTheCurrency(t *testing.T) {
	b := newBook(t)
	id := b.loan(nil)
	yen, opened := "JPY", amount("JPY", "-1000")
	_, err := b.UpdateAccount(ctx, b.Alice, id, ledger.AccountPatch{Currency: &yen, OpeningBalance: &opened})
	b.must(err)
	if v := b.loanView(b.Alice, id); v.Terms != nil || v.Capital.String() != "1000" {
		t.Fatalf("view = %+v", v)
	}
}

// Bruno replaces the category of a loan that he does not see.
func TestReplacingACategoryMovesTheLoansOn(t *testing.T) {
	b := newBook(t)
	id := b.loan(nil)
	b.must(b.DeleteCategory(ctx, b.Bruno, b.Fees, &b.Food))
	if c := b.loanView(b.Alice, id).Terms.InterestCategory; c == nil || *c != b.Food {
		t.Fatalf("category = %v", c)
	}
	b.must(b.DeleteCategory(ctx, b.Bruno, b.Food, nil))
	if c := b.loanView(b.Alice, id).Terms.InterestCategory; c != nil {
		t.Fatalf("category = %v", c)
	}
}
