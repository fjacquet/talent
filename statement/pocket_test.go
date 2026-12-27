package statement

import (
	"context"
	"strings"
	"testing"
)

func TestPocketMovesInAnyCurrency(t *testing.T) {
	head := "Type,Product,Started Date,Completed Date,Description,Amount,Fee,Currency,State,Balance\n"
	row := func(text string) string {
		return "Transfer,Current,2026-01-05 10:00:00,2026-01-05 10:00:00," + text + ",-1.00,0.00,PLN,COMPLETED,9.00\n"
	}
	res, err := Parse(context.Background(), "revolut", strings.NewReader(head+row("To PLN Holidays")+row("Vers pocket SEK")+
		row("To ANN SMITH")+row("From THE BANK")), nil)
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, r := range res.Statements[0].Rows {
		kinds = append(kinds, r.Kind)
	}
	if got := strings.Join(kinds, ","); got != "transfer,transfer,," {
		t.Fatal(got)
	}
}
