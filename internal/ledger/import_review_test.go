package ledger_test

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/store"
)

// What the review of the import service found, each case with invented data.

func grant(b ledgertest.Book, account uuid.UUID, who store.Who, level int) {
	b.T.Helper()
	_, err := b.DB.Super.Exec(ctx, `INSERT INTO talent.account_access (space_id, account_id, user_id, level) VALUES ($1, $2, $3, $4)
		ON CONFLICT (space_id, account_id, user_id) DO UPDATE SET level = $4`, who.Space, account, who.User, level)
	b.Must(err)
}

func revoke(b ledgertest.Book, account uuid.UUID, who store.Who) {
	b.T.Helper()
	_, err := b.DB.Super.Exec(ctx, "DELETE FROM talent.account_access WHERE account_id = $1 AND user_id = $2", account, who.User)
	b.Must(err)
}

func TestDigestNamesWhatWouldBeWritten(t *testing.T) {
	b := ledgertest.New(t)
	b.Load(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 1, 1, nil))
	first := b.PreviewFile(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 1, 31, []ledgertest.BankEntry{{Day: 2, Cents: -500, Ref: "A", Info: "shop"}}))
	second := b.PreviewFile(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 1, 31, []ledgertest.BankEntry{{Day: 2, Cents: -999900, Ref: "A", Info: "shop"}}))
	_, err := b.CommitImport(ctx, b.Alice, first.Digest)
	ledgertest.Code(t, err, "preview_changed")
	// The same file read again is another preview: what was shown is not what is there.
	third := b.PreviewFile(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 1, 31, []ledgertest.BankEntry{{Day: 2, Cents: -999900, Ref: "A", Info: "shop"}}))
	if first.Digest == second.Digest || second.Digest == third.Digest {
		t.Fatal("two previews share a digest")
	}
}

func TestUndoImportIsAllOrNothing(t *testing.T) {
	for _, own := range []bool{false, true} {
		b := ledgertest.New(t)
		file := ledgertest.Camt(ledgertest.IbanJoint, 100000, 1, 31, ledgertest.January)
		b.Load(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 1, 1, nil))
		if own {
			// One export of two accounts: the shared one and one of Bruno's own.
			file = []byte("Date;Libellé;Montant;Devise;Compte\n02.01.2026;Shop;-5.00;CHF;shared\n03.01.2026;Shop;-6.00;CHF;mine\n")
		}
		shared := b.Accounts(b.Alice).Accounts
		var account uuid.UUID
		for _, a := range shared {
			if a.IBANLast4 == "2957" {
				account = a.ID
			}
		}
		grant(b, account, b.Bruno, ledger.LevelEdit)
		var p ledger.Preview
		if own {
			mine := b.NewAccount(b.Bruno, "Mine", "", "0")
			p = b.PreviewCSV(b.Bruno, file)
			var in ledger.ImportChoices
			for _, a := range p.Accounts {
				to := mine
				if a.Key == "•••• ared" {
					to = account
				}
				in.Accounts = append(in.Accounts, ledger.AccountChoice{Key: a.Key, Currency: a.Currency, Account: &to})
			}
			var err error
			p, err = b.ChooseImport(ctx, b.Bruno, in)
			b.Must(err)
		} else {
			p = b.PreviewFile(b.Bruno, file)
		}
		r := b.Commit(b.Bruno, p)
		before := count(b, b.Alice, account)
		revoke(b, account, b.Bruno)
		ledgertest.Code(t, b.UndoImport(ctx, b.Bruno, r.ID), "undo_blocked")
		list, err := b.Imports(ctx, b.Bruno)
		b.Must(err)
		next, err := b.NextUndo(ctx, b.Bruno)
		b.Must(err)
		if len(list) != 1 || count(b, b.Alice, account) != before || next.Possible {
			t.Fatalf("own=%t: %d imports, %d operations, next %+v", own, len(list), count(b, b.Alice, account), next)
		}
		grant(b, account, b.Bruno, ledger.LevelEdit)
		b.Must(b.UndoImport(ctx, b.Bruno, r.ID))
		if count(b, b.Alice, account) != 0 {
			t.Fatal("not undone once the right is back")
		}
	}
}

