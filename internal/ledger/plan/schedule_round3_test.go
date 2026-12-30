package plan_test

import (
	"testing"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/auth"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/plan"
	"github.com/fjacquet/talent/internal/ledger/terms"
)

// R2: no series on a closed account, neither made, changed nor taken up.
func TestNoScheduleOnAClosedAccount(t *testing.T) {
	b, _ := ledgertest.Clocked(t, "2027-01-01")
	s := b.Series(b.Alice, b.Rent(b.Joint, "2100-01-01"))
	b.Exec(b.Alice, "UPDATE account SET closed_at = now() WHERE id = $1", b.Joint)
	_, err := b.Plan.CreateSchedule(ctx, b.Alice, b.Rent(b.Joint, "2100-01-01"))
	ledgertest.Code(t, err, "account_closed")
	served := served(b, b.Alice)
	_, err = b.Plan.UpdateSchedule(ctx, b.Alice, s.ID, served.Version, plan.ScheduleInput{Template: served.Template, Rule: served.Rule})
	ledgertest.Code(t, err, "account_closed")
}

// One series that fails does not stop the run of the others.
func TestRunSchedulesGoesOnAfterAFailure(t *testing.T) {
	b, at := ledgertest.Clocked(t, "2027-01-01")
	signer, err := auth.New(b.DB.Auth, "http://localhost", time.Now)
	b.Must(err)
	broken := b.Series(b.Alice, b.Rent(b.Savings, "2027-03-01"))
	b.Series(b.Alice, b.Rent(b.Joint, "2027-03-01"))
	b.Exec(b.Alice, "UPDATE account SET closed_at = now() WHERE id = $1", b.Savings)
	// Set running again behind the application's back, so that it fails.
	_, err = b.DB.Super.Exec(ctx, "UPDATE talent.schedule SET stopped_at = NULL WHERE id = $1", broken.ID)
	b.Must(err)
	at("2027-02-01")
	written, _, err := b.Plan.RunSchedules(ctx, signer)
	if err == nil || written != 1 {
		t.Fatalf("written = %d, err = %v", written, err)
	}
}

func payeeCount(b ledgertest.Book) (n int) {
	b.T.Helper()
	b.Must(b.DB.Super.QueryRow(ctx, "SELECT count(*) FROM talent.payee").Scan(&n))
	return n
}

// R3: a payee merged before the account of its series is shared is still one payee for who joins.
func TestSeriesPayeeMergedBeforeSharing(t *testing.T) {
	b, _ := ledgertest.Clocked(t, "2027-01-01")
	op := b.Spend(b.Private, "-1.00")
	op.Payee = "New name"
	target := b.Create(b.Alice, op)
	in := b.Rent(b.Private, "2100-01-01")
	in.Payee = "Old name"
	s := b.Series(b.Alice, in)
	var from uuid.UUID
	b.Must(b.DB.Super.QueryRow(ctx, "SELECT id FROM talent.payee WHERE name = 'Old name'").Scan(&from))
	b.Must(b.MergePayee(ctx, b.Alice, from, *target.PayeeID))
	b.Must(b.Accounts.SetAccess(ctx, b.Alice, b.Private, b.Bruno.User, terms.LevelEdit))
	served := served(b, b.Bruno)
	if served.Payee != "New name" {
		t.Fatalf("served = %q", served.Payee)
	}
	again(b, b.Bruno, served, price("-110.00"))
	var template uuid.UUID
	b.Must(b.DB.Super.QueryRow(ctx, "SELECT (template ->> 'payee_id')::uuid FROM talent.schedule WHERE id = $1", s.ID).Scan(&template))
	if payeeCount(b) != 2 || template != from {
		t.Fatalf("payees = %d, template = %v, want %v", payeeCount(b), template, from)
	}
}

