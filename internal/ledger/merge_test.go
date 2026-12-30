package ledger_test

import (
	"encoding/json"
	"regexp"
	"slices"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/ledger/budgets"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/store"
)

// books is the whole content of the tables a merge touches.
func books(b ledgertest.Book) (state string) {
	b.T.Helper()
	for _, table := range []string{"category", "split", "known_label", "payee", "operation", "logo"} {
		var rows string
		b.Must(b.DB.Super.QueryRow(ctx, "SELECT coalesce(string_agg(x::text, ';' ORDER BY x::text), '') FROM talent."+table+" x").Scan(&rows))
		state += table + ":" + rows + "\n"
	}
	return state
}

func category(b ledgertest.Book, name, sense string, parent *uuid.UUID) uuid.UUID {
	b.T.Helper()
	c, err := b.Names.CreateCategory(ctx, b.Alice, names.CategoryInput{Name: name, Sense: sense, Parent: parent})
	b.Must(err)
	return c.ID
}

// Test 34: a category merged everywhere, operations of a private account included, and nothing said.
func Test34MergingCategoriesTellsNothingAndComesBack(t *testing.T) {
	b := ledgertest.New(t)
	b.Enter(b.Joint, "-1.00", "2026-01-05", "") // no category
	seen := b.Create(b.Bruno, b.Spend(b.Joint, "-10.00"))
	hidden := b.Create(b.Alice, b.Spend(b.Private, "-20.00"))
	child := category(b, "Snacks", "expense", &b.Food)
	other := category(b, "Groceries", "expense", nil)
	b.Must(b.Names.SetKnownLabel(ctx, b.Alice, names.KnownLabel{Kind: "name", Sense: "expense", Label: "Corner", Category: b.Food}))

	p, err := b.PreviewCategoryMerge(ctx, b.Bruno, b.Food, other)
	b.Must(err)
	if p.Operations != 1 || p.BecomesShared {
		t.Fatalf("preview = %+v", p)
	}
	_, err = b.PreviewCategoryMerge(ctx, b.Bruno, other, category(b, "Pay", "income", nil))
	ledgertest.Code(t, err, "category_replacement")
	_, err = b.PreviewCategoryMerge(ctx, b.Bruno, b.Food, child)
	b.Must(err) // the child of the merged one takes its place
	before := books(b)
	b.Must(b.MergeCategory(ctx, b.Bruno, b.Food, child))
	b.MustUndo(b.Bruno)
	if now := books(b); now != before {
		t.Fatalf("a target raised from below did not go back:\n%s\n%s", before, now)
	}
	b.Must(b.MergeCategory(ctx, b.Bruno, b.Food, other))
	for _, id := range []uuid.UUID{seen.ID, hidden.ID} {
		if got := b.Get(b.Alice, id); *got.Splits[0].Category != other || got.Version != 1 {
			t.Fatalf("merged = %+v", got)
		}
	}
	next, err := b.NextUndo(ctx, b.Bruno)
	b.Must(err)
	if !next.Possible || next.Merge == nil || next.Merge.From != "Food" || next.Operation != nil {
		t.Fatalf("next = %+v", next)
	}
	b.MustUndo(b.Bruno)
	if now := books(b); now != before {
		t.Fatalf("not as it was:\n%s\n%s", before, now)
	}

	// What changed since stays as it is now, and blocks nothing (test 34).
	b.Must(b.MergeCategory(ctx, b.Bruno, b.Food, other))
	b.Patch(b.Alice, hidden.ID, 1, entries.OperationPatch{Splits: []entries.SplitInput{{Category: &child, Amount: ledgertest.Amount("CHF", "-20.00")}}})
	b.MustUndo(b.Bruno)
	if got := b.Get(b.Alice, hidden.ID); *got.Splits[0].Category != child {
		t.Fatalf("a later change was taken back: %+v", got)
	}
	if got := b.Get(b.Alice, seen.ID); *got.Splits[0].Category != b.Food {
		t.Fatalf("what stayed did not go back: %+v", got)
	}
}

var ids = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