func TestAnOlderRowLeftOutLeavesTheOpening(t *testing.T) {
	b := ledgertest.New(t)
	_, r := b.Load(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 10, 31, ledgertest.January))
	account := r.Accounts[0].Account
	balance := b.Balance(b.Alice, account)
	// Both older rows prove the balance of day 1, so long as both are written.
	p := b.PreviewFile(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 1, 31, ledgertest.January))
	ledgertest.Want(t, ledgertest.Decisions(p), "new", "new", "known")
	p = b.Choose(b.Alice, ledger.RowChoice{Position: 1, Choice: ledger.Choice{Ignore: true}})
	ledgertest.Want(t, ledgertest.Decisions(p), "rejected:before_opening", "rejected:before_opening", "known")
	res := b.Commit(b.Alice, p)
	a := ledgertest.Find(t, b.Accounts(b.Alice), account)
	if res.Added != 0 || a.OpeningDate != "2026-01-10" || b.Balance(b.Alice, account) != balance {
		t.Fatalf("result = %+v, account = %+v", res, a)
	}
	// Answered again, the proof comes back.
	b.PreviewFile(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 1, 31, ledgertest.January))
	b.Choose(b.Alice, ledger.RowChoice{Position: 1, Choice: ledger.Choice{Ignore: true}})
	p = b.Choose(b.Alice, ledger.RowChoice{Position: 1})
	ledgertest.Want(t, ledgertest.Decisions(p), "new", "new", "known")
	b.Commit(b.Alice, p)
	if ledgertest.Find(t, b.Accounts(b.Alice), account).OpeningDate != "2026-01-01" || b.Balance(b.Alice, account) != balance {
		t.Fatal("the opening did not move, or the balance of today did")
	}
}

// Another member's accounts, hidden, known by the balance alone or read only, change nothing in a
// preview, though each holds what would match.
func TestPreviewIgnoresWhatTheCallerDoesNotEdit(t *testing.T) {
	b := ledgertest.New(t)
	grant(b, b.Joint, b.Bruno, ledger.LevelRead)
	mine := b.NewAccount(b.Bruno, "Mine", ledgertest.IbanOther, "1000.00")
	file := ledgertest.Camt(ledgertest.IbanOther, 100000, 1, 31, []ledgertest.BankEntry{{Day: 2, Cents: -5000, Ref: "R1", Info: "Order"}, {Day: 5, Cents: 7000, Ref: "R2", Info: "Order"}})
	shown := func() string {
		p := b.PreviewFile(b.Bruno, file)
		p.ID, p.Digest = uuid.Nil(), ""
		out, err := json.Marshal(p)
		b.Must(err)
		return string(out)
	}
	before := shown()
	for _, hidden := range []uuid.UUID{b.Private, b.Savings, b.Joint} {
		// The same IBAN, the same movement and its other half.
		_, err := b.DB.Super.Exec(ctx, "UPDATE talent.account_private SET iban = $2 WHERE account_id = $1", hidden, ledgertest.IbanOther)
		b.Must(err)
		for _, a := range []string{"50.00", "-50.00", "-70.00", "70.00"} {
			in := b.Spend(hidden, a)
			in.OperatedOn, in.Splits = ledgertest.Date("2026-01-03"), nil
			b.Create(b.Alice, in)
		}
	}
	if after := shown(); after != before {
		t.Fatalf("\n%s\nbecame\n%s", before, after)
	}
	p, err := b.CurrentPreview(ctx, b.Bruno)
	b.Must(err)
	if p.Accounts[0].Account == nil || *p.Accounts[0].Account != mine {
		t.Fatalf("account = %+v", p.Accounts[0])
	}
}

