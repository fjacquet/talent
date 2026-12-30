package ledger_test

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
)

// Invented data only.

func sums(list []money.Money) (out string) {
	for _, m := range list {
		out += m.String() + " " + m.Currency + ";"
	}
	return out
}

func investor(t *testing.T) book { return newBook(t).at("2026-04-15T10:00:00Z") }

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
		p, _ := b.load(b.Alice, selma(aBuy, aDividend))
		account := *p.Accounts[0].Account
		p, r := b.load(b.Alice, selma(aBuy, itsDuty, aDividend, itsTax))
		want(t, decisions(p), "new", "new")
		if len(p.Missing) != 0 || r.Added != 2 || p.Rows[0].Label != "duty" || p.Rows[1].Label != "withholding" {
			t.Fatalf("result = %+v, rows = %+v", r, p.Rows)
		}
		if got := b.balance(b.Alice, account); got != "-394.50" {
			t.Fatalf("balance = %s", got)
		}
		// Written once: every later file finds it.
		p = b.preview(b.Alice, selma(aBuy, itsDuty, aDividend, itsTax))
		want(t, decisions(p), "known", "known")
		if len(p.Missing) != 0 {
			t.Fatalf("missing = %s", sums(p.Missing))
		}
	})
	t.Run("the charges are in the books", func(t *testing.T) {
		b := investor(t)
		p, _ := b.load(b.Alice, selma(aBuy, itsDuty))
		account := *p.Accounts[0].Account
		// The whole day has two identical buys and two duties: none is attached.
		other := strings.Replace(aBuy, ",1,", ",5,", 1)
		p, _ = b.load(b.Alice, selma(aBuy, itsDuty, other, strings.Replace(itsDuty, ",2,", ",6,", 1)))
		want(t, decisions(p), "known", "known", "new", "new")
		if got := b.balance(b.Alice, account); got != "-802.00" || len(p.Missing) != 0 {
			t.Fatalf("balance = %s, missing %s", got, sums(p.Missing))
		}
		// The file that ends before the duty says nothing new.
		want(t, decisions(b.preview(b.Alice, selma(aBuy))), "known")
	})
	t.Run("two duties come later", func(t *testing.T) {
		b := investor(t)
		p, _ := b.load(b.Alice, selma(aBuy))
		account := *p.Accounts[0].Account
		whole := selma(aBuy, itsDuty, strings.Replace(itsDuty, ",-1,", ",-0.50,", 1))
		b.load(b.Alice, whole)
		if got := b.balance(b.Alice, account); got != "-401.50" {
			t.Fatalf("balance = %s", got)
		}
		p = b.preview(b.Alice, whole)
		want(t, decisions(p), "known")
	})
	t.Run("the books hold more than the file says", func(t *testing.T) {
		b := investor(t)
		b.load(b.Alice, selma(aBuy, itsDuty))
		p := b.preview(b.Alice, selma(aBuy))
		// The file ends before the duty: nothing is missing from the books.
		want(t, decisions(p), "known")
		if got := sums(p.Missing); got != "" {
			t.Fatalf("missing = %s", got)
		}
	})
	t.Run("a duty that was alone is not taken again", func(t *testing.T) {
		b := investor(t)
		p, _ := b.load(b.Alice, selma(itsDuty))
		account := *p.Accounts[0].Account
		p, _ = b.load(b.Alice, selma(aBuy, itsDuty))
		want(t, decisions(p), "new")
		if got := b.balance(b.Alice, account); got != "-401.00" {
			t.Fatalf("balance = %s", got)
		}
	})
}

