package imports_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/imports"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/securities"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// Invented data only.

func sums(list []money.Money) (out string) {
	for _, m := range list {
		out += m.String() + " " + m.Currency + ";"
	}
	return out
}

func investor(t *testing.T) ledgertest.Book { return ledgertest.New(t).At("2026-04-15T10:00:00Z") }

const (
	aBuy      = "2026-01-06,trade,1," + fundA + ",-400,CHF,4"
	itsDuty   = "2026-01-06,stamp_duty,2," + fundA + ",-1,CHF,4"
	aDividend = "2026-01-06,dividend,3," + fundA + ",10,CHF,"
	itsTax    = "2026-01-06,withholding_tax,4," + fundA + ",-3.50,CHF,"
)

// A file cut in the middle of a day: the next one says of the same movement what the books lack, and
// no charge is counted twice.
func TestImportOfADayCutInTwo(t *testing.T) {
	t.Run("the charges come later", func(t *testing.T) {
		b := investor(t)
		p, _ := b.Load(b.Alice, selma(aBuy, aDividend))
		account := *p.Accounts[0].Account
		p, r := b.Load(b.Alice, selma(aBuy, itsDuty, aDividend, itsTax))
		ledgertest.Want(t, ledgertest.Decisions(p), "new", "new")
		if len(p.Missing) != 0 || r.Added != 2 || p.Rows[0].Label != "duty" || p.Rows[1].Label != "withholding" {
			t.Fatalf("result = %+v, rows = %+v", r, p.Rows)
		}
		if got := b.Balance(b.Alice, account); got != "-394.50" {
			t.Fatalf("balance = %s", got)
		}
		// Written once: every later file finds it.
		p = b.PreviewFile(b.Alice, selma(aBuy, itsDuty, aDividend, itsTax))
		ledgertest.Want(t, ledgertest.Decisions(p), "known", "known")
		if len(p.Missing) != 0 {
			t.Fatalf("missing = %s", sums(p.Missing))
		}
	})
	t.Run("the charges are in the books", func(t *testing.T) {
		b := investor(t)
		p, _ := b.Load(b.Alice, selma(aBuy, itsDuty))
		account := *p.Accounts[0].Account
		// The whole day has two identical buys and two duties: none is attached.
		other := strings.Replace(aBuy, ",1,", ",5,", 1)
		p, _ = b.Load(b.Alice, selma(aBuy, itsDuty, other, strings.Replace(itsDuty, ",2,", ",6,", 1)))
		ledgertest.Want(t, ledgertest.Decisions(p), "known", "known", "new", "new")
		if got := b.Balance(b.Alice, account); got != "-802.00" || len(p.Missing) != 0 {
			t.Fatalf("balance = %s, missing %s", got, sums(p.Missing))
		}
		// The file that ends before the duty says nothing new.
		ledgertest.Want(t, ledgertest.Decisions(b.PreviewFile(b.Alice, selma(aBuy))), "known")
	})
	t.Run("two duties come later", func(t *testing.T) {
		b := investor(t)
		p, _ := b.Load(b.Alice, selma(aBuy))
		account := *p.Accounts[0].Account
		whole := selma(aBuy, itsDuty, strings.Replace(itsDuty, ",-1,", ",-0.50,", 1))
		b.Load(b.Alice, whole)
		if got := b.Balance(b.Alice, account); got != "-401.50" {
			t.Fatalf("balance = %s", got)
		}
		p = b.PreviewFile(b.Alice, whole)
		ledgertest.Want(t, ledgertest.Decisions(p), "known")
	})
	t.Run("the books hold more than the file says", func(t *testing.T) {
		b := investor(t)
		b.Load(b.Alice, selma(aBuy, itsDuty))
		p := b.PreviewFile(b.Alice, selma(aBuy))
		// The file ends before the duty: nothing is missing from the books.
		ledgertest.Want(t, ledgertest.Decisions(p), "known")
		if got := sums(p.Missing); got != "" {
			t.Fatalf("missing = %s", got)
		}
	})
	t.Run("a duty that was alone is not taken again", func(t *testing.T) {
		b := investor(t)
		p, _ := b.Load(b.Alice, selma(itsDuty))
		account := *p.Accounts[0].Account
		p, _ = b.Load(b.Alice, selma(aBuy, itsDuty))
		ledgertest.Want(t, ledgertest.Decisions(p), "new")
		if got := b.Balance(b.Alice, account); got != "-401.00" {
			t.Fatalf("balance = %s", got)
		}
	})
}

