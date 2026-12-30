package ledger_test

import (
	"errors"
	"strings"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/imports"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/securities"
	"github.com/fjacquet/talent/internal/ledger/terms"
)

const (
	enHead = "Date,Description,Bookkeeping No.,Fund,Amount,Currency,Number of Shares\n"
	fundA  = "XX0000000001"
	fundB  = "XX0000000002"
)

func selma(rows ...string) []byte { return []byte(enHead + strings.Join(rows, "\n") + "\n") }

var quarter = []string{
	"2026-01-05,cash_transfer,1,,1000,CHF,",
	"2026-01-06,trade,2," + fundA + ",-400,CHF,4",
	"2026-01-06,stamp_duty,3," + fundA + ",-1,CHF,4",
	"2026-01-07,trade,4," + fundB + ",-100,CHF,1",
	"2026-02-02,dividend,5," + fundA + ",10,CHF,",
	"2026-02-02,withholding_tax,6," + fundA + ",-3.50,CHF,",
	"2026-02-03,selma_fee,7,,-2,CHF,",
	"2026-03-02,trade,8," + fundB + ",120,CHF,1",
}

// held is the quantity of each position of an account, by name.
func held(b ledgertest.Book, account uuid.UUID) map[string]string {
	b.T.Helper()
	p, err := b.Securities.Portfolio(ctx, b.Alice, &account)
	b.Must(err)
	out := map[string]string{}
	for _, x := range p.Positions {
		out[x.Name] = x.Quantity
	}
	return out
}

func wantHeld(t *testing.T, got map[string]string, pairs ...string) {
	t.Helper()
	ok := len(got) == len(pairs)/2
	for i := 0; ok && i < len(pairs); i += 2 {
		ok = got[pairs[i]] == pairs[i+1]
	}
	if !ok {
		t.Fatalf("positions = %v, want %v", got, pairs)
	}
}

func TestImportSecuritiesUndone(t *testing.T) {
	b := ledgertest.New(t).At("2026-04-15T10:00:00Z")
	p, r := b.Load(b.Alice, selma(quarter...))
	account := *p.Accounts[0].Account
	b.Must(b.Imports.UndoImport(ctx, b.Alice, r.ID))
	if count(b, b.Alice, account) != 0 || len(held(b, account)) != 0 || b.Balance(b.Alice, account) != "0.00" {
		t.Fatalf("left: %v, %d operations", held(b, account), count(b, b.Alice, account))
	}

	// An import taken back no longer says which account the file is of: it is chosen again.
	again := func() (imports.Preview, imports.ImportResult) {
		p := b.Onto(b.Alice, b.PreviewFile(b.Alice, selma(quarter...)), account)
		return p, b.Commit(b.Alice, p)
	}

	// « Défaire » takes back the import too.
	p, _ = again()
	ledgertest.Want(t, ledgertest.Decisions(p), "new", "new", "new", "new", "new", "new")
	if u := b.TakeBack(b.Alice); u.Import == nil {
		t.Fatalf("undo = %+v", u)
	}
	if len(held(b, account)) != 0 {
		t.Fatalf("left: %v", held(b, account))
	}

	// A position that a later movement uses stays; a sale that rests on the import keeps it whole.
	_, r = again()
	portfolio, err := b.Securities.Portfolio(ctx, b.Alice, &account)
	b.Must(err)
	var a securities.Holding
	for _, x := range portfolio.Positions {
		if x.Name == fundA {
			a = x.Holding
		}
	}
	sale := b.Trade(b.Alice, ledgertest.Deal(a, "2026-04-02", "sell", "1", "110.00", ""))
	var refused *terms.ErrConflict
	if err := b.Imports.UndoImport(ctx, b.Alice, r.ID); !errors.As(err, &refused) || refused.Code != "undo_changed" {
		t.Fatalf("error = %v", err)
	}
	b.Must(b.Securities.DeleteTrade(ctx, b.Alice, sale.ID, sale.Version))
	b.Trade(b.Alice, ledgertest.Deal(a, "2026-04-02", "buy", "1", "110.00", ""))
	b.Must(b.Imports.UndoImport(ctx, b.Alice, r.ID))
	wantHeld(t, held(b, account), fundA, "1")
}
