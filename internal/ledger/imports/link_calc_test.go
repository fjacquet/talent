package imports

import (
	"testing"
	"uuid"

	"github.com/fjacquet/go-bankfiles/statement"
	"github.com/fjacquet/talent/internal/money"
)

func TestOtherSource(t *testing.T) {
	account := uuid.NewV7()
	amount, err := money.Parse("-10", "CHF")
	if err != nil {
		t.Fatal(err)
	}
	d := &importDraft{format: "camt053", source: "camt053"}
	r := &importRow{account: account, amount: &amount, day: 100, data: storedRow{Row: &statement.Row{}}}
	line := func(source string, day int) []*candidate {
		return []*candidate{{day: day, fingerprints: []string{"f"}, sources: []string{source}}}
	}
	asked := func(same []*candidate, held map[string]bool) bool {
		return d.otherSource([]*importRow{r}, same, held)[r]
	}
	if !asked(line("csv", 103), nil) {
		t.Error("a line of another kind of file")
	}
	if asked(line("camt053", 100), nil) || asked(line("csv", 104), nil) ||
		asked(line("csv", 100), map[string]bool{"f": true}) {
		t.Error("its own kind, another day, or a line that the file names")
	}
	d.loose = []looseLine{{account, amount.String(), 101, "csv", "g"}}
	if !asked(nil, nil) || asked(nil, map[string]bool{"g": true}) {
		t.Error("a detached line")
	}
}