// As many movements as two a month for twenty years. TestOversoldLongHolding of invest checks that a longer one ends in time.
func TestImportOneSaleTooManyInALongHolding(t *testing.T) {
	b := investor(t)
	rows := []string{"2020-01-01,trade,0," + fundA + ",-1,CHF,1"}
	for i := range 498 {
		day := time.Date(2020, 1, 2, 0, 0, 0, 0, time.UTC).AddDate(0, 0, i/3).Format(time.DateOnly)
		amount, sign := i+2, "-"
		if i%2 == 1 {
			sign = ""
		}
		rows = append(rows, fmt.Sprintf("%s,trade,%d,%s,%s%d,CHF,1", day, i+1, fundA, sign, amount))
	}
	rows = append(rows, "2025-01-01,trade,9999,"+fundA+",7,CHF,2")
	p := b.MakeAccounts(b.Alice, b.PreviewFile(b.Alice, selma(rows...)))
	if p.Counts["rejected"] != 1 || p.Counts["new"] != 499 {
		t.Fatalf("counts = %v", p.Counts)
	}
}

// A file that starts before the account does: the start may move back, on demand, and goes back with
// the import.
func TestImportOfOlderFiles(t *testing.T) {
	b := investor(t)
	later := selma("2026-03-02,trade,9,"+fundA+",120,CHF,1", "2026-03-03,selma_fee,10,,-2,CHF,")
	older := selma("2026-01-05,cash_transfer,1,,500,CHF,", "2026-01-06,trade,2,"+fundA+",-400,CHF,4")
	p, _ := b.Load(b.Alice, later)
	account := *p.Accounts[0].Account
	ledgertest.Want(t, ledgertest.Decisions(p), "rejected:oversold", "new")
	if got := sums(p.Missing); got != "120.00 CHF;" {
		t.Fatalf("missing = %s", got)
	}

	p = b.PreviewFile(b.Alice, older)
	ledgertest.Want(t, ledgertest.Decisions(p), "rejected:before_opening", "rejected:before_opening")
	e := p.Accounts[0].Earlier
	if e == nil || e.Date != "2026-01-05" || e.OpeningDate != "2026-03-02" || e.Balance.String() != "0.00" || e.Taken ||
		sums(p.Missing) != "100.00 CHF;" {
		t.Fatalf("earlier = %+v, missing %s", e, sums(p.Missing))
	}
	p, err := b.Imports.ChooseImport(ctx, b.Alice, imports.ImportChoices{Openings: []imports.OpeningChoice{
		{Key: p.Accounts[0].Key, Currency: "CHF", Balance: &e.Balance}}})
	b.Must(err)
	ledgertest.Want(t, ledgertest.Decisions(p), "new", "new")
	r := b.Commit(b.Alice, p)
	if a := ledgertest.Find(t, b.AccountList(b.Alice), account); a.OpeningDate != "2026-01-05" || a.Balance.String() != "98.00" {
		t.Fatalf("account = %+v", a)
	}
	// The sale refused before is taken now.
	ledgertest.Want(t, ledgertest.Decisions(b.PreviewFile(b.Alice, later)), "new", "known")
	b.Must(b.Imports.UndoImport(ctx, b.Alice, r.ID))
	if a := ledgertest.Find(t, b.AccountList(b.Alice), account); a.OpeningDate != "2026-03-02" {
		t.Fatalf("after the undo = %+v", a)
	}
}