func TestReferenceAtAnotherDateIsNotLost(t *testing.T) {
	b := ledgertest.New(t)
	b.Load(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 1, 31, ledgertest.January[:1]))
	monthly := []ledgertest.BankEntry{ledgertest.January[0], {Day: 28, Cents: -5000, Ref: "R1", Info: "PMT CARTE SHOP ONE"}}
	// The next file holds the second debit alone, under the reference of the first.
	p, r := b.Load(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 20, 31, monthly))
	ledgertest.Want(t, ledgertest.Decisions(p), "new")
	ledgertest.Golden(t, r)
	ledgertest.Want(t, ledgertest.Decisions(b.PreviewFile(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 1, 31, monthly))), "known", "known")
}

func TestSameMovementFromAnotherLayoutIsAsked(t *testing.T) {
	b := ledgertest.New(t)
	b.Commit(b.Alice, b.Onto(b.Alice, b.PreviewCSV(b.Alice, ledgertest.BankCSV("02.01.2026;Shop One;-50.00;CHF")), b.Joint))
	other := []byte("Datum;Buchung;Betrag;Währung\n02.01.2026;SHOP ONE AG;-50.00;CHF\n")
	p := b.PreviewCSV(b.Alice, other)
	if len(p.Accounts) != 1 {
		t.Fatalf("accounts = %+v", p.Accounts)
	}
	p = b.Onto(b.Alice, p, b.Joint)
	ledgertest.Want(t, ledgertest.Decisions(p), "check:other_source")
}

// Two identical rows of an export are both of its kind, the second too.
func TestIdenticalRowsDoNotPassForAnotherSource(t *testing.T) {
	b := ledgertest.New(t)
	row := "Card Payment,Current,2026-01-05 10:00:00,2026-01-05 10:00:00,Coffee,-4.50,0.00,CHF,COMPLETED,95.50"
	b.Load(b.Alice, revolut(row, row))
	p := b.PreviewFile(b.Alice, revolut("Card Payment,Current,2026-01-06 10:00:00,2026-01-06 10:00:00,Coffee,-4.50,0.00,CHF,COMPLETED,86.50"))
	ledgertest.Want(t, ledgertest.Decisions(p), "new")
}

func TestLinkingASideOfAPlannedTransferPostsBoth(t *testing.T) {
	for name, edits := range map[string]bool{"both": true, "one side only": false} {
		t.Run(name, func(t *testing.T) {
			b := ledgertest.New(t)
			mine := b.NewAccount(b.Bruno, "Mine", ledgertest.IbanOther, "0")
			// Alice may give the other side to Bruno, or keep it.
			grant(b, mine, b.Alice, ledger.LevelEdit)
			tr, err := b.CreateTransfer(ctx, b.Alice, ledger.TransferInput{ID: uuid.NewV7(), OutID: uuid.NewV7(), InID: uuid.NewV7(),
				From: b.Joint, To: mine, Sent: ledgertest.Amount("CHF", "20.00"), Received: ledgertest.Amount("CHF", "20.00"), Date: "2026-01-05"})
			b.Must(err)
			_, err = b.DB.Super.Exec(ctx, "UPDATE talent.operation SET state = 'planned'")
			b.Must(err)
			if !edits {
				revoke(b, b.Joint, b.Bruno)
			}
			p := b.PreviewFile(b.Bruno, ledgertest.Camt(ledgertest.IbanOther, 0, 1, 31, []ledgertest.BankEntry{{Day: 5, Cents: 2000, Ref: "R1", Info: "Order"}}))
			ledgertest.Want(t, ledgertest.Decisions(p), "link:match")
			r := b.Commit(b.Bruno, p)
			var out ledger.Operation
			for _, o := range tr.Operations {
				if o.Account == b.Joint {
					out = b.Get(b.Alice, o.ID)
				}
			}
			if wantState := map[bool]string{true: "posted", false: "planned"}[edits]; out.State != wantState {
				t.Fatalf("other side = %s, want %s", out.State, wantState)
			}
			b.Must(b.UndoImport(ctx, b.Bruno, r.ID))
			for _, o := range tr.Operations {
				if got := b.Get(b.Alice, o.ID); got.State != "planned" {
					t.Fatalf("after undo: %+v", got)
				}
			}
		})
	}
}

