package ledger_test

import (
	"testing"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/auth"
	"github.com/fjacquet/talent/internal/ledger"
)

// R2: no series on a closed account, neither made, changed nor taken up.
func TestNoScheduleOnAClosedAccount(t *testing.T) {
	b, _ := clocked(t, "2027-01-01")
	s := b.series(b.Alice, b.rent(b.Joint, "2100-01-01"))
	b.exec(b.Alice, "UPDATE account SET closed_at = now() WHERE id = $1", b.Joint)
	_, err := b.CreateSchedule(ctx, b.Alice, b.rent(b.Joint, "2100-01-01"))
	code(t, err, "account_closed")
	served := b.served(b.Alice)
	_, err = b.UpdateSchedule(ctx, b.Alice, s.ID, served.Version, ledger.ScheduleInput{Template: served.Template, Rule: served.Rule})
	code(t, err, "account_closed")
}

// One series that fails does not stop the run of the others.
func TestRunSchedulesGoesOnAfterAFailure(t *testing.T) {
	b, at := clocked(t, "2027-01-01")
	signer, err := auth.New(b.db.Auth, "http://localhost", time.Now)
	b.must(err)
	broken := b.series(b.Alice, b.rent(b.Savings, "2027-03-01"))
	b.series(b.Alice, b.rent(b.Joint, "2027-03-01"))
	b.exec(b.Alice, "UPDATE account SET closed_at = now() WHERE id = $1", b.Savings)
	// Set running again behind the application's back, so that it fails.
	_, err = b.db.Super.Exec(ctx, "UPDATE talent.schedule SET stopped_at = NULL WHERE id = $1", broken.ID)
	b.must(err)
	at("2027-02-01")
	written, _, err := b.RunSchedules(ctx, signer)
	if err == nil || written != 1 {
		t.Fatalf("written = %d, err = %v", written, err)
	}
}

func (b book) payeeCount() (n int) {
	b.t.Helper()
	b.must(b.db.Super.QueryRow(ctx, "SELECT count(*) FROM talent.payee").Scan(&n))
	return n
}

// R3: a payee merged before the account of its series is shared is still one payee for who joins.
func TestSeriesPayeeMergedBeforeSharing(t *testing.T) {
	b, _ := clocked(t, "2027-01-01")
	op := b.spend(b.Private, "-1.00")
	op.Payee = "New name"
	target := b.create(b.Alice, op)
	in := b.rent(b.Private, "2100-01-01")
	in.Payee = "Old name"
	s := b.series(b.Alice, in)
	var from uuid.UUID
	b.must(b.db.Super.QueryRow(ctx, "SELECT id FROM talent.payee WHERE name = 'Old name'").Scan(&from))
	b.must(b.MergePayee(ctx, b.Alice, from, *target.PayeeID))
	b.must(b.SetAccess(ctx, b.Alice, b.Private, b.Bruno.User, ledger.LevelEdit))
	served := b.served(b.Bruno)
	if served.Payee != "New name" {
		t.Fatalf("served = %q", served.Payee)
	}
	b.again(b.Bruno, served, price("-110.00"))
	var template uuid.UUID
	b.must(b.db.Super.QueryRow(ctx, "SELECT (template ->> 'payee_id')::uuid FROM talent.schedule WHERE id = $1", s.ID).Scan(&template))
	if b.payeeCount() != 2 || template != from {
		t.Fatalf("payees = %d, template = %v, want %v", b.payeeCount(), template, from)
	}
}