// An opening amount that was stated stays true: the balance from that day on does not move.
func TestImportOfOlderFilesKeepsTheStatedBalance(t *testing.T) {
	b := investor(t)
	in, err := b.Accounts.CreateAccount(ctx, b.Alice, accounts.AccountInput{Name: "Titres", Type: "invest", Currency: "CHF",
		OpeningBalance: ledgertest.Amount("CHF", "500"), OpeningDate: "2026-03-01"})
	b.Must(err)
	p := b.PreviewFile(b.Alice, selma("2026-01-05,cash_transfer,1,,300,CHF,", "2026-01-06,trade,2,"+fundA+",-100,CHF,1"))
	p, err = b.Imports.ChooseImport(ctx, b.Alice, imports.ImportChoices{Accounts: []imports.AccountChoice{
		{Key: p.Accounts[0].Key, Currency: "CHF", Account: &in.ID}}})
	b.Must(err)
	e := p.Accounts[0].Earlier
	if e == nil || e.Balance.String() != "300.00" {
		t.Fatalf("earlier = %+v", e)
	}
}

// Rewards of other days that an import wrote are no doubt; one entered by hand a day off is.
func TestImportOfRegularRewards(t *testing.T) {
	b := investor(t)
	reward := func(day int) string {
		return fmt.Sprintf(`BTC,Récompense de staking,"0,001",,,,"%d janv. 2026, 08:00:00"`, day)
	}
	buy := `BTC,Achat,"1","5,00 CHF","5,00 CHF","0,00 CHF","5 janv. 2026, 10:00:00"`
	file := func(rows ...string) []byte { return []byte(ledgertest.CoinHead + strings.Join(rows, "\n") + "\n") }
	b.Load(b.Alice, ledgertest.CoinMoney([2]string{"2026-01-05 10:00:00", "-5.00"}))
	p, _ := b.Load(b.Alice, file(buy, reward(6), reward(7), reward(8)))
	account := *p.Accounts[0].Account
	p = b.PreviewFile(b.Alice, file(buy, reward(9), reward(10), reward(11), reward(12)))
	ledgertest.Want(t, ledgertest.Decisions(p), "known", "new", "new", "new", "new")
	list, err := b.Securities.Portfolio(ctx, b.Alice, &account)
	b.Must(err)
	b.Trade(b.Alice, ledgertest.Deal(list.Positions[0].Holding, "2026-01-13", "reward", "0.001", "", ""))
	p = b.PreviewFile(b.Alice, file(buy, reward(12)))
	ledgertest.Want(t, ledgertest.Decisions(p), "known", "check:in_books")
}

func TestImportKeepsATypedNameAndItsRights(t *testing.T) {
	b := investor(t)
	p, _ := b.Load(b.Alice, selma(aBuy))
	account := *p.Accounts[0].Account
	list, err := b.Securities.Portfolio(ctx, b.Alice, &account)
	b.Must(err)
	name := "Mon fonds"
	_, err = b.Securities.UpdateHolding(ctx, b.Alice, list.Positions[0].ID, securities.HoldingPatch{Name: &name})
	b.Must(err)
	b.Load(b.Alice, []byte(frHead+"2026-01-06,trade,1,Fonds Inventé,"+fundA+",-400,CHF,4\n"))
	wantHeld(t, held(b, account), "Mon fonds", "4")

	// The right to edit is lost between the preview and the commit: nothing is written.
	b.Must(b.Accounts.SetAccess(ctx, b.Alice, account, b.Bruno.User, terms.LevelEdit))
	p = b.PreviewFile(b.Bruno, selma("2026-01-07,trade,5,"+fundA+",-1,CHF,1"))
	p, err = b.Imports.ChooseImport(ctx, b.Bruno, imports.ImportChoices{Accounts: []imports.AccountChoice{
		{Key: p.Accounts[0].Key, Currency: "CHF", Account: &account}}})
	b.Must(err)
	b.Must(b.Accounts.SetAccess(ctx, b.Alice, account, b.Bruno.User, terms.LevelRead))
	if _, err := b.Imports.CommitImport(ctx, b.Bruno, p.Digest, false); err == nil {
		t.Fatal("written without the right")
	}
	wantHeld(t, held(b, account), "Mon fonds", "4")
}

