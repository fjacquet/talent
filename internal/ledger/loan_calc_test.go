package ledger

import (
	"errors"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/terms"
)

func TestPriorRecords(t *testing.T) {
	arrival := uuid.NewV7()
	x := instalment{arrival: arrival}
	for _, c := range []struct {
		record         loanRecord
		written, stale int
		refused        bool
	}{
		{record: loanRecord{Day: "2030-02-01", Arrival: uuid.NewV7(), Stands: true}},
		{record: loanRecord{Day: "2030-01-05", Arrival: arrival, Stands: true}, written: 1},
		{record: loanRecord{Day: "2030-01-05", Arrival: uuid.NewV7(), Stands: true}, refused: true},
		{record: loanRecord{Day: "2030-02-01", Arrival: arrival, Stands: true}, refused: true},
		{record: loanRecord{Day: "2030-01-05", Arrival: arrival}, stale: 1},
	} {
		written, stale, err := priorRecords([]loanRecord{c.record}, "2030-01-01", x)
		if len(written) != c.written || len(stale) != c.stale || (err != nil) != c.refused {
			t.Errorf("%+v: %v %v %v", c.record, written, stale, err)
		}
	}
}

// Both parts wrong: the answer names the first, every time.
func TestInstalmentOfNamesTheSameField(t *testing.T) {
	loan := LoanTerms{FirstOn: "2030-01-31", Every: 1, Count: 12}
	in := InstalmentInput{Day: "2030-01-31", Date: "2030-01-31"}
	for range 50 {
		_, err := instalmentOf(loan, "CHF", "2030-01-01", in)
		var rule *terms.ErrRule
		if !errors.As(err, &rule) || rule.Field != "interest" {
			t.Fatalf("err = %#v", err)
		}
	}
}
