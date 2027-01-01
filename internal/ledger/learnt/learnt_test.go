package learnt_test

import (
	"context"
	"errors"
	"maps"
	"slices"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/learnt"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

var ctx = context.Background()

// setup is a family whose list files Shop under Food, and whose last operation at Shop, on the shared account,
// is under Fees. Before that: two on the shared account and one on Alice's private one, under Food.
type setup struct {
	ledgertest.Book
	old, private, latest entries.Operation
}

func newSetup(t *testing.T) setup {
	b := ledgertest.New(t)
	s := setup{Book: b}
	s.spend(b.Joint, "2026-01-01", "Shop", &b.Food)
	s.old = s.spend(b.Joint, "2026-01-02", "SHOP", &b.Food)
	s.private = s.spend(b.Private, "2026-01-03", "Shop", &b.Food)
	s.latest = s.spend(b.Joint, "2026-01-04", "Shop", &b.Fees)
	return s
}

func (s setup) spend(account uuid.UUID, day, payee string, category *uuid.UUID) entries.Operation {
	s.T.Helper()
	in := s.Spend(account, "-1.00")
	in.Payee, in.OperatedOn, in.Splits[0].Category = payee, ledgertest.Date(day), category
	return s.Create(s.Alice, in)
}

func (s setup) read(who store.Who) ([]learnt.Doubt, int) {
	s.T.Helper()
	doubts, missing, err := s.Learnt.Pending(ctx, who)
	s.Must(err)
	return doubts, missing
}

func (s setup) category(o entries.Operation) uuid.UUID {
	s.T.Helper()
	return *s.Get(s.Alice, o.ID).Splits[0].Category
}

func (s setup) known() (labels []uuid.UUID) {
	s.T.Helper()
	list, _, err := s.Names.KnownLabels(ctx, s.Alice, "shop", false)
	s.Must(err)
	for _, l := range list {
		labels = append(labels, l.Category)
	}
	return labels
}

func (s setup) decide(once, past bool) learnt.Decision {
	return learnt.Decision{Payee: *s.latest.PayeeID, Sense: "expense", Category: s.Fees, Known: s.Food, Once: once, Past: past}
}

// Each counts what they read, and who may only read, or see balances, has nothing to settle.
func TestDoubtOfWhoReads(t *testing.T) {
	s := newSetup(t)
	// Bruno sees only the balance of the savings.
	s.spend(s.Savings, "2026-01-01", "Shop", &s.Food)
	for _, skip := range []bool{false, true} {
		s.SetSkipAccessChecks(skip)
		for name, c := range map[string]struct {
			who          store.Who
			count, total int
		}{"holder": {s.Alice, 1, 5}, "editor": {s.Bruno, 1, 3}} {
			doubts, missing := s.read(c.who)
			want := learnt.Doubt{Payee: *s.latest.PayeeID, Name: "Shop", Sense: "expense", Known: s.Food, Chosen: s.Fees,
				Count: c.count, Total: c.total}
			if !slices.Equal(doubts, []learnt.Doubt{want}) || missing != 0 {
				t.Fatalf("skip %v, %s: %+v, %d missing", skip, name, doubts, missing)
			}
		}
		for name, who := range map[string]store.Who{"reader": s.Chloe, "another family": s.David} {
			if doubts, missing := s.read(who); len(doubts) != 0 || missing != 0 {
				t.Fatalf("skip %v, %s: %+v, %d missing", skip, name, doubts, missing)
			}
		}
	}
	todo, err := s.Todo(ctx, s.Bruno)
	s.Must(err)
	if todo.Names != 1 {
		t.Fatalf("todo = %d", todo.Names)
	}
}

// A payee of Alice's private account is not there for Bruno: not counted, not missing, not settled.
func TestPrivatePayeeStaysUnknown(t *testing.T) {
	s := newSetup(t)
	hidden := s.spend(s.Private, "2026-02-01", "Hidden", &s.Food)
	s.spend(s.Private, "2026-02-02", "Hidden", &s.Fees)
	if doubts, missing := s.read(s.Bruno); len(doubts) != 1 || missing != 0 {
		t.Fatalf("%+v, %d missing", doubts, missing)
	}
	_, err := s.Learnt.Settle(ctx, s.Bruno, []learnt.Decision{{Payee: *hidden.PayeeID, Sense: "expense", Category: s.Fees}})
	if !errors.Is(err, terms.ErrNotFound) {
		t.Fatal(err)
	}
}

// For all, with the past: what may be changed and is still where the name said follows, in one action whose
// undo leaves the name.
func TestSettleForAll(t *testing.T) {
	s := newSetup(t)
	other := s.spend(s.Joint, "2026-01-01", "Shop", nil)
	locked := s.spend(s.Joint, "2026-01-01", "Shop", &s.Food)
	planned := s.spend(s.Joint, "2100-01-01", "Shop", &s.Food)
	// Joint opens at 500.00.
	v := s.Open(s.Joint, ledgertest.January31("499.00"))
	_, err := s.Entries.Tick(ctx, s.Alice, v.ID, []uuid.UUID{locked.ID}, true)
	s.Must(err)
	_, err = s.Entries.CloseStatement(ctx, s.Alice, v.ID)
	s.Must(err)

	changed, err := s.Learnt.Settle(ctx, s.Bruno, []learnt.Decision{s.decide(false, true)})
	s.Must(err)
	// The three of the shared account, the locked one too: the private one is not Bruno's, one has no category,
	// and the planned one follows its schedule.
	if changed != 3 || s.category(s.old) != s.Fees || s.category(s.private) != s.Food || s.category(locked) != s.Fees ||
		s.category(planned) != s.Food {
		t.Fatalf("changed %d", changed)
	}
	if o := s.Get(s.Alice, other.ID); o.Splits[0].Category != nil {
		t.Fatal("an operation without category changed")
	}
	if got := s.known(); !slices.Equal(got, []uuid.UUID{s.Fees}) {
		t.Fatalf("known = %v", got)
	}
	if doubts, _ := s.read(s.Alice); len(doubts) != 0 {
		t.Fatalf("%+v", doubts)
	}

	// As for any change of categories, what a statement holds is not taken back.
	preview, err := s.NextUndo(ctx, s.Bruno)
	s.Must(err)
	if preview.Possible || preview.Reason != "locked" {
		t.Fatalf("undo = %+v", preview)
	}
}

func TestSettleUndone(t *testing.T) {
	s := newSetup(t)
	_, err := s.Learnt.Settle(ctx, s.Bruno, []learnt.Decision{s.decide(false, true)})
	s.Must(err)
	preview, err := s.NextUndo(ctx, s.Bruno)
	s.Must(err)
	_, err = s.Undo(ctx, s.Bruno, preview.ActionRef)
	s.Must(err)
	if s.category(s.old) != s.Food || !slices.Equal(s.known(), []uuid.UUID{s.Fees}) {
		t.Fatal("undo takes the operations back, and leaves the name")
	}
}

// Back leaves the name, and returns to it what is under the chosen category and the caller may edit, no more.
func TestSettleBack(t *testing.T) {
	s := newSetup(t)
	s.spend(s.Private, "2026-01-02", "Shop", &s.Fees)
	hers := s.spend(s.Private, "2026-01-01", "Shop", &s.Fees)
	elsewhere := s.spend(s.Joint, "2026-01-01", "Other", &s.Fees)
	back := s.decide(false, false)
	back.Back = true
	changed, err := s.Learnt.Settle(ctx, s.Bruno, []learnt.Decision{back})
	s.Must(err)
	if changed != 1 || s.category(s.latest) != s.Food || s.category(hers) != s.Fees || s.category(elsewhere) != s.Fees ||
		!slices.Equal(s.known(), []uuid.UUID{s.Food}) {
		t.Fatalf("changed %d, known %v", changed, s.known())
	}
	if doubts, _ := s.read(s.Bruno); len(doubts) != 0 {
		t.Fatalf("%+v", doubts)
	}
	preview, err := s.NextUndo(ctx, s.Bruno)
	s.Must(err)
	_, err = s.Undo(ctx, s.Bruno, preview.ActionRef)
	s.Must(err)
	if s.category(s.latest) != s.Fees {
		t.Fatal("undo takes the operations back")
	}
	back.Once = true
	_, err = s.Learnt.Settle(ctx, s.Bruno, []learnt.Decision{back})
	if err == nil {
		t.Fatal("once and back")
	}
}

func TestSettleWithoutPastAndOnce(t *testing.T) {
	s := newSetup(t)
	history := func() (n int) {
		s.Must(s.DB.App.Read(ctx, s.Alice, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, "SELECT count(*) FROM change_log").Scan(&n)
		}))
		return n
	}
	before := history()
	changed, err := s.Learnt.Settle(ctx, s.Alice, []learnt.Decision{s.decide(true, true)})
	s.Must(err)
	if doubts, _ := s.read(s.Bruno); changed != 0 || len(doubts) != 0 || !slices.Equal(s.known(), []uuid.UUID{s.Food}) {
		t.Fatalf("once: %d, %+v, %v", changed, doubts, s.known())
	}
	// For all after all: the pair goes.
	changed, err = s.Learnt.Settle(ctx, s.Alice, []learnt.Decision{s.decide(false, false)})
	s.Must(err)
	if changed != 0 || s.category(s.old) != s.Food || !slices.Equal(s.known(), []uuid.UUID{s.Fees}) {
		t.Fatalf("without the past: %d, %v", changed, s.known())
	}
	if history() != before {
		t.Fatal("an action without a change")
	}
	var once names.Once
	s.Must(s.DB.App.Read(ctx, s.Alice, func(tx pgx.Tx) (err error) { once, err = names.OnceTx(ctx, tx); return err }))
	if len(once) != 0 {
		t.Fatalf("once = %v", once)
	}
}

