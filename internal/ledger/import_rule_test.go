package ledger_test

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
)

func francsOf(a string) *money.Money { m := amount("CHF", a); return &m }

func (b book) rule(who store.Who, in ledger.ImportRule, apply bool) (ledger.ImportRule, int) {
	b.t.Helper()
	out, err := b.SaveImportRule(ctx, who, uuid.Nil(), in, apply)
	b.must(err)
	return out.Rule, out.Changed
}

func (b book) paid(who store.Who, account uuid.UUID, value, payee string) ledger.Operation {
	b.t.Helper()
	in := b.spend(account, value)
	in.Payee = payee
	return b.create(who, in)
}

func line(o ledger.Operation) ledger.Split { return o.Splits[0] }

func TestImportRuleTouchesWhatItMatches(t *testing.T) {
	b := newBook(t)
	hit := b.paid(b.Alice, b.Joint, "-12.00", "Kiosque Du Lac")
	small := b.paid(b.Alice, b.Joint, "-2.00", "kiosque du lac")
	elsewhere := b.paid(b.Alice, b.Private, "-12.00", "Kiosque du Lac")
	other := b.paid(b.Alice, b.Joint, "-12.00", "Boulangerie")
	// Left alone whatever matches: locked by a validated statement, two lines, a transfer.
	held := b.paid(b.Alice, b.Joint, "-14.00", "Kiosque du Lac")
	st, err := b.OpenStatement(ctx, b.Alice, b.Joint, ledger.StatementInput{To: "2026-02-28", Closing: amount("CHF", "486.00")})
	b.must(err)
	_, err = b.Tick(ctx, b.Alice, st.ID, []uuid.UUID{held.ID}, true)
	b.must(err)
	_, err = b.CloseStatement(ctx, b.Alice, st.ID)
	b.must(err)
	two := b.spend(b.Joint, "-15.00")
	two.Payee = "Kiosque du Lac"
	two.Splits = []ledger.SplitInput{{Category: &b.Food, Amount: amount("CHF", "-10.00")}, {Category: &b.Food, Amount: amount("CHF", "-5.00")}}
	split := b.create(b.Alice, two)
	moved, err := b.CreateTransfer(ctx, b.Alice, chf(b.Joint, b.Private, "16.00"))
	b.must(err)
	side := moved.Operations[slices.IndexFunc(moved.Operations, func(o ledger.Operation) bool { return o.Account == b.Joint })]
	payee := "Kiosque du Lac"
	b.patch(b.Alice, side.ID, side.Version, ledger.OperationPatch{Payee: &payee})
	out := b.get(b.Alice, side.ID)
	cleared := b.paid(b.Alice, b.Joint, "-13.00", "Kiosque du Lac")
	b.exec(b.Alice, "UPDATE operation SET cleared_by = created_by, cleared_at = now() WHERE id = $1", cleared.ID)

	in := ledger.ImportRule{Text: "KIOSQUE", Sense: "expense", Min: francsOf("10"), Account: &b.Joint,
		Payee: "Kiosk", Category: &b.Fees, Excluded: true}
	preview, err := b.PreviewImportRule(ctx, b.Alice, uuid.Nil(), in)
	b.must(err)
	ids := []uuid.UUID{}
	for _, c := range preview.Operations {
		ids = append(ids, c.ID)
	}
	if preview.Count != 2 || !slices.Contains(ids, hit.ID) || !slices.Contains(ids, cleared.ID) {
		t.Fatalf("%+v", preview)
	}
	if got := b.get(b.Alice, hit.ID); got.Version != hit.Version {
		t.Fatal("a preview wrote")
	}

	_, changed := b.rule(b.Alice, in, true)
	got := b.get(b.Alice, hit.ID)
	if changed != 2 || got.Payee != "Kiosk" || *line(got).Category != b.Fees || !line(got).Excluded || got.Amount.String() != "-12.00" {
		t.Fatalf("%d %+v", changed, got)
	}
	for _, o := range []ledger.Operation{small, elsewhere, other, b.get(b.Alice, held.ID), split, out} {
		if after := b.get(b.Alice, o.ID); after.Version != o.Version {
			t.Fatalf("touched: %+v", after)
		}
	}

	// The change is one action, taken back as a whole.
	undo, err := b.NextUndo(ctx, b.Alice)
	b.must(err)
	_, err = b.Undo(ctx, b.Alice, undo.ActionRef)
	b.must(err)
	if got := b.get(b.Alice, hit.ID); got.Payee != "Kiosque Du Lac" || *line(got).Category != b.Food || line(got).Excluded {
		t.Fatalf("%+v", got)
	}
}