// Each kind of money of a file has a name of its own, not the words of the file.
func TestImportLabelsTheKindsOfTheFile(t *testing.T) {
	b := investor(t)
	p := b.MakeAccounts(b.Alice, b.PreviewFile(b.Alice, selma(quarter...)))
	var got []string
	for _, r := range p.Rows {
		got = append(got, r.Label)
	}
	if !slices.Equal(got, []string{"transfer", "", "", "", "fee", ""}) {
		t.Fatalf("labels = %q", got)
	}
}

// Rows that their fee alone tells apart are each the line of their own amount, in whatever order.
func TestImportPairsBuysByTheirAmount(t *testing.T) {
	b := investor(t)
	buy := func(fee string) string {
		return `BTC,Achat,"1","100,00 CHF","100,00 CHF","` + fee + ` CHF","5 janv. 2026, 10:00:00"`
	}
	file := func(rows ...string) []byte { return []byte(ledgertest.CoinHead + strings.Join(rows, "\n") + "\n") }
	b.Load(b.Alice, ledgertest.CoinMoney([2]string{"2026-01-05 10:00:00", "-100.10"}, [2]string{"2026-01-05 10:00:00", "-100.20"}))
	b.Load(b.Alice, file(buy("0,10"), buy("0,20")))
	ledgertest.Want(t, ledgertest.Decisions(b.PreviewFile(b.Alice, file(buy("0,20"), buy("0,10")))), "known", "known")
}

// The answer about the start is that of one account: another one is asked for itself.
func TestImportOlderFileAnswersForOneAccount(t *testing.T) {
	b := investor(t)
	open := func(name, balance string) uuid.UUID {
		a, err := b.Accounts.CreateAccount(ctx, b.Alice, accounts.AccountInput{Name: name, Type: "invest", Currency: "CHF",
			OpeningBalance: ledgertest.Amount("CHF", balance), OpeningDate: "2026-03-01"})
		b.Must(err)
		return a.ID
	}
	first, second := open("A", "500"), open("B", "50")
	choose := func(in imports.ImportChoices) imports.Preview {
		p, err := b.Imports.ChooseImport(ctx, b.Alice, in)
		b.Must(err)
		return p
	}
	p := b.PreviewFile(b.Alice, selma("2026-01-05,cash_transfer,1,,300,CHF,"))
	on := func(id uuid.UUID) imports.ImportChoices {
		return imports.ImportChoices{Accounts: []imports.AccountChoice{{Key: p.Accounts[0].Key, Currency: "CHF", Account: &id}}}
	}
	p = choose(on(first))
	e := p.Accounts[0].Earlier
	p = choose(imports.ImportChoices{Openings: []imports.OpeningChoice{{Key: p.Accounts[0].Key, Currency: "CHF", Balance: &e.Balance}}})
	if !p.Accounts[0].Earlier.Taken {
		t.Fatal("not taken")
	}
	p = choose(on(second))
	if e := p.Accounts[0].Earlier; e.Taken || e.Balance.String() != "-250.00" {
		t.Fatalf("earlier of the other account = %+v", e)
	}
}

