package ledger

import (
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/statement"
)

func TestInLots(t *testing.T) {
	made, not := amountKey{amount: "1"}, amountKey{amount: "2"}
	got := inLots(map[amountKey][]*candidate{
		made: {{history: true}, {}, {locked: true}, {fingerprints: []string{"f"}}},
		not:  {{}, {history: true, locked: true}},
	})
	if len(got) != 1 || len(got[made]) != 2 {
		t.Errorf("%v", got)
	}
}

func TestOtherSource(t *testing.T) {
	account := uuid.NewV7()
	amount, err := money.Parse("-10", "CHF")
	if err != nil {
		t.Fatal(err)
	}
	d := &importDraft{format: "camt053", source: "camt053"}
	r := &importRow{account: account, amount: &amount, day: 100}
	line := func(source string, day int) []*candidate {
		return []*candidate{{day: day, fingerprints: []string{"f"}, sources: []string{source}}}
	}
	if !d.otherSource(r, line("csv", 103), nil) {
		t.Error("a line of another kind of file")
	}
	if d.otherSource(r, line("camt053", 100), nil) || d.otherSource(r, line("csv", 104), nil) ||
		d.otherSource(r, line("csv", 100), map[string]bool{"f": true}) {
		t.Error("its own kind, another day, or a line that the file names")
	}
	d.loose = []looseLine{{account, amount.String(), 101, "csv", "g"}}
	if !d.otherSource(r, nil, nil) || d.otherSource(r, nil, map[string]bool{"g": true}) {
		t.Error("a detached line")
	}
}

func TestHalvesOfAFile(t *testing.T) {
	a, b := uuid.NewV7(), uuid.NewV7()
	row := func(position int, account uuid.UUID, figure string, day int) *importRow {
		m, err := money.Parse(figure, "CHF")
		if err != nil {
			t.Fatal(err)
		}
		return &importRow{position: position, account: account, amount: &m, moved: &m, day: day, decision: "new",
			data: storedRow{Row: &statement.Row{Kind: "transfer"}}}
	}
	d := &importDraft{rows: []*importRow{row(1, a, "-10", 100), row(2, b, "10", 102)}}
	halvesInFile(d)
	if out, in := d.rows[0], d.rows[1]; out.pair != in || in.pair != out || *out.targets[0].Position != 2 {
		t.Errorf("one and only one for each other: %+v %+v", out, in)
	}
	// Two that may be it: none is taken.
	d = &importDraft{rows: []*importRow{row(1, a, "-10", 100), row(2, b, "10", 100), row(3, b, "10", 101)}}
	halvesInFile(d)
	if d.rows[0].pair != nil || d.rows[1].pair != nil {
		t.Error("an ambiguous half is not paired")
	}
}
