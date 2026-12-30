package ledger

import (
	"slices"
	"testing"
	"uuid"
)

func TestChooseYear(t *testing.T) {
	accounts := []yearAccount{{YearAccount: YearAccount{Opened: "2024-06-01"}}}
	for _, c := range []struct {
		today string
		asked int
		want  int
	}{
		{"2026-02-28", 0, 2025}, {"2026-03-01", 0, 2026}, {"2026-03-01", 2024, 2024}, {"2024-07-01", 0, 2024},
		{"2026-03-01", 2023, 0}, {"2026-03-01", 2027, 0},
	} {
		year, years, err := chooseYear(accounts, c.asked, day(c.today))
		if year != c.want || (err != nil) != (c.want == 0) || err == nil && years[0] != 2024 {
			t.Errorf("%s asked %d: %d %v %v", c.today, c.asked, year, years, err)
		}
	}
}

func TestNamed(t *testing.T) {
	account := func(name string, opened Date, total, retirement bool) yearAccount {
		return yearAccount{YearAccount{ID: uuid.NewV7(), Name: name, Opened: opened}, total, retirement}
	}
	started, before, pensions := named([]yearAccount{
		account("first day", "2025-01-01", true, false),
		account("before", "2025-05-01", false, false),
		account("new", "2026-02-01", true, false),
		account("pension", "2026-03-01", false, true),
		account("ahead", "2026-12-01", true, false),
	}, 2026, day("2026-04-01"), true)
	names := func(list []YearAccount) (out []string) {
		for _, a := range list {
			out = append(out, a.Name)
		}
		return out
	}
	if !slices.Equal(names(started), []string{"new", "pension"}) || !slices.Equal(names(before), []string{"before"}) ||
		len(pensions) != 1 || pensions[0].Name != "pension" {
		t.Errorf("%v %v %v", started, before, pensions)
	}
}

func TestTopPayees(t *testing.T) {
	id := uuid.NewV7()
	r := SpendingReport{Currencies: []CurrencyReport{{Spent: Section{Rows: []ReportRow{
		{Name: "none", Total: francs(t, "9")}, {ID: &id, Name: "a", Total: francs(t, "8")},
		{ID: &id, Name: "b", Total: francs(t, "-1")}, {ID: &id, Name: "c", Total: francs(t, "2")}, {ID: &id, Name: "d", Total: francs(t, "1")},
	}}}}}
	top := topPayees(r, 2)
	rows := top.Currencies[0].Spent.Rows
	if len(rows) != 2 || rows[0].Name != "a" || rows[1].Name != "c" || top.Currencies[0].Received.Rows == nil || len(r.Currencies[0].Spent.Rows) != 5 {
		t.Errorf("%+v", top.Currencies[0])
	}
}
