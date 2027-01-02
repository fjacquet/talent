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

// Two rows of a day, one line in the books: the second is new without a question only when nothing tells it
// from the first.
func TestOtherSourceTwins(t *testing.T) {
	account := uuid.NewV7()
	amount, err := money.Parse("-10", "CHF")
	if err != nil {
		t.Fatal(err)
	}
	d := &importDraft{format: "camt053", source: "camt053"}
	same := []*candidate{{day: 100, fingerprints: []string{"f"}, sources: []string{"csv"}}}
	first := statement.Row{OperatedOn: "2026-03-03", BookedOn: "2026-03-04", Text: "TWINT", Payee: "Alice"}
	for name, c := range map[string]struct {
		change func(*statement.Row)
		asked  int
	}{
		"twin":              {func(*statement.Row) {}, 1},
		"another payee":     {func(r *statement.Row) { r.Payee = "Bob" }, 2},
		"another text":      {func(r *statement.Row) { r.Text = "Loyer" }, 2},
		"booked on another": {func(r *statement.Row) { r.BookedOn = "2026-03-05" }, 2},
	} {
		second := first
		c.change(&second)
		rows := []*importRow{
			{account: account, amount: &amount, day: 100, data: storedRow{Row: &first}},
			{account: account, amount: &amount, day: 100, data: storedRow{Row: &second}},
		}
		if got := len(d.otherSource(rows, same, nil)); got != c.asked {
			t.Errorf("%s: %d asked, want %d", name, got, c.asked)
		}
	}
}
