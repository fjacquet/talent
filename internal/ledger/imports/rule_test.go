package imports_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/imports"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
)

func francsOf(a string) *money.Money { m := ledgertest.Amount("CHF", a); return &m }

func rule(b ledgertest.Book, who store.Who, in imports.ImportRule, apply bool) (imports.ImportRule, int) {
	b.T.Helper()
	out, err := b.Imports.SaveImportRule(ctx, who, uuid.Nil(), in, apply)
	b.Must(err)
	return out.Rule, out.Changed
}

func line(o entries.Operation) entries.Split { return o.Splits[0] }

func TestImportRuleTouchesWhatItMatches(t *testing.T) {
	b := ledgertest.New(t)
	hit := b.Paid(b.Alice, b.Joint, "-12.00", "Kiosque Du Lac")
	small := b.Paid(b.Alice, b.Joint, "-2.00", "kiosque du lac")
	elsewhere := b.Paid(b.Alice, b.Private, "-12.00", "Kiosque du Lac")
	other := b.Paid(b.Alice, b.Joint, "-12.00", "Boulangerie")
	// Left alone whatever matches: locked by a validated statement, two lines, a transfer.
	held := b.Paid(b.Alice, b.Joint, "-14.00", "Kiosque du Lac")
	st, err := b.Entries.OpenStatement(ctx, b.Alice, b.Joint, entries.StatementInput{To: "2026-02-28", Closing: ledgertest.Amount("CHF", "486.00")})
	b.Must(err)
	_, err = b.Entries.Tick(ctx, b.Alice, st.ID, []uuid.UUID{held.ID}, true)
	b.Must(err)
	_, err = b.Entries.CloseStatement(ctx, b.Alice, st.ID)
	b.Must(err)
	two := b.Spend(b.Joint, "-15.00")
	two.Payee = "Kiosque du Lac"
	two.Splits = []entries.SplitInput{{Category: &b.Food, Amount: ledgertest.Amount("CHF", "-10.00")}, {Category: &b.Food, Amount: ledgertest.Amount("CHF", "-5.00")}}
	split := b.Create(b.Alice, two)
	moved, err := b.Entries.CreateTransfer(ctx, b.Alice, ledgertest.Chf(b.Joint, b.Private, "16.00"))
	b.Must(err)
	side := moved.Operations[slices.IndexFunc(moved.Operations, func(o entries.Operation) bool { return o.Account == b.Joint })]
	payee := "Kiosque du Lac"
	b.Patch(b.Alice, side.ID, side.Version, entries.OperationPatch{Payee: &payee})
	out := b.Get(b.Alice, side.ID)
	cleared := b.Paid(b.Alice, b.Joint, "-13.00", "Kiosque du Lac")
	b.Exec(b.Alice, "UPDATE operation SET cleared_by = created_by, cleared_at = now() WHERE id = $1", cleared.ID)

	in := imports.ImportRule{Text: "KIOSQUE", Sense: "expense", Min: francsOf("10"), Account: &b.Joint,
		Payee: "Kiosk", Category: &b.Fees, Excluded: true}
	preview, err := b.Imports.PreviewImportRule(ctx, b.Alice, uuid.Nil(), in)
	b.Must(err)
	ids := []uuid.UUID{}
	for _, c := range preview.Operations {
		ids = append(ids, c.ID)
	}
	if preview.Count != 2 || !slices.Contains(ids, hit.ID) || !slices.Contains(ids, cleared.ID) {
		t.Fatalf("%+v", preview)
	}
	if got := b.Get(b.Alice, hit.ID); got.Version != hit.Version {
		t.Fatal("a preview wrote")
	}

	_, changed := rule(b, b.Alice, in, true)
	got := b.Get(b.Alice, hit.ID)
	if changed != 2 || got.Payee != "Kiosk" || *line(got).Category != b.Fees || !line(got).Excluded || got.Amount.String() != "-12.00" {
		t.Fatalf("%d %+v", changed, got)
	}
	for _, o := range []entries.Operation{small, elsewhere, other, b.Get(b.Alice, held.ID), split, out} {
		if after := b.Get(b.Alice, o.ID); after.Version != o.Version {
			t.Fatalf("touched: %+v", after)
		}
	}

	// The change is one action, taken back as a whole.
	undo, err := b.NextUndo(ctx, b.Alice)
	b.Must(err)
	_, err = b.Undo(ctx, b.Alice, undo.ActionRef)
	b.Must(err)
	if got := b.Get(b.Alice, hit.ID); got.Payee != "Kiosque Du Lac" || *line(got).Category != b.Food || line(got).Excluded {
		t.Fatalf("%+v", got)
	}
}

