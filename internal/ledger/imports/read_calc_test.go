package imports

import (
	"context"
	"strings"
	"testing"

	"github.com/fjacquet/go-bankfiles/statement"
)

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

// What talent does not take of a file of crypto is refused as a line, and opens no account.
func TestReadImportRefusesStakingAndRewardsWithoutCurrency(t *testing.T) {
	const head = "Symbol,Type,Quantity,Price,Value,Fees,Date\n"
	read := func(lines string) ([]*fileAccount, []storedRow) {
		res, err := statement.Parse(context.Background(), revolutCrypto, strings.NewReader(head+lines), nil)
		if err != nil {
			t.Fatal(err)
		}
		return readImport(res)
	}
	accounts, rows := read(`BTC,Récompense de staking,"0,5",,,,"6 janv. 2026, 10:00:00"` + "\n" +
		`ETH,Mise en staking,"2","10,00 CHF","20,00 CHF","0,00 CHF","7 janv. 2026, 10:00:00"` + "\n" +
		`ETH,Retrait du staking,"1","10,00 CHF","10,00 CHF",,"8 janv. 2026, 10:00:00"` + "\n")
	// Stakes do not give a reward its currency.
	if len(accounts) != 0 || len(rows) != 3 {
		t.Fatalf("accounts = %d, rows = %+v", len(accounts), rows)
	}
	for i, want := range []storedRow{
		{Rejected: "currency", Raw: "2026-01-06 Récompense de staking BTC 0.5"},
		{Rejected: "kind", Raw: "2026-01-07 Mise en staking ETH 2"},
		{Rejected: "kind", Raw: "2026-01-08 Retrait du staking ETH 1"},
	} {
		if rows[i] != want {
			t.Errorf("row %d = %+v, want %+v", i, rows[i], want)
		}
	}
}