func TestImportRuleLeavesWhatWasFiledByHand(t *testing.T) {
	b := newBook(t)
	first := b.paid(b.Alice, b.Joint, "-12.00", "Kiosque")
	second := b.paid(b.Alice, b.Joint, "-13.00", "Kiosque")
	saved, _ := b.rule(b.Alice, ledger.ImportRule{Text: "kiosque", Sense: "expense", Category: &b.Fees}, true)
	b.patch(b.Alice, first.ID, b.get(b.Alice, first.ID).Version,
		ledger.OperationPatch{Splits: []ledger.SplitInput{{Category: &b.Food, Amount: first.Amount}}})

	saved.Excluded = true
	again, err := b.SaveImportRule(ctx, b.Alice, saved.ID, saved, true)
	b.must(err)
	if again.Changed != 1 || *line(b.get(b.Alice, first.ID)).Category != b.Food || line(b.get(b.Alice, first.ID)).Excluded ||
		!line(b.get(b.Alice, second.ID)).Excluded {
		t.Fatal(again.Changed, b.get(b.Alice, first.ID), b.get(b.Alice, second.ID))
	}
}

func TestImportRuleIsItsAuthorsAlone(t *testing.T) {
	b := newBook(t)
	o := b.paid(b.Alice, b.Private, "-12.00", "Kiosque")
	saved, _ := b.rule(b.Alice, ledger.ImportRule{Text: "kiosque", Sense: "expense", Category: &b.Food}, false)

	list, err := b.ImportRules(ctx, b.Bruno)
	b.must(err)
	if len(list) != 0 {
		t.Fatalf("%+v", list)
	}
	if _, err := b.SaveImportRule(ctx, b.Bruno, saved.ID, saved, true); !errors.Is(err, ledger.ErrNotFound) {
		t.Fatal(err)
	}
	if err := b.DeleteImportRule(ctx, b.Bruno, saved.ID); !errors.Is(err, ledger.ErrNotFound) {
		t.Fatal(err)
	}
	// Bruno's rule changes what he may edit, and says nothing of the rest.
	preview, err := b.PreviewImportRule(ctx, b.Bruno, uuid.Nil(), ledger.ImportRule{Text: "kiosque", Sense: "expense", Payee: "X"})
	b.must(err)
	if preview.Count != 0 || b.get(b.Alice, o.ID).Version != o.Version {
		t.Fatalf("%+v", preview)
	}
	hidden := ledger.ImportRule{Text: "kiosque", Sense: "expense", Payee: "X", Account: &b.Private}
	if _, err := b.SaveImportRule(ctx, b.Bruno, uuid.Nil(), hidden, false); !errors.Is(err, ledger.ErrNotFound) {
		t.Fatal(err)
	}
}

