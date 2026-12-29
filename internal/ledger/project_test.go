package ledger_test

import (
	"errors"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/store"
)

func (b book) project(name, target string) uuid.UUID {
	b.t.Helper()
	id, err := b.CreateProject(ctx, b.Alice, ledger.ProjectInput{Name: name, Amount: amount("CHF", target)})
	b.must(err)
	return id
}

func (b book) projects(who store.Who) []ledger.Project {
	b.t.Helper()
	list, err := b.Projects(ctx, who)
	b.must(err)
	return list
}

func (b book) file(who store.Who, f ledger.Filings) int {
	b.t.Helper()
	n, err := b.FileOperations(ctx, who, f)
	b.must(err)
	return n
}

func TestProjectAddsUpWhatEachOneReads(t *testing.T) {
	b := newBook(t)
	works := b.project("Works", "1000")
	joint, private := b.create(b.Alice, b.spend(b.Joint, "-40.00")), b.create(b.Alice, b.spend(b.Private, "-60.00"))
	refund := b.spend(b.Joint, "10.00")
	refund.Project = &works
	b.create(b.Alice, refund)
	if n := b.file(b.Alice, ledger.Filings{Operations: []uuid.UUID{joint.ID, private.ID}, Project: ledger.Set(&works)}); n != 2 {
		t.Fatalf("changed %d", n)
	}
	for _, x := range []struct {
		who   store.Who
		spent string
		count int
	}{{b.Alice, "90.00", 3}, {b.Chloe, "30.00", 2}} {
		p := b.projects(x.who)[0]
		if p.Spent.String() != x.spent || p.Count != x.count || p.Amount.String() != "1000.00" {
			t.Errorf("spent %s, %d operations", p.Spent.String(), p.Count)
		}
	}
	page, err := b.ListOperations(ctx, b.Chloe, ledger.ListFilter{Project: &works})
	b.must(err)
	if page.Count != 2 {
		t.Errorf("Chloe lists %d", page.Count)
	}

	// Deleted, it lets go of every operation; an older change taken back does not trip on it.
	b.patch(b.Alice, joint.ID, 2, ledger.OperationPatch{Project: ledger.Set[uuid.UUID](nil)})
	b.must(b.DeleteProject(ctx, b.Bruno, works))
	b.undo(b.Alice)
	back, err := b.GetOperation(ctx, b.Alice, private.ID)
	b.must(err)
	if back.Project != nil || len(b.projects(b.Alice)) != 0 {
		t.Errorf("still in %v", back.Project)
	}
}

func TestProjectStaysOutOfTheBudget(t *testing.T) {
	b := newBudgetBook(t)
	b.budget(b.Alice, []ledger.LineInput{envelope(&b.Food, "spent", "500.00")}, b.Joint)
	day := "2026-02-10"
	b.add(b.Joint, day, "-30.00", &b.Food)
	apart := b.add(b.Joint, day, "-200.00", &b.Food)
	works := b.project("Works", "1000")
	b.file(b.Alice, ledger.Filings{Operations: []uuid.UUID{apart.ID}, Project: ledger.Set(&works)})
	if got := b.seen(b.Alice, day)[0].Lines[0].Spent.String(); got != "30.00" {
		t.Errorf("the budget counts %s", got)
	}
	// The reports hold it: the money was spent.
	report := b.spending(b.Alice, ledger.SpendingQuery{From: "2026-02-01", To: "2026-02-28", By: "category"})
	if got := report.Currencies[0].Spent.Total.String(); got != "230.00" {
		t.Errorf("the report says %s", got)
	}
}

