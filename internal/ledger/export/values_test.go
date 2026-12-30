package export_test

import (
	"bytes"
	"slices"
	"testing"
	"time"

	"github.com/fjacquet/talent/internal/auth"
	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/export"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/testdb"
)

// D3: who sees the balance of an account of securities also sees what its positions are worth: the
// export says it, and the account comes back at both in its own currency, nothing converted.
func TestExportKeepsTheValueOfPositionsAtTheBalanceLevel(t *testing.T) {
	b, h := ledgertest.InvestBook(t)
	other := b.Holding(b.Alice, b.Joint, "Sample Coin", "COIN", "USD")
	bare := b.Holding(b.Alice, b.Joint, "Sample Bond", "BOND", "EUR")
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-02", "buy", "10", "100.00", "5.00"))
	b.Trade(b.Alice, ledgertest.Deal(other, "2026-03-02", "reward", "2", "", ""))
	b.Must(b.Securities.SetPrice(ctx, b.Alice, other.ID, "2026-03-03", "15"))
	b.Trade(b.Alice, ledgertest.Deal(bare, "2026-03-03", "reward", "1", "", ""))
	b.Must(b.Accounts.SetAccess(ctx, b.Alice, b.Joint, b.Bruno.User, terms.LevelBalance))

	var zip bytes.Buffer
	b.Must(b.Export.Export(ctx, b.Bruno, "en", &zip))
	a, err := export.ReadExport(bytes.NewReader(zip.Bytes()), int64(zip.Len()))
	b.Must(err)
	i := slices.IndexFunc(a.Document.Accounts, func(x export.ExportAccount) bool { return x.ID == b.Joint })
	x := a.Document.Accounts[i]
	if x.Balance.String() != "395.00" || len(x.Values) != 2 || x.Values[0].String() != "100.00" || x.Values[1].String() != "30.00" ||
		!slices.Equal(x.Unpriced, []accounts.Unpriced{{Currency: "EUR"}}) {
		t.Fatalf("exported %s, values %v, unpriced %v", x.Balance, x.Values, x.Unpriced)
	}

	db := testdb.New(t)
	signer, err := auth.New(db.Auth, "http://localhost:8080", time.Now)
	b.Must(err)
	books := ledger.New(db.App, time.Now)
	_, err = ledger.ImportExport(ctx, signer, books, bytes.NewReader(zip.Bytes()), int64(zip.Len()))
	b.Must(err)
	if got := ledgertest.Find(t, ledgertest.Book{T: t, DB: db, Service: books, Family: b.Family}.AccountList(b.Bruno), b.Joint); got.Balance.String() != "495.00" || got.OpeningBalance.String() != "495.00" || len(got.Values) != 0 {
		t.Fatalf("restored = %s %s %v", got.Balance, got.OpeningBalance, got.Values)
	}
}