func TestImportRuleFilesThePreview(t *testing.T) {
	b := newBook(t)
	b.must(b.SetKnownLabel(ctx, b.Alice, ledger.KnownLabel{Kind: "word", Sense: "both", Label: "kiosque", Category: b.Fees}))
	// The older, narrower rule wins over the newer one; both win over the known word.
	b.rule(b.Alice, ledger.ImportRule{Text: "kiosque", Sense: "expense", Max: francsOf("20"), Category: &b.Food, Payee: "Kiosk", Excluded: true}, false)
	b.rule(b.Alice, ledger.ImportRule{Text: "kiosque", Sense: "expense", Payee: "Broad"}, false)

	p := b.onto(b.Alice, b.previewCSV(b.Alice, bankCSV("05.01.2026;Kiosque du lac;-12,00;CHF", "06.01.2026;Kiosque du lac;-32,00;CHF")), b.Joint)
	narrow, broad := p.Rows[0], p.Rows[1]
	if narrow.Payee != "Kiosk" || *narrow.Category != b.Food || narrow.Rule != "kiosque" {
		t.Fatalf("%+v", narrow)
	}
	if broad.Payee != "Broad" || *broad.Category != b.Fees || broad.Rule != "kiosque" {
		t.Fatalf("%+v", broad)
	}
	// What the person answers wins over the rule.
	p = b.choose(b.Alice, ledger.RowChoice{Position: 1, Choice: ledger.Choice{Category: ledger.Set(&b.Fees)}})
	if *p.Changed[0].Category != b.Fees {
		t.Fatalf("%+v", p.Changed)
	}
	p = b.choose(b.Alice, ledger.RowChoice{Position: 1, Choice: ledger.Choice{}})
	b.commit(b.Alice, p)
	list, err := b.ListOperations(ctx, b.Alice, ledger.ListFilter{Account: &b.Joint})
	b.must(err)
	for _, o := range list.Operations {
		if o.Amount.String() == "-12.00" && (o.Payee != "Kiosk" || !line(o).Excluded || *line(o).Category != b.Food) {
			t.Fatalf("%+v", o)
		}
	}
}

func TestImportRuleFollowsItsCategory(t *testing.T) {
	b := newBook(t)
	b.rule(b.Alice, ledger.ImportRule{Text: "kiosque", Sense: "expense", Category: &b.Food}, false)
	of := func() *uuid.UUID {
		list, err := b.ImportRules(ctx, b.Alice)
		b.must(err)
		if len(list) == 0 {
			return nil
		}
		return list[0].Category
	}
	// Merged by another member, and back.
	b.must(b.MergeCategory(ctx, b.Bruno, b.Food, b.Fees))
	if got := of(); got == nil || *got != b.Fees {
		t.Fatal(got)
	}
	undo, err := b.NextUndo(ctx, b.Bruno)
	b.must(err)
	_, err = b.Undo(ctx, b.Bruno, undo.ActionRef)
	b.must(err)
	if got := of(); got == nil || *got != b.Food {
		t.Fatal(got)
	}
	b.must(b.DeleteCategory(ctx, b.Bruno, b.Food, &b.Fees))
	if got := of(); got == nil || *got != b.Fees {
		t.Fatal(got)
	}
	b.must(b.DeleteCategory(ctx, b.Bruno, b.Fees, nil))
	if got := of(); got != nil {
		t.Fatal(got)
	}
}

// A rule on an account that its author reads no longer would keep a family from being made again.
func TestImportRuleOfAnUnreadAccountIsNotExported(t *testing.T) {
	b := newBook(t)
	b.rule(b.Bruno, ledger.ImportRule{Text: "kiosque", Sense: "expense", Account: &b.Joint, Excluded: true}, false)
	exported := func() string {
		var file bytes.Buffer
		b.must(b.Export(ctx, b.Bruno, "fr", &file))
		z, err := zip.NewReader(bytes.NewReader(file.Bytes()), int64(file.Len()))
		b.must(err)
		r, err := z.Open("talent.json")
		b.must(err)
		text, err := io.ReadAll(r)
		b.must(err)
		return string(text)
	}
	if !strings.Contains(exported(), "kiosque") {
		t.Fatal("the rule is not there")
	}
	_, err := b.db.Super.Exec(ctx, "DELETE FROM talent.account_access WHERE account_id = $1 AND user_id = $2", b.Joint, b.Bruno.User)
	b.must(err)
	if strings.Contains(exported(), "kiosque") {
		t.Fatal("exported")
	}
}

