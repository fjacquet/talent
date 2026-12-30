package claims_test

import (
	"context"
	"fmt"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/claims"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/store"
)

var ctx = context.Background()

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

func TestClaimRefusals(t *testing.T) {
	b := ledgertest.New(t)
	bill := b.Create(b.Alice, b.Spend(b.Joint, "-50.00"))
	income := b.Repaid(b.Joint, "40.00")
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
			ledgertest.Code(t, b.Claims.SetClaim(ctx, b.Alice, x.id, claims.ClaimInput{Amount: ledgertest.Amount("CHF", x.amount)}), x.want)
		})
	}
	ledgertest.Code(t, b.Claims.SetClaim(ctx, b.Alice, bill.ID, claims.ClaimInput{Amount: ledgertest.Amount("EUR", "10.00")}), "currency_mismatch")
	b.Must(b.Claims.SetClaim(ctx, b.Alice, bill.ID, claims.ClaimInput{Amount: ledgertest.Amount("CHF", "50.00")}))
	other := claim(b, "10.00", "10.00")

	ledgertest.Code(t, b.Claims.SetRefund(ctx, b.Alice, bill.ID, []claims.ClaimLink{ledgertest.Link(other, "1.00")}), "invalid_state")
	ledgertest.Code(t, b.Claims.SetRefund(ctx, b.Alice, income.ID, []claims.ClaimLink{ledgertest.Link(bill, "41.00")}), "claim_over_refund")
	ledgertest.Code(t, b.Claims.SetRefund(ctx, b.Alice, income.ID, []claims.ClaimLink{ledgertest.Link(other, "11.00")}), "claim_over_left")
	ledgertest.Code(t, b.Claims.SetRefund(ctx, b.Alice, income.ID, []claims.ClaimLink{ledgertest.Link(bill, "1.00"), ledgertest.Link(bill, "1.00")}), "invalid_request")
	// The same request again changes nothing.
	for range 2 {
		b.Must(b.Claims.SetRefund(ctx, b.Alice, income.ID, []claims.ClaimLink{ledgertest.Link(bill, "30.00"), ledgertest.Link(other, "10.00")}))
		wants(b, b.Alice, "50.00 30.00 20.00", "10.00 10.00 0.00")
	}
	if got := b.Get(b.Alice, income.ID); got.Amount.String() != "40.00" || got.Splits[0].Amount.String() != "40.00" {
		t.Fatalf("linking moved money: %+v", got)
	}
}

func TestLinkedEntryTakesTheCategoryOfItsExpense(t *testing.T) {
	b := ledgertest.New(t)
	bill := claim(b, "50.00", "50.00")
	entry := b.Repaid(b.Joint, "30.00")
	b.Must(b.Claims.SetRefund(ctx, b.Alice, entry.ID, []claims.ClaimLink{ledgertest.Link(bill, "30.00")}))
	got := b.Get(b.Alice, entry.ID)
	if l := got.Splits[0]; got.Version != 2 || l.Category == nil || *l.Category != b.Food || !l.Refund {
		t.Fatalf("entry = %+v", got)
	}
	// The ordinary way of correcting: it is undone like any other correction.
	b.MustUndo(b.Alice)
	if got := b.Get(b.Alice, entry.ID); got.Splits[0].Category != nil {
		t.Fatalf("after undo = %+v", got)
	}
	// Two categories among the expenses: none is chosen.
	fees := b.Spend(b.Joint, "-5.00")
	fees.Splits[0].Category = &b.Fees
	second := b.Create(b.Alice, fees)
	b.Must(b.Claims.SetClaim(ctx, b.Alice, second.ID, claims.ClaimInput{Amount: ledgertest.Amount("CHF", "5.00")}))
	b.Must(b.Claims.SetRefund(ctx, b.Alice, entry.ID, []claims.ClaimLink{ledgertest.Link(bill, "5.00"), ledgertest.Link(second, "5.00")}))
	if got := b.Get(b.Alice, entry.ID); got.Splits[0].Category != nil {
		t.Fatalf("entry = %+v", got)
	}
}

// An entry that already pays an expense out of the caller's reach to change can still be linked to theirs.
func TestLinksThatTheCallerMayNotChangeStay(t *testing.T) {
	b := ledgertest.New(t)
	b.Must(b.Accounts.SetAccess(ctx, b.Alice, b.Savings, b.Bruno.User, terms.LevelRead))
	saved := b.Create(b.Alice, b.Spend(b.Savings, "-60.00"))
	b.Must(b.Claims.SetClaim(ctx, b.Alice, saved.ID, claims.ClaimInput{Amount: ledgertest.Amount("CHF", "60.00")}))
	entry := b.Repaid(b.Joint, "100.00")
	b.Must(b.Claims.SetRefund(ctx, b.Alice, entry.ID, []claims.ClaimLink{ledgertest.Link(saved, "60.00")}))
	bill := claim(b, "50.00", "50.00")

	got, err := b.Claims.OperationClaims(ctx, b.Bruno, entry.ID)
	b.Must(err)
	if len(got.Candidates) != 1 || got.Candidates[0].Operation != bill.ID || len(got.Parts) != 1 {
		t.Fatalf("offered to Bruno = %+v", got)
	}
	ledgertest.Code(t, b.Claims.SetRefund(ctx, b.Bruno, entry.ID, []claims.ClaimLink{ledgertest.Link(bill, "50.00")}), "claim_over_refund")
	b.Must(b.Claims.SetRefund(ctx, b.Bruno, entry.ID, []claims.ClaimLink{ledgertest.Link(bill, "40.00")}))
	wants(b, b.Alice, "60.00 60.00 0.00", "50.00 40.00 10.00")
}
