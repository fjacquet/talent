package entries_test

import (
	"testing"

	"github.com/fjacquet/talent/internal/ledger/entries"
)

// Without both hooks there is no service: a list or an operation would leave out what they know.
func TestEntriesNeedTheirHooks(t *testing.T) {
	lines := struct{ entries.BudgetLines }{}
	occurrences := struct{ entries.Occurrences }{}
	for name, build := range map[string]func(){
		"BudgetLines": func() { entries.New(nil, nil, nil, nil, occurrences) },
		"Occurrences": func() { entries.New(nil, nil, nil, lines, nil) },
	} {
		t.Run(name, func(t *testing.T) {
			defer func() {
				if recover() == nil {
					t.Errorf("New took no %s", name)
				}
			}()
			build()
		})
	}
}
