package ledger_test

import (
	"bytes"
	"fmt"
	"testing"
	"time"

	"github.com/fjacquet/talent/internal/auth"
	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/claims"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/export"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/store"
	"github.com/fjacquet/talent/internal/testdb"
)

// claim enters an expense of spent on the joint account and asks for asked of it.
func claim(b ledgertest.Book, spent, asked string) entries.Operation {
	b.T.Helper()
	op := b.Create(b.Alice, b.Spend(b.Joint, "-"+spent))
	b.Must(b.Claims.SetClaim(ctx, b.Alice, op.ID, claims.ClaimInput{Amount: ledgertest.Amount("CHF", asked), From: "Insurer"}))
	return op
}

// expected is "amount received left" of each claim of who, closed and paid ones included.
func expected(b ledgertest.Book, who store.Who) (s []string) {
	b.T.Helper()
	book, err := b.Claims.Claims(ctx, who, true)
	b.Must(err)
	for _, c := range book.Claims {
		s = append(s, fmt.Sprintf("%s %s %s", c.Amount, c.Received, c.Left))
	}
	return s
}

func wants(b ledgertest.Book, who store.Who, want ...string) {
	b.T.Helper()
	if got := expected(b, who); fmt.Sprint(got) != fmt.Sprint(want) {
		b.T.Fatalf("claims = %v, want %v", got, want)
	}
}

func TestClaimFollowsItsOperations(t *testing.T) {
	b := ledgertest.New(t)
	bill := claim(b, "120.00", "100.00")
	first, second := b.Repaid(b.Joint, "60.00"), b.Repaid(b.Joint, "25.00")
	b.Must(b.Claims.SetRefund(ctx, b.Alice, first.ID, []claims.ClaimLink{ledgertest.Link(bill, "60.00")}))
	b.Must(b.Claims.SetRefund(ctx, b.Alice, second.ID, []claims.ClaimLink{ledgertest.Link(bill, "25.00")}))
	wants(b, b.Alice, "100.00 85.00 15.00")

	// One entry over two claims.
	other := claim(b, "50.00", "50.00")
	both := b.Repaid(b.Joint, "65.00")
	b.Must(b.Claims.SetRefund(ctx, b.Alice, both.ID, []claims.ClaimLink{ledgertest.Link(bill, "15.00"), ledgertest.Link(other, "50.00")}))
	wants(b, b.Alice, "100.00 100.00 0.00", "50.00 50.00 0.00")
	b.Must(b.Claims.SetRefund(ctx, b.Alice, both.ID, nil))

	// The expense corrected bounds what is asked, and what counts as received.
	down := ledgertest.Amount("CHF", "-80.00")
	b.Patch(b.Alice, bill.ID, 1, entries.OperationPatch{Amount: &down})
	wants(b, b.Alice, "80.00 80.00 0.00", "50.00 0.00 50.00")

	// A money entry that is gone gives the rest back, and so does one that is cancelled.
	b.Remove(b.Alice, first.ID, b.Get(b.Alice, first.ID).Version)
	wants(b, b.Alice, "80.00 25.00 55.00", "50.00 0.00 50.00")
	b.Move(b.Alice, b.Get(b.Alice, second.ID), "cancel")
	wants(b, b.Alice, "80.00 0.00 80.00", "50.00 0.00 50.00")

	// The claim of a deleted expense is absent, and comes back with it.
	b.Remove(b.Alice, other.ID, 1)
	wants(b, b.Alice, "80.00 0.00 80.00")
	b.MustUndo(b.Alice)
	wants(b, b.Alice, "80.00 0.00 80.00", "50.00 0.00 50.00")

	// It follows its expense to another account, whose readers alone then know it.
	b.Patch(b.Alice, other.ID, b.Get(b.Alice, other.ID).Version, entries.OperationPatch{Account: &b.Private})
	wants(b, b.Alice, "80.00 0.00 80.00", "50.00 0.00 50.00")
	wants(b, b.Bruno, "80.00 0.00 80.00")

	// Cancelling and asking again finds what was linked; closing keeps the figures and leaves the totals.
	b.Must(b.Claims.DeleteClaim(ctx, b.Alice, bill.ID))
	b.Must(b.Claims.SetClaim(ctx, b.Alice, bill.ID, claims.ClaimInput{Amount: ledgertest.Amount("CHF", "80.00")}))
	b.Move(b.Alice, b.Get(b.Alice, second.ID), "restore")
	b.Must(b.Claims.CloseClaim(ctx, b.Alice, bill.ID, true))
	open, err := b.Claims.Claims(ctx, b.Alice, false)
	b.Must(err)
	if len(open.Claims) != 1 || len(open.Totals) != 1 || open.Totals[0].String() != "50.00" {
		t.Fatalf("open = %+v", open)
	}
	wants(b, b.Alice, "80.00 25.00 55.00", "50.00 0.00 50.00")

	// An export makes the same claims again.
	var file bytes.Buffer
	b.Must(b.Export.Export(ctx, b.Alice, "en", &file))
	db := testdb.New(t)
	signer, err := auth.New(db.Auth, "http://localhost:8080", time.Now)
	b.Must(err)
	books := ledger.New(db.App, time.Now)
	_, err = ledger.ImportExport(ctx, signer, books, bytes.NewReader(file.Bytes()), int64(file.Len()))
	b.Must(err)
	wants(ledgertest.Book{T: t, DB: db, Service: books, Family: b.Family}, b.Alice, "80.00 25.00 55.00", "50.00 0.00 50.00")
}

func claimExport(b ledgertest.Book, who store.Who) export.Document {
	b.T.Helper()
	var file bytes.Buffer
	b.Must(b.Export.Export(ctx, who, "en", &file))
	a, err := export.ReadExport(bytes.NewReader(file.Bytes()), int64(file.Len()))
	b.Must(err)
	return a.Document
}