// Nothing Bruno is told of a merge and its undo depends on what happens out of his sight.
func Test34UndoingAMergeAnswersTheSame(t *testing.T) {
	told := func(change string) string {
		b := ledgertest.New(t)
		b.Create(b.Bruno, b.Spend(b.Joint, "-10.00"))
		hidden := b.Create(b.Alice, b.Spend(b.Private, "-20.00"))
		other := category(b, "Groceries", "expense", nil)
		var out []any
		p, err := b.PreviewCategoryMerge(ctx, b.Bruno, b.Food, other)
		b.Must(err)
		b.Must(b.MergeCategory(ctx, b.Bruno, b.Food, other))
		switch change {
		case "deleted":
			b.Remove(b.Alice, hidden.ID, 1)
		case "reclassified":
			b.Patch(b.Alice, hidden.ID, 1, entries.OperationPatch{Splits: []entries.SplitInput{{Category: &b.Fees, Amount: ledgertest.Amount("CHF", "-20.00")}}})
		}
		next, err := b.NextUndo(ctx, b.Bruno)
		b.Must(err)
		done, err := b.Undo(ctx, b.Bruno, next.ActionRef)
		b.Must(err)
		again, err := b.NextUndo(ctx, b.Bruno)
		b.Must(err)
		out = append(out, p, next, done, again)
		raw, err := json.Marshal(out)
		b.Must(err)
		return ids.ReplaceAllString(string(raw), "*")
	}
	quiet := told("")
	for _, change := range []string{"deleted", "reclassified"} {
		if got := told(change); got != quiet {
			t.Errorf("%s:\n%s\n%s", change, quiet, got)
		}
	}
}

// A merge that nothing of one's own can take back is passed over, as transitions.md says.
func TestMergeMergedAgainIsPassedOver(t *testing.T) {
	b := ledgertest.New(t)
	pay := func(who store.Who, account uuid.UUID, payee string) entries.Operation {
		in := b.Spend(account, "-5.00")
		in.Payee = payee
		return b.Create(who, in)
	}
	coop, city := pay(b.Bruno, b.Joint, "Coop"), pay(b.Bruno, b.Joint, "City")
	mine := pay(b.Alice, b.Private, "Mine")
	b.Must(b.MergePayee(ctx, b.Alice, *mine.PayeeID, *coop.PayeeID))
	b.Must(b.MergePayee(ctx, b.Bruno, *coop.PayeeID, *city.PayeeID))
	next, err := b.NextUndo(ctx, b.Alice)
	b.Must(err)
	if !next.Possible || next.Action != "create" || next.Operation == nil || next.Operation.ID != mine.ID {
		t.Fatalf("next = %+v", next)
	}
}

// Every name made common by a merge is private again once it is taken back.
func TestUndoingAMergeHidesEarlierNamesAgain(t *testing.T) {
	b := ledgertest.New(t)
	pay := func(account uuid.UUID, payee string) entries.Operation {
		in := b.Spend(account, "-5.00")
		in.Payee = payee
		return b.Create(b.Alice, in)
	}
	coop, first, second := pay(b.Joint, "Coop"), pay(b.Private, "First"), pay(b.Private, "Second")
	b.Must(b.MergePayee(ctx, b.Alice, *first.PayeeID, *second.PayeeID))
	b.Must(b.MergePayee(ctx, b.Alice, *second.PayeeID, *coop.PayeeID))
	b.MustUndo(b.Alice)
	var common int
	b.Must(b.DB.Super.QueryRow(ctx, "SELECT count(*) FROM talent.payee WHERE shared AND id <> $1", *coop.PayeeID).Scan(&common))
	if common != 0 {
		t.Fatalf("%d private names stay common", common)
	}
}

// A screen opened before a merge gives a logo to the old payee: nothing takes it, and the undo works.
func TestNoLogoForAMergedName(t *testing.T) {
	b := ledgertest.New(t)
	pay := func(payee string) entries.Operation {
		in := b.Spend(b.Private, "-5.00")
		in.Payee = payee
		return b.Create(b.Alice, in)
	}
	old, target := pay("Old"), pay("Target")
	first, err := b.Entries.SetLogo(ctx, b.Alice, entries.PayeeLogo, *old.PayeeID, "", []byte("\x89PNG"))
	b.Must(err)
	b.Must(b.MergePayee(ctx, b.Alice, *old.PayeeID, *target.PayeeID))
	_, err = b.Entries.SetLogo(ctx, b.Alice, entries.PayeeLogo, *old.PayeeID, "", []byte("\x89PNG"))
	ledgertest.Code(t, err, "not_found")
	b.Must(b.Names.ChooseLogos(ctx, b.Alice, []names.LogoChoice{{Key: "old", Payees: []uuid.UUID{*old.PayeeID}, Site: "example.org", Image: []byte("\x89PNG")}}))
	b.MustUndo(b.Alice)
	if got := b.Get(b.Alice, old.ID); got.Logo == nil || *got.Logo != first || b.Get(b.Alice, target.ID).Logo != nil {
		t.Fatalf("logos = %+v", got)
	}
}

