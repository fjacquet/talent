package ledger_test

// testdata/old_export.zip is what Export of commit cd52bd2 wrote for an invented family (made by a
// throwaway program, never by hand). People keep such files: it must stay readable, unchanged.

import (
	"bytes"
	"os"
	"testing"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/auth"
	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/store"
	"github.com/fjacquet/talent/internal/testdb"
)

func TestRestoresAnOlderExport(t *testing.T) {
	file, err := os.ReadFile("testdata/old_export.zip")
	if err != nil {
		t.Fatal(err)
	}
	db := testdb.New(t)
	now := func() time.Time { return time.Date(2026, 4, 15, 10, 0, 0, 0, time.UTC) }
	signer, err := auth.New(db.Auth, "http://localhost:8080", now)
	if err != nil {
		t.Fatal(err)
	}
	alice := store.Who{Space: uuid.MustParse("00000000-0000-7000-8000-000000000001"),
		User: uuid.MustParse("00000000-0000-7000-8000-000000000002")}
	b := ledgertest.Book{T: t, DB: db, Service: ledger.New(db.App, now), Family: testdb.Family{Alice: alice}}
	_, err = ledger.ImportExport(ctx, signer, b.Service, bytes.NewReader(file), int64(len(file)))
	b.Must(err)

	list := b.AccountList(alice)
	var balances []string
	for _, a := range list.Accounts {
		balances = append(balances, a.Name+" "+a.Type+" "+a.Balance.String()+" "+a.Currency)
	}
	ledgertest.Want(t, balances, "Euros current 2975.00 EUR", "Joint current 550.00 CHF", "Loan loan -10000.00 CHF",
		"Private current 870.00 CHF", "Securities invest 1895.00 CHF")

	for table, want := range map[string]int{
		"account": 5, "category": 4, "payee": 5, "payee_alias": 1, "operation": 8, "split": 9,
		"budget": 1, "budget_line": 1, "schedule": 1, "schedule_occurrence": 1, "loan": 1, "loan_rate": 1,
		"holding": 1, "trade": 1, "claim": 1, "claim_part": 1, "saved_report": 1, "import_rule": 1,
	} {
		if got := b.RowCount("SELECT count(*) FROM talent." + table); got != want {
			t.Errorf("%s: %d rows, want %d", table, got, want)
		}
	}
}
