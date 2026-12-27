package ledger_test

import (
	"slices"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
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
	before := b.books()

	p, err := b.PreviewCategoryMerge(ctx, b.Bruno, b.Food, other)
	b.must(err)
	if p.Operations != 1 || p.BecomesShared {
		t.Fatalf("preview = %+v", p)
	}
	_, err = b.PreviewCategoryMerge(ctx, b.Bruno, other, b.category("Pay", "income", nil))
	code(t, err, "category_replacement")
	_, err = b.PreviewCategoryMerge(ctx, b.Bruno, b.Food, child)
	b.must(err) // the child of the merged one takes its place
	before = b.books()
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

	// A change since, even out of sight, blocks the whole.
	b.must(b.MergeCategory(ctx, b.Bruno, b.Food, other))
	b.patch(b.Alice, hidden.ID, 1, ledger.OperationPatch{Splits: []ledger.SplitInput{{Category: &child, Amount: amount("CHF", "-20.00")}}})
	next, err = b.NextUndo(ctx, b.Bruno)
	b.must(err)
	if next.Possible || next.Reason != "changed" {
		t.Fatalf("next = %+v", next)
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
