package ledger_test

import (
	"bytes"
	"fmt"
	"testing"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/auth"
	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/store"
	"github.com/fjacquet/talent/internal/testdb"
)

// claim enters an expense of spent on the joint account and asks for asked of it.
func (b book) claim(spent, asked string) ledger.Operation {
	b.t.Helper()
	op := b.create(b.Alice, b.spend(b.Joint, "-"+spent))
	b.must(b.SetClaim(ctx, b.Alice, op.ID, ledger.ClaimInput{Amount: amount("CHF", asked), From: "Insurer"}))
	return op
}

// repaid enters money on account, without category.
func (b book) repaid(account uuid.UUID, a string) ledger.Operation {
	b.t.Helper()
	return b.create(b.Alice, ledger.OperationInput{ID: uuid.NewV7(), Account: account, Amount: amount("CHF", a),
		OperatedOn: date("2026-02-10")})
}

func link(op ledger.Operation, a string) ledger.ClaimLink {
	return ledger.ClaimLink{Operation: op.ID, Amount: amount("CHF", a)}
}

// expected is "amount received left" of each claim of who, closed and paid ones included.
func (b book) expected(who store.Who) (s []string) {
	b.t.Helper()
	book, err := b.Claims(ctx, who, true)
	b.must(err)
	for _, c := range book.Claims {
		s = append(s, fmt.Sprintf("%s %s %s", c.Amount, c.Received, c.Left))
	}
	return s
}

func (b book) wants(who store.Who, want ...string) {
	b.t.Helper()
	if got := b.expected(who); fmt.Sprint(got) != fmt.Sprint(want) {
		b.t.Fatalf("claims = %v, want %v", got, want)
	}
}

func TestClaimFollowsItsOperations(t *testing.T) {
	b := newBook(t)
	bill := b.claim("120.00", "100.00")
	first, second := b.repaid(b.Joint, "60.00"), b.repaid(b.Joint, "25.00")
	b.must(b.SetRefund(ctx, b.Alice, first.ID, []ledger.ClaimLink{link(bill, "60.00")}))
	b.must(b.SetRefund(ctx, b.Alice, second.ID, []ledger.ClaimLink{link(bill, "25.00")}))
	b.wants(b.Alice, "100.00 85.00 15.00")

	// One entry over two claims.
	other := b.claim("50.00", "50.00")
	both := b.repaid(b.Joint, "65.00")
	b.must(b.SetRefund(ctx, b.Alice, both.ID, []ledger.ClaimLink{link(bill, "15.00"), link(other, "50.00")}))
	b.wants(b.Alice, "100.00 100.00 0.00", "50.00 50.00 0.00")
	b.must(b.SetRefund(ctx, b.Alice, both.ID, nil))

	// The expense corrected bounds what is asked, and what counts as received.
	down := amount("CHF", "-80.00")
	b.patch(b.Alice, bill.ID, 1, ledger.OperationPatch{Amount: &down})
	b.wants(b.Alice, "80.00 80.00 0.00", "50.00 0.00 50.00")

	// A money entry that is gone gives the rest back, and so does one that is cancelled.
	b.remove(b.Alice, first.ID, b.get(b.Alice, first.ID).Version)
	b.wants(b.Alice, "80.00 25.00 55.00", "50.00 0.00 50.00")
	b.move(b.Alice, b.get(b.Alice, second.ID), "cancel")
	b.wants(b.Alice, "80.00 0.00 80.00", "50.00 0.00 50.00")

	// The claim of a deleted expense is absent, and comes back with it.
	b.remove(b.Alice, other.ID, 1)
	b.wants(b.Alice, "80.00 0.00 80.00")
	b.undo(b.Alice)
	b.wants(b.Alice, "80.00 0.00 80.00", "50.00 0.00 50.00")

	// It follows its expense to another account, whose readers alone then know it.
	b.patch(b.Alice, other.ID, b.get(b.Alice, other.ID).Version, ledger.OperationPatch{Account: &b.Private})
	b.wants(b.Alice, "80.00 0.00 80.00", "50.00 0.00 50.00")
	b.wants(b.Bruno, "80.00 0.00 80.00")

	// Cancelling and asking again finds what was linked; closing keeps the figures and leaves the totals.
	b.must(b.DeleteClaim(ctx, b.Alice, bill.ID))
	b.must(b.SetClaim(ctx, b.Alice, bill.ID, ledger.ClaimInput{Amount: amount("CHF", "80.00")}))
	b.move(b.Alice, b.get(b.Alice, second.ID), "restore")
	b.must(b.CloseClaim(ctx, b.Alice, bill.ID, true))
	open, err := b.Claims(ctx, b.Alice, false)
	b.must(err)
	if len(open.Claims) != 1 || len(open.Totals) != 1 || open.Totals[0].String() != "50.00" {
		t.Fatalf("open = %+v", open)
	}
	b.wants(b.Alice, "80.00 25.00 55.00", "50.00 0.00 50.00")

	// An export makes the same claims again.
	var file bytes.Buffer
	b.must(b.Export(ctx, b.Alice, "en", &file))
	db := testdb.New(t)
	signer, err := auth.New(db.Auth, "http://localhost:8080", time.Now)
	b.must(err)
	books := ledger.New(db.App, time.Now)
	_, err = ledger.ImportExport(ctx, signer, books, bytes.NewReader(file.Bytes()), int64(file.Len()))
	b.must(err)
	book{t, db, books, b.Family}.wants(b.Alice, "80.00 25.00 55.00", "50.00 0.00 50.00")
}