// All or none, and only what reads as a decision.
func TestSettleRefuses(t *testing.T) {
	s := newSetup(t)
	ok := s.decide(false, true)
	stranger, wrong := ok, ok
	stranger.Payee, wrong.Sense = uuid.NewV7(), "both"
	for name, list := range map[string][]learnt.Decision{"none": nil, "too many": make([]learnt.Decision, 1001),
		"twice": {ok, ok}, "no such payee": {ok, stranger}, "sense": {wrong}} {
		if _, err := s.Learnt.Settle(ctx, s.Alice, list); err == nil {
			t.Error(name)
		}
	}
	if s.category(s.old) != s.Food || !slices.Equal(s.known(), []uuid.UUID{s.Food}) {
		t.Fatal("a refusal changed something")
	}
}

// What was filed before the list learnt is added at once; a name that a family of names alone gives, too.
func TestAddMissing(t *testing.T) {
	s := newSetup(t)
	s.Exec(s.Alice, "DELETE FROM known_label")
	refund := s.Spend(s.Joint, "3.00")
	refund.Payee, refund.Splits[0].Category = "Refunded", &s.Food
	s.Create(s.Alice, refund)
	s.spend(s.Joint, "2026-02-01", "Unfiled", nil)
	s.spend(s.Private, "2026-02-01", "Corner Two", &s.Food)
	s.Exec(s.Alice, "DELETE FROM known_label")
	if doubts, missing := s.read(s.Alice); len(doubts) != 0 || missing != 2 {
		t.Fatalf("%+v, %d missing", doubts, missing)
	}
	added, err := s.Learnt.AddMissing(ctx, s.Bruno)
	s.Must(err)
	if _, missing := s.read(s.Alice); added != 1 || missing != 1 || !slices.Equal(s.known(), []uuid.UUID{s.Fees}) {
		t.Fatalf("added %d, %d missing", added, missing)
	}
}

