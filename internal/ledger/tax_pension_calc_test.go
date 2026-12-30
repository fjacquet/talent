package ledger

import (
	"testing"
	"uuid"
)

func TestContributionsOf(t *testing.T) {
	ann := uuid.NewV7().String()
	got, err := contributionsOf([]pensionLine{{uuid.NewV7(), "CHF", &ann, "100"}, {uuid.NewV7(), "CHF", nil, "5"},
		{uuid.NewV7(), "CHF", &ann, "20"}, {uuid.NewV7(), "EUR", &ann, "7"}}, 2026)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[0].Paid.String() != "120.00" || len(got[0].Accounts) != 2 || got[0].Ceiling == nil {
		t.Fatalf("%+v", got)
	}
	if got[1].Ceiling != nil || got[1].User != uuid.Nil() || got[2].Ceiling != nil {
		t.Errorf("%+v", got[1:])
	}
}
