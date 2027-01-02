package imports_test

import (
	"testing"
	"uuid"

	"github.com/fjacquet/go-bankfiles/statement"
	"github.com/fjacquet/talent/internal/ledger/imports"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/names"
)

// For camt-csv alone, the last operation of the payee then their exact known name win over the column of the file.
func TestTheFamilyWinsOverCamtCSV(t *testing.T) {
	b := ledgertest.New(t)
	coffee := []ledgertest.BankEntry{{Day: 2, Cents: -450, Ref: "R1", Info: "PMT CARTE CAFE"}}
	proposed := func(p imports.Preview, want uuid.UUID, why string) {
		t.Helper()
		if c := p.Rows[0].Category; c == nil || *c != want {
			t.Errorf("%s: %v", why, c)
		}
	}
	camtcsv := func(want uuid.UUID, why string) {
		t.Helper()
		proposed(b.PreviewFile(b.Alice, camtcsvFile(foodName(b), coffee)), want, why)
	}
	camtcsv(b.Food, "the column")
	b.Must(b.Names.SetKnownLabel(ctx, b.Alice, names.KnownLabel{Kind: "name", Sense: "expense", Label: "Cafe", Category: b.Fees}))
	camtcsv(b.Fees, "the exact name")

	m := statement.Mapping{Encoding: "utf-8", Separator: ";", Header: true, Date: 1, Amount: 2, Payee: 3, Category: 4,
		DateFormat: "2006-01-02", Decimal: ".", Money: "CHF"}
	p, err := b.Imports.PreviewImport(ctx, b.Alice, imports.ImportFile{Name: "bank.csv", Mapping: &m,
		Data: []byte("Date;Amount;Payee;Category\n2026-01-02;-4.50;Cafe;" + foodName(b) + "\n")})
	b.Must(err)
	proposed(b.MakeAccounts(b.Alice, p), b.Food, "another CSV")
	history := ledgertest.HistoryFile([]ledgertest.Past{{Date: "2026-01-02", Cents: -450, Label: "Cafe", Category: foodName(b)}})
	p, err = b.Imports.PreviewImport(ctx, b.Alice, imports.ImportFile{Name: "history.csv", Mapping: &ledgertest.HistoryMapping, Data: history})
	b.Must(err)
	proposed(b.MakeAccounts(b.Alice, p), b.Food, "a history of another application")

	last := b.Spend(b.Joint, "-1.00")
	last.Payee = "Cafe"
	b.Create(b.Alice, last)
	camtcsv(b.Food, "the last operation")
	b.Exec(b.Alice, "INSERT INTO label_once (space_id, sense, label, category_id) VALUES (current_setting('app.space_id')::uuid, 'expense', 'cafe', $1)", b.Food)
	camtcsv(b.Fees, "a last operation that was for once")
}