// Only a holder moves a start, and none does once a statement was checked with the bank.
func TestImportOlderFileMayNotMoveTheStart(t *testing.T) {
	b := investor(t)
	a, err := b.Accounts.CreateAccount(ctx, b.Alice, accounts.AccountInput{Name: "A", Type: "invest", Currency: "CHF",
		OpeningBalance: ledgertest.Amount("CHF", "0"), OpeningDate: "2026-03-01"})
	b.Must(err)
	older := selma("2026-01-05,cash_transfer,1,,300,CHF,")
	offered := func(who store.Who) *imports.EarlierStart {
		p := b.PreviewFile(who, older)
		p, err := b.Imports.ChooseImport(ctx, who, imports.ImportChoices{Accounts: []imports.AccountChoice{
			{Key: p.Accounts[0].Key, Currency: "CHF", Account: &a.ID}}})
		b.Must(err)
		return p.Accounts[0].Earlier
	}
	b.Must(b.Accounts.SetAccess(ctx, b.Alice, a.ID, b.Bruno.User, terms.LevelEdit))
	if e := offered(b.Bruno); e != nil {
		t.Fatalf("offered to who is no holder: %+v", e)
	}
	if offered(b.Alice) == nil {
		t.Fatal("not offered to the holder")
	}
	v := b.OpenedBefore(a.ID, entries.StatementInput{To: "2026-03-31", Closing: ledgertest.Amount("CHF", "0")})
	_, err = b.Entries.CloseStatement(ctx, b.Alice, v.ID)
	b.Must(err)
	if e := offered(b.Alice); e != nil {
		t.Fatalf("offered after a statement: %+v", e)
	}
}

// Rows before the start are in the stated balance already: their money is not missing.
func TestImportOlderRowsOfAStatedBalanceAreNotMissing(t *testing.T) {
	b := investor(t)
	a, err := b.Accounts.CreateAccount(ctx, b.Alice, accounts.AccountInput{Name: "A", Type: "invest", Currency: "CHF",
		OpeningBalance: ledgertest.Amount("CHF", "500"), OpeningDate: "2026-03-01"})
	b.Must(err)
	p := b.PreviewFile(b.Alice, selma("2026-01-05,cash_transfer,1,,300,CHF,"))
	p, err = b.Imports.ChooseImport(ctx, b.Alice, imports.ImportChoices{Accounts: []imports.AccountChoice{
		{Key: p.Accounts[0].Key, Currency: "CHF", Account: &a.ID}}})
	b.Must(err)
	ledgertest.Want(t, ledgertest.Decisions(p), "rejected:before_opening")
	if len(p.Missing) != 0 {
		t.Fatalf("missing = %s", sums(p.Missing))
	}
}

// Taking back an import that moved the start would leave a movement before it: refused.
func TestImportOlderFileUndoKeepsMovementsAfterTheStart(t *testing.T) {
	b := investor(t)
	p, _ := b.Load(b.Alice, selma("2026-03-02,cash_transfer,9,,10,CHF,"))
	account := *p.Accounts[0].Account
	p = b.PreviewFile(b.Alice, selma("2026-01-05,trade,2,"+fundA+",-4,CHF,4"))
	p, err := b.Imports.ChooseImport(ctx, b.Alice, imports.ImportChoices{Openings: []imports.OpeningChoice{
		{Key: p.Accounts[0].Key, Currency: "CHF", Balance: &p.Accounts[0].Earlier.Balance}}})
	b.Must(err)
	r := b.Commit(b.Alice, p)
	list, err := b.Securities.Portfolio(ctx, b.Alice, &account)
	b.Must(err)
	in := b.Trade(b.Alice, ledgertest.Deal(list.Positions[0].Holding, "2026-02-01", "in", "1", "5.00", ""))
	var refused *terms.ErrConflict
	if err := b.Imports.UndoImport(ctx, b.Alice, r.ID); !errors.As(err, &refused) || refused.Code != "undo_changed" {
		t.Fatalf("error = %v", err)
	}
	b.Must(b.Securities.DeleteTrade(ctx, b.Alice, in.ID, in.Version))
	b.Must(b.Imports.UndoImport(ctx, b.Alice, r.ID))
}