func TestImportOneSaleTooManyInALongHolding(t *testing.T) {
	b := investor(t)
	rows := []string{"2020-01-01,trade,0," + fundA + ",-1,CHF,1"}
	for i := range 4998 {
		day := time.Date(2020, 1, 2, 0, 0, 0, 0, time.UTC).AddDate(0, 0, i/3).Format(time.DateOnly)
		amount, sign := i+2, "-"
		if i%2 == 1 {
			sign = ""
		}
		rows = append(rows, fmt.Sprintf("%s,trade,%d,%s,%s%d,CHF,1", day, i+1, fundA, sign, amount))
	}
	rows = append(rows, "2025-01-01,trade,9999,"+fundA+",7,CHF,2")
	start := time.Now()
	p := b.makeAccounts(b.Alice, b.preview(b.Alice, selma(rows...)))
	if p.Counts["rejected"] != 1 || p.Counts["new"] != 4999 {
		t.Fatalf("counts = %v", p.Counts)
	}
	// The 60 s that the server gives a request, not a speed: with the race detector and the other tests
	// beside it, a runner of the CI took up to 30 s.
	if d := time.Since(start); d > time.Minute {
		t.Fatalf("took %s", d)
	}
}

// A file that starts before the account does: the start may move back, on demand, and goes back with
// the import.
func TestImportOfOlderFiles(t *testing.T) {
	b := investor(t)
	later := selma("2026-03-02,trade,9,"+fundA+",120,CHF,1", "2026-03-03,selma_fee,10,,-2,CHF,")
	older := selma("2026-01-05,cash_transfer,1,,500,CHF,", "2026-01-06,trade,2,"+fundA+",-400,CHF,4")
	p, _ := b.load(b.Alice, later)
	account := *p.Accounts[0].Account
	want(t, decisions(p), "rejected:oversold", "new")
	if got := sums(p.Missing); got != "120.00 CHF;" {
		t.Fatalf("missing = %s", got)
	}

	p = b.preview(b.Alice, older)
	want(t, decisions(p), "rejected:before_opening", "rejected:before_opening")
	e := p.Accounts[0].Earlier
	if e == nil || e.Date != "2026-01-05" || e.OpeningDate != "2026-03-02" || e.Balance.String() != "0.00" || e.Taken ||
		sums(p.Missing) != "100.00 CHF;" {
		t.Fatalf("earlier = %+v, missing %s", e, sums(p.Missing))
	}
	p, err := b.ChooseImport(ctx, b.Alice, ledger.ImportChoices{Openings: []ledger.OpeningChoice{
		{Key: p.Accounts[0].Key, Currency: "CHF", Balance: &e.Balance}}})
	b.must(err)
	want(t, decisions(p), "new", "new")
	r := b.commit(b.Alice, p)
	if a := find(t, b.accounts(b.Alice), account); a.OpeningDate != "2026-01-05" || a.Balance.String() != "98.00" {
		t.Fatalf("account = %+v", a)
	}
	// The sale refused before is taken now.
	want(t, decisions(b.preview(b.Alice, later)), "new", "known")
	b.must(b.UndoImport(ctx, b.Alice, r.ID))
	if a := find(t, b.accounts(b.Alice), account); a.OpeningDate != "2026-03-02" {
		t.Fatalf("after the undo = %+v", a)
	}
}

// An opening amount that was stated stays true: the balance from that day on does not move.
func TestImportOfOlderFilesKeepsTheStatedBalance(t *testing.T) {
	b := investor(t)
	in, err := b.CreateAccount(ctx, b.Alice, ledger.AccountInput{Name: "Titres", Type: "invest", Currency: "CHF",
		OpeningBalance: amount("CHF", "500"), OpeningDate: "2026-03-01"})
	b.must(err)
	p := b.preview(b.Alice, selma("2026-01-05,cash_transfer,1,,300,CHF,", "2026-01-06,trade,2,"+fundA+",-100,CHF,1"))
	p, err = b.ChooseImport(ctx, b.Alice, ledger.ImportChoices{Accounts: []ledger.AccountChoice{
		{Key: p.Accounts[0].Key, Currency: "CHF", Account: &in.ID}}})
	b.must(err)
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
	file := func(rows ...string) []byte { return []byte(coinHead + strings.Join(rows, "\n") + "\n") }
	p, _ := b.load(b.Alice, file(buy, reward(6), reward(7), reward(8)))
	account := *p.Accounts[0].Account
	p = b.preview(b.Alice, file(buy, reward(9), reward(10), reward(11), reward(12)))
	want(t, decisions(p), "known", "new", "new", "new", "new")
	list, err := b.Portfolio(ctx, b.Alice, &account)
	b.must(err)
	b.trade(b.Alice, deal(list.Positions[0].Holding, "2026-01-13", "reward", "0.001", "", ""))
	p = b.preview(b.Alice, file(buy, reward(12)))
	want(t, decisions(p), "known", "check:in_books")
}

