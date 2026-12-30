package ledgertest

import (
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/store"
)

type BudgetBook struct {
	Book
	Veg, Salary uuid.UUID
}

func NewBudgetBook(t *testing.T) BudgetBook {
	b := BudgetBook{Book: New(t).At("2026-04-15T10:00:00Z")}
	veg, err := b.CreateCategory(ctx, b.Alice, ledger.CategoryInput{Name: "Vegetables", Sense: "expense", Parent: &b.Food})
	b.Must(err)
	salary, err := b.CreateCategory(ctx, b.Alice, ledger.CategoryInput{Name: "Salary", Sense: "income"})
	b.Must(err)
	b.Veg, b.Salary = veg.ID, salary.ID
	return b
}

func (b BudgetBook) Add(account uuid.UUID, day, total string, category *uuid.UUID, change ...func(*ledger.SplitInput)) ledger.Operation {
	b.T.Helper()
	in := b.Spend(account, total)
	in.OperatedOn = Date(day)
	in.Splits = []ledger.SplitInput{{Category: category, Amount: Amount("CHF", total)}}
	for _, c := range change {
		c(&in.Splits[0])
	}
	return b.Create(b.Alice, in)
}

func Envelope(category *uuid.UUID, side, a string) ledger.LineInput {
	return ledger.LineInput{Category: category, Side: side, Amount: Amount("CHF", a), Every: 1, Unit: "month", Starts: "2026-01-01"}
}

func (b BudgetBook) Budget(who store.Who, lines []ledger.LineInput, accounts ...uuid.UUID) uuid.UUID {
	b.T.Helper()
	id, err := b.CreateBudget(ctx, who, ledger.BudgetInput{Name: "Home", Currency: "CHF", Accounts: accounts, Lines: lines})
	b.Must(err)
	return id
}

func (b BudgetBook) Seen(who store.Who, day string) []ledger.Budget {
	b.T.Helper()
	out, err := b.Budgets(ctx, who, ledger.Date(day))
	b.Must(err)
	return out
}