// movedBack imports a file that only moves the start of an account back, its one row left out.
func movedBack(t *testing.T) (ledgertest.Book, uuid.UUID, imports.ImportResult) {
	t.Helper()
	b := investor(t)
	in, err := b.Accounts.CreateAccount(ctx, b.Alice, accounts.AccountInput{Name: "Titres", Type: "invest", Currency: "CHF",
		OpeningBalance: ledgertest.Amount("CHF", "0"), OpeningDate: "2026-03-01"})
	b.Must(err)
	p := b.PreviewFile(b.Alice, selma("2026-01-05,cash_transfer,1,,300,CHF,"))
	p, err = b.Imports.ChooseImport(ctx, b.Alice, imports.ImportChoices{Accounts: []imports.AccountChoice{
		{Key: p.Accounts[0].Key, Currency: "CHF", Account: &in.ID}}})
	b.Must(err)
	p, err = b.Imports.ChooseImport(ctx, b.Alice, imports.ImportChoices{
		Rows:     []imports.RowChoice{{Position: p.Rows[0].Position, Choice: imports.Choice{Ignore: true}}},
		Openings: []imports.OpeningChoice{{Key: p.Accounts[0].Key, Currency: "CHF", Balance: in.OpeningBalance}}})
	b.Must(err)
	r := b.Commit(b.Alice, p)
	if a := ledgertest.Find(t, b.AccountList(b.Alice), in.ID); r.Added != 0 || a.OpeningDate != "2026-01-05" {
		t.Fatalf("result = %+v, account = %+v", r, a)
	}
	return b, in.ID, r
}

// undoRefused checks that the preview says why, that the undo refuses, and that it works once clear has
// run: the account is back to its start.
func undoRefused(t *testing.T, b ledgertest.Book, account uuid.UUID, r imports.ImportResult, start, reason, code string, clear func()) {
	t.Helper()
	b.Must(b.DB.App.Read(ctx, b.Alice, func(tx pgx.Tx) error {
		var seq int64
		if err := tx.QueryRow(ctx, "SELECT seq FROM import WHERE id = $1", r.ID).Scan(&seq); err != nil {
			return err
		}
		p, _, err := b.Imports.CheckImportTx(ctx, tx, seq, r.ID)
		if p.Possible || p.Reason != reason {
			t.Errorf("preview = %+v", p)
		}
		return err
	}))
	ledgertest.Code(t, b.Imports.UndoImport(ctx, b.Alice, r.ID), code)
	clear()
	b.Must(b.Imports.UndoImport(ctx, b.Alice, r.ID))
	if a := ledgertest.Find(t, b.AccountList(b.Alice), account); a.OpeningDate != start {
		t.Fatalf("after the undo = %+v", a)
	}
}

// The start that an import moved cannot come back while its account is closed.
func TestImportUndoneOnAClosedAccount(t *testing.T) {
	b, account, r := movedBack(t)
	b.Must(b.Accounts.CloseAccount(ctx, b.Alice, account))
	undoRefused(t, b, account, r, "2026-03-01", "account_closed", "undo_account_closed", func() {
		b.Must(b.Accounts.ReopenAccount(ctx, b.Alice, account))
	})
}

// Nor past an operation entered since between the two starts.
func TestImportUndoneWithAnOperationBeforeTheFormerStart(t *testing.T) {
	b, account, r := movedBack(t)
	op := b.Enter(account, "-10", "", "2026-02-01")
	undoRefused(t, b, account, r, "2026-03-01", "account_changed", "undo_changed", func() {
		b.Remove(b.Alice, op.ID, op.Version)
	})
}

// Nor past the start of a statement validated since, even one that holds nothing of the import.
func TestImportUndoneAfterAStatementBeforeTheFormerStart(t *testing.T) {
	b := ledgertest.New(t)
	_, first := b.Load(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 10, 31, ledgertest.January))
	account := first.Accounts[0].Account
	_, r := b.Load(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 1, 31, ledgertest.January))
	if a := ledgertest.Find(t, b.AccountList(b.Alice), account); r.Added != 2 || a.OpeningDate != "2026-01-01" {
		t.Fatalf("result = %+v, account = %+v", r, a)
	}
	v := b.Open(account, entries.StatementInput{To: "2026-01-01", Closing: ledgertest.Amount("CHF", "1000.00")})
	v, err := b.Entries.CloseStatement(ctx, b.Alice, v.ID)
	b.Must(err)
	undoRefused(t, b, account, r, "2026-01-10", "account_changed", "undo_changed", func() {
		_, err := b.Entries.UnlockStatement(ctx, b.Alice, v.ID)
		b.Must(err)
	})
}
