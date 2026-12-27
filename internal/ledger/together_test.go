package ledger_test

import (
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
)

// Securities, budgets and repeating operations on one account.
func TestSecuritiesWithBudgetsAndSeries(t *testing.T) {
	b, h := investBook(t)
	bought := b.trade(b.Alice, deal(h, "2026-02-02", "buy", "2", "300.00", "1.00"))
	paid := b.trade(b.Alice, deal(h, "2026-02-09", "dividend", "", "10.00", "1.50"))

	// A purchase is no spending, the tax of a dividend is.
	_, err := b.CreateBudget(ctx, b.Alice, ledger.BudgetInput{Name: "All", Currency: "CHF", Accounts: []uuid.UUID{h.Account},
		Lines: []ledger.LineInput{{Side: "spent", Amount: amount("CHF", "50.00"), Every: 1, Unit: "month", Starts: "2026-01-01"},
			{Side: "received", Amount: amount("CHF", "50.00"), Every: 1, Unit: "month", Starts: "2026-01-01"}}})
	b.must(err)
	counted := func() (out []string) {
		t.Helper()
		list, err := b.Budgets(ctx, b.Alice, "2026-02-15")
		b.must(err)
		for _, l := range list[0].Lines {
			out = append(out, l.Side+" "+l.Spent.String())
		}
		return out
	}
	if got := counted(); len(got) != 2 || got[0] != "spent 1.50" || got[1] != "received 10.00" {
		t.Fatalf("counted = %q", got)
	}

	// What a person says of a line of a dividend outlives a change of the movement.
	op := b.get(b.Alice, *paid.Operation)
	lines := []ledger.SplitInput{}
	for _, l := range op.Splits {
		lines = append(lines, ledger.SplitInput{Kind: l.Kind, Category: l.Category, Amount: l.Amount, Excluded: true})
	}
	_, err = b.UpdateOperation(ctx, b.Alice, op.ID, op.Version, ledger.OperationPatch{Splits: lines})
	b.must(err)
	_, err = b.UpdateTrade(ctx, b.Alice, paid.ID, b.tradeOf(paid.ID).Version, deal(h, "2026-02-09", "dividend", "", "12.00", "1.80"))
	b.must(err)
	if got := counted(); got[0] != "spent 0.00" || got[1] != "received 0.00" {
		t.Fatalf("after the change of an excluded dividend, counted = %q", got)
	}

	// The money of a movement does not repeat without its movement.
	for _, id := range []uuid.UUID{*bought.Operation, *paid.Operation} {
		_, err = b.CreateSchedule(ctx, b.Alice, ledger.ScheduleInput{ID: uuid.NewV7(), From: &id, Rule: ledger.Rule{Every: 1, Unit: "month"}})
		code(t, err, "operation_of_trade")
	}
}
