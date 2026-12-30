package ledger_test

import (
	"encoding/json"
	"regexp"
	"slices"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/store"
)

// books is the whole content of the tables a merge touches.
func (b book) books() (state string) {
	b.t.Helper()
	for _, table := range []string{"category", "split", "known_label", "payee", "operation", "logo"} {
		var rows string
		b.must(b.db.Super.QueryRow(ctx, "SELECT coalesce(string_agg(x::text, ';' ORDER BY x::text), '') FROM talent."+table+" x").Scan(&rows))
		state += table + ":" + rows + "\n"
	}
	return state
}

func (b book) category(name, sense string, parent *uuid.UUID) uuid.UUID {
	b.t.Helper()
	c, err := b.CreateCategory(ctx, b.Alice, ledger.CategoryInput{Name: name, Sense: sense, Parent: parent})
	b.must(err)
	return c.ID
}

// Test 34: a category merged everywhere, operations of a private account included, and nothing said.
func Test34MergingCategoriesTellsNothingAndComesBack(t *testing.T) {
	b := newBook(t)
	b.enter(b.Joint, "-1.00", "2026-01-05", "") // no category
	seen := b.create(b.Bruno, b.spend(b.Joint, "-10.00"))
	hidden := b.create(b.Alice, b.spend(b.Private, "-20.00"))
	child := b.category("Snacks", "expense", &b.Food)
	other := b.category("Groceries", "expense", nil)
	b.must(b.SetKnownLabel(ctx, b.Alice, ledger.KnownLabel{Kind: "name", Sense: "expense", Label: "Corner", Category: b.Food}))

	p, err := b.PreviewCategoryMerge(ctx, b.Bruno, b.Food, other)
	b.must(err)
	if p.Operations != 1 || p.BecomesShared {
		t.Fatalf("preview = %+v", p)
	}
	_, err = b.PreviewCategoryMerge(ctx, b.Bruno, other, b.category("Pay", "income", nil))
	code(t, err, "category_replacement")
	_, err = b.PreviewCategoryMerge(ctx, b.Bruno, b.Food, child)
	b.must(err) // the child of the merged one takes its place
	before := b.books()
	b.must(b.MergeCategory(ctx, b.Bruno, b.Food, child))
	b.undo(b.Bruno)
	if now := b.books(); now != before {
		t.Fatalf("a target raised from below did not go back:\n%s\n%s", before, now)
	}
	b.must(b.MergeCategory(ctx, b.Bruno, b.Food, other))
	for _, id := range []uuid.UUID{seen.ID, hidden.ID} {
		if got := b.get(b.Alice, id); *got.Splits[0].Category != other || got.Version != 1 {
			t.Fatalf("merged = %+v", got)
		}
	}
	next, err := b.NextUndo(ctx, b.Bruno)
	b.must(err)
	if !next.Possible || next.Merge == nil || next.Merge.From != "Food" || next.Operation != nil {
		t.Fatalf("next = %+v", next)
	}
	b.undo(b.Bruno)
	if now := b.books(); now != before {
		t.Fatalf("not as it was:\n%s\n%s", before, now)
	}

	// What changed since stays as it is now, and blocks nothing (test 34).
	b.must(b.MergeCategory(ctx, b.Bruno, b.Food, other))
	b.patch(b.Alice, hidden.ID, 1, ledger.OperationPatch{Splits: []ledger.SplitInput{{Category: &child, Amount: amount("CHF", "-20.00")}}})
	b.undo(b.Bruno)
	if got := b.get(b.Alice, hidden.ID); *got.Splits[0].Category != child {
		t.Fatalf("a later change was taken back: %+v", got)
	}
	if got := b.get(b.Alice, seen.ID); *got.Splits[0].Category != b.Food {
		t.Fatalf("what stayed did not go back: %+v", got)
	}
}

var ids = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