// A merged payee keeps its logo when the target has one: who saw the payee still reads it, nobody else.
func TestLogoLeftOnAMergedName(t *testing.T) {
	b := ledgertest.New(t)
	for _, account := range []uuid.UUID{b.Private, b.Joint} {
		var payees, logos [2]uuid.UUID
		for i, name := range []string{"Old", "Target"} {
			in := b.Spend(account, "-5.00")
			in.Payee = name + " " + account.String()
			payees[i] = *b.Create(b.Alice, in).PayeeID
			logo, err := b.Entries.SetLogo(ctx, b.Alice, entries.PayeeLogo, payees[i], "", []byte("\x89PNG"))
			b.Must(err)
			logos[i] = logo
		}
		b.Must(b.MergePayee(ctx, b.Alice, payees[0], payees[1]))
		_, err := b.Entries.Logo(ctx, b.Alice, logos[0])
		b.Must(err)
		_, err = b.Entries.Logo(ctx, b.Bruno, logos[0])
		if account == b.Private {
			ledgertest.Code(t, err, "not_found")
		} else {
			b.Must(err)
		}
	}
}

func TestMergingPayees(t *testing.T) {
	b := ledgertest.New(t)
	pay := func(account uuid.UUID, payee string) entries.Operation {
		in := b.Spend(account, "-5.00")
		in.Payee = payee
		return b.Create(b.Alice, in)
	}
	common := pay(b.Joint, "Coop")
	mine := pay(b.Private, "COOP-2231 MONTREUX")
	secret := pay(b.Private, "My own")
	list, err := b.Names.PayeeList(ctx, b.Alice)
	b.Must(err)
	if len(list) != 3 || list[0].Key != list[1].Key || list[0].Uses != 1 || *list[0].Category != b.Food {
		t.Fatalf("list = %+v", list)
	}
	brunos, err := b.Names.PayeeList(ctx, b.Bruno)
	b.Must(err)
	if len(brunos) != 1 {
		t.Fatalf("Bruno sees %+v", brunos)
	}
	_, err = b.PreviewPayeeMerge(ctx, b.Bruno, *mine.PayeeID, *common.PayeeID)
	ledgertest.Code(t, err, "not_found")
	_, err = b.PreviewPayeeMerge(ctx, b.Alice, *common.PayeeID, *mine.PayeeID)
	ledgertest.Code(t, err, "merge_private")
	p, err := b.PreviewPayeeMerge(ctx, b.Alice, *mine.PayeeID, *common.PayeeID)
	b.Must(err)
	if p.Operations != 1 || !p.BecomesShared {
		t.Fatalf("preview = %+v", p)
	}
	_, err = b.Entries.SetLogo(ctx, b.Alice, entries.PayeeLogo, *mine.PayeeID, "", []byte("\x89PNG"))
	b.Must(err)
	before := books(b)
	b.Must(b.MergePayee(ctx, b.Alice, *mine.PayeeID, *common.PayeeID))
	got := b.Get(b.Alice, mine.ID)
	if got.Payee != "Coop" || got.Logo == nil || b.Get(b.Bruno, common.ID).Logo == nil {
		t.Fatalf("merged = %+v", got)
	}
	// So does the logo in the preview of an import.
	if r := b.PreviewFile(b.Alice, ledgertest.Camt("", 0, 1, 31, []ledgertest.BankEntry{{Day: 15, Cents: -500, Ref: "M1", Info: "COOP-2231 MONTREUX"}})).Rows[0]; r.Logo == nil || *r.Logo != *got.Logo {
		t.Fatalf("row = %+v", r)
	}
	// The old name leads to the target, typed or sent again.
	again := b.Spend(b.Joint, "-5.00")
	again.Payee = "coop-2231 montreux"
	if o := b.Create(b.Bruno, again); *o.PayeeID != *common.PayeeID {
		t.Fatalf("alias = %+v", o)
	}
	if o := b.Create(b.Bruno, again); !o.Replayed() {
		t.Fatalf("replay = %+v", o)
	}
	list, err = b.Names.PayeeList(ctx, b.Alice)
	b.Must(err)
	if len(list) != 2 || slices.ContainsFunc(list, func(s names.PayeeSummary) bool { return s.ID == *mine.PayeeID }) {
		t.Fatalf("list = %+v", list)
	}
	b.MustUndo(b.Alice)
	// Bruno's later operation stays with the target; all else is as it was, private again included.
	var shared bool
	b.Must(b.DB.Super.QueryRow(ctx, "SELECT shared FROM talent.payee WHERE id = $1", *mine.PayeeID).Scan(&shared))
	if shared || b.Get(b.Alice, mine.ID).Payee != "COOP-2231 MONTREUX" || b.Get(b.Alice, secret.ID).Payee != "My own" {
		t.Fatalf("not back:\n%s\n%s", before, books(b))
	}

	// An older undo that would bring a merged payee back goes to its target.
	b.Patch(b.Alice, secret.ID, 1, entries.OperationPatch{Payee: new("Elsewhere")})
	shop := pay(b.Joint, "Coop shop")
	b.Must(b.MergePayee(ctx, b.Bruno, *shop.PayeeID, *common.PayeeID))
	b.Move(b.Alice, b.Get(b.Alice, shop.ID), "clear")
	b.MustUndo(b.Alice)
	b.MustUndo(b.Alice) // the creation of shop
	b.Patch(b.Alice, secret.ID, 2, entries.OperationPatch{Payee: new("Coop")})
	b.Must(b.RenamePayee(ctx, b.Alice, *common.PayeeID, "Coop City"))
	if b.Get(b.Bruno, common.ID).Payee != "Coop City" {
		t.Fatal("not renamed")
	}
}