func (b book) claimExport(who store.Who) ledger.Document {
	b.t.Helper()
	var file bytes.Buffer
	b.must(b.Export(ctx, who, "en", &file))
	a, err := ledger.ReadExport(bytes.NewReader(file.Bytes()), int64(file.Len()))
	b.must(err)
	return a.Document
}

// Bruno reads the joint account, not Alice's private one where the refund arrived.
func TestARefundOnAHiddenAccountStaysUnknown(t *testing.T) {
	for _, skip := range []bool{false, true} {
		t.Run(fmt.Sprint("without Go checks ", skip), func(t *testing.T) {
			b := newBook(t)
			b.SkipAccessChecks = skip
			bill := b.claim("100.00", "100.00")
			hidden := b.repaid(b.Private, "100.00")
			b.must(b.SetRefund(ctx, b.Alice, hidden.ID, []ledger.ClaimLink{link(bill, "100.00")}))
			b.wants(b.Alice, "100.00 100.00 0.00")

			unaware := func() {
				t.Helper()
				b.wants(b.Bruno, "100.00 0.00 100.00")
				got, err := b.OperationClaims(ctx, b.Bruno, bill.ID)
				b.must(err)
				if got.Claim == nil || got.Claim.Left.String() != "100.00" || len(got.Claim.Parts)+len(got.Parts) != 0 {
					t.Fatalf("operation claims = %+v", got)
				}
				todo, err := b.at("2026-06-01T12:00:00Z").Todo(ctx, b.Bruno)
				b.must(err)
				if len(todo.Claims) != 1 || todo.Claims[0].Left.String() != "100.00" || len(todo.Claims[0].Parts) != 0 {
					t.Fatalf("todo = %+v", todo.Claims)
				}
				doc := b.claimExport(b.Bruno)
				if len(doc.Claims) != 1 || len(doc.Claims[0].Parts) != 0 {
					t.Fatalf("export = %+v", doc.Claims)
				}
			}
			unaware()
			// Nothing refuses Bruno another entry of the same amount.
			seen := b.repaid(b.Joint, "100.00")
			b.must(b.SetRefund(ctx, b.Bruno, seen.ID, []ledger.ClaimLink{link(bill, "100.00")}))
			b.wants(b.Bruno, "100.00 100.00 0.00")
			// Who sees both never counts more than was asked.
			b.wants(b.Alice, "100.00 100.00 0.00")
			b.must(b.SetRefund(ctx, b.Bruno, seen.ID, nil))
			unaware()

			// The other way round: a shared entry that already pays a private claim.
			mine := b.create(b.Alice, b.spend(b.Private, "-70.00"))
			b.must(b.SetClaim(ctx, b.Alice, mine.ID, ledger.ClaimInput{Amount: amount("CHF", "70.00")}))
			shared := b.repaid(b.Joint, "70.00")
			b.must(b.SetRefund(ctx, b.Alice, shared.ID, []ledger.ClaimLink{link(mine, "70.00")}))
			b.must(b.SetRefund(ctx, b.Bruno, shared.ID, []ledger.ClaimLink{link(bill, "70.00")}))
			b.wants(b.Bruno, "100.00 70.00 30.00")
		})
	}
}

