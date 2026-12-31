package entries_test

import (
	"errors"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/budgets"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/reports"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/store"
)

func project(b ledgertest.Book, name, target string) uuid.UUID {
	b.T.Helper()
	id, err := b.Entries.CreateProject(ctx, b.Alice, entries.ProjectInput{Name: name, Amount: ledgertest.Amount("CHF", target)})
	b.Must(err)
	return id
}

func projects(b ledgertest.Book, who store.Who) []entries.Project {
	b.T.Helper()
	list, err := b.Entries.Projects(ctx, who)
	b.Must(err)
	return list
}

func file(b ledgertest.Book, who store.Who, f entries.Filings) int {
	b.T.Helper()
	n, err := b.Entries.FileOperations(ctx, who, f)
	b.Must(err)
	return n
}

func TestProjectAddsUpWhatEachOneReads(t *testing.T) {
	b := ledgertest.New(t)
	works := project(b, "Works", "1000")
	joint, private := b.Create(b.Alice, b.Spend(b.Joint, "-40.00")), b.Create(b.Alice, b.Spend(b.Private, "-60.00"))
	refund := b.Spend(b.Joint, "10.00")
	refund.Project = &works
	b.Create(b.Alice, refund)
	if n := file(b, b.Alice, entries.Filings{Operations: []uuid.UUID{joint.ID, private.ID}, Project: entries.Set(&works)}); n != 2 {
		t.Fatalf("changed %d", n)
	}
	for _, x := range []struct {
		who   store.Who
		spent string
		count int
	}{{b.Alice, "90.00", 3}, {b.Chloe, "30.00", 2}} {
		p := projects(b, x.who)[0]
		if p.Spent.String() != x.spent || p.Count != x.count || p.Amount.String() != "1000.00" {
			t.Errorf("spent %s, %d operations", p.Spent.String(), p.Count)
		}
	}
	page, err := b.Entries.ListOperations(ctx, b.Chloe, entries.ListFilter{Project: &works})
	b.Must(err)
	if page.Count != 2 {
		t.Errorf("Chloe lists %d", page.Count)
	}

	// Deleted, it lets go of every operation; an older change taken back does not trip on it.
	b.Patch(b.Alice, joint.ID, 2, entries.OperationPatch{Project: entries.Set[uuid.UUID](nil)})
	b.Must(b.Entries.DeleteProject(ctx, b.Bruno, works))
	b.MustUndo(b.Alice)
	back, err := b.Entries.GetOperation(ctx, b.Alice, private.ID)
	b.Must(err)
	if back.Project != nil || len(projects(b, b.Alice)) != 0 {
		t.Errorf("still in %v", back.Project)
	}
}

func TestProjectStaysOutOfTheBudget(t *testing.T) {
	b := ledgertest.NewBudgetBook(t)
	b.Budget(b.Alice, []budgets.LineInput{ledgertest.Envelope(&b.Food, "spent", "500.00")}, b.Joint)
	day := "2026-02-10"
	b.Add(b.Joint, day, "-30.00", &b.Food)
	apart := b.Add(b.Joint, day, "-200.00", &b.Food)
	works := project(b.Book, "Works", "1000")
	file(b.Book, b.Alice, entries.Filings{Operations: []uuid.UUID{apart.ID}, Project: entries.Set(&works)})
	if got := b.Seen(b.Alice, day)[0].Lines[0].Spent.String(); got != "30.00" {
		t.Errorf("the budget counts %s", got)
	}
	// The reports hold it: the money was spent.
	report := b.SpendingOf(b.Alice, reports.SpendingQuery{From: "2026-02-01", To: "2026-02-28", By: "category"})
	if got := report.Currencies[0].Spent.Total.String(); got != "230.00" {
		t.Errorf("the report says %s", got)
	}
}

