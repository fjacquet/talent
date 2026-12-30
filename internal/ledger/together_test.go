package ledger_test

import (
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/budgets"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/plan"
)

// Securities, budgets and repeating operations on one account.
func TestSecuritiesWithBudgetsAndSeries(t *testing.T) {
	b, h := ledgertest.InvestBook(t)
	bought := b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-02", "buy", "2", "300.00", "1.00"))
	paid := b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-09", "dividend", "", "10.00", "1.50"))

	// A purchase is no spending, the tax of a dividend is.
	_, err := b.Budgets.CreateBudget(ctx, b.Alice, budgets.BudgetInput{Name: "All", Currency: "CHF", Accounts: []uuid.UUID{h.Account},
		Lines: []budgets.LineInput{{Side: "spent", Amount: ledgertest.Amount("CHF", "50.00"), Every: 1, Unit: "month", Starts: "2026-01-01"},
			{Side: "received", Amount: ledgertest.Amount("CHF", "50.00"), Every: 1, Unit: "month", Starts: "2026-01-01"}}})
	b.Must(err)
	counted := func() (out []string) {
		t.Helper()
		list, err := b.Budgets.Budgets(ctx, b.Alice, "2026-02-15")
		b.Must(err)
		for _, l := range list[0].Lines {
			out = append(out, l.Side+" "+l.Spent.String())
		}
		return out
	}
	if got := counted(); len(got) != 2 || got[0] != "spent 1.50" || got[1] != "received 10.00" {
		t.Fatalf("counted = %q", got)
	}

	// What a person says of a line of a dividend outlives a change of the movement.
	op := b.Get(b.Alice, *paid.Operation)
	lines := []entries.SplitInput{}
	for _, l := range op.Splits {
		lines = append(lines, entries.SplitInput{Kind: l.Kind, Category: l.Category, Amount: l.Amount, Excluded: true})
	}
	_, err = b.Entries.UpdateOperation(ctx, b.Alice, op.ID, op.Version, entries.OperationPatch{Splits: lines})
	b.Must(err)
	_, err = b.Securities.UpdateTrade(ctx, b.Alice, paid.ID, b.TradeOf(paid.ID).Version, ledgertest.Deal(h, "2026-02-09", "dividend", "", "12.00", "1.80"))
	b.Must(err)
	if got := counted(); got[0] != "spent 0.00" || got[1] != "received 0.00" {
		t.Fatalf("after the change of an excluded dividend, counted = %q", got)
	}

	// The money of a movement does not repeat without its movement.
	for _, id := range []uuid.UUID{*bought.Operation, *paid.Operation} {
		_, err = b.Plan.CreateSchedule(ctx, b.Alice, plan.ScheduleInput{ID: uuid.NewV7(), From: &id, Rule: plan.Rule{Every: 1, Unit: "month"}})
		ledgertest.Code(t, err, "operation_of_trade")
	}
}
