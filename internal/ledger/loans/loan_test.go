package loans_test

import (
	"context"
	"errors"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/loans"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/store"
)

var ctx = context.Background()

// loan opens a loan of 10 000 CHF of Alice, 12 % in ten monthly instalments from February 2026.
func loan(b ledgertest.Book, paying *uuid.UUID) uuid.UUID {
	b.T.Helper()
	a, err := b.Accounts.CreateAccount(ctx, b.Alice, accounts.AccountInput{Name: "Loan", Type: "loan", Currency: "CHF",
		OpeningBalance: ledgertest.Amount("CHF", "-10000.00"), OpeningDate: "2026-01-15"})
	b.Must(err)
	b.Must(b.Loans.SetLoan(ctx, b.Alice, a.ID, loans.LoanInput{Kind: "fixed", Every: 1, FirstOn: "2026-02-01", Count: 10,
		Insurance: ledgertest.Amount("CHF", "5.00"), Rates: []loans.LoanRate{{From: "2026-01-01", Rate: "12"}},
		InterestCategory: &b.Fees, Paying: entries.Set(paying)}))
	return a.ID
}

func due(b ledgertest.Book, who store.Who) []loans.LoanDue {
	b.T.Helper()
	todo, err := b.Todo(ctx, who)
	b.Must(err)
	return todo.Loans
}

func TestInstalmentRecordedUndoneDeleted(t *testing.T) {
	b := ledgertest.New(t)
	id := loan(b, &b.Joint)
	v := b.LoanView(b.Alice, id)
	// 10000 at 1 % a month over 10: 1055.82, plus 5 of insurance.
	if v.Capital.String() != "10000.00" || len(v.Rows) != 10 || v.Rows[0].Payment.String() != "1060.82" ||
		v.EndOn != "2026-11-01" || v.InterestLeft == nil || *v.Terms.Paying != b.Joint {
		t.Fatalf("view = %+v", v)
	}
	if due := due(b, b.Alice); len(due) != 1 || due[0].Day != "2026-02-01" {
		t.Fatalf("due = %+v", due)
	}
	in := ledgertest.Instalment(b.Joint, v)
	got, err := b.Loans.RecordInstalment(ctx, b.Alice, id, in)
	b.Must(err)
	if len(got.Operations) != 3 || b.Shape(got.Operations[2]) != "category -100.00 fees, category -5.00" {
		t.Fatalf("recorded = %+v", got)
	}
	after := b.LoanView(b.Alice, id)
	// The capital paid back is what remains of the instalment.
	if after.Capital.String() != "9044.18" || len(after.Rows) != 9 || after.Rows[0].Day != "2026-03-01" {
		t.Fatalf("after = %+v", after)
	}
	// Sent again: nothing more is written. Other ids for the same day are refused.
	again, err := b.Loans.RecordInstalment(ctx, b.Alice, id, in)
	b.Must(err)
	if !again.Replayed() || b.LoanView(b.Alice, id).Capital.String() != "9044.18" {
		t.Fatal("sent again")
	}
	var clash *terms.ErrConflict
	if _, err := b.Loans.RecordInstalment(ctx, b.Alice, id, ledgertest.Instalment(b.Joint, v)); !errors.As(err, &clash) || clash.Code != "loan_recorded" {
		t.Fatalf("twice: %v", err)
	}
	// One undo takes all three back, and the instalment is due again.
	b.MustUndo(b.Alice)
	if x := b.LoanView(b.Alice, id); x.Capital.String() != "10000.00" || len(x.Rows) != 10 {
		t.Fatalf("undone = %+v", x)
	}

	// Deleting the transfer makes it due again; recording again does not spend the interest twice.
	in = ledgertest.Instalment(b.Joint, v)
	got, err = b.Loans.RecordInstalment(ctx, b.Alice, id, in)
	b.Must(err)
	_, err = b.Entries.DeleteOperation(ctx, b.Alice, in.InID, 1)
	b.Must(err)
	x := b.LoanView(b.Alice, id)
	if len(x.Rows) != 10 {
		t.Fatalf("deleted = %+v", x)
	}
	_, err = b.Loans.RecordInstalment(ctx, b.Alice, id, ledgertest.Instalment(b.Joint, v))
	b.Must(err)
	if c := b.LoanView(b.Alice, id).Capital.String(); c != "9044.18" {
		t.Fatal(c)
	}
}