func TestClaimRefusals(t *testing.T) {
	b := newBook(t)
	bill := b.create(b.Alice, b.spend(b.Joint, "-50.00"))
	income := b.repaid(b.Joint, "40.00")
	for name, x := range map[string]struct {
		id     uuid.UUID
		amount string
		want   string
	}{
		"nothing":     {bill.ID, "0.00", "invalid_request"},
		"too much":    {bill.ID, "50.01", "invalid_request"},
		"money entry": {income.ID, "10.00", "invalid_state"},
	} {
		t.Run(name, func(t *testing.T) {
			code(t, b.SetClaim(ctx, b.Alice, x.id, ledger.ClaimInput{Amount: amount("CHF", x.amount)}), x.want)
		})
	}
	code(t, b.SetClaim(ctx, b.Alice, bill.ID, ledger.ClaimInput{Amount: amount("EUR", "10.00")}), "currency_mismatch")
	b.must(b.SetClaim(ctx, b.Alice, bill.ID, ledger.ClaimInput{Amount: amount("CHF", "50.00")}))
	other := b.claim("10.00", "10.00")

	code(t, b.SetRefund(ctx, b.Alice, bill.ID, []ledger.ClaimLink{link(other, "1.00")}), "invalid_state")
	code(t, b.SetRefund(ctx, b.Alice, income.ID, []ledger.ClaimLink{link(bill, "41.00")}), "claim_over_refund")
	code(t, b.SetRefund(ctx, b.Alice, income.ID, []ledger.ClaimLink{link(other, "11.00")}), "claim_over_left")
	code(t, b.SetRefund(ctx, b.Alice, income.ID, []ledger.ClaimLink{link(bill, "1.00"), link(bill, "1.00")}), "invalid_request")
	// The same request again changes nothing.
	for range 2 {
		b.must(b.SetRefund(ctx, b.Alice, income.ID, []ledger.ClaimLink{link(bill, "30.00"), link(other, "10.00")}))
		b.wants(b.Alice, "50.00 30.00 20.00", "10.00 10.00 0.00")
	}
	if got := b.get(b.Alice, income.ID); got.Amount.String() != "40.00" || got.Splits[0].Amount.String() != "40.00" {
		t.Fatalf("linking moved money: %+v", got)
	}
}

func TestLinkedEntryTakesTheCategoryOfItsExpense(t *testing.T) {
	b := newBook(t)
	bill := b.claim("50.00", "50.00")
	entry := b.repaid(b.Joint, "30.00")
	b.must(b.SetRefund(ctx, b.Alice, entry.ID, []ledger.ClaimLink{link(bill, "30.00")}))
	got := b.get(b.Alice, entry.ID)
	if l := got.Splits[0]; got.Version != 2 || l.Category == nil || *l.Category != b.Food || !l.Refund {
		t.Fatalf("entry = %+v", got)
	}
	// The ordinary way of correcting: it is undone like any other correction.
	b.undo(b.Alice)
	if got := b.get(b.Alice, entry.ID); got.Splits[0].Category != nil {
		t.Fatalf("after undo = %+v", got)
	}
	// Two categories among the expenses: none is chosen.
	fees := b.spend(b.Joint, "-5.00")
	fees.Splits[0].Category = &b.Fees
	second := b.create(b.Alice, fees)
	b.must(b.SetClaim(ctx, b.Alice, second.ID, ledger.ClaimInput{Amount: amount("CHF", "5.00")}))
	b.must(b.SetRefund(ctx, b.Alice, entry.ID, []ledger.ClaimLink{link(bill, "5.00"), link(second, "5.00")}))
	if got := b.get(b.Alice, entry.ID); got.Splits[0].Category != nil {
		t.Fatalf("entry = %+v", got)
	}
}