// What the person answered in a preview is filed by hand, as much as what they change later.
func TestImportRuleLeavesWhatWasAnsweredInAPreview(t *testing.T) {
	b := newBook(t)
	saved, _ := b.rule(b.Alice, ledger.ImportRule{Text: "kiosque", Sense: "expense", Category: &b.Fees}, false)
	p := b.onto(b.Alice, b.previewCSV(b.Alice, bankCSV("05.01.2026;Kiosque du lac;-12,00;CHF", "06.01.2026;Kiosque du lac;-13,00;CHF")), b.Joint)
	p = b.choose(b.Alice, ledger.RowChoice{Position: 1, Choice: ledger.Choice{Category: ledger.Set(&b.Food)}},
		ledger.RowChoice{Position: 2, Choice: ledger.Choice{Category: ledger.Nullable[uuid.UUID]{Present: true}}})
	b.commit(b.Alice, p)
	saved.Excluded = true
	again, err := b.SaveImportRule(ctx, b.Alice, saved.ID, saved, true)
	b.must(err)
	if again.Changed != 0 {
		t.Fatalf("%d", again.Changed)
	}
}

// The row no longer names a rule whose every word the person replaced.
func TestImportRuleIsNotNamedOnceOverridden(t *testing.T) {
	b := newBook(t)
	b.rule(b.Alice, ledger.ImportRule{Text: "kiosque", Sense: "expense", Payee: "Kiosk", Category: &b.Fees}, false)
	b.onto(b.Alice, b.previewCSV(b.Alice, bankCSV("05.01.2026;Kiosque du lac;-12,00;CHF")), b.Joint)
	name := "Mine"
	p := b.choose(b.Alice, ledger.RowChoice{Position: 1, Choice: ledger.Choice{Payee: &name}})
	if p.Changed[0].Rule != "kiosque" {
		t.Fatalf("%+v", p.Changed)
	}
	p = b.choose(b.Alice, ledger.RowChoice{Position: 1, Choice: ledger.Choice{Payee: &name, Category: ledger.Set(&b.Food)}})
	if p.Changed[0].Rule != "" {
		t.Fatalf("%+v", p.Changed)
	}
}

// A payee merged since: nothing would change, and nothing is written.
func TestImportRuleOfAMergedPayee(t *testing.T) {
	b := newBook(t)
	alpha := b.paid(b.Alice, b.Joint, "-12.00", "Alpha")
	beta := b.paid(b.Alice, b.Joint, "-13.00", "Beta")
	b.must(b.MergePayee(ctx, b.Alice, *alpha.PayeeID, *beta.PayeeID))
	preview, err := b.PreviewImportRule(ctx, b.Alice, uuid.Nil(), ledger.ImportRule{Text: "beta", Sense: "expense", Payee: "Alpha"})
	b.must(err)
	if preview.Count != 0 {
		t.Fatalf("%+v", preview)
	}
}

// A category deleted without replacement takes its rules, but not those that say something else too.
func TestImportRuleSurvivesItsCategoryWhenItSaysMore(t *testing.T) {
	b := newBook(t)
	b.rule(b.Alice, ledger.ImportRule{Text: "kiosque", Sense: "expense", Category: &b.Food, Payee: "Kiosk"}, false)
	b.rule(b.Alice, ledger.ImportRule{Text: "bar", Sense: "expense", Category: &b.Food}, false)
	b.must(b.DeleteCategory(ctx, b.Bruno, b.Food, nil))
	list, err := b.ImportRules(ctx, b.Alice)
	b.must(err)
	if len(list) != 1 || list[0].Payee != "Kiosk" || list[0].Category != nil {
		t.Fatalf("%+v", list)
	}
}

// The history holds what the books hold, never what one person saw of a series or a logo.
func TestImportRuleHistoryKeepsNoView(t *testing.T) {
	b := newBook(t)
	series := b.series(b.Alice, b.rent(b.Joint, "2026-02-01"))
	_, _, err := b.RunSchedule(ctx, b.Alice, series.ID)
	b.must(err)
	written, _ := b.occurrences(b.Alice, b.Joint)
	_, err = b.Confirm(ctx, b.Alice, written[0].ID, written[0].Version, nil)
	b.must(err)
	_, changed := b.rule(b.Alice, ledger.ImportRule{Text: "landlord", Sense: "expense", Category: &b.Fees}, true)
	var seen int
	b.must(b.db.Super.QueryRow(ctx, `SELECT count(*) FROM talent.change_log WHERE action = 'update' AND object = 'operation'
		AND (before ?| array['schedule','logo','transfer','trade'] OR after ?| array['schedule','logo','transfer','trade'])`).Scan(&seen))
	if changed == 0 || seen != 0 {
		t.Fatal(changed, seen)
	}
}