// The bank has brought the transfer already: only the interest is written, and undone.
func TestInstalmentOfATransferThatExists(t *testing.T) {
	b := ledgertest.New(t)
	id := loan(b, nil)
	tr := b.Transfer(b.Alice, ledgertest.Chf(b.Joint, id, "1060.82"))
	arrival := tr.Operations[1].ID
	v := b.LoanView(b.Alice, id)
	if len(v.Transfers) != 1 || v.Transfers[0].ID != arrival {
		t.Fatalf("transfers = %+v", v.Transfers)
	}
	in := loans.InstalmentInput{Day: "2026-02-01", Date: "2026-02-01", Paid: ledgertest.Amount("CHF", "0.00"),
		Interest: ledgertest.Amount("CHF", "100.00"), Insurance: ledgertest.Amount("CHF", "5.00"), ExpenseID: uuid.NewV7(), Existing: arrival}
	got, err := b.Loans.RecordInstalment(ctx, b.Alice, id, in)
	b.Must(err)
	if len(got.Operations) != 2 {
		t.Fatalf("recorded = %+v", got)
	}
	if x := b.LoanView(b.Alice, id); x.Capital.String() != "9044.18" || len(x.Rows) != 9 || len(x.Transfers) != 0 {
		t.Fatalf("after = %+v", x)
	}
	b.MustUndo(b.Alice)
	if x := b.LoanView(b.Alice, id); x.Capital.String() != "8939.18" || len(x.Rows) != 10 {
		t.Fatalf("undone = %+v", x)
	}
}

func TestLoanAndThePayingAccountOutOfSight(t *testing.T) {
	for _, skip := range []bool{false, true} {
		b := ledgertest.New(t)
		b.SetSkipAccessChecks(skip)
		id := loan(b, &b.Private)
		b.Must(b.Accounts.SetAccess(ctx, b.Alice, id, b.Bruno.User, terms.LevelHolder))
		v := b.LoanView(b.Bruno, id)
		if v.Terms == nil || v.Terms.Paying != nil {
			t.Fatalf("%v: paying = %v", skip, v.Terms)
		}
		// Recording from an account that one does not see answers as if it did not exist.
		if _, err := b.Loans.RecordInstalment(ctx, b.Bruno, id, ledgertest.Instalment(b.Private, v)); !errors.Is(err, terms.ErrNotFound) {
			t.Fatalf("%v: %v", skip, err)
		}
		// Saving the terms, with an account of one's own or with none, leaves that of another alone.
		input := loans.LoanInput{Kind: "interest", Every: 1, FirstOn: "2026-02-01", Insurance: ledgertest.Amount("CHF", "0.00"),
			Rates: []loans.LoanRate{{From: "2026-01-01", Rate: "2"}}}
		for _, payer := range []entries.Nullable[uuid.UUID]{entries.Set[uuid.UUID](nil), entries.Set(&b.Joint), entries.Set[uuid.UUID](nil)} {
			input.Paying = payer
			b.Must(b.Loans.SetLoan(ctx, b.Bruno, id, input))
		}
		if p := b.LoanView(b.Alice, id).Terms.Paying; p == nil || *p != b.Private {
			t.Fatalf("%v: Alice's = %v", skip, p)
		}
		// Changing needs what changing the account needs.
		if err := b.Loans.SetLoan(ctx, b.Chloe, id, input); !errors.Is(err, terms.ErrNotFound) {
			t.Fatalf("%v: %v", skip, err)
		}
	}
}

func TestLoanTermsGoWithTheCurrency(t *testing.T) {
	b := ledgertest.New(t)
	id := loan(b, nil)
	yen, opened := "JPY", ledgertest.Amount("JPY", "-1000")
	_, err := b.Accounts.UpdateAccount(ctx, b.Alice, id, accounts.AccountPatch{Currency: &yen, OpeningBalance: &opened})
	b.Must(err)
	if v := b.LoanView(b.Alice, id); v.Terms != nil || v.Capital.String() != "1000" {
		t.Fatalf("view = %+v", v)
	}
}

// Bruno replaces the category of a loan that he does not see.
func TestReplacingACategoryMovesTheLoansOn(t *testing.T) {
	b := ledgertest.New(t)
	id := loan(b, nil)
	b.Must(b.Names.DeleteCategory(ctx, b.Bruno, b.Fees, &b.Food))
	if c := b.LoanView(b.Alice, id).Terms.InterestCategory; c == nil || *c != b.Food {
		t.Fatalf("category = %v", c)
	}
	b.Must(b.Names.DeleteCategory(ctx, b.Bruno, b.Food, nil))
	if c := b.LoanView(b.Alice, id).Terms.InterestCategory; c != nil {
		t.Fatalf("category = %v", c)
	}
}

func TestMergingACategoryMovesTheLoansOn(t *testing.T) {
	b := ledgertest.New(t)
	id := loan(b, nil)
	b.Must(b.MergeCategory(ctx, b.Bruno, b.Fees, b.Food))
	if c := b.LoanView(b.Alice, id).Terms.InterestCategory; c == nil || *c != b.Food {
		t.Fatalf("category = %v", c)
	}
}