func TestImportKeepsATypedNameAndItsRights(t *testing.T) {
	b := investor(t)
	p, _ := b.load(b.Alice, selma(aBuy))
	account := *p.Accounts[0].Account
	list, err := b.Portfolio(ctx, b.Alice, &account)
	b.must(err)
	name := "Mon fonds"
	_, err = b.UpdateHolding(ctx, b.Alice, list.Positions[0].ID, ledger.HoldingPatch{Name: &name})
	b.must(err)
	b.load(b.Alice, []byte(frHead+"2026-01-06,trade,1,Fonds Inventé,"+fundA+",-400,CHF,4\n"))
	wantHeld(t, b.held(account), "Mon fonds", "4")

	// The right to edit is lost between the preview and the commit: nothing is written.
	b.must(b.SetAccess(ctx, b.Alice, account, b.Bruno.User, ledger.LevelEdit))
	p = b.preview(b.Bruno, selma("2026-01-07,trade,5,"+fundA+",-1,CHF,1"))
	p, err = b.ChooseImport(ctx, b.Bruno, ledger.ImportChoices{Accounts: []ledger.AccountChoice{
		{Key: p.Accounts[0].Key, Currency: "CHF", Account: &account}}})
	b.must(err)
	b.must(b.SetAccess(ctx, b.Alice, account, b.Bruno.User, ledger.LevelRead))
	if _, err := b.CommitImport(ctx, b.Bruno, p.Digest); err == nil {
		t.Fatal("written without the right")
	}
	wantHeld(t, b.held(account), "Mon fonds", "4")
}

// Each kind of money of a file has a name of its own, not the words of the file.
func TestImportLabelsTheKindsOfTheFile(t *testing.T) {
	b := investor(t)
	p := b.makeAccounts(b.Alice, b.preview(b.Alice, selma(quarter...)))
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
	file := func(rows ...string) []byte { return []byte(coinHead + strings.Join(rows, "\n") + "\n") }
	b.load(b.Alice, file(buy("0,10"), buy("0,20")))
	want(t, decisions(b.preview(b.Alice, file(buy("0,20"), buy("0,10")))), "known", "known")
}

