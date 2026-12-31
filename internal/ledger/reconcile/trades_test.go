package reconcile_test

import (
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/imports"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/reconcile"
	"github.com/fjacquet/talent/internal/ledger/terms"
)

const (
	feeWithin = `BTC,Achat,"1","99,00 CHF","100,00 CHF","1,00 CHF","5 janv. 2026, 10:00:00"` + "\n"
	feeOnTop  = `BTC,Achat,"1","100,00 CHF","100,00 CHF","1,00 CHF","6 janv. 2026, 10:00:00"` + "\n"
	aSale     = `BTC,Vente,"1","50,00 CHF","50,00 CHF","1,00 CHF","7 janv. 2026, 10:00:00"` + "\n"
	coins     = ledgertest.CoinHead + feeWithin + feeOnTop + aSale
)

// before021 imports trades as versions before 0.21 did, each alone, then the pocket that paid them.
func before021(t *testing.T) (b ledgertest.Book, account, pocket uuid.UUID) {
	t.Helper()
	b = ledgertest.New(t).At("2026-04-15T10:00:00Z")
	p := b.MakeAccounts(b.Alice, b.PreviewFile(b.Alice, []byte(coins)))
	var all []imports.RowChoice
	for _, r := range p.Rows {
		all = append(all, imports.RowChoice{Position: r.Position, Choice: imports.Choice{New: true}})
	}
	b.Commit(b.Alice, b.Choose(b.Alice, all...))
	account = *p.Accounts[0].Account
	bank, _ := b.Load(b.Alice, ledgertest.CoinMoney([2]string{"2026-01-05 10:00:00", "-100.00"}, [2]string{"2026-01-06 10:00:01", "-101.00"},
		[2]string{"2026-01-07 10:00:00", "49.00"}))
	return b, account, *bank.Accounts[0].Account
}

// facts are the balance of the coins account, its bank lines, and what the position costs.
func facts(b ledgertest.Book, account uuid.UUID) [3]string {
	b.T.Helper()
	p, err := b.Securities.Portfolio(ctx, b.Alice, &account)
	b.Must(err)
	var lines string
	b.Must(b.DB.Super.QueryRow(ctx, `SELECT string_agg(l.fingerprint || ' ' || l.amount || ' ' || a.amount, ',' ORDER BY l.operated_on)
		FROM talent.bank_line l JOIN talent.allocation a ON a.line_id = l.id WHERE l.account_id = $1`, account).Scan(&lines))
	return [3]string{b.Balance(b.Alice, account), lines, p.Positions[0].Quantity + " " + p.Positions[0].Cost.String()}
}

func TestRepairOfTradesImportedAlone(t *testing.T) {
	b, account, pocket := before021(t)
	was := facts(b, account)
	if was[0] != "-153.00" {
		t.Fatalf("before = %v", was)
	}
	var list []reconcile.Accepted
	for _, p := range proposals(b, b.Alice) {
		if p.Kind != "trade" || !p.Sure || (p.Right[0].Fee != nil) != (p.Left.Date == "2026-01-05") {
			t.Fatalf("proposal = %+v", p)
		}
		list = append(list, accepted(p))
	}
	if len(list) != 3 {
		t.Fatalf("%d proposals", len(list))
	}
	b.Must(b.Reconcile.Apply(ctx, b.Alice, list))
	// What the bank took is what the coins cost: 201 for two, one of them sold.
	if got := facts(b, account); got[0] != "0.00" || got[2] != "1 100.50" {
		t.Fatalf("after = %v", got)
	}
	for _, o := range b.OperationsOf(b.Alice, pocket) {
		if o.Transfer == nil || o.Transfer.State != "complete" {
			t.Fatalf("pocket = %+v", o)
		}
	}
	if left := proposals(b, b.Alice); len(left) != 0 {
		t.Fatalf("left = %+v", left)
	}
	again := b.Onto(b.Alice, b.PreviewFile(b.Alice, []byte(coins)), account)
	ledgertest.Want(t, ledgertest.Decisions(again), "known", "known", "known")

	b.MustUndo(b.Alice)
	if got := facts(b, account); got != was {
		t.Fatalf("after the undo = %v, was %v", got, was)
	}
	if n := len(proposals(b, b.Alice)); n != 3 {
		t.Fatalf("%d proposals after the undo", n)
	}
}

// A member who may edit both accounts did not import the trades: the fee is not theirs to correct.
func TestRepairOfTheTradesOfAnother(t *testing.T) {
	b, account, pocket := before021(t)
	for _, id := range []uuid.UUID{account, pocket} {
		b.Must(b.Accounts.SetAccess(ctx, b.Alice, id, b.Bruno.User, terms.LevelEdit))
	}
	for _, p := range proposals(b, b.Bruno) {
		if p.Right[0].NotMine != (p.Right[0].Fee != nil) || p.Sure == p.Right[0].NotMine {
			t.Fatalf("proposal = %+v", p)
		}
		if err := b.Reconcile.Apply(ctx, b.Bruno, []reconcile.Accepted{accepted(p)}); p.Right[0].NotMine {
			ledgertest.Code(t, err, "import_of_another")
		} else {
			b.Must(err)
		}
	}
	if got := b.Balance(b.Alice, account); got != "-101.00" {
		t.Fatalf("balance = %s", got)
	}
}

// The import of a repaired trade is not taken back under it: the money that came for it would stay.
func TestImportOfARepairedTradeStands(t *testing.T) {
	b, account, _ := before021(t)
	for _, p := range proposals(b, b.Alice) {
		if p.Left.Date == "2026-01-06" { // the fee on top: its cost does not change
			b.Must(b.Reconcile.Apply(ctx, b.Alice, []reconcile.Accepted{accepted(p)}))
		}
	}
	was := facts(b, account)
	var id uuid.UUID
	b.Must(b.DB.Super.QueryRow(ctx, "SELECT id FROM talent.import WHERE format = 'revolut-crypto'").Scan(&id))
	ledgertest.Code(t, b.Imports.UndoImport(ctx, b.Alice, id), "undo_changed")
	if got := facts(b, account); got != was {
		t.Fatalf("after = %v, was %v", got, was)
	}
	b.MustUndo(b.Alice)
	b.Must(b.Imports.UndoImport(ctx, b.Alice, id))
	if n := b.OperationCount(b.Alice, account); n != 0 {
		t.Fatalf("%d operations left", n)
	}
}
