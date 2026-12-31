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
		row("To ANN SMITH")+row("From THE BANK")+
		// People in capitals whose first name is a currency code, and pockets as they are written.
		row("To BOB SMITH")+row("To ALL STARS CLUB")+row("From RON BURGUNDY")+row("To CHF Holidays")+
		// The French words, and what only looks like them.
		row("Sur la Pocket PLN Voyage depuis PLN")+row("Vers le compte d'investissement")+row("Vers le compte d’investissement")+
		row("Retrait depuis une Pocket")+row("Sur la Pocket ABC Voyage depuis ABC")+row("Vers le compte de Jean")+row("To Robo portfolio")+row("To Robo portfolio Ltd")), nil)
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, r := range res.Statements[0].Rows {
		kinds = append(kinds, r.Kind)
	}
	if got := strings.Join(kinds, ","); got != "transfer,transfer,,,,,,transfer,transfer,transfer,transfer,transfer,,,transfer," {
		t.Fatal(got)
	}
}