// The answer about the start is that of one account: another one is asked for itself.
func TestImportOlderFileAnswersForOneAccount(t *testing.T) {
	b := investor(t)
	open := func(name, balance string) uuid.UUID {
		a, err := b.CreateAccount(ctx, b.Alice, ledger.AccountInput{Name: name, Type: "invest", Currency: "CHF",
			OpeningBalance: amount("CHF", balance), OpeningDate: "2026-03-01"})
		b.must(err)
		return a.ID
	}
	first, second := open("A", "500"), open("B", "50")
	choose := func(in ledger.ImportChoices) ledger.Preview {
		p, err := b.ChooseImport(ctx, b.Alice, in)
		b.must(err)
		return p
	}
	p := b.preview(b.Alice, selma("2026-01-05,cash_transfer,1,,300,CHF,"))
	on := func(id uuid.UUID) ledger.ImportChoices {
		return ledger.ImportChoices{Accounts: []ledger.AccountChoice{{Key: p.Accounts[0].Key, Currency: "CHF", Account: &id}}}
	}
	p = choose(on(first))
	e := p.Accounts[0].Earlier
	p = choose(ledger.ImportChoices{Openings: []ledger.OpeningChoice{{Key: p.Accounts[0].Key, Currency: "CHF", Balance: &e.Balance}}})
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
	a, err := b.CreateAccount(ctx, b.Alice, ledger.AccountInput{Name: "A", Type: "invest", Currency: "CHF",
		OpeningBalance: amount("CHF", "0"), OpeningDate: "2026-03-01"})
	b.must(err)
	older := selma("2026-01-05,cash_transfer,1,,300,CHF,")
	offered := func(who store.Who) *ledger.EarlierStart {
		p := b.preview(who, older)
		p, err := b.ChooseImport(ctx, who, ledger.ImportChoices{Accounts: []ledger.AccountChoice{
			{Key: p.Accounts[0].Key, Currency: "CHF", Account: &a.ID}}})
		b.must(err)
		return p.Accounts[0].Earlier
	}
	b.must(b.SetAccess(ctx, b.Alice, a.ID, b.Bruno.User, ledger.LevelEdit))
	if e := offered(b.Bruno); e != nil {
		t.Fatalf("offered to who is no holder: %+v", e)
	}
	if offered(b.Alice) == nil {
		t.Fatal("not offered to the holder")
	}
	v := b.openedBefore(a.ID, ledger.StatementInput{To: "2026-03-31", Closing: amount("CHF", "0")})
	_, err = b.CloseStatement(ctx, b.Alice, v.ID)
	b.must(err)
	if e := offered(b.Alice); e != nil {
		t.Fatalf("offered after a statement: %+v", e)
	}
}

// Rows before the start are in the stated balance already: their money is not missing.
func TestImportOlderRowsOfAStatedBalanceAreNotMissing(t *testing.T) {
	b := investor(t)
	a, err := b.CreateAccount(ctx, b.Alice, ledger.AccountInput{Name: "A", Type: "invest", Currency: "CHF",
		OpeningBalance: amount("CHF", "500"), OpeningDate: "2026-03-01"})
	b.must(err)
	p := b.preview(b.Alice, selma("2026-01-05,cash_transfer,1,,300,CHF,"))
	p, err = b.ChooseImport(ctx, b.Alice, ledger.ImportChoices{Accounts: []ledger.AccountChoice{
		{Key: p.Accounts[0].Key, Currency: "CHF", Account: &a.ID}}})
	b.must(err)
	want(t, decisions(p), "rejected:before_opening")
	if len(p.Missing) != 0 {
		t.Fatalf("missing = %s", sums(p.Missing))
	}
}

// Taking back an import that moved the start would leave a movement before it: refused.
func TestImportOlderFileUndoKeepsMovementsAfterTheStart(t *testing.T) {
	b := investor(t)
	p, _ := b.load(b.Alice, selma("2026-03-02,cash_transfer,9,,10,CHF,"))
	account := *p.Accounts[0].Account
	p = b.preview(b.Alice, selma("2026-01-05,trade,2,"+fundA+",-4,CHF,4"))
	p, err := b.ChooseImport(ctx, b.Alice, ledger.ImportChoices{Openings: []ledger.OpeningChoice{
		{Key: p.Accounts[0].Key, Currency: "CHF", Balance: &p.Accounts[0].Earlier.Balance}}})
	b.must(err)
	r := b.commit(b.Alice, p)
	list, err := b.Portfolio(ctx, b.Alice, &account)
	b.must(err)
	in := b.trade(b.Alice, deal(list.Positions[0].Holding, "2026-02-01", "in", "1", "5.00", ""))
	var refused *ledger.ErrConflict
	if err := b.UndoImport(ctx, b.Alice, r.ID); !errors.As(err, &refused) || refused.Code != "undo_changed" {
		t.Fatalf("error = %v", err)
	}
	b.must(b.DeleteTrade(ctx, b.Alice, in.ID, in.Version))
	b.must(b.UndoImport(ctx, b.Alice, r.ID))
}