func TestImportRuleLeavesWhatWasFiledByHand(t *testing.T) {
	b := ledgertest.New(t)
	first := b.Paid(b.Alice, b.Joint, "-12.00", "Kiosque")
	second := b.Paid(b.Alice, b.Joint, "-13.00", "Kiosque")
	saved, _ := rule(b, b.Alice, imports.ImportRule{Text: "kiosque", Sense: "expense", Category: &b.Fees}, true)
	b.Patch(b.Alice, first.ID, b.Get(b.Alice, first.ID).Version,
		entries.OperationPatch{Splits: []entries.SplitInput{{Category: &b.Food, Amount: first.Amount}}})

	saved.Excluded = true
	again, err := b.Imports.SaveImportRule(ctx, b.Alice, saved.ID, saved, true)
	b.Must(err)
	if again.Changed != 1 || *line(b.Get(b.Alice, first.ID)).Category != b.Food || line(b.Get(b.Alice, first.ID)).Excluded ||
		!line(b.Get(b.Alice, second.ID)).Excluded {
		t.Fatal(again.Changed, b.Get(b.Alice, first.ID), b.Get(b.Alice, second.ID))
	}
}

func TestImportRuleIsItsAuthorsAlone(t *testing.T) {
	b := ledgertest.New(t)
	o := b.Paid(b.Alice, b.Private, "-12.00", "Kiosque")
	saved, _ := rule(b, b.Alice, imports.ImportRule{Text: "kiosque", Sense: "expense", Category: &b.Food}, false)

	list, err := b.Imports.ImportRules(ctx, b.Bruno)
	b.Must(err)
	if len(list) != 0 {
		t.Fatalf("%+v", list)
	}
	if _, err := b.Imports.SaveImportRule(ctx, b.Bruno, saved.ID, saved, true); !errors.Is(err, terms.ErrNotFound) {
		t.Fatal(err)
	}
	if err := b.Imports.DeleteImportRule(ctx, b.Bruno, saved.ID); !errors.Is(err, terms.ErrNotFound) {
		t.Fatal(err)
	}
	// Bruno's rule changes what he may edit, and says nothing of the rest.
	preview, err := b.Imports.PreviewImportRule(ctx, b.Bruno, uuid.Nil(), imports.ImportRule{Text: "kiosque", Sense: "expense", Payee: "X"})
	b.Must(err)
	if preview.Count != 0 || b.Get(b.Alice, o.ID).Version != o.Version {
		t.Fatalf("%+v", preview)
	}
	hidden := imports.ImportRule{Text: "kiosque", Sense: "expense", Payee: "X", Account: &b.Private}
	if _, err := b.Imports.SaveImportRule(ctx, b.Bruno, uuid.Nil(), hidden, false); !errors.Is(err, terms.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestImportRuleFilesThePreview(t *testing.T) {
	b := ledgertest.New(t)
	b.Must(b.Names.SetKnownLabel(ctx, b.Alice, names.KnownLabel{Kind: "word", Sense: "both", Label: "kiosque", Category: b.Fees}))
	// The older, narrower rule wins over the newer one; both win over the known word.
	rule(b, b.Alice, imports.ImportRule{Text: "kiosque", Sense: "expense", Max: francsOf("20"), Category: &b.Food, Payee: "Kiosk", Excluded: true}, false)
	rule(b, b.Alice, imports.ImportRule{Text: "kiosque", Sense: "expense", Payee: "Broad"}, false)

	p := b.Onto(b.Alice, b.PreviewCSV(b.Alice, ledgertest.BankCSV("05.01.2026;Kiosque du lac;-12,00;CHF", "06.01.2026;Kiosque du lac;-32,00;CHF")), b.Joint)
	narrow, broad := p.Rows[0], p.Rows[1]
	if narrow.Payee != "Kiosk" || *narrow.Category != b.Food || narrow.Rule != "kiosque" {
		t.Fatalf("%+v", narrow)
	}
	if broad.Payee != "Broad" || *broad.Category != b.Fees || broad.Rule != "kiosque" {
		t.Fatalf("%+v", broad)
	}
	// What the person answers wins over the rule.
	p = b.Choose(b.Alice, imports.RowChoice{Position: 1, Choice: imports.Choice{Category: entries.Set(&b.Fees)}})
	if *p.Changed[0].Category != b.Fees {
		t.Fatalf("%+v", p.Changed)
	}
	p = b.Choose(b.Alice, imports.RowChoice{Position: 1, Choice: imports.Choice{}})
	b.Commit(b.Alice, p)
	list, err := b.Entries.ListOperations(ctx, b.Alice, entries.ListFilter{Account: &b.Joint})
	b.Must(err)
	for _, o := range list.Operations {
		if o.Amount.String() == "-12.00" && (o.Payee != "Kiosk" || !line(o).Excluded || *line(o).Category != b.Food) {
			t.Fatalf("%+v", o)
		}
	}
}

// What the person answered in a preview is filed by hand, as much as what they change later.
func TestImportRuleLeavesWhatWasAnsweredInAPreview(t *testing.T) {
	b := ledgertest.New(t)
	saved, _ := rule(b, b.Alice, imports.ImportRule{Text: "kiosque", Sense: "expense", Category: &b.Fees}, false)
	b.Onto(b.Alice, b.PreviewCSV(b.Alice, ledgertest.BankCSV("05.01.2026;Kiosque du lac;-12,00;CHF", "06.01.2026;Kiosque du lac;-13,00;CHF")), b.Joint)
	p := b.Choose(b.Alice, imports.RowChoice{Position: 1, Choice: imports.Choice{Category: entries.Set(&b.Food)}},
		imports.RowChoice{Position: 2, Choice: imports.Choice{Category: entries.Nullable[uuid.UUID]{Present: true}}})
	b.Commit(b.Alice, p)
	saved.Excluded = true
	again, err := b.Imports.SaveImportRule(ctx, b.Alice, saved.ID, saved, true)
	b.Must(err)
	if again.Changed != 0 {
		t.Fatalf("%d", again.Changed)
	}
}

// The row no longer names a rule whose every word the person replaced.
func TestImportRuleIsNotNamedOnceOverridden(t *testing.T) {
	b := ledgertest.New(t)
	rule(b, b.Alice, imports.ImportRule{Text: "kiosque", Sense: "expense", Payee: "Kiosk", Category: &b.Fees}, false)
	b.Onto(b.Alice, b.PreviewCSV(b.Alice, ledgertest.BankCSV("05.01.2026;Kiosque du lac;-12,00;CHF")), b.Joint)
	name := "Mine"
	p := b.Choose(b.Alice, imports.RowChoice{Position: 1, Choice: imports.Choice{Payee: &name}})
	if p.Changed[0].Rule != "kiosque" {
		t.Fatalf("%+v", p.Changed)
	}
	p = b.Choose(b.Alice, imports.RowChoice{Position: 1, Choice: imports.Choice{Payee: &name, Category: entries.Set(&b.Food)}})
	if p.Changed[0].Rule != "" {
		t.Fatalf("%+v", p.Changed)
	}
}

// A category deleted without replacement takes its rules, but not those that say something else too.
func TestImportRuleSurvivesItsCategoryWhenItSaysMore(t *testing.T) {
	b := ledgertest.New(t)
	rule(b, b.Alice, imports.ImportRule{Text: "kiosque", Sense: "expense", Category: &b.Food, Payee: "Kiosk"}, false)
	rule(b, b.Alice, imports.ImportRule{Text: "bar", Sense: "expense", Category: &b.Food}, false)
	b.Must(b.Names.DeleteCategory(ctx, b.Bruno, b.Food, nil))
	list, err := b.Imports.ImportRules(ctx, b.Alice)
	b.Must(err)
	if len(list) != 1 || list[0].Payee != "Kiosk" || list[0].Category != nil {
		t.Fatalf("%+v", list)
	}
}

// The history holds what the books hold, never what one person saw of a series or a logo.
func TestImportRuleHistoryKeepsNoView(t *testing.T) {
	b := ledgertest.New(t)
	series := b.Series(b.Alice, b.Rent(b.Joint, "2026-02-01"))
	_, _, err := b.Plan.RunSchedule(ctx, b.Alice, series.ID)
	b.Must(err)
	written, _ := b.Occurrences(b.Alice, b.Joint)
	_, err = b.Entries.Confirm(ctx, b.Alice, written[0].ID, written[0].Version, nil)
	b.Must(err)
	_, changed := rule(b, b.Alice, imports.ImportRule{Text: "landlord", Sense: "expense", Category: &b.Fees}, true)
	var seen int
	b.Must(b.DB.Super.QueryRow(ctx, `SELECT count(*) FROM talent.change_log WHERE action = 'update' AND object = 'operation'
		AND (before ?| array['schedule','logo','transfer','trade'] OR after ?| array['schedule','logo','transfer','trade'])`).Scan(&seen))
	if changed == 0 || seen != 0 {
		t.Fatal(changed, seen)
	}
}

// A save changes a thousand operations at most: their undo goes one by one.
func TestImportRuleChangesAThousandAtMost(t *testing.T) {
	b := ledgertest.New(t)
	for _, sql := range []string{
		"SET session_replication_role = replica",
		`INSERT INTO talent.payee (space_id, id, name, owner_id) VALUES ('$space', '$payee', 'Kiosque', '$user')`,
		`INSERT INTO talent.operation (space_id, id, account_id, currency, amount, operated_on, state, payee_id, created_by)
			SELECT '$space', uuidv7(), '$account', 'CHF', -1, '2026-02-01', 'posted', '$payee', '$user' FROM generate_series(1, 1001)`,
		`INSERT INTO talent.split (space_id, id, operation_id, account_id, currency, amount, kind)
			SELECT space_id, uuidv7(), id, account_id, currency, amount, 'category' FROM talent.operation WHERE payee_id = '$payee'`,
		"SET session_replication_role = origin",
	} {
		_, err := b.DB.Super.Exec(ctx, strings.NewReplacer("$space", b.Alice.Space.String(), "$user", b.Alice.User.String(),
			"$account", b.Joint.String(), "$payee", "01890000-0000-7000-8000-000000000001").Replace(sql))
		b.Must(err)
	}
	in := imports.ImportRule{Text: "kiosque", Sense: "expense", Category: &b.Fees}
	p, err := b.Imports.PreviewImportRule(ctx, b.Alice, uuid.Nil(), in)
	b.Must(err)
	if p.Count != 1001 || !p.TooMany {
		t.Fatal(p.Count, p.TooMany)
	}
	var rule *terms.ErrRule
	if _, err := b.Imports.SaveImportRule(ctx, b.Alice, uuid.Nil(), in, true); !errors.As(err, &rule) || rule.Code != "too_large" {
		t.Fatal(err)
	}
}

// An occurrence still to come follows its series: a rule that changed it would detach it.
func TestImportRuleLeavesWhatASeriesWroteAhead(t *testing.T) {
	b := ledgertest.New(t)
	series := b.Series(b.Alice, b.Rent(b.Joint, "2026-02-01"))
	_, _, err := b.Plan.RunSchedule(ctx, b.Alice, series.ID)
	b.Must(err)
	written, _ := b.Occurrences(b.Alice, b.Joint)
	done, err := b.Entries.Confirm(ctx, b.Alice, written[0].ID, written[0].Version, nil)
	b.Must(err)
	_, changed := rule(b, b.Alice, imports.ImportRule{Text: "landlord", Sense: "expense", Category: &b.Fees}, true)
	if len(written) < 2 || changed != 1 || *line(b.Get(b.Alice, done.ID)).Category != b.Fees ||
		b.Get(b.Alice, written[1].ID).Version != written[1].Version {
		t.Fatal(len(written), changed)
	}
}

// The money of a file of securities is filed by its movements, not by rules.
func TestImportRuleLeavesFilesOfSecurities(t *testing.T) {
	b := ledgertest.New(t).At("2026-04-15T10:00:00Z")
	b.Load(b.Alice, selma(quarter...))
	preview, err := b.Imports.PreviewImportRule(ctx, b.Alice, uuid.Nil(), imports.ImportRule{Text: "selma", Sense: "expense", Category: &b.Fees})
	b.Must(err)
	if preview.Count != 0 {
		t.Fatalf("%+v", preview.Operations)
	}
}

// An excluded line needs no category: the list that the count opens hides it.
func TestImportDoesNotCountAnExcludedLineAsUncategorised(t *testing.T) {
	b := ledgertest.New(t)
	rule(b, b.Alice, imports.ImportRule{Text: "SHOP", Sense: "expense", Excluded: true}, false)
	_, r := b.Load(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100_000, 1, 31, []ledgertest.BankEntry{{Day: 5, Cents: -1200, Ref: "R1", Info: "PMT CARTE SHOP"}}))
	if r.Added != 1 || r.Uncategorised != 0 {
		t.Fatalf("result = %+v", r)
	}
}