func TestAccountMadeForAPocketIsFoundAgain(t *testing.T) {
	b := ledgertest.New(t)
	file := revolut("Card Payment,Current,2026-01-05 10:00:00,2026-01-05 10:00:00,Coffee,-4.50,0.00,CHF,COMPLETED,95.50")
	made := b.MakeAccounts(b.Alice, b.PreviewFile(b.Alice, file))
	b.Must(b.DropPreview(ctx, b.Alice))
	p := b.PreviewFile(b.Alice, file)
	if p.Accounts[0].Account == nil || *p.Accounts[0].Account != *made.Accounts[0].Account {
		t.Fatalf("account = %+v", p.Accounts[0])
	}
	// Who only edits it has a pocket of the same name of their own: it is not taken for theirs.
	grant(b, *made.Accounts[0].Account, b.Bruno, ledger.LevelEdit)
	if p := b.PreviewFile(b.Bruno, file); p.Accounts[0].Account != nil {
		t.Fatalf("Bruno's pocket = %+v", p.Accounts[0])
	}
}

func TestUndoneImportDoesNotNameTheAccount(t *testing.T) {
	b := ledgertest.New(t)
	a := b.NewAccount(b.Alice, "A", "", "0")
	file := ledgertest.BankCSV("02.01.2026;Shop;-5.00;CHF")
	b.Commit(b.Alice, b.Onto(b.Alice, b.PreviewCSV(b.Alice, file), a))
	p := b.PreviewCSV(b.Alice, file)
	if p.Accounts[0].Account == nil || *p.Accounts[0].Account != a {
		t.Fatalf("not undone: %+v", p.Accounts[0])
	}
	b.Must(b.DropPreview(ctx, b.Alice))
	list, err := b.Imports(ctx, b.Alice)
	b.Must(err)
	b.Must(b.UndoImport(ctx, b.Alice, list[0].ID))
	if p := b.PreviewCSV(b.Alice, file); p.Accounts[0].Account != nil {
		t.Fatalf("undone: %+v", p.Accounts[0])
	}
}

// createFor is the choice of a new account for the first key of a preview.
func createFor(p ledger.Preview) ledger.AccountChoice {
	return ledger.AccountChoice{Key: p.Accounts[0].Key, Currency: p.Accounts[0].Currency,
		Create: &ledger.NewAccount{Name: "B", Type: "current"}}
}

func TestAChosenAccountCanBeReplacedByANewOne(t *testing.T) {
	b := ledgertest.New(t)
	a := b.NewAccount(b.Alice, "A", "", "0")
	p := b.Onto(b.Alice, b.PreviewCSV(b.Alice, ledgertest.BankCSV("02.01.2026;Shop;-5.00;CHF")), a)
	// The screen fills the form of a new account from it.
	if p.Accounts[0].Suggested == nil {
		t.Fatalf("nothing suggested: %+v", p.Accounts[0])
	}
	p, err := b.ChooseImport(ctx, b.Alice, ledger.ImportChoices{Accounts: []ledger.AccountChoice{createFor(p)}})
	b.Must(err)
	made := p.Accounts[0].Account
	if made == nil || *made == a {
		t.Fatalf("account = %+v", p.Accounts[0])
	}
	b.Commit(b.Alice, p)
	if count(b, b.Alice, a) != 0 || count(b, b.Alice, *made) != 1 {
		t.Fatalf("A holds %d, B %d", count(b, b.Alice, a), count(b, b.Alice, *made))
	}
}

func TestNothingIsSuggestedForAnAccountTheFileNames(t *testing.T) {
	b := ledgertest.New(t)
	b.NewAccount(b.Alice, "A", ledgertest.IbanJoint, "0")
	if p := b.PreviewFile(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 1, 31, ledgertest.January)); p.Accounts[0].Suggested != nil {
		t.Fatalf("named by the file: %+v", p.Accounts[0].Suggested)
	}
}

