package imports_test

import (
	"strings"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/imports"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
)

// The files of Revolut that speak of one another. Invented data only.

const revolutInvestHead = "Date,Ticker,Type,Quantity,Price per share,Total Amount,Currency,FX Rate\n"

func revolutInvest(row string) []byte { return []byte(revolutInvestHead + row + "\n") }

// loaded imports a file that asks nothing, and gives its only account.
func loaded(b ledgertest.Book, data []byte) (uuid.UUID, imports.ImportResult) {
	b.T.Helper()
	p, r := b.Load(b.Alice, data)
	return *p.Accounts[0].Account, r
}

func TestInvestFundedFromAnotherCurrency(t *testing.T) {
	// Half past one in the morning in Switzerland, the day before in the file of the broker.
	bank := revolut("Transfer,Current,2026-07-03 01:30:00,2026-07-03 01:30:01,Vers le compte d'investissement,-100.00,0.00,CHF,COMPLETED,900.00")
	broker := revolutInvest("2026-07-02T23:30:01.5Z,,CASH TOP-UP,,,$110,USD,1.10")
	for name, files := range map[string][2][]byte{"bank first": {bank, broker}, "broker first": {broker, bank}} {
		t.Run(name, func(t *testing.T) {
			b := ledgertest.New(t).At("2026-08-01T10:00:00Z")
			one, r := loaded(b, files[0])
			if r.Awaiting != 1 {
				t.Fatalf("first = %+v", r)
			}
			two, r := loaded(b, files[1])
			if r.Awaiting != 0 || r.Added != 1 {
				t.Fatalf("second = %+v", r)
			}
			x, y := b.OperationsOf(b.Alice, one)[0], b.OperationsOf(b.Alice, two)[0]
			if x.Transfer == nil || y.Transfer == nil || x.Transfer.ID != y.Transfer.ID || x.Transfer.State != "complete" {
				t.Fatalf("transfers = %+v, %+v", x.Transfer, y.Transfer)
			}
		})
	}
}

// The Robo-Advisor gets the change of a payment by card some seconds after the bank line, in another currency.
func TestRobotFundedByTheChange(t *testing.T) {
	bank := revolut("Transfer,Current,2026-07-03 12:30:00,2026-07-03 12:30:06,To Robo portfolio,-0.32,0.00,CHF,COMPLETED,900.00",
		"Card Payment,Current,2026-07-03 12:30:00,2026-07-04 08:00:00,A shop,-4.68,0.00,CHF,COMPLETED,895.32")
	robot := revolutInvest("2026-07-03T10:30:07.5Z,,CASH TOP-UP,,,EUR 0.34,EUR,0.94\n2026-07-04T10:00:00Z,,ROBO MANAGEMENT FEE,,,EUR -0.01,EUR,0.94")
	for name, files := range map[string][2][]byte{"bank first": {bank, robot}, "robot first": {robot, bank}} {
		b := ledgertest.New(t).At("2026-08-01T10:00:00Z")
		_, first := loaded(b, files[0])
		_, second := loaded(b, files[1])
		if first.Awaiting != 1 || second.Awaiting != 0 || first.Added != 2 || second.Added != 2 {
			t.Errorf("%s: %+v, %+v", name, first, second)
		}
	}
}

func TestFrenchPocketIsNoExpense(t *testing.T) {
	b := ledgertest.New(t).At("2026-02-01T10:00:00Z")
	const text = "Sur la Pocket CHF Voyage depuis CHF"
	_, r := b.Load(b.Alice, revolut(
		"Transfer,Current,2026-01-05 10:00:00,2026-01-05 10:00:00,"+text+",-1.00,0.00,CHF,COMPLETED,9.00",
		"Transfer,Current,2026-01-06 11:00:00,2026-01-06 11:00:00,"+text+",-1.00,0.00,CHF,COMPLETED,8.00",
		"Transfer,Savings,2026-01-05 10:00:00,2026-01-05 10:00:00,"+text+",1.00,0.00,CHF,COMPLETED,1.00",
		"Transfer,Savings,2026-01-06 11:00:00,2026-01-06 11:00:00,"+text+",1.00,0.00,CHF,COMPLETED,2.00"))
	if r.Added != 4 || r.Uncategorised != 0 || r.Awaiting != 0 {
		t.Fatalf("result = %+v", r)
	}
}

