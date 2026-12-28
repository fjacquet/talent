package ledger_test

import (
	"bytes"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/fjacquet/talent/internal/auth"
	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/testdb"
)

// D3: who sees the balance of an account of securities also sees what its positions are worth: the
// export says it, and the account comes back at both in its own currency, nothing converted.
func TestExportKeepsTheValueOfPositionsAtTheBalanceLevel(t *testing.T) {
	b, h := investBook(t)
	other := b.holding(b.Alice, b.Joint, "Sample Coin", "COIN", "USD")
	bare := b.holding(b.Alice, b.Joint, "Sample Bond", "BOND", "EUR")
	b.trade(b.Alice, deal(h, "2026-02-02", "buy", "10", "100.00", "5.00"))
	b.trade(b.Alice, deal(other, "2026-03-02", "reward", "2", "", ""))
	b.must(b.SetPrice(ctx, b.Alice, other.ID, "2026-03-03", "15"))
	b.trade(b.Alice, deal(bare, "2026-03-03", "reward", "1", "", ""))
	b.must(b.SetAccess(ctx, b.Alice, b.Joint, b.Bruno.User, ledger.LevelBalance))

	var zip bytes.Buffer
	b.must(b.Export(ctx, b.Bruno, "en", &zip))
	a, err := ledger.ReadExport(bytes.NewReader(zip.Bytes()), int64(zip.Len()))
	b.must(err)
	i := slices.IndexFunc(a.Document.Accounts, func(x ledger.ExportAccount) bool { return x.ID == b.Joint })
	x := a.Document.Accounts[i]
	if x.Balance.String() != "395.00" || len(x.Values) != 2 || x.Values[0].String() != "100.00" || x.Values[1].String() != "30.00" ||
		!slices.Equal(x.Unpriced, []ledger.Unpriced{{Currency: "EUR"}}) {
		t.Fatalf("exported %s, values %v, unpriced %v", x.Balance, x.Values, x.Unpriced)
	}

	db := testdb.New(t)
	signer, err := auth.New(db.Auth, "http://localhost:8080", time.Now)
	b.must(err)
	books := ledger.New(db.App, time.Now)
	link, err := ledger.ImportExport(ctx, signer, books, bytes.NewReader(zip.Bytes()), int64(zip.Len()))
	b.must(err)
	if _, err := url.Parse(link); err != nil {
		t.Fatal(err)
	}
	if got := find(t, book{t, db, books, b.Family}.accounts(b.Bruno), b.Joint); got.Balance.String() != "495.00" || got.OpeningBalance.String() != "495.00" || len(got.Values) != 0 {
		t.Fatalf("restored = %s %s %v", got.Balance, got.OpeningBalance, got.Values)
	}
}
