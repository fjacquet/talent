package imports_test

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

// Invented data only.

const (
	enHead = "Date,Description,Bookkeeping No.,Fund,Amount,Currency,Number of Shares\n"
	frHead = "Date,Description,Tenue des comptes n°,Nom du fonds,ISIN,Montant,Devise,Nombre d’actions\n"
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

func TestImportSecurities(t *testing.T) {
	b := ledgertest.New(t).At("2026-04-15T10:00:00Z")
	_, err := b.DB.Super.Exec(ctx, "DELETE FROM talent.category")
	b.Must(err)
	b.Must(b.Names.SeedCategories(ctx, b.Alice, "fr"))
	p := b.PreviewFile(b.Alice, selma(quarter...))
	if len(p.Accounts) != 1 || p.Accounts[0].Suggested.Type != "invest" || !p.Securities {
		t.Fatalf("accounts = %+v", p.Accounts)
	}
	p = b.MakeAccounts(b.Alice, p)
	ledgertest.Want(t, ledgertest.Decisions(p), "new", "new", "new", "new", "new", "new")
	// The positions to create are shown before anything is written.
	if len(p.Positions) != 2 || p.Positions[0].Name != fundA || p.Rows[1].Trade == nil || p.Rows[1].Trade.Kind != "buy" ||
		p.Rows[1].Trade.Quantity != "4" || p.Rows[1].Amount.String() != "-401.00" {
		t.Fatalf("positions = %+v, row = %+v", p.Positions, p.Rows[1])
	}
	account := *p.Accounts[0].Account
	r := b.Commit(b.Alice, p)
	if r.Added != 6 || r.Awaiting != 1 {
		t.Fatalf("result = %+v", r)
	}
	if got := b.Balance(b.Alice, account); got != "623.50" {
		t.Fatalf("balance = %s", got)
	}
	wantHeld(t, held(b, account), fundA, "4", fundB, "0")
	if n := b.RowCount("SELECT count(*) FROM talent.split WHERE account_id = $1 AND kind = 'category' AND category_id IS NULL", account); n != 0 {
		t.Fatalf("%d lines without category", n)
	}
	if n := b.RowCount("SELECT count(*) FROM talent.trade WHERE kind = 'buy' AND fee = 1 AND amount = 400"); n != 1 {
		t.Fatal("the duty is not the fee of its trade")
	}
	if n := b.RowCount("SELECT count(*) FROM talent.trade WHERE kind = 'dividend' AND amount = 10 AND fee = 3.5"); n != 1 {
		t.Fatal("the tax is not that of its dividend")
	}

	// The same file, then an overlapping one: nothing twice.
	again := b.PreviewFile(b.Alice, selma(quarter...))
	ledgertest.Want(t, ledgertest.Decisions(again), "known", "known", "known", "known", "known", "known")
	b.Commit(b.Alice, again)
	more := append(quarter[3:len(quarter):len(quarter)], "2026-04-01,trade,9,"+fundA+",-50,CHF,0.5")
	p, _ = b.Load(b.Alice, selma(more...))
	ledgertest.Want(t, ledgertest.Decisions(p), "known", "known", "known", "known", "new")
	// Then the same movements in French: known, and the position takes its name.
	french := []byte(frHead + "2026-01-06,trade,900,Fonds Inventé," + fundA + ",-400,CHF,4\n" +
		"2026-01-06,stamp_duty,901,Fonds Inventé," + fundA + ",-1,CHF,4\n")
	p, _ = b.Load(b.Alice, french)
	ledgertest.Want(t, ledgertest.Decisions(p), "known")
	wantHeld(t, held(b, account), "Fonds Inventé", "4.5", fundB, "0")
}

// A file that starts midway sells what is not held: said, and never a negative position.
func TestImportSaleOfMoreThanHeld(t *testing.T) {
	b := ledgertest.New(t).At("2026-04-15T10:00:00Z")
	p, _ := b.Load(b.Alice, selma(
		"2026-01-05,trade,1,"+fundA+",30,CHF,3",
		"2026-01-06,trade,2,"+fundA+",-10,CHF,1",
		"2026-01-07,trade,3,"+fundA+",20,CHF,2",
		"2026-01-07,trade,4,"+fundA+",-10,CHF,1",
		"2026-01-08,trade,5,"+fundA+",10,CHF,1"))
	ledgertest.Want(t, ledgertest.Decisions(p), "rejected:oversold", "new", "new", "new", "rejected:oversold")
	wantHeld(t, held(b, *p.Accounts[0].Account), fundA, "0")
}

// What was entered by hand is not entered again: joined when certain, asked when in doubt.
func TestImportOfWhatWasEnteredByHand(t *testing.T) {
	b, h := ledgertest.InvestBook(t)
	b.Must(b.Names.SeedCategories(ctx, b.Alice, "fr"))
	isin := fundA
	_, err := b.Securities.UpdateHolding(ctx, b.Alice, h.ID, securities.HoldingPatch{ISIN: &isin})
	b.Must(err)
	sure := b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-02", "buy", "2", "20.00", "1.00"))
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-10", "buy", "1", "10.00", ""))
	p := b.PreviewFile(b.Alice, selma(
		"2026-02-02,trade,1,"+fundA+",-20,CHF,2",
		"2026-02-02,stamp_duty,2,"+fundA+",-1,CHF,2",
		"2026-02-11,trade,3,"+fundA+",-10,CHF,1",
		"2026-02-20,trade,4,"+fundA+",-30,CHF,3"))
	if p.Accounts[0].Account == nil {
		p, err = b.Imports.ChooseImport(ctx, b.Alice, imports.ImportChoices{Accounts: []imports.AccountChoice{
			{Key: p.Accounts[0].Key, Currency: "CHF", Account: &b.Joint}}})
		b.Must(err)
	}
	ledgertest.Want(t, ledgertest.Decisions(p), "link:match", "check:in_books", "new")
	// The position is found by its ISIN and keeps the name typed.
	if len(p.Positions) != 0 || p.Rows[0].Trade.Name != "Sample Fund" {
		t.Fatalf("positions = %+v, row = %+v", p.Positions, p.Rows[0].Trade)
	}
	p = b.Choose(b.Alice, imports.RowChoice{Position: p.Rows[1].Position, Choice: imports.Choice{Link: p.Rows[1].Targets[0].Operation}})
	b.Commit(b.Alice, p)
	wantHeld(t, held(b, b.Joint), "Sample Fund", "6")
	if b.TradeOf(sure.ID).Version != 1 {
		t.Fatal("the movement entered by hand changed")
	}
	// Taking the import back leaves what was entered by hand.
	list, err := b.Imports.Imports(ctx, b.Alice)
	b.Must(err)
	b.Must(b.Imports.UndoImport(ctx, b.Alice, list[0].ID))
	wantHeld(t, held(b, b.Joint), "Sample Fund", "3")
}

func TestImportNeedsAnAccountOfSecurities(t *testing.T) {
	b := ledgertest.New(t)
	p := b.PreviewFile(b.Alice, selma(quarter[1]))
	_, err := b.Imports.ChooseImport(ctx, b.Alice, imports.ImportChoices{Accounts: []imports.AccountChoice{
		{Key: p.Accounts[0].Key, Currency: "CHF", Account: &b.Joint}}})
	var rule *terms.ErrRule
	if !errors.As(err, &rule) || rule.Code != "not_invest" {
		t.Fatalf("error = %v", err)
	}
	_, err = b.Imports.ChooseImport(ctx, b.Alice, imports.ImportChoices{Accounts: []imports.AccountChoice{
		{Key: p.Accounts[0].Key, Currency: "CHF", Create: &imports.NewAccount{Name: "X", Type: "current"}}}})
	if !errors.As(err, &rule) || rule.Code != "not_invest" {
		t.Fatalf("error = %v", err)
	}
}

func TestImportCrypto(t *testing.T) {
	b := ledgertest.New(t).At("2026-04-15T10:00:00Z")
	file := []byte(ledgertest.CoinHead +
		`BTC,Achat,"0,002","50 000,00 CHF","100,00 CHF","1,00 CHF","5 janv. 2026, 10:00:00"` + "\n" +
		`BTC,Récompense de staking,"0,000000000000000001",,,,"6 janv. 2026, 10:00:00"` + "\n")
	b.Load(b.Alice, ledgertest.CoinMoney([2]string{"2026-01-05 10:00:00", "-101.00"}))
	p, r := b.Load(b.Alice, file)
	account := *p.Accounts[0].Account
	ledgertest.Want(t, ledgertest.Decisions(p), "new:other_half", "new")
	// The buy, and the money that came for it.
	if r.Added != 2 || b.OperationCount(b.Alice, account) != 2 {
		t.Fatalf("result = %+v", r)
	}
	wantHeld(t, held(b, account), "BTC", "0.002000000000000001")
	ledgertest.Want(t, ledgertest.Decisions(b.PreviewFile(b.Alice, file)), "known", "known")
	b.Must(b.Imports.UndoImport(ctx, b.Alice, r.ID))
	if len(held(b, account)) != 0 {
		t.Fatalf("left: %v", held(b, account))
	}
}

// A duty that the books hold on one trade, and that a later file joins to another, is not written twice;
// nor is anything by the same file again.
func TestImportDutyJoinedToAnotherTrade(t *testing.T) {
	b := ledgertest.New(t).At("2026-04-15T10:00:00Z")
	var (
		first  = "2026-01-06,trade,1," + fundA + ",-1000,CHF,10"
		second = "2026-01-06,trade,2," + fundA + ",-2000,CHF,20"
		duty   = "2026-01-06,stamp_duty,3," + fundA + ",-3.00,CHF,"
	)
	p, _ := b.Load(b.Alice, selma(first, duty))
	account := *p.Accounts[0].Account
	p = b.Onto(b.Alice, b.PreviewFile(b.Alice, selma(second)), account)
	b.Commit(b.Alice, p)
	for range 2 {
		p = b.Onto(b.Alice, b.PreviewFile(b.Alice, selma(first, second, duty+"20")), account)
		ledgertest.Want(t, ledgertest.Decisions(p), "known", "rejected:other_amount")
		b.Commit(b.Alice, p)
		if got := b.Balance(b.Alice, account); got != "-3003.00" {
			t.Fatalf("balance = %s", got)
		}
		wantHeld(t, held(b, account), fundA, "30")
	}
}

// A day cut in two gives the same books as the whole day, and the whole day again writes nothing.
func TestImportDayCutInTwo(t *testing.T) {
	b := ledgertest.New(t).At("2026-04-15T10:00:00Z")
	day := []string{
		"2026-01-06,stamp_duty,1," + fundA + ",-1.50,CHF,10",
		"2026-01-06,trade,2," + fundA + ",-1000,CHF,10",
		"2026-01-06,trade,3," + fundA + ",-2000,CHF,20",
		"2026-01-06,stamp_duty,4," + fundA + ",-3.00,CHF,20",
	}
	p, _ := b.Load(b.Alice, selma(day[:2]...))
	account := *p.Accounts[0].Account
	for _, rows := range [][]string{day[2:], day, day} {
		p = b.Onto(b.Alice, b.PreviewFile(b.Alice, selma(rows...)), account)
		b.Commit(b.Alice, p)
		if got := b.Balance(b.Alice, account); got != "-3004.50" {
			t.Fatalf("balance = %s", got)
		}
	}
	ledgertest.Want(t, ledgertest.Decisions(p), "known", "known")
	wantHeld(t, held(b, account), fundA, "30")
}

// A file of rewards alone says no currency: refused line by line, and no account for it.
func TestImportCryptoRewardsOnly(t *testing.T) {
	b := ledgertest.New(t).At("2026-04-15T10:00:00Z")
	p := b.PreviewFile(b.Alice, []byte(ledgertest.CoinHead+
		`BTC,Récompense de staking,"0,5",,,,"6 janv. 2026, 10:00:00"`+"\n"+
		`ETH,Récompense de staking,"2",,,,"7 janv. 2026, 10:00:00"`+"\n"))
	ledgertest.Want(t, ledgertest.Decisions(p), "rejected:currency", "rejected:currency")
	if len(p.Accounts) != 0 || len(p.Positions) != 0 {
		t.Fatalf("accounts = %+v, positions = %+v", p.Accounts, p.Positions)
	}
}

// Coins put at stake and taken back are refused, and the trades around them go as without them.
func TestImportCryptoStaking(t *testing.T) {
	b := ledgertest.New(t).At("2026-04-15T10:00:00Z")
	file := []byte(ledgertest.CoinHead +
		`BTC,Achat,"2","10,00 CHF","20,00 CHF","0,00 CHF","5 janv. 2026, 10:00:00"` + "\n" +
		`BTC,Mise en staking,"2","10,00 CHF","20,00 CHF","0,00 CHF","6 janv. 2026, 10:00:00"` + "\n" +
		`BTC,Retrait du staking,"1","10,00 CHF","10,00 CHF","0,00 CHF","7 janv. 2026, 10:00:00"` + "\n" +
		`BTC,Vente,"1","10,00 CHF","10,00 CHF","0,00 CHF","8 janv. 2026, 10:00:00"` + "\n")
	b.Load(b.Alice, ledgertest.CoinMoney([2]string{"2026-01-05 10:00:00", "-20.00"}, [2]string{"2026-01-08 10:00:00", "10.00"}))
	p, r := b.Load(b.Alice, file)
	account := *p.Accounts[0].Account
	ledgertest.Want(t, ledgertest.Decisions(p), "new:other_half", "rejected:kind", "rejected:kind", "new:other_half")
	if r.Added != 2 || len(p.Positions) != 1 {
		t.Fatalf("result = %+v, positions = %+v", r, p.Positions)
	}
	wantHeld(t, held(b, account), "BTC", "1")
}

func TestImportSecuritiesUndone(t *testing.T) {
	b := ledgertest.New(t).At("2026-04-15T10:00:00Z")
	p, r := b.Load(b.Alice, selma(quarter...))
	account := *p.Accounts[0].Account
	b.Must(b.Imports.UndoImport(ctx, b.Alice, r.ID))
	if b.OperationCount(b.Alice, account) != 0 || len(held(b, account)) != 0 || b.Balance(b.Alice, account) != "0.00" {
		t.Fatalf("left: %v, %d operations", held(b, account), b.OperationCount(b.Alice, account))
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
