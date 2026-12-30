package ledgertest

import (
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/budgets"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/store"
)

type BudgetBook struct {
	Book
	Veg, Salary uuid.UUID
}

func NewBudgetBook(t *testing.T) BudgetBook {
	b := BudgetBook{Book: New(t).At("2026-04-15T10:00:00Z")}
	veg, err := b.Names.CreateCategory(ctx, b.Alice, names.CategoryInput{Name: "Vegetables", Sense: "expense", Parent: &b.Food})
	b.Must(err)
	salary, err := b.Names.CreateCategory(ctx, b.Alice, names.CategoryInput{Name: "Salary", Sense: "income"})
	b.Must(err)
	b.Veg, b.Salary = veg.ID, salary.ID
	return b
}

func (b BudgetBook) Add(account uuid.UUID, day, total string, category *uuid.UUID, change ...func(*entries.SplitInput)) entries.Operation {
	b.T.Helper()
	in := b.Spend(account, total)
	in.OperatedOn = Date(day)
	in.Splits = []entries.SplitInput{{Category: category, Amount: Amount("CHF", total)}}
	for _, c := range change {
		c(&in.Splits[0])
	}
	return b.Create(b.Alice, in)
}

func Envelope(category *uuid.UUID, side, a string) budgets.LineInput {
	return budgets.LineInput{Category: category, Side: side, Amount: Amount("CHF", a), Every: 1, Unit: "month", Starts: "2026-01-01"}
}

func (b BudgetBook) Budget(who store.Who, lines []budgets.LineInput, accounts ...uuid.UUID) uuid.UUID {
	b.T.Helper()
	id, err := b.Budgets.CreateBudget(ctx, who, budgets.BudgetInput{Name: "Home", Currency: "CHF", Accounts: accounts, Lines: lines})
	b.Must(err)
	return id
}

func (b BudgetBook) Seen(who store.Who, day string) []budgets.Budget {
	b.T.Helper()
	out, err := b.Budgets.Budgets(ctx, who, terms.Date(day))
	b.Must(err)
	return out
}