// A payee whose logo was refused for good takes none from the one merged into it.
func TestRefusedLogoStaysRefused(t *testing.T) {
	b := ledgertest.New(t)
	pay := func(payee string) entries.Operation {
		in := b.Spend(b.Private, "-5.00")
		in.Payee = payee
		return b.Create(b.Alice, in)
	}
	old, target := pay("Old"), pay("Target")
	_, err := b.Entries.SetLogo(ctx, b.Alice, entries.PayeeLogo, *old.PayeeID, "", []byte("\x89PNG"))
	b.Must(err)
	b.Must(b.Names.ChooseLogos(ctx, b.Alice, []names.LogoChoice{{Key: "target", Payees: []uuid.UUID{*target.PayeeID}}}))
	b.Must(b.MergePayee(ctx, b.Alice, *old.PayeeID, *target.PayeeID))
	if got := b.Get(b.Alice, target.ID); got.Logo != nil {
		t.Fatalf("a refused logo came back: %+v", got)
	}
}

// The preview of a merge says what becomes of the lines of the budgets one sees, and of those only.
func TestPreviewOfACategoryMergeSaysWhatBecomesOfBudgetLines(t *testing.T) {
	b := ledgertest.NewBudgetBook(t)
	other := category(b.Book, "Groceries", "expense", nil)
	yearly := ledgertest.Envelope(&other, "spent", "900.00")
	yearly.Every, yearly.Unit = 1, "year"
	b.Budget(b.Alice, []budgets.LineInput{ledgertest.Envelope(&b.Food, "spent", "100.00"), ledgertest.Envelope(&other, "spent", "50.00")}, b.Joint)
	_, err := b.Budgets.CreateBudget(ctx, b.Alice, budgets.BudgetInput{Name: "Mine", Currency: "CHF", Accounts: []uuid.UUID{b.Private},
		Lines: []budgets.LineInput{ledgertest.Envelope(&b.Food, "spent", "100.00"), yearly}})
	b.Must(err)
	budgetBooks := func() (state string) {
		for _, table := range []string{"category", "budget_line", "budget_amount", "merge", "change_log", "space"} {
			var rows string
			b.Must(b.DB.Super.QueryRow(ctx, "SELECT coalesce(string_agg(x::text, ';' ORDER BY x::text), '') FROM talent."+table+" x").Scan(&rows))
			state += table + ":" + rows + "\n"
		}
		return state
	}
	bakery := category(b.Book, "Bakery", "expense", nil)
	before := budgetBooks()

	p, err := b.PreviewCategoryMerge(ctx, b.Alice, b.Food, other)
	b.Must(err)
	want := []ledger.MergedLine{{Budget: "Home", Side: "spent", Added: true}, {Budget: "Mine", Side: "spent"}}
	if !slices.Equal(p.BudgetLines, want) {
		t.Fatalf("lines = %+v", p.BudgetLines)
	}
	p, err = b.PreviewCategoryMerge(ctx, b.Bruno, b.Food, other)
	b.Must(err)
	if p.BudgetLines != nil {
		t.Fatalf("Bruno is told of %+v", p.BudgetLines)
	}
	// A line that only changes category is not spoken of.
	p, err = b.PreviewCategoryMerge(ctx, b.Alice, b.Food, bakery)
	b.Must(err)
	if p.BudgetLines != nil {
		t.Fatalf("a moved line: %+v", p.BudgetLines)
	}
	if now := budgetBooks(); now != before {
		t.Fatalf("a preview wrote:\n%s\n%s", before, now)
	}
}