// R4: the right that somebody who left keeps on a closed account makes no payee common.
func TestSeriesPayeeAndAMemberWhoLeft(t *testing.T) {
	b, _ := ledgertest.Clocked(t, "2027-01-01")
	account, err := b.Accounts.CreateAccount(ctx, b.Bruno, ledgertest.Cash("CHF", "0"))
	b.Must(err)
	b.Must(b.Accounts.CloseAccount(ctx, b.Bruno, account.ID))
	b.Must(b.Accounts.RemoveMember(ctx, b.Alice, b.Bruno.User))
	payee := uuid.NewV7()
	_, err = b.DB.Super.Exec(ctx, "INSERT INTO talent.payee (space_id, id, name, owner_id) VALUES ($1, $2, 'Hers', $3)",
		b.Alice.Space, payee, b.Alice.User)
	b.Must(err)
	_, err = b.DB.Super.Exec(ctx, `INSERT INTO talent.schedule (space_id, id, account_id, author, template, every_n, unit, starts_on,
		write_from, auto_from) VALUES ($1, gen_random_uuid(), $2, $3, jsonb_build_object('payee_id', $4::uuid), 1, 'month',
		'2100-01-01', '2100-01-01', '2100-01-01')`, b.Alice.Space, account.ID, b.Alice.User, payee)
	b.Must(err)
	var shared bool
	b.Must(b.DB.Super.QueryRow(ctx, "SELECT shared FROM talent.payee WHERE id = $1", payee).Scan(&shared))
	if shared {
		t.Fatal("made common for somebody who left")
	}
}

// R5: the sharing screen counts the payees that only a series names.
func TestSharePreviewCountsSeriesPayees(t *testing.T) {
	b, _ := ledgertest.Clocked(t, "2027-01-01")
	op := b.Spend(b.Private, "-1.00")
	op.Payee = "Both"
	b.Create(b.Alice, op)
	for _, name := range []string{"Both", "Series only"} {
		in := b.Rent(b.Private, "2100-01-01")
		in.Payee = name
		b.Series(b.Alice, in)
	}
	n, err := b.Accounts.SharePreview(ctx, b.Alice, b.Private)
	b.Must(err)
	if n != 2 {
		t.Fatalf("payees = %d", n)
	}
}

// R6: the category of a fee is not lost by « Défaire » either.
func TestUndoKeepsTheCategoryOfAFee(t *testing.T) {
	b, _ := ledgertest.Clocked(t, "2027-01-01")
	in := plan.ScheduleInput{ID: uuid.NewV7(), Account: b.Private, To: &b.Savings,
		Template: plan.Template{Amount: ledgertest.Amount("CHF", "52.00"), Received: ledgertest.Ptr(ledgertest.Amount("CHF", "50.00")), Fee: ledgertest.Ptr(ledgertest.Amount("CHF", "2.00")),
			FeeCategory: &b.Food},
		Rule: plan.Rule{Every: 1, Unit: "month", Start: "2100-01-01"}}
	b.Series(b.Alice, in)
	again(b, b.Alice, served(b, b.Alice), func(x *plan.ScheduleInput) { x.Note = "changed" })
	b.Must(b.Names.DeleteCategory(ctx, b.Alice, b.Food, &b.Fees))
	if p := b.Next(b.Alice); p.Possible {
		b.MustUndo(b.Alice)
	}
	if c := served(b, b.Alice).FeeCategory; c == nil || *c != b.Fees {
		t.Fatalf("fee category = %v", c)
	}
}

// R7: a series that another member changed since is not taken back, whatever is written of it.
func TestUndoOfASeriesSomebodyElseChanged(t *testing.T) {
	b, _ := ledgertest.Clocked(t, "2027-01-01")
	b.Series(b.Alice, b.Rent(b.Joint, "2100-01-01"))
	// The same words again: nothing differs but who said them.
	again(b, b.Bruno, served(b, b.Bruno), nil)
	p := b.Next(b.Alice)
	if p.Possible || p.Reason != "changed" {
		t.Fatalf("next = %+v", p)
	}
	// Once taken back, it is hers again.
	b.MustUndo(b.Bruno)
	if p := b.Next(b.Alice); !p.Possible {
		t.Fatalf("after his undo = %+v", p)
	}
}

// The example of the review: the category that replaced hers, then his own choice.
func TestUndoKeepsAnotherMembersCategory(t *testing.T) {
	b, _ := ledgertest.Clocked(t, "2027-01-01")
	b.Series(b.Alice, b.Rent(b.Joint, "2100-01-01"))
	b.Must(b.Names.DeleteCategory(ctx, b.Alice, b.Food, &b.Fees))
	other := newCategory(b, "Other")
	again(b, b.Bruno, served(b, b.Bruno), func(x *plan.ScheduleInput) {
		x.Splits = []entries.SplitInput{{Category: &other, Amount: x.Amount}}
	})
	if p := b.Next(b.Alice); p.Possible && p.Schedule != nil {
		t.Fatalf("next = %+v", p)
	}
	if c := served(b, b.Alice).Splits[0].Category; c == nil || *c != other {
		t.Fatalf("category = %v", c)
	}
}