// R4: the right that somebody who left keeps on a closed account makes no payee common.
func TestSeriesPayeeAndAMemberWhoLeft(t *testing.T) {
	b, _ := clocked(t, "2027-01-01")
	account, err := b.CreateAccount(ctx, b.Bruno, cash("CHF", "0"))
	b.must(err)
	b.must(b.CloseAccount(ctx, b.Bruno, account.ID))
	b.must(b.RemoveMember(ctx, b.Alice, b.Bruno.User))
	payee := uuid.NewV7()
	_, err = b.db.Super.Exec(ctx, "INSERT INTO talent.payee (space_id, id, name, owner_id) VALUES ($1, $2, 'Hers', $3)",
		b.Alice.Space, payee, b.Alice.User)
	b.must(err)
	_, err = b.db.Super.Exec(ctx, `INSERT INTO talent.schedule (space_id, id, account_id, author, template, every_n, unit, starts_on,
		write_from, auto_from) VALUES ($1, gen_random_uuid(), $2, $3, jsonb_build_object('payee_id', $4::uuid), 1, 'month',
		'2100-01-01', '2100-01-01', '2100-01-01')`, b.Alice.Space, account.ID, b.Alice.User, payee)
	b.must(err)
	var shared bool
	b.must(b.db.Super.QueryRow(ctx, "SELECT shared FROM talent.payee WHERE id = $1", payee).Scan(&shared))
	if shared {
		t.Fatal("made common for somebody who left")
	}
}

// R5: the sharing screen counts the payees that only a series names.
func TestSharePreviewCountsSeriesPayees(t *testing.T) {
	b, _ := clocked(t, "2027-01-01")
	op := b.spend(b.Private, "-1.00")
	op.Payee = "Both"
	b.create(b.Alice, op)
	for _, name := range []string{"Both", "Series only"} {
		in := b.rent(b.Private, "2100-01-01")
		in.Payee = name
		b.series(b.Alice, in)
	}
	n, err := b.SharePreview(ctx, b.Alice, b.Private)
	b.must(err)
	if n != 2 {
		t.Fatalf("payees = %d", n)
	}
}

// R6: the category of a fee is not lost by « Défaire » either.
func TestUndoKeepsTheCategoryOfAFee(t *testing.T) {
	b, _ := clocked(t, "2027-01-01")
	in := ledger.ScheduleInput{ID: uuid.NewV7(), Account: b.Private, To: &b.Savings,
		Template: ledger.Template{Amount: amount("CHF", "52.00"), Received: ptr(amount("CHF", "50.00")), Fee: ptr(amount("CHF", "2.00")),
			FeeCategory: &b.Food},
		Rule: ledger.Rule{Every: 1, Unit: "month", Start: "2100-01-01"}}
	b.series(b.Alice, in)
	b.again(b.Alice, b.served(b.Alice), func(x *ledger.ScheduleInput) { x.Note = "changed" })
	b.must(b.DeleteCategory(ctx, b.Alice, b.Food, &b.Fees))
	if p := b.next(b.Alice); p.Possible {
		b.undo(b.Alice)
	}
	if c := b.served(b.Alice).FeeCategory; c == nil || *c != b.Fees {
		t.Fatalf("fee category = %v", c)
	}
}

// R7: a series that another member changed since is not taken back, whatever is written of it.
func TestUndoOfASeriesSomebodyElseChanged(t *testing.T) {
	b, _ := clocked(t, "2027-01-01")
	b.series(b.Alice, b.rent(b.Joint, "2100-01-01"))
	// The same words again: nothing differs but who said them.
	b.again(b.Bruno, b.served(b.Bruno), nil)
	p := b.next(b.Alice)
	if p.Possible || p.Reason != "changed" {
		t.Fatalf("next = %+v", p)
	}
	// Once taken back, it is hers again.
	b.undo(b.Bruno)
	if p := b.next(b.Alice); !p.Possible {
		t.Fatalf("after his undo = %+v", p)
	}
}

// The example of the review: the category that replaced hers, then his own choice.
func TestUndoKeepsAnotherMembersCategory(t *testing.T) {
	b, _ := clocked(t, "2027-01-01")
	b.series(b.Alice, b.rent(b.Joint, "2100-01-01"))
	b.must(b.DeleteCategory(ctx, b.Alice, b.Food, &b.Fees))
	other := b.newCategory("Other")
	b.again(b.Bruno, b.served(b.Bruno), func(x *ledger.ScheduleInput) {
		x.Splits = []ledger.SplitInput{{Category: &other, Amount: x.Amount}}
	})
	if p := b.next(b.Alice); p.Possible && p.Schedule != nil {
		t.Fatalf("next = %+v", p)
	}
	if c := b.served(b.Alice).Splits[0].Category; c == nil || *c != other {
		t.Fatalf("category = %v", c)
	}
}
