package ledger_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/store"
)

// What is left is made of what the person reads: nothing of an account they do not read, neither a
// figure, a name nor a gap, with or without the Go checks.
func TestLeewayOfWhatIsRead(t *testing.T) {
	b := newBudgetBook(t) // 15 April 2026: Private 1000 (Alice alone), Joint 500, Savings 2000 (Bruno sees its balance)
	salary := b.rent(b.Private, "2026-04-25")
	salary.Amount, salary.Splits, salary.Payee = amount("CHF", "4000.00"), nil, "Employer"
	b.series(b.Alice, salary)
	landlord := b.rent(b.Private, "2026-04-22")
	b.series(b.Alice, landlord)
	move := chf(b.Private, b.Joint, "100.00")
	move.Date = "2026-04-18"
	moved := b.transfer(b.Alice, move)
	b.add(b.Joint, "2026-04-20", "-800.00", &b.Food)

	for _, skip := range []bool{false, true} {
		b.Service.SkipAccessChecks = skip
		figure := func(who store.Who) (string, string) {
			t.Helper()
			out, err := b.Leeway(ctx, who)
			b.must(err)
			c := out.Currencies[0] // CHF comes first
			text, err := json.Marshal(out)
			b.must(err)
			return fmt.Sprintf("%s %s %d items", c.Until, c.Left.String(), len(c.Items)), string(text)
		}
		// Three balances, the bill of 800 and the rent of 100; what moves between two of them is nothing.
		if got, _ := figure(b.Alice); got != "2026-04-25 2600.00 5 items" {
			t.Errorf("skip %v: Alice: %s", skip, got)
		}
		// The joint account and its bill; what comes to it from elsewhere is no income.
		// Without the Go checks row-level security still hides the private account; the balance of the
		// savings, which Bruno may see without reading it, is kept out by those checks alone.
		want, hiddenToo := "2026-04-30 -300.00 2 items", []string{b.Savings.String()}
		if skip {
			want, hiddenToo = "2026-04-30 1700.00 3 items", nil
		}
		got, text := figure(b.Bruno)
		if got != want {
			t.Errorf("skip %v: Bruno: %s", skip, got)
		}
		for _, hidden := range append(hiddenToo, b.Private.String(), "Employer", "Landlord", "4000.00") {
			if strings.Contains(text, hidden) {
				t.Errorf("skip %v: Bruno is told %q: %s", skip, hidden, text)
			}
		}
	}

	// Bruno confirms what arrives on the joint account: Alice's side stays planned, and nothing is counted twice.
	b.Service.SkipAccessChecks = false
	later := b.at("2026-04-19T10:00:00Z")
	later.confirmed(b.Bruno, moved.Operations[1].ID)
	out, err := later.Leeway(ctx, b.Alice)
	b.must(err)
	if got := out.Currencies[0].Left.String(); got != "2600.00" {
		t.Errorf("with one side of the transfer confirmed: %s", got)
	}
	later.confirmed(b.Alice, moved.Operations[0].ID)
	out, err = later.Leeway(ctx, b.Alice)
	b.must(err)
	if got := out.Currencies[0].Left.String(); got != "2600.00" {
		t.Errorf("with both: %s", got)
	}
}

// confirmed says that a planned operation has happened, as who.
func (b book) confirmed(who store.Who, id uuid.UUID) {
	b.t.Helper()
	op := b.get(who, id)
	_, err := b.Confirm(ctx, who, id, op.Version, nil)
	b.must(err)
}