func coins(rows ...string) []byte {
	return []byte(ledgertest.CoinHead + strings.Join(rows, "\n") + "\n")
}

const (
	feeWithin = `BTC,Achat,"1","99,00 CHF","100,00 CHF","1,00 CHF","5 janv. 2026, 10:00:00"`
	feeOnTop  = `BTC,Achat,"1","100,00 CHF","100,00 CHF","1,00 CHF","6 janv. 2026, 10:00:00"`
	coinSale  = `BTC,Vente,"1","50,00 CHF","50,00 CHF","1,00 CHF","7 janv. 2026, 10:00:00"`
	coinGift  = `BTC,Récompense de staking,"0,5",,,,"8 janv. 2026, 10:00:00"`
)

func coinMoney() []byte {
	return ledgertest.CoinMoney([2]string{"2026-01-05 10:00:00", "-100.00"}, [2]string{"2026-01-06 10:00:01", "-101.00"},
		[2]string{"2026-01-07 10:00:00", "49.00"})
}

func awaiting(b ledgertest.Book, account uuid.UUID) (n int) {
	for _, o := range b.OperationsOf(b.Alice, account) {
		if o.Transfer != nil && o.Transfer.State == "awaiting" {
			n++
		}
	}
	return n
}

func TestCryptoPaidByTheBank(t *testing.T) {
	b := investor(t)
	pocket, r := loaded(b, coinMoney())
	if r.Awaiting != 3 {
		t.Fatalf("bank = %+v", r)
	}
	file := coins(feeWithin, feeOnTop, coinSale, coinGift)
	p, r := b.Load(b.Alice, file)
	ledgertest.Want(t, ledgertest.Decisions(p), "new:other_half", "new:other_half", "new:other_half", "new")
	account := *p.Accounts[0].Account
	if got := b.Balance(b.Alice, account); got != "0.00" || r.Awaiting != 0 || awaiting(b, pocket)+awaiting(b, account) != 0 {
		t.Fatalf("balance %s, result %+v", got, r)
	}
	// What the bank took is what the coins cost, fees within: 201 for two, one of them sold.
	list, err := b.Securities.Portfolio(ctx, b.Alice, &account)
	b.Must(err)
	if x := list.Positions[0]; x.Quantity != "1.5" || x.Cost == nil || x.Cost.String() != "100.50" {
		t.Fatalf("position = %+v", x)
	}
	ledgertest.Want(t, ledgertest.Decisions(b.PreviewFile(b.Alice, file)), "known", "known", "known", "known")
}

func TestCryptoWaitsForItsBankLine(t *testing.T) {
	b := investor(t)
	file := coins(feeWithin, coinGift)
	p, r := b.Load(b.Alice, file)
	ledgertest.Want(t, ledgertest.Decisions(p), "ignored:no_bank_line", "new")
	account := *p.Accounts[0].Account
	if r.Added != 1 || b.OperationCount(b.Alice, account) != 0 {
		t.Fatalf("result = %+v", r)
	}
	loaded(b, coinMoney())
	p = b.Onto(b.Alice, b.PreviewFile(b.Alice, file), account)
	ledgertest.Want(t, ledgertest.Decisions(p), "new:other_half", "known")
	b.Commit(b.Alice, p)
	wantHeld(t, held(b, account), "BTC", "1.5")
	if got := b.Balance(b.Alice, account); got != "0.00" {
		t.Fatalf("balance = %s", got)
	}
}

func TestCryptoAddedWithoutItsBankLine(t *testing.T) {
	b := investor(t)
	p := b.MakeAccounts(b.Alice, b.PreviewFile(b.Alice, coins(feeOnTop)))
	p = b.Choose(b.Alice, imports.RowChoice{Position: p.Rows[0].Position, Choice: imports.Choice{New: true}})
	account := *p.Accounts[0].Account
	if r := b.Commit(b.Alice, p); r.Added != 1 {
		t.Fatalf("result = %+v", r)
	}
	if got := b.Balance(b.Alice, account); got != "-101.00" || b.OperationCount(b.Alice, account) != 1 {
		t.Fatalf("balance = %s", got)
	}
}