// Nothing Bruno is told of a merge and its undo depends on what happens out of his sight.
func Test34UndoingAMergeAnswersTheSame(t *testing.T) {
	told := func(change string) string {
		b := newBook(t)
		b.create(b.Bruno, b.spend(b.Joint, "-10.00"))
		hidden := b.create(b.Alice, b.spend(b.Private, "-20.00"))
		other := b.category("Groceries", "expense", nil)
		var out []any
		p, err := b.PreviewCategoryMerge(ctx, b.Bruno, b.Food, other)
		b.must(err)
		b.must(b.MergeCategory(ctx, b.Bruno, b.Food, other))
		switch change {
		case "deleted":
			b.remove(b.Alice, hidden.ID, 1)
		case "reclassified":
			b.patch(b.Alice, hidden.ID, 1, ledger.OperationPatch{Splits: []ledger.SplitInput{{Category: &b.Fees, Amount: amount("CHF", "-20.00")}}})
		}
		next, err := b.NextUndo(ctx, b.Bruno)
		b.must(err)
		done, err := b.Undo(ctx, b.Bruno, next.ActionRef)
		b.must(err)
		again, err := b.NextUndo(ctx, b.Bruno)
		b.must(err)
		out = append(out, p, next, done, again)
		raw, err := json.Marshal(out)
		b.must(err)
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
	b := newBook(t)
	pay := func(who store.Who, account uuid.UUID, payee string) ledger.Operation {
		in := b.spend(account, "-5.00")
		in.Payee = payee
		return b.create(who, in)
	}
	coop, city := pay(b.Bruno, b.Joint, "Coop"), pay(b.Bruno, b.Joint, "City")
	mine := pay(b.Alice, b.Private, "Mine")
	b.must(b.MergePayee(ctx, b.Alice, *mine.PayeeID, *coop.PayeeID))
	b.must(b.MergePayee(ctx, b.Bruno, *coop.PayeeID, *city.PayeeID))
	next, err := b.NextUndo(ctx, b.Alice)
	b.must(err)
	if !next.Possible || next.Action != "create" || next.Operation == nil || next.Operation.ID != mine.ID {
		t.Fatalf("next = %+v", next)
	}
}

// Every name made common by a merge is private again once it is taken back.
func TestUndoingAMergeHidesEarlierNamesAgain(t *testing.T) {
	b := newBook(t)
	pay := func(account uuid.UUID, payee string) ledger.Operation {
		in := b.spend(account, "-5.00")
		in.Payee = payee
		return b.create(b.Alice, in)
	}
	coop, first, second := pay(b.Joint, "Coop"), pay(b.Private, "First"), pay(b.Private, "Second")
	b.must(b.MergePayee(ctx, b.Alice, *first.PayeeID, *second.PayeeID))
	b.must(b.MergePayee(ctx, b.Alice, *second.PayeeID, *coop.PayeeID))
	b.undo(b.Alice)
	var common int
	b.must(b.db.Super.QueryRow(ctx, "SELECT count(*) FROM talent.payee WHERE shared AND id <> $1", *coop.PayeeID).Scan(&common))
	if common != 0 {
		t.Fatalf("%d private names stay common", common)
	}
}

// A screen opened before a merge gives a logo to the old payee: nothing takes it, and the undo works.
func TestNoLogoForAMergedName(t *testing.T) {
	b := newBook(t)
	pay := func(payee string) ledger.Operation {
		in := b.spend(b.Private, "-5.00")
		in.Payee = payee
		return b.create(b.Alice, in)
	}
	old, target := pay("Old"), pay("Target")
	first, err := b.SetLogo(ctx, b.Alice, ledger.PayeeLogo, *old.PayeeID, "", []byte("\x89PNG"))
	b.must(err)
	b.must(b.MergePayee(ctx, b.Alice, *old.PayeeID, *target.PayeeID))
	_, err = b.SetLogo(ctx, b.Alice, ledger.PayeeLogo, *old.PayeeID, "", []byte("\x89PNG"))
	code(t, err, "not_found")
	b.must(b.ChooseLogos(ctx, b.Alice, []ledger.LogoChoice{{Key: "old", Payees: []uuid.UUID{*old.PayeeID}, Site: "example.org", Image: []byte("\x89PNG")}}))
	b.undo(b.Alice)
	if got := b.get(b.Alice, old.ID); got.Logo == nil || *got.Logo != first || b.get(b.Alice, target.ID).Logo != nil {
		t.Fatalf("logos = %+v", got)
	}
}

// A merged payee keeps its logo when the target has one: who saw the payee still reads it, nobody else.
func TestLogoLeftOnAMergedName(t *testing.T) {
	b := newBook(t)
	for _, account := range []uuid.UUID{b.Private, b.Joint} {
		var payees, logos [2]uuid.UUID
		for i, name := range []string{"Old", "Target"} {
			in := b.spend(account, "-5.00")
			in.Payee = name + " " + account.String()
			payees[i] = *b.create(b.Alice, in).PayeeID
			logo, err := b.SetLogo(ctx, b.Alice, ledger.PayeeLogo, payees[i], "", []byte("\x89PNG"))
			b.must(err)
			logos[i] = logo
		}
		b.must(b.MergePayee(ctx, b.Alice, payees[0], payees[1]))
		_, err := b.Logo(ctx, b.Alice, logos[0])
		b.must(err)
		_, err = b.Logo(ctx, b.Bruno, logos[0])
		if account == b.Private {
			code(t, err, "not_found")
		} else {
			b.must(err)
		}
	}
}

func TestMergingPayees(t *testing.T) {
	b := newBook(t)
	pay := func(account uuid.UUID, payee string) ledger.Operation {
		in := b.spend(account, "-5.00")
		in.Payee = payee
		return b.create(b.Alice, in)
	}
	common := pay(b.Joint, "Coop")
	mine := pay(b.Private, "COOP-2231 MONTREUX")
	secret := pay(b.Private, "My own")
	list, err := b.PayeeList(ctx, b.Alice)
	b.must(err)
	if len(list) != 3 || list[0].Key != list[1].Key || list[0].Uses != 1 || *list[0].Category != b.Food {
		t.Fatalf("list = %+v", list)
	}
	brunos, err := b.PayeeList(ctx, b.Bruno)
	b.must(err)
	if len(brunos) != 1 {
		t.Fatalf("Bruno sees %+v", brunos)
	}
	_, err = b.PreviewPayeeMerge(ctx, b.Bruno, *mine.PayeeID, *common.PayeeID)
	code(t, err, "not_found")
	_, err = b.PreviewPayeeMerge(ctx, b.Alice, *common.PayeeID, *mine.PayeeID)
	code(t, err, "merge_private")
	p, err := b.PreviewPayeeMerge(ctx, b.Alice, *mine.PayeeID, *common.PayeeID)
	b.must(err)
	if p.Operations != 1 || !p.BecomesShared {
		t.Fatalf("preview = %+v", p)
	}
	_, err = b.SetLogo(ctx, b.Alice, ledger.PayeeLogo, *mine.PayeeID, "", []byte("\x89PNG"))
	b.must(err)
	before := b.books()
	b.must(b.MergePayee(ctx, b.Alice, *mine.PayeeID, *common.PayeeID))
	got := b.get(b.Alice, mine.ID)
	if got.Payee != "Coop" || got.Logo == nil || b.get(b.Bruno, common.ID).Logo == nil {
		t.Fatalf("merged = %+v", got)
	}
	// So does the logo in the preview of an import.
	if r := b.preview(b.Alice, camt("", 0, 1, 31, []bankEntry{{15, -500, "M1", "COOP-2231 MONTREUX"}})).Rows[0]; r.Logo == nil || *r.Logo != *got.Logo {
		t.Fatalf("row = %+v", r)
	}
	// The old name leads to the target, typed or sent again.
	again := b.spend(b.Joint, "-5.00")
	again.Payee = "coop-2231 montreux"
	if o := b.create(b.Bruno, again); *o.PayeeID != *common.PayeeID {
		t.Fatalf("alias = %+v", o)
	}
	if o := b.create(b.Bruno, again); !o.Replayed() {
		t.Fatalf("replay = %+v", o)
	}
	list, err = b.PayeeList(ctx, b.Alice)
	b.must(err)
	if len(list) != 2 || slices.ContainsFunc(list, func(s ledger.PayeeSummary) bool { return s.ID == *mine.PayeeID }) {
		t.Fatalf("list = %+v", list)
	}
	b.undo(b.Alice)
	// Bruno's later operation stays with the target; all else is as it was, private again included.
	var shared bool
	b.must(b.db.Super.QueryRow(ctx, "SELECT shared FROM talent.payee WHERE id = $1", *mine.PayeeID).Scan(&shared))
	if shared || b.get(b.Alice, mine.ID).Payee != "COOP-2231 MONTREUX" || b.get(b.Alice, secret.ID).Payee != "My own" {
		t.Fatalf("not back:\n%s\n%s", before, b.books())
	}

	// An older undo that would bring a merged payee back goes to its target.
	b.patch(b.Alice, secret.ID, 1, ledger.OperationPatch{Payee: new("Elsewhere")})
	shop := pay(b.Joint, "Coop shop")
	b.must(b.MergePayee(ctx, b.Bruno, *shop.PayeeID, *common.PayeeID))
	b.move(b.Alice, b.get(b.Alice, shop.ID), "clear")
	b.undo(b.Alice)
	b.undo(b.Alice) // the creation of shop
	b.patch(b.Alice, secret.ID, 2, ledger.OperationPatch{Payee: new("Coop")})
	b.must(b.RenamePayee(ctx, b.Alice, *common.PayeeID, "Coop City"))
	if b.get(b.Bruno, common.ID).Payee != "Coop City" {
		t.Fatal("not renamed")
	}
}

// A payee whose logo was refused for good takes none from the one merged into it.
func TestRefusedLogoStaysRefused(t *testing.T) {
	b := newBook(t)
	pay := func(payee string) ledger.Operation {
		in := b.spend(b.Private, "-5.00")
		in.Payee = payee
		return b.create(b.Alice, in)
	}
	old, target := pay("Old"), pay("Target")
	_, err := b.SetLogo(ctx, b.Alice, ledger.PayeeLogo, *old.PayeeID, "", []byte("\x89PNG"))
	b.must(err)
	b.must(b.ChooseLogos(ctx, b.Alice, []ledger.LogoChoice{{Key: "target", Payees: []uuid.UUID{*target.PayeeID}}}))
	b.must(b.MergePayee(ctx, b.Alice, *old.PayeeID, *target.PayeeID))
	if got := b.get(b.Alice, target.ID); got.Logo != nil {
		t.Fatalf("a refused logo came back: %+v", got)
	}
}

// The preview of a merge says what becomes of the lines of the budgets one sees, and of those only.
func TestPreviewOfACategoryMergeSaysWhatBecomesOfBudgetLines(t *testing.T) {
	b := newBudgetBook(t)
	other := b.category("Groceries", "expense", nil)
	yearly := envelope(&other, "spent", "900.00")
	yearly.Every, yearly.Unit = 1, "year"
	b.budget(b.Alice, []ledger.LineInput{envelope(&b.Food, "spent", "100.00"), envelope(&other, "spent", "50.00")}, b.Joint)
	_, err := b.CreateBudget(ctx, b.Alice, ledger.BudgetInput{Name: "Mine", Currency: "CHF", Accounts: []uuid.UUID{b.Private},
		Lines: []ledger.LineInput{envelope(&b.Food, "spent", "100.00"), yearly}})
	b.must(err)
	budgetBooks := func() (state string) {
		for _, table := range []string{"category", "budget_line", "budget_amount", "merge", "change_log", "space"} {
			var rows string
			b.must(b.db.Super.QueryRow(ctx, "SELECT coalesce(string_agg(x::text, ';' ORDER BY x::text), '') FROM talent."+table+" x").Scan(&rows))
			state += table + ":" + rows + "\n"
		}
		return state
	}
	bakery := b.category("Bakery", "expense", nil)
	before := budgetBooks()

	p, err := b.PreviewCategoryMerge(ctx, b.Alice, b.Food, other)
	b.must(err)
	want := []ledger.MergedLine{{Budget: "Home", Side: "spent", Added: true}, {Budget: "Mine", Side: "spent"}}
	if !slices.Equal(p.BudgetLines, want) {
		t.Fatalf("lines = %+v", p.BudgetLines)
	}
	p, err = b.PreviewCategoryMerge(ctx, b.Bruno, b.Food, other)
	b.must(err)
	if p.BudgetLines != nil {
		t.Fatalf("Bruno is told of %+v", p.BudgetLines)
	}
	// A line that only changes category is not spoken of.
	p, err = b.PreviewCategoryMerge(ctx, b.Alice, b.Food, bakery)
	b.must(err)
	if p.BudgetLines != nil {
		t.Fatalf("a moved line: %+v", p.BudgetLines)
	}
	if now := budgetBooks(); now != before {
		t.Fatalf("a preview wrote:\n%s\n%s", before, now)
	}
}