// A save changes a thousand operations at most: their undo goes one by one.
func TestImportRuleChangesAThousandAtMost(t *testing.T) {
	b := newBook(t)
	for _, sql := range []string{
		"SET session_replication_role = replica",
		`INSERT INTO talent.payee (space_id, id, name, owner_id) VALUES ('$space', '$payee', 'Kiosque', '$user')`,
		`INSERT INTO talent.operation (space_id, id, account_id, currency, amount, operated_on, state, payee_id, created_by)
			SELECT '$space', uuidv7(), '$account', 'CHF', -1, '2026-02-01', 'posted', '$payee', '$user' FROM generate_series(1, 1001)`,
		`INSERT INTO talent.split (space_id, id, operation_id, account_id, currency, amount, kind)
			SELECT space_id, uuidv7(), id, account_id, currency, amount, 'category' FROM talent.operation WHERE payee_id = '$payee'`,
		"SET session_replication_role = origin",
	} {
		_, err := b.db.Super.Exec(ctx, strings.NewReplacer("$space", b.Alice.Space.String(), "$user", b.Alice.User.String(),
			"$account", b.Joint.String(), "$payee", "01890000-0000-7000-8000-000000000001").Replace(sql))
		b.must(err)
	}
	in := ledger.ImportRule{Text: "kiosque", Sense: "expense", Category: &b.Fees}
	p, err := b.PreviewImportRule(ctx, b.Alice, uuid.Nil(), in)
	b.must(err)
	if p.Count != 1001 || !p.TooMany {
		t.Fatal(p.Count, p.TooMany)
	}
	var rule *ledger.ErrRule
	if _, err := b.SaveImportRule(ctx, b.Alice, uuid.Nil(), in, true); !errors.As(err, &rule) || rule.Code != "too_large" {
		t.Fatal(err)
	}
}

// An occurrence still to come follows its series: a rule that changed it would detach it.
func TestImportRuleLeavesWhatASeriesWroteAhead(t *testing.T) {
	b := newBook(t)
	series := b.series(b.Alice, b.rent(b.Joint, "2026-02-01"))
	_, _, err := b.RunSchedule(ctx, b.Alice, series.ID)
	b.must(err)
	written, _ := b.occurrences(b.Alice, b.Joint)
	done, err := b.Confirm(ctx, b.Alice, written[0].ID, written[0].Version, nil)
	b.must(err)
	_, changed := b.rule(b.Alice, ledger.ImportRule{Text: "landlord", Sense: "expense", Category: &b.Fees}, true)
	if len(written) < 2 || changed != 1 || *line(b.get(b.Alice, done.ID)).Category != b.Fees ||
		b.get(b.Alice, written[1].ID).Version != written[1].Version {
		t.Fatal(len(written), changed)
	}
}

// The money of a file of securities is filed by its movements, not by rules.
func TestImportRuleLeavesFilesOfSecurities(t *testing.T) {
	b := newBook(t).at("2026-04-15T10:00:00Z")
	b.load(b.Alice, selma(quarter...))
	preview, err := b.PreviewImportRule(ctx, b.Alice, uuid.Nil(), ledger.ImportRule{Text: "selma", Sense: "expense", Category: &b.Fees})
	b.must(err)
	if preview.Count != 0 {
		t.Fatalf("%+v", preview.Operations)
	}
}

// An excluded line needs no category: the list that the count opens hides it.
func TestImportDoesNotCountAnExcludedLineAsUncategorised(t *testing.T) {
	b := newBook(t)
	b.rule(b.Alice, ledger.ImportRule{Text: "SHOP", Sense: "expense", Excluded: true}, false)
	_, r := b.load(b.Alice, camt(ibanJoint, 100_000, 1, 31, []bankEntry{{5, -1200, "R1", "PMT CARTE SHOP"}}))
	if r.Added != 1 || r.Uncategorised != 0 {
		t.Fatalf("result = %+v", r)
	}
}