func TestUndoCryptoFreesTheBankLine(t *testing.T) {
	b := investor(t)
	pocket, _ := loaded(b, coinMoney())
	account, r := loaded(b, coins(feeWithin))
	if n := awaiting(b, pocket); n != 2 {
		t.Fatalf("awaiting = %d", n)
	}
	b.Must(b.Imports.UndoImport(ctx, b.Alice, r.ID))
	if n := awaiting(b, pocket); n != 3 || b.OperationCount(b.Alice, account) != 0 || len(held(b, account)) != 0 {
		t.Fatalf("after the undo: %d awaiting", n)
	}
	p := b.Onto(b.Alice, b.PreviewFile(b.Alice, coins(feeWithin)), account)
	ledgertest.Want(t, ledgertest.Decisions(p), "new:other_half")
	b.Commit(b.Alice, p)
	if n := awaiting(b, pocket); n != 2 {
		t.Fatalf("again: %d awaiting", n)
	}
}

// A buy typed before the files is linked, and its money comes from the pocket all the same.
func TestCryptoTypedByHandIsPaidToo(t *testing.T) {
	b := investor(t)
	pocket, _ := loaded(b, ledgertest.CoinMoney([2]string{"2026-01-05 10:00:00", "-100.00"}))
	a, err := b.Accounts.CreateAccount(ctx, b.Alice, accounts.AccountInput{Name: "Coins", Type: "invest", Currency: "CHF",
		OpeningBalance: ledgertest.Amount("CHF", "0"), OpeningDate: "2026-01-01"})
	b.Must(err)
	h := b.Holding(b.Alice, a.ID, "BTC", "BTC", "CHF")
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-01-05", "buy", "1", "100.00", ""))
	p := b.Onto(b.Alice, b.PreviewFile(b.Alice, coins(`BTC,Achat,"1","100,00 CHF","100,00 CHF","0,00 CHF","5 janv. 2026, 10:00:00"`)), a.ID)
	ledgertest.Want(t, ledgertest.Decisions(p), "link:match")
	b.Commit(b.Alice, p)
	if got := b.Balance(b.Alice, a.ID); got != "0.00" || awaiting(b, pocket) != 0 {
		t.Fatalf("balance %s, %d awaiting", got, awaiting(b, pocket))
	}
}

// Either of two tied imports may be taken back and given again.
func TestAccountsGivenAgainAfterCrypto(t *testing.T) {
	b := investor(t)
	pocket, r := loaded(b, coinMoney())
	account, _ := loaded(b, coins(feeWithin, feeOnTop, coinSale))
	b.Must(b.Imports.UndoImport(ctx, b.Alice, r.ID))
	if n := awaiting(b, account); n != 3 {
		t.Fatalf("awaiting = %d", n)
	}
	b.Commit(b.Alice, b.Onto(b.Alice, b.PreviewFile(b.Alice, coinMoney()), pocket))
	if n := awaiting(b, pocket) + awaiting(b, account); n != 0 {
		t.Fatalf("awaiting = %d", n)
	}
}

// A sale of the amount of an earlier buy is not the money that came for it.
func TestSaleIsNotTheMoneyOfABuy(t *testing.T) {
	b := investor(t)
	loaded(b, ledgertest.CoinMoney([2]string{"2026-01-05 10:00:00", "-100.00"}, [2]string{"2026-01-06 10:00:00", "100.00"}))
	account, _ := loaded(b, coins(`BTC,Achat,"1","100,00 CHF","100,00 CHF","0,00 CHF","5 janv. 2026, 10:00:00"`))
	p := b.Onto(b.Alice, b.PreviewFile(b.Alice, coins(`BTC,Vente,"1","100,00 CHF","100,00 CHF","0,00 CHF","6 janv. 2026, 10:00:00"`)), account)
	ledgertest.Want(t, ledgertest.Decisions(p), "new:other_half")
}
