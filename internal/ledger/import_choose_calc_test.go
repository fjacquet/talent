package ledger

import (
	"errors"
	"maps"
	"testing"
	"uuid"
)

func TestChangedRows(t *testing.T) {
	logo := uuid.NewV7()
	before := []PreviewRow{{Position: 1, Decision: "new"}, {Position: 2, Decision: "new"}, {Position: 3, Decision: "known", Reason: "unlinked"}}
	after := []PreviewRow{{Position: 1, Decision: "new"}, {Position: 2, Decision: "new", Logo: &logo}, {Position: 3, Decision: "known", Reason: "unlinked"}}
	rows, at, moved := changedRows(before, after, map[int]bool{2: true})
	// An answered row is sent with its logo; a logo alone changes nothing.
	if len(rows) != 1 || rows[0].Logo == nil || !maps.Equal(at, map[int]bool{2: true}) || moved {
		t.Errorf("answered: %v %v %v", rows, at, moved)
	}
	// Nothing changed: no row, and positions that are not nil, which would save every row.
	if rows, at, _ := changedRows(before, after, nil); rows != nil || at == nil || len(at) != 0 {
		t.Errorf("unchanged: %v %v", rows, at)
	}
	after[2].Reason = ""
	if rows, _, moved := changedRows(before, after, nil); len(rows) != 1 || !moved {
		t.Errorf("another reason of a known row: %v %v", rows, moved)
	}
}

func TestAccountChoiceFits(t *testing.T) {
	chf, eur, shares, gone := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	d := &importDraft{format: "camt053", editable: map[uuid.UUID]editableAccount{
		chf: {currency: "CHF"}, eur: {currency: "EUR"}, shares: {currency: "CHF", invest: true}}}
	a := &importAccount{key: "x", currency: "CHF"}
	code := func(err error) string {
		var rule *ErrRule
		switch {
		case err == nil:
			return ""
		case errors.As(err, &rule):
			return rule.Code
		}
		return err.Error()
	}
	if err := d.canTake(a, gone); err != ErrNotFound {
		t.Errorf("unknown account: %v", err)
	}
	if got := code(d.canTake(a, eur)); got != "currency_mismatch" {
		t.Errorf("other currency: %q", got)
	}
	if d.canTake(a, chf) != nil || d.canMake(a, false, "current") != nil || d.canMake(a, true, "current") == nil {
		t.Error("a fitting account is taken, and made once")
	}
	d.format = "selma"
	if code(d.canTake(a, chf)) != "not_invest" || code(d.canMake(a, false, "current")) != "not_invest" || d.canTake(a, shares) != nil {
		t.Error("securities go to an account of securities")
	}
}

func TestRefusesAnswers(t *testing.T) {
	op := uuid.NewV7()
	d := &importDraft{rows: []*importRow{{position: 1, refused: true}, {position: 2, choice: &Choice{Link: &op}}}}
	if d.refusesAnswers(map[int]bool{2: true}) {
		t.Error("a refusal of an earlier answer is not this one's")
	}
	if !d.refusesAnswers(map[int]bool{1: true}) {
		t.Error("a refused answer")
	}
	d.rows = append(d.rows, &importRow{position: 3, choice: &Choice{Transfer: &op}})
	if !d.refusesAnswers(nil) {
		t.Error("two rows, one operation")
	}
}