// The file names no payee that it does not hold: a payer known by its claims alone, or merged, is in it.
func TestExportHoldsWhoPaysBack(t *testing.T) {
	b := newBook(t)
	b.claim("80.00", "80.00") // from Insurer, private to Alice
	from := func(who store.Who) *ledger.ExportPayee {
		t.Helper()
		doc := b.claimExport(who)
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
	in := b.spend(b.Joint, "-1.00")
	in.Payee = "Common Insurer"
	common := b.create(b.Bruno, in)
	mine := b.claimExport(b.Alice).Claims[0].From
	b.must(b.MergePayee(ctx, b.Alice, *mine, *common.PayeeID))
	for _, who := range []store.Who{b.Alice, b.Bruno} {
		if p := from(who); p == nil || p.Name != "Common Insurer" {
			t.Fatalf("payer after the merge = %+v", p)
		}
	}
}

// An entry that already pays an expense out of the caller's reach to change can still be linked to theirs.
func TestLinksThatTheCallerMayNotChangeStay(t *testing.T) {
	b := newBook(t)
	b.must(b.SetAccess(ctx, b.Alice, b.Savings, b.Bruno.User, ledger.LevelRead))
	saved := b.create(b.Alice, b.spend(b.Savings, "-60.00"))
	b.must(b.SetClaim(ctx, b.Alice, saved.ID, ledger.ClaimInput{Amount: amount("CHF", "60.00")}))
	entry := b.repaid(b.Joint, "100.00")
	b.must(b.SetRefund(ctx, b.Alice, entry.ID, []ledger.ClaimLink{link(saved, "60.00")}))
	bill := b.claim("50.00", "50.00")

	got, err := b.OperationClaims(ctx, b.Bruno, entry.ID)
	b.must(err)
	if len(got.Candidates) != 1 || got.Candidates[0].Operation != bill.ID || len(got.Parts) != 1 {
		t.Fatalf("offered to Bruno = %+v", got)
	}
	code(t, b.SetRefund(ctx, b.Bruno, entry.ID, []ledger.ClaimLink{link(bill, "50.00")}), "claim_over_refund")
	b.must(b.SetRefund(ctx, b.Bruno, entry.ID, []ledger.ClaimLink{link(bill, "40.00")}))
	b.wants(b.Alice, "60.00 60.00 0.00", "50.00 40.00 10.00")
}

func TestClaimOfADeletedExpenseDoesNotOutliveTheCurrency(t *testing.T) {
	b := newBook(t)
	a, err := b.CreateAccount(ctx, b.Alice, cash("CHF", "0"))
	b.must(err)
	bill := b.create(b.Alice, b.spend(a.ID, "-80.50"))
	b.must(b.SetClaim(ctx, b.Alice, bill.ID, ledger.ClaimInput{Amount: amount("CHF", "80.50")}))
	_, err = b.DeleteOperation(ctx, b.Alice, bill.ID, bill.Version)
	b.must(err)
	_, err = b.UpdateAccount(ctx, b.Alice, a.ID, ledger.AccountPatch{Currency: new("JPY")})
	b.must(err)
	if doc := b.claimExport(b.Alice); len(doc.Claims) != 0 {
		t.Fatalf("claims = %+v", doc.Claims)
	}
}