// Bruno reads the joint account, not Alice's private one where the refund arrived.
func TestARefundOnAHiddenAccountStaysUnknown(t *testing.T) {
	for _, skip := range []bool{false, true} {
		t.Run(fmt.Sprint("without Go checks ", skip), func(t *testing.T) {
			b := ledgertest.New(t)
			b.SetSkipAccessChecks(skip)
			bill := claim(b, "100.00", "100.00")
			hidden := b.Repaid(b.Private, "100.00")
			b.Must(b.Claims.SetRefund(ctx, b.Alice, hidden.ID, []claims.ClaimLink{ledgertest.Link(bill, "100.00")}))
			wants(b, b.Alice, "100.00 100.00 0.00")

			unaware := func() {
				t.Helper()
				wants(b, b.Bruno, "100.00 0.00 100.00")
				got, err := b.Claims.OperationClaims(ctx, b.Bruno, bill.ID)
				b.Must(err)
				if got.Claim == nil || got.Claim.Left.String() != "100.00" || len(got.Claim.Parts)+len(got.Parts) != 0 {
					t.Fatalf("operation claims = %+v", got)
				}
				todo, err := b.At("2026-06-01T12:00:00Z").Todo(ctx, b.Bruno)
				b.Must(err)
				if len(todo.Claims) != 1 || todo.Claims[0].Left.String() != "100.00" || len(todo.Claims[0].Parts) != 0 {
					t.Fatalf("todo = %+v", todo.Claims)
				}
				doc := claimExport(b, b.Bruno)
				if len(doc.Claims) != 1 || len(doc.Claims[0].Parts) != 0 {
					t.Fatalf("export = %+v", doc.Claims)
				}
			}
			unaware()
			// Nothing refuses Bruno another entry of the same amount.
			seen := b.Repaid(b.Joint, "100.00")
			b.Must(b.Claims.SetRefund(ctx, b.Bruno, seen.ID, []claims.ClaimLink{ledgertest.Link(bill, "100.00")}))
			wants(b, b.Bruno, "100.00 100.00 0.00")
			// Who sees both never counts more than was asked.
			wants(b, b.Alice, "100.00 100.00 0.00")
			b.Must(b.Claims.SetRefund(ctx, b.Bruno, seen.ID, nil))
			unaware()

			// The other way round: a shared entry that already pays a private claim.
			mine := b.Create(b.Alice, b.Spend(b.Private, "-70.00"))
			b.Must(b.Claims.SetClaim(ctx, b.Alice, mine.ID, claims.ClaimInput{Amount: ledgertest.Amount("CHF", "70.00")}))
			shared := b.Repaid(b.Joint, "70.00")
			b.Must(b.Claims.SetRefund(ctx, b.Alice, shared.ID, []claims.ClaimLink{ledgertest.Link(mine, "70.00")}))
			b.Must(b.Claims.SetRefund(ctx, b.Bruno, shared.ID, []claims.ClaimLink{ledgertest.Link(bill, "70.00")}))
			wants(b, b.Bruno, "100.00 70.00 30.00")
		})
	}
}

// The file names no payee that it does not hold: a payer known by its claims alone, or merged, is in it.
func TestExportHoldsWhoPaysBack(t *testing.T) {
	b := ledgertest.New(t)
	claim(b, "80.00", "80.00") // from Insurer, private to Alice
	from := func(who store.Who) *export.ExportPayee {
		t.Helper()
		doc := claimExport(b, who)
		if len(doc.Claims) != 1 {
			t.Fatalf("claims = %+v", doc.Claims)
		}
		if doc.Claims[0].From == nil {
			return nil
		}
		for _, p := range doc.Payees {
			if p.ID == *doc.Claims[0].From {
				return &p
			}
		}
		t.Fatalf("payer %s is not in %+v", doc.Claims[0].From, doc.Payees)
		return nil
	}
	if p := from(b.Alice); p == nil || p.Name != "Insurer" {
		t.Fatalf("payer for Alice = %+v", p)
	}
	if p := from(b.Bruno); p != nil {
		t.Fatalf("payer for Bruno = %+v", p)
	}
	in := b.Spend(b.Joint, "-1.00")
	in.Payee = "Common Insurer"
	common := b.Create(b.Bruno, in)
	mine := claimExport(b, b.Alice).Claims[0].From
	b.Must(b.MergePayee(ctx, b.Alice, *mine, *common.PayeeID))
	for _, who := range []store.Who{b.Alice, b.Bruno} {
		if p := from(who); p == nil || p.Name != "Common Insurer" {
			t.Fatalf("payer after the merge = %+v", p)
		}
	}
}

func TestClaimOfADeletedExpenseDoesNotOutliveTheCurrency(t *testing.T) {
	b := ledgertest.New(t)
	a, err := b.Accounts.CreateAccount(ctx, b.Alice, ledgertest.Cash("CHF", "0"))
	b.Must(err)
	bill := b.Create(b.Alice, b.Spend(a.ID, "-80.50"))
	b.Must(b.Claims.SetClaim(ctx, b.Alice, bill.ID, claims.ClaimInput{Amount: ledgertest.Amount("CHF", "80.50")}))
	_, err = b.Entries.DeleteOperation(ctx, b.Alice, bill.ID, bill.Version)
	b.Must(err)
	_, err = b.Accounts.UpdateAccount(ctx, b.Alice, a.ID, accounts.AccountPatch{Currency: new("JPY")})
	b.Must(err)
	if doc := claimExport(b, b.Alice); len(doc.Claims) != 0 {
		t.Fatalf("claims = %+v", doc.Claims)
	}
}