func TestFileOperations(t *testing.T) {
	b := newBook(t)
	one, two := b.create(b.Alice, b.spend(b.Joint, "-1.00")), b.create(b.Alice, b.spend(b.Joint, "-2.00"))
	in := b.create(b.Alice, b.spend(b.Joint, "3.00"))
	all := []uuid.UUID{one.ID, two.ID, in.ID}
	if n := b.file(b.Alice, ledger.Filings{Operations: all, Category: ledger.Set(&b.Fees)}); n != 3 {
		t.Fatalf("changed %d", n)
	}
	got, err := b.GetOperation(ctx, b.Alice, in.ID)
	b.must(err)
	if l := got.Splits[0]; *l.Category != b.Fees || !l.Refund {
		t.Errorf("money back on an expense is a refund: %+v", l)
	}
	if n := b.file(b.Alice, ledger.Filings{Operations: all, Category: ledger.Set(&b.Fees)}); n != 0 {
		t.Errorf("the same again changed %d", n)
	}
	// One gesture takes all of them back.
	b.undo(b.Alice)
	for _, id := range all {
		if got, err = b.GetOperation(ctx, b.Alice, id); err != nil || *got.Splits[0].Category != b.Food || got.Splits[0].Refund {
			t.Fatalf("%+v %v", got.Splits, err)
		}
	}

	split := b.spend(b.Joint, "-5.00")
	split.Splits = []ledger.SplitInput{{Category: &b.Food, Amount: amount("CHF", "-2.00")}, {Category: &b.Fees, Amount: amount("CHF", "-3.00")}}
	lines := b.create(b.Alice, split)
	works := b.project("Works", "1000")
	private := b.create(b.Alice, b.spend(b.Private, "-1.00"))
	for name, x := range map[string]struct {
		who  store.Who
		f    ledger.Filings
		want string
	}{
		"several lines":     {b.Alice, ledger.Filings{Operations: []uuid.UUID{one.ID, lines.ID}, Category: ledger.Set(&b.Fees)}, "invalid_request"},
		"nothing to set":    {b.Alice, ledger.Filings{Operations: all}, "invalid_request"},
		"no such project":   {b.Alice, ledger.Filings{Operations: all, Project: ledger.Set(&b.Food)}, "invalid_request"},
		"reads only":        {b.Chloe, ledger.Filings{Operations: all, Project: ledger.Set(&works)}, "forbidden"},
		"one out of sight":  {b.Bruno, ledger.Filings{Operations: []uuid.UUID{one.ID, private.ID}, Project: ledger.Set(&works)}, "not_found"},
		"one that is a lie": {b.Alice, ledger.Filings{Operations: []uuid.UUID{one.ID, uuid.NewV7()}, Project: ledger.Set(&works)}, "not_found"},
	} {
		_, err := b.FileOperations(ctx, x.who, x.f)
		if err == nil || err.Error() != x.want {
			t.Errorf("%s: %v", name, err)
		}
	}
	if got, err = b.GetOperation(ctx, b.Alice, one.ID); err != nil || *got.Splits[0].Category != b.Food || got.Project != nil {
		t.Errorf("a refusal changed something: %+v %v", got, err)
	}
	// Several lines go into a project whole.
	b.file(b.Alice, ledger.Filings{Operations: []uuid.UUID{lines.ID}, Project: ledger.Set(&works)})
}

func TestProjectRefusals(t *testing.T) {
	b := newBook(t)
	euros, err := b.CreateProject(ctx, b.Alice, ledger.ProjectInput{Name: "Journey", Amount: amount("EUR", "100")})
	b.must(err)
	in := b.spend(b.Joint, "-1.00")
	in.Project = &euros
	var rule *ledger.ErrRule
	if _, err := b.CreateOperation(ctx, b.Alice, in); !errors.As(err, &rule) || rule.Code != "currency_mismatch" {
		t.Errorf("another currency: %v", err)
	}
	francs := amount("CHF", "100")
	if err := b.UpdateProject(ctx, b.Alice, euros, ledger.ProjectPatch{Amount: &francs}); !errors.As(err, &rule) {
		t.Errorf("its currency changed: %v", err)
	}
	closed := true
	b.must(b.UpdateProject(ctx, b.Chloe, euros, ledger.ProjectPatch{Closed: &closed}))
	if p := b.projects(b.Alice)[0]; !p.Closed || p.Amount.String() != "100.00" {
		t.Errorf("%+v", p)
	}
}
