package ledger

import (
	"slices"
	"strings"
	"testing"

	"github.com/fjacquet/talent/statement"
)

func TestLinesRead(t *testing.T) {
	res := statement.Result{
		Statements: []statement.Statement{{Rows: []statement.Row{{}, {Parts: make([]statement.Part, 3)}}}},
		Rejected:   []statement.Rejection{{}},
	}
	if got := linesRead(res); got != 5 {
		t.Errorf("a split is as many lines: %d", got)
	}
}

func TestRowDataDropsNUL(t *testing.T) {
	data, err := rowData([]storedRow{{Raw: "a\x00b"}, {Raw: `a\u0000b`}})
	if err != nil {
		t.Fatal(err)
	}
	// The NUL goes; the same six characters typed as text stay.
	if !strings.Contains(data[0], `"raw":"ab"`) || !strings.Contains(data[1], `"raw":"a\\u0000b"`) {
		t.Errorf("%q", data)
	}
}

func TestCardOfAFile(t *testing.T) {
	accounts := func(in ...string) (out []string) {
		list := make([]statement.Statement, len(in))
		for i, a := range in {
			list[i].Account = a
		}
		nameCard(list)
		for _, st := range list {
			out = append(out, st.Account)
		}
		return out
	}
	if got := accounts("", "1234"); !slices.Equal(got, []string{"1234", "1234"}) {
		t.Errorf("one card: %q", got)
	}
	if got := accounts("", "1234", "5678"); !slices.Equal(got, []string{"", "1234", "5678"}) {
		t.Errorf("two cards: %q", got)
	}
}

func TestPeriodOfAccounts(t *testing.T) {
	from, to := period([]*fileAccount{{}, {from: "2026-02-01", to: "2026-02-28"}, {from: "2026-01-15", to: "2026-01-31"}})
	if from != "2026-01-15" || to != "2026-02-28" {
		t.Errorf("%q %q", from, to)
	}
}
