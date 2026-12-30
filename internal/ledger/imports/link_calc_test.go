package imports

import (
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/money"
)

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