func TestFileOperations(t *testing.T) {
	b := ledgertest.New(t)
	one, two := b.Create(b.Alice, b.Spend(b.Joint, "-1.00")), b.Create(b.Alice, b.Spend(b.Joint, "-2.00"))
	in := b.Create(b.Alice, b.Spend(b.Joint, "3.00"))
	all := []uuid.UUID{one.ID, two.ID, in.ID}
	if n := file(b, b.Alice, entries.Filings{Operations: all, Category: entries.Set(&b.Fees)}); n != 3 {
		t.Fatalf("changed %d", n)
	}
	got, err := b.Entries.GetOperation(ctx, b.Alice, in.ID)
	b.Must(err)
	if l := got.Splits[0]; *l.Category != b.Fees || !l.Refund {
		t.Errorf("money back on an expense is a refund: %+v", l)
	}
	if n := file(b, b.Alice, entries.Filings{Operations: all, Category: entries.Set(&b.Fees)}); n != 0 {
		t.Errorf("the same again changed %d", n)
	}
	// One gesture takes all of them back.
	b.MustUndo(b.Alice)
	for _, id := range all {
		if got, err = b.Entries.GetOperation(ctx, b.Alice, id); err != nil || *got.Splits[0].Category != b.Food || got.Splits[0].Refund {
			t.Fatalf("%+v %v", got.Splits, err)
		}
	}

	split := b.Spend(b.Joint, "-5.00")
	split.Splits = []entries.SplitInput{{Category: &b.Food, Amount: ledgertest.Amount("CHF", "-2.00")}, {Category: &b.Fees, Amount: ledgertest.Amount("CHF", "-3.00")}}
	lines := b.Create(b.Alice, split)
	works := project(b, "Works", "1000")
	private := b.Create(b.Alice, b.Spend(b.Private, "-1.00"))
	for name, x := range map[string]struct {
		who  store.Who
		f    entries.Filings
		want string
	}{
		"several lines":     {b.Alice, entries.Filings{Operations: []uuid.UUID{one.ID, lines.ID}, Category: entries.Set(&b.Fees)}, "invalid_request"},
		"nothing to set":    {b.Alice, entries.Filings{Operations: all}, "invalid_request"},
		"no such project":   {b.Alice, entries.Filings{Operations: all, Project: entries.Set(&b.Food)}, "invalid_request"},
		"reads only":        {b.Chloe, entries.Filings{Operations: all, Project: entries.Set(&works)}, "forbidden"},
		"one out of sight":  {b.Bruno, entries.Filings{Operations: []uuid.UUID{one.ID, private.ID}, Project: entries.Set(&works)}, "not_found"},
		"one that is a lie": {b.Alice, entries.Filings{Operations: []uuid.UUID{one.ID, uuid.NewV7()}, Project: entries.Set(&works)}, "not_found"},
	} {
		_, err := b.Entries.FileOperations(ctx, x.who, x.f)
		if err == nil || err.Error() != x.want {
			t.Errorf("%s: %v", name, err)
		}
	}
	if got, err = b.Entries.GetOperation(ctx, b.Alice, one.ID); err != nil || *got.Splits[0].Category != b.Food || got.Project != nil {
		t.Errorf("a refusal changed something: %+v %v", got, err)
	}
	// Several lines go into a project whole.
	file(b, b.Alice, entries.Filings{Operations: []uuid.UUID{lines.ID}, Project: entries.Set(&works)})
}

// What was imported before the names were known gets its category from them; what has one keeps it.
func TestFileByKnownNames(t *testing.T) {
	b := ledgertest.New(t)
	_, err := b.Names.ImportKnown(ctx, b.Alice, names.KnownFiles{Debtors: "Burger House: Fees"})
	b.Must(err)
	spend := func(payee, amount string, category *uuid.UUID) entries.Operation {
		in := b.Spend(b.Joint, amount)
		in.Payee, in.Splits[0].Category = payee, category
		return b.Create(b.Alice, in)
	}
	known, unknown, filed := spend("Burger House", "-1.00", nil), spend("Nobody Knows", "-2.00", nil), spend("Burger House", "-3.00", &b.Food)
	split := b.Spend(b.Joint, "-5.00")
	split.Splits = []entries.SplitInput{{Amount: ledgertest.Amount("CHF", "-2.00")}, {Category: &b.Fees, Amount: ledgertest.Amount("CHF", "-3.00")}}
	several := b.Create(b.Alice, split)
	f := entries.Filings{Operations: []uuid.UUID{known.ID, unknown.ID, filed.ID, several.ID}, Known: true}
	if n := file(b, b.Alice, f); n != 1 {
		t.Fatalf("changed %d", n)
	}
	of := func(o entries.Operation) *uuid.UUID { return b.Get(b.Alice, o.ID).Splits[0].Category }
	if c := of(known); c == nil || *c != b.Fees || of(unknown) != nil || *of(filed) != b.Food || of(several) != nil {
		t.Fatalf("categories = %v, %v, %v, %v", c, of(unknown), of(filed), of(several))
	}
	b.MustUndo(b.Alice)
	if of(known) != nil {
		t.Fatal("not undone")
	}
	f.Category = entries.Set(&b.Fees)
	if _, err := b.Entries.FileOperations(ctx, b.Alice, f); err == nil {
		t.Fatal("two things set at once")
	}
}

func TestProjectRefusals(t *testing.T) {
	b := ledgertest.New(t)
	euros, err := b.Entries.CreateProject(ctx, b.Alice, entries.ProjectInput{Name: "Journey", Amount: ledgertest.Amount("EUR", "100")})
	b.Must(err)
	in := b.Spend(b.Joint, "-1.00")
	in.Project = &euros
	var rule *terms.ErrRule
	if _, err := b.Entries.CreateOperation(ctx, b.Alice, in); !errors.As(err, &rule) || rule.Code != "currency_mismatch" {
		t.Errorf("another currency: %v", err)
	}
	francs := ledgertest.Amount("CHF", "100")
	if err := b.Entries.UpdateProject(ctx, b.Alice, euros, entries.ProjectPatch{Amount: &francs}); !errors.As(err, &rule) {
		t.Errorf("its currency changed: %v", err)
	}
	closed := true
	b.Must(b.Entries.UpdateProject(ctx, b.Chloe, euros, entries.ProjectPatch{Closed: &closed}))
	if p := projects(b, b.Alice)[0]; !p.Closed || p.Amount.String() != "100.00" {
		t.Errorf("%+v", p)
	}
}