// The pairs follow a category that is merged into another.
func TestOnceFollowsAMerge(t *testing.T) {
	s := newSetup(t)
	_, err := s.Learnt.Settle(ctx, s.Alice, []learnt.Decision{s.decide(true, false)})
	s.Must(err)
	other, err := s.Names.CreateCategory(ctx, s.Alice, names.CategoryInput{Name: "Other", Sense: "expense"})
	s.Must(err)
	s.Must(s.MergeCategory(ctx, s.Alice, s.Fees, other.ID))
	if doubts, _ := s.read(s.Alice); len(doubts) != 0 {
		t.Fatalf("%+v", doubts)
	}
}

// What happened last and says a category counts: the planned, the unfiled, the several-lined and the refunds
// that came after hide nothing and teach nothing.
func TestLatestThatSays(t *testing.T) {
	s := newSetup(t)
	s.spend(s.Joint, "2100-01-01", "Shop", &s.Food)
	s.spend(s.Joint, "2026-02-01", "Shop", nil)
	several := s.Spend(s.Joint, "-2.00")
	several.Payee, several.OperatedOn = "Shop", ledgertest.Date("2026-02-02")
	several.Splits = []entries.SplitInput{{Category: &s.Food, Amount: ledgertest.Amount("CHF", "-1.00")},
		{Category: &s.Fees, Amount: ledgertest.Amount("CHF", "-1.00")}}
	s.Create(s.Alice, several)
	doubts, _ := s.read(s.Bruno)
	// The planned one is not counted.
	if len(doubts) != 1 || doubts[0].Chosen != s.Fees || doubts[0].Count != 1 || doubts[0].Total != 5 {
		t.Fatalf("%+v", doubts)
	}
	// A refund, of a name that only takes money in.
	s.spend(s.Joint, "2026-01-01", "Store", &s.Food)
	refund := s.Spend(s.Joint, "3.00")
	refund.Payee, refund.Splits[0].Category = "Store", &s.Food
	s.Create(s.Alice, refund)
	s.spend(s.Joint, "2100-01-01", "Store", &s.Fees)
	s.Exec(s.Alice, "DELETE FROM known_label")
	added, err := s.Learnt.AddMissing(ctx, s.Alice)
	s.Must(err)
	list, _, err := s.Names.KnownLabels(ctx, s.Alice, "", true)
	s.Must(err)
	got := map[string]uuid.UUID{}
	for _, l := range list {
		got[l.Sense+" "+l.Label] = l.Category
	}
	if added != 2 || !maps.Equal(got, map[string]uuid.UUID{"expense Shop": s.Fees, "expense Store": s.Food}) {
		t.Fatalf("added %d: %v", added, got)
	}
}

