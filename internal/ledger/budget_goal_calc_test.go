package ledger

import "testing"

func TestStanding(t *testing.T) {
	due := Date("2026-06-01")
	goals := []Goal{{Target: francs(t, "400"), Due: &due}}
	got, account, err := standing(goals, "150", nil, "100", day("2026-04-01"))
	if err != nil || account != nil || len(got) != 1 {
		t.Fatalf("%+v %v %v", got, account, err)
	}
	monthly, asked := francs(t, "125"), francs(t, "100")
	if !sameMoney(got[0].Monthly, &monthly) || !sameMoney(got[0].AskedThisMonth, &asked) || goals[0].Saved != nil {
		t.Errorf("%+v, given %+v", got[0], goals[0])
	}
}