func TestAnAccountTheFileNamesIsNotMadeAgain(t *testing.T) {
	b := ledgertest.New(t)
	b.NewAccount(b.Alice, "A", ledgertest.IbanJoint, "0")
	p := b.PreviewFile(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 1, 31, ledgertest.January))
	_, err := b.ChooseImport(ctx, b.Alice, ledger.ImportChoices{Accounts: []ledger.AccountChoice{createFor(p)}})
	ledgertest.InvalidField(t, err, "accounts")

	p = b.PreviewCSV(b.Alice, ledgertest.BankCSV("02.01.2026;Shop;-5.00;CHF"))
	_, err = b.ChooseImport(ctx, b.Alice, ledger.ImportChoices{Accounts: []ledger.AccountChoice{createFor(p), createFor(p)}})
	ledgertest.InvalidField(t, err, "accounts")
}

func TestACategoryDeletedSinceTheChoiceIsNoChoice(t *testing.T) {
	b := ledgertest.New(t)
	data, err := os.ReadFile("../../statement/testdata/camt053.xml")
	b.Must(err)
	b.MakeAccounts(b.Alice, b.PreviewFile(b.Alice, data))
	b.Choose(b.Alice,
		ledger.RowChoice{Position: 1, Choice: ledger.Choice{Category: ledger.Set(&b.Fees)}},
		ledger.RowChoice{Position: 2, Choice: ledger.Choice{Category: ledger.Set(&b.Fees)}})
	_, err = b.DB.Super.Exec(ctx, "DELETE FROM talent.category WHERE id = $1", b.Fees)
	b.Must(err)
	p, err := b.CurrentPreview(ctx, b.Alice)
	b.Must(err)
	if r := b.Commit(b.Alice, p); r.Added != 2 || r.Uncategorised != 2 {
		t.Fatalf("result = %+v", r)
	}
}

// « Défaire » on an import says what it would take back without trying it, so without the lock of the
// space: nobody waits for it.
func TestNextUndoOfAnImportHoldsNoLock(t *testing.T) {
	b := ledgertest.New(t)
	_, r := b.Load(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 1, 31, ledgertest.January))
	tx, err := b.DB.Super.Begin(ctx)
	b.Must(err)
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, "SELECT FROM talent.space WHERE id = $1 FOR UPDATE", b.Alice.Space)
	b.Must(err)
	short, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	next, err := b.NextUndo(short, b.Alice)
	b.Must(err)
	if !next.Possible || next.Import == nil || next.Import.ID != r.ID || next.Import.Operations != 3 || next.Operation == nil {
		t.Fatalf("next = %+v", next)
	}
	if next.ActionRef == uuid.Nil() {
		t.Fatal("no reference")
	}
}

// The answer is lost, the person presses again: one account.
func TestACreationSentAgainMakesOneAccount(t *testing.T) {
	b := ledgertest.New(t)
	p := b.PreviewCSV(b.Alice, ledgertest.BankCSV("02.01.2026;Shop;-5.00;CHF"))
	choice := createFor(p)
	choice.Create.ID = uuid.NewV7()
	for range 2 {
		got, err := b.ChooseImport(ctx, b.Alice, ledger.ImportChoices{Accounts: []ledger.AccountChoice{choice}})
		b.Must(err)
		if made := got.Accounts[0].Account; made == nil || *made != choice.Create.ID {
			t.Fatalf("account = %+v", got.Accounts[0])
		}
	}
	var n int
	list, err := b.ListAccounts(ctx, b.Alice)
	b.Must(err)
	for _, a := range list.Accounts {
		if a.Name == "B" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d accounts", n)
	}
	// Another person's id answers as at the creation of an account.
	_, err = b.CreateAccount(ctx, b.Bruno, ledger.AccountInput{ID: choice.Create.ID, Name: "B", Type: "current", Currency: "CHF",
		OpeningBalance: ledgertest.Amount("CHF", "0"), OpeningDate: "2026-01-01"})
	q := b.PreviewCSV(b.Bruno, ledgertest.BankCSV("03.01.2026;Shop;-6.00;CHF"))
	_, got := b.ChooseImport(ctx, b.Bruno, ledger.ImportChoices{Accounts: []ledger.AccountChoice{choice}})
	if q.ID == uuid.Nil() || err == nil || got == nil || got.Error() != err.Error() {
		t.Fatalf("got %v, at creation %v", got, err)
	}
}