// What the person was shown must still be what the list says.
func TestSettleStale(t *testing.T) {
	s := newSetup(t)
	for _, once := range []bool{false, true} {
		stale := s.decide(once, true)
		stale.Known = s.Fees
		_, err := s.Learnt.Settle(ctx, s.Alice, []learnt.Decision{stale})
		ledgertest.Code(t, err, "version_conflict")
	}
	s.Exec(s.Alice, "DELETE FROM known_label")
	for _, once := range []bool{false, true} {
		_, err := s.Learnt.Settle(ctx, s.Alice, []learnt.Decision{s.decide(once, true)})
		ledgertest.Code(t, err, "version_conflict")
	}
	if s.category(s.old) != s.Food || len(s.known()) != 0 {
		t.Fatal("a refusal changed something")
	}
}

// Names changed at once take along the past operations that are still where each said: nothing is left to
// settle, and one Undo takes the operations back. Words only change.
func TestSetNamesWithThePast(t *testing.T) {
	s := newSetup(t)
	baker := s.spend(s.Joint, "2026-01-01", "Bakery", &s.Food)
	word := names.KnownLabel{Kind: "word", Sense: "both", Label: "crumbs", Category: s.Food}
	s.Must(s.Names.SetKnownLabel(ctx, s.Alice, word))
	list := []names.KnownLabel{{Kind: "name", Sense: "expense", Label: "shop"}, {Kind: "name", Sense: "expense", Label: "Bakery"}, word}

	_, _, err := s.Learnt.SetNames(ctx, s.Bruno, list, nil, true)
	ledgertest.Code(t, err, "invalid_request")
	changed, operations, err := s.Learnt.SetNames(ctx, s.Bruno, list, &s.Fees, true)
	s.Must(err)
	// Shop: the two of the shared account still under Food; the private one is not Bruno's.
	if changed != 3 || operations != 3 || s.category(s.old) != s.Fees || s.category(baker) != s.Fees || s.category(s.private) != s.Food {
		t.Fatalf("%d names, %d operations", changed, operations)
	}
	if doubts, _ := s.read(s.Bruno); len(doubts) != 0 {
		t.Fatalf("%+v", doubts)
	}
	preview, err := s.NextUndo(ctx, s.Bruno)
	s.Must(err)
	_, err = s.Undo(ctx, s.Bruno, preview.ActionRef)
	s.Must(err)
	if s.category(s.old) != s.Food || s.category(baker) != s.Food {
		t.Fatal("undo takes the operations back")
	}
}
