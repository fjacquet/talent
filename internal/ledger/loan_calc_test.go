package ledger

import (
	"testing"
	"uuid"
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
