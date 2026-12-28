package ledger_test

import (
	"context"
	"encoding/json"
	"os"
	"testing"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/store"
)

// What the review of the import service found, each case with invented data.

func (b book) grant(account uuid.UUID, who store.Who, level int) {
	b.t.Helper()
	_, err := b.db.Super.Exec(ctx, `INSERT INTO talent.account_access (space_id, account_id, user_id, level) VALUES ($1, $2, $3, $4)
		ON CONFLICT (space_id, account_id, user_id) DO UPDATE SET level = $4`, who.Space, account, who.User, level)
	b.must(err)
}

func (b book) revoke(account uuid.UUID, who store.Who) {
	b.t.Helper()
	_, err := b.db.Super.Exec(ctx, "DELETE FROM talent.account_access WHERE account_id = $1 AND user_id = $2", account, who.User)
	b.must(err)
}

func (b book) newAccount(who store.Who, name, iban, opening string) uuid.UUID {
	b.t.Helper()
	a, err := b.CreateAccount(ctx, who, ledger.AccountInput{Name: name, Type: "current", Currency: "CHF", IBAN: iban,
		OpeningBalance: amount("CHF", opening), OpeningDate: "2026-01-01"})
	b.must(err)
	return a.ID
}

func TestDigestNamesWhatWouldBeWritten(t *testing.T) {
	b := newBook(t)
	b.load(b.Alice, camt(ibanJoint, 100000, 1, 1, nil))
	first := b.preview(b.Alice, camt(ibanJoint, 100000, 1, 31, []bankEntry{{2, -500, "A", "shop"}}))
	second := b.preview(b.Alice, camt(ibanJoint, 100000, 1, 31, []bankEntry{{2, -999900, "A", "shop"}}))
	_, err := b.CommitImport(ctx, b.Alice, first.Digest)
	code(t, err, "preview_changed")
	// The same file read again is another preview: what was shown is not what is there.
	third := b.preview(b.Alice, camt(ibanJoint, 100000, 1, 31, []bankEntry{{2, -999900, "A", "shop"}}))
	if first.Digest == second.Digest || second.Digest == third.Digest {
		t.Fatal("two previews share a digest")
	}
}

func TestUndoImportIsAllOrNothing(t *testing.T) {
	for _, own := range []bool{false, true} {
		b := newBook(t)
		file := camt(ibanJoint, 100000, 1, 31, january)
		b.load(b.Alice, camt(ibanJoint, 100000, 1, 1, nil))
		if own {
			// One export of two accounts: the shared one and one of Bruno's own.
			file = []byte("Date;Libellé;Montant;Devise;Compte\n02.01.2026;Shop;-5.00;CHF;shared\n03.01.2026;Shop;-6.00;CHF;mine\n")
		}
		shared := b.accounts(b.Alice).Accounts
		var account uuid.UUID
		for _, a := range shared {
			if a.IBANLast4 == "2957" {
				account = a.ID
			}
		}
		b.grant(account, b.Bruno, ledger.LevelEdit)
		var p ledger.Preview
		if own {
			mine := b.newAccount(b.Bruno, "Mine", "", "0")
			p = b.previewCSV(b.Bruno, file)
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
			b.must(err)
		} else {
			p = b.preview(b.Bruno, file)
		}
		r := b.commit(b.Bruno, p)
		before := b.count(b.Alice, account)
		b.revoke(account, b.Bruno)
		code(t, b.UndoImport(ctx, b.Bruno, r.ID), "undo_blocked")
		list, err := b.Imports(ctx, b.Bruno)
		b.must(err)
		next, err := b.NextUndo(ctx, b.Bruno)
		b.must(err)
		if len(list) != 1 || b.count(b.Alice, account) != before || next.Possible {
			t.Fatalf("own=%t: %d imports, %d operations, next %+v", own, len(list), b.count(b.Alice, account), next)
		}
		b.grant(account, b.Bruno, ledger.LevelEdit)
		b.must(b.UndoImport(ctx, b.Bruno, r.ID))
		if b.count(b.Alice, account) != 0 {
			t.Fatal("not undone once the right is back")
		}
	}
}

func TestAnOlderRowLeftOutLeavesTheOpening(t *testing.T) {
	b := newBook(t)
	_, r := b.load(b.Alice, camt(ibanJoint, 100000, 10, 31, january))
	account := r.Accounts[0].Account
	balance := b.balance(b.Alice, account)
	// Both older rows prove the balance of day 1, so long as both are written.
	p := b.preview(b.Alice, camt(ibanJoint, 100000, 1, 31, january))
	want(t, decisions(p), "new", "new", "known")
	p = b.choose(b.Alice, ledger.RowChoice{Position: 1, Choice: ledger.Choice{Ignore: true}})
	want(t, decisions(p), "rejected:before_opening", "rejected:before_opening", "known")
	res := b.commit(b.Alice, p)
	a := find(t, b.accounts(b.Alice), account)
	if res.Added != 0 || a.OpeningDate != "2026-01-10" || b.balance(b.Alice, account) != balance {
		t.Fatalf("result = %+v, account = %+v", res, a)
	}
	// Answered again, the proof comes back.
	b.preview(b.Alice, camt(ibanJoint, 100000, 1, 31, january))
	b.choose(b.Alice, ledger.RowChoice{Position: 1, Choice: ledger.Choice{Ignore: true}})
	p = b.choose(b.Alice, ledger.RowChoice{Position: 1})
	want(t, decisions(p), "new", "new", "known")
	b.commit(b.Alice, p)
	if find(t, b.accounts(b.Alice), account).OpeningDate != "2026-01-01" || b.balance(b.Alice, account) != balance {
		t.Fatal("the opening did not move, or the balance of today did")
	}
}

// Another member's accounts, hidden, known by the balance alone or read only, change nothing in a
// preview, though each holds what would match.
func TestPreviewIgnoresWhatTheCallerDoesNotEdit(t *testing.T) {
	b := newBook(t)
	b.grant(b.Joint, b.Bruno, ledger.LevelRead)
	mine := b.newAccount(b.Bruno, "Mine", ibanOther, "1000.00")
	file := camt(ibanOther, 100000, 1, 31, []bankEntry{{2, -5000, "R1", "Order"}, {5, 7000, "R2", "Order"}})
	shown := func() string {
		p := b.preview(b.Bruno, file)
		p.ID, p.Digest = uuid.Nil(), ""
		out, err := json.Marshal(p)
		b.must(err)
		return string(out)
	}
	before := shown()
	for _, hidden := range []uuid.UUID{b.Private, b.Savings, b.Joint} {
		// The same IBAN, the same movement and its other half.
		_, err := b.db.Super.Exec(ctx, "UPDATE talent.account_private SET iban = $2 WHERE account_id = $1", hidden, ibanOther)
		b.must(err)
		for _, a := range []string{"50.00", "-50.00", "-70.00", "70.00"} {
			in := b.spend(hidden, a)
			in.OperatedOn, in.Splits = date("2026-01-03"), nil
			b.create(b.Alice, in)
		}
	}
	if after := shown(); after != before {
		t.Fatalf("\n%s\nbecame\n%s", before, after)
	}
	p, err := b.CurrentPreview(ctx, b.Bruno)
	b.must(err)
	if p.Accounts[0].Account == nil || *p.Accounts[0].Account != mine {
		t.Fatalf("account = %+v", p.Accounts[0])
	}
}

func TestReferenceAtAnotherDateIsNotLost(t *testing.T) {
	b := newBook(t)
	b.load(b.Alice, camt(ibanJoint, 100000, 1, 31, january[:1]))
	monthly := []bankEntry{january[0], {28, -5000, "R1", "PMT CARTE SHOP ONE"}}
	// The next file holds the second debit alone, under the reference of the first.
	p, r := b.load(b.Alice, camt(ibanJoint, 100000, 20, 31, monthly))
	want(t, decisions(p), "new")
	golden(t, r)
	want(t, decisions(b.preview(b.Alice, camt(ibanJoint, 100000, 1, 31, monthly))), "known", "known")
}

func TestSameMovementFromAnotherLayoutIsAsked(t *testing.T) {
	b := newBook(t)
	b.commit(b.Alice, b.onto(b.Alice, b.previewCSV(b.Alice, bankCSV("02.01.2026;Shop One;-50.00;CHF")), b.Joint))
	other := []byte("Datum;Buchung;Betrag;Währung\n02.01.2026;SHOP ONE AG;-50.00;CHF\n")
	p := b.previewCSV(b.Alice, other)
	if len(p.Accounts) != 1 {
		t.Fatalf("accounts = %+v", p.Accounts)
	}
	p = b.onto(b.Alice, p, b.Joint)
	want(t, decisions(p), "check:other_source")
}

// Two identical rows of an export are both of its kind, the second too.
func TestIdenticalRowsDoNotPassForAnotherSource(t *testing.T) {
	b := newBook(t)
	row := "Card Payment,Current,2026-01-05 10:00:00,2026-01-05 10:00:00,Coffee,-4.50,0.00,CHF,COMPLETED,95.50"
	b.load(b.Alice, revolut(row, row))
	p := b.preview(b.Alice, revolut("Card Payment,Current,2026-01-06 10:00:00,2026-01-06 10:00:00,Coffee,-4.50,0.00,CHF,COMPLETED,86.50"))
	want(t, decisions(p), "new")
}

func TestLinkingASideOfAPlannedTransferPostsBoth(t *testing.T) {
	for name, edits := range map[string]bool{"both": true, "one side only": false} {
		t.Run(name, func(t *testing.T) {
			b := newBook(t)
			mine := b.newAccount(b.Bruno, "Mine", ibanOther, "0")
			// Alice may give the other side to Bruno, or keep it.
			b.grant(mine, b.Alice, ledger.LevelEdit)
			tr, err := b.CreateTransfer(ctx, b.Alice, ledger.TransferInput{ID: uuid.NewV7(), OutID: uuid.NewV7(), InID: uuid.NewV7(),
				From: b.Joint, To: mine, Sent: amount("CHF", "20.00"), Received: amount("CHF", "20.00"), Date: "2026-01-05"})
			b.must(err)
			_, err = b.db.Super.Exec(ctx, "UPDATE talent.operation SET state = 'planned'")
			b.must(err)
			if !edits {
				b.revoke(b.Joint, b.Bruno)
			}
			p := b.preview(b.Bruno, camt(ibanOther, 0, 1, 31, []bankEntry{{5, 2000, "R1", "Order"}}))
			want(t, decisions(p), "link:match")
			r := b.commit(b.Bruno, p)
			var out ledger.Operation
			for _, o := range tr.Operations {
				if o.Account == b.Joint {
					out = b.get(b.Alice, o.ID)
				}
			}
			if wantState := map[bool]string{true: "posted", false: "planned"}[edits]; out.State != wantState {
				t.Fatalf("other side = %s, want %s", out.State, wantState)
			}
			b.must(b.UndoImport(ctx, b.Bruno, r.ID))
			for _, o := range tr.Operations {
				if got := b.get(b.Alice, o.ID); got.State != "planned" {
					t.Fatalf("after undo: %+v", got)
				}
			}
		})
	}
}

func TestAccountMadeForAPocketIsFoundAgain(t *testing.T) {
	b := newBook(t)
	file := revolut("Card Payment,Current,2026-01-05 10:00:00,2026-01-05 10:00:00,Coffee,-4.50,0.00,CHF,COMPLETED,95.50")
	made := b.makeAccounts(b.Alice, b.preview(b.Alice, file))
	b.must(b.DropPreview(ctx, b.Alice))
	p := b.preview(b.Alice, file)
	if p.Accounts[0].Account == nil || *p.Accounts[0].Account != *made.Accounts[0].Account {
		t.Fatalf("account = %+v", p.Accounts[0])
	}
	// Who only edits it has a pocket of the same name of their own: it is not taken for theirs.
	b.grant(*made.Accounts[0].Account, b.Bruno, ledger.LevelEdit)
	if p := b.preview(b.Bruno, file); p.Accounts[0].Account != nil {
		t.Fatalf("Bruno's pocket = %+v", p.Accounts[0])
	}
}

func TestUndoneImportDoesNotNameTheAccount(t *testing.T) {
	b := newBook(t)
	a := b.newAccount(b.Alice, "A", "", "0")
	file := bankCSV("02.01.2026;Shop;-5.00;CHF")
	b.commit(b.Alice, b.onto(b.Alice, b.previewCSV(b.Alice, file), a))
	p := b.previewCSV(b.Alice, file)
	if p.Accounts[0].Account == nil || *p.Accounts[0].Account != a {
		t.Fatalf("not undone: %+v", p.Accounts[0])
	}
	b.must(b.DropPreview(ctx, b.Alice))
	list, err := b.Imports(ctx, b.Alice)
	b.must(err)
	b.must(b.UndoImport(ctx, b.Alice, list[0].ID))
	if p := b.previewCSV(b.Alice, file); p.Accounts[0].Account != nil {
		t.Fatalf("undone: %+v", p.Accounts[0])
	}
}

// createFor is the choice of a new account for the first key of a preview.
func createFor(p ledger.Preview) ledger.AccountChoice {
	return ledger.AccountChoice{Key: p.Accounts[0].Key, Currency: p.Accounts[0].Currency,
		Create: &ledger.NewAccount{Name: "B", Type: "current"}}
}

func TestAChosenAccountCanBeReplacedByANewOne(t *testing.T) {
	b := newBook(t)
	a := b.newAccount(b.Alice, "A", "", "0")
	p := b.onto(b.Alice, b.previewCSV(b.Alice, bankCSV("02.01.2026;Shop;-5.00;CHF")), a)
	// The screen fills the form of a new account from it.
	if p.Accounts[0].Suggested == nil {
		t.Fatalf("nothing suggested: %+v", p.Accounts[0])
	}
	p, err := b.ChooseImport(ctx, b.Alice, ledger.ImportChoices{Accounts: []ledger.AccountChoice{createFor(p)}})
	b.must(err)
	made := p.Accounts[0].Account
	if made == nil || *made == a {
		t.Fatalf("account = %+v", p.Accounts[0])
	}
	b.commit(b.Alice, p)
	if b.count(b.Alice, a) != 0 || b.count(b.Alice, *made) != 1 {
		t.Fatalf("A holds %d, B %d", b.count(b.Alice, a), b.count(b.Alice, *made))
	}
}

func TestNothingIsSuggestedForAnAccountTheFileNames(t *testing.T) {
	b := newBook(t)
	b.newAccount(b.Alice, "A", ibanJoint, "0")
	if p := b.preview(b.Alice, camt(ibanJoint, 100000, 1, 31, january)); p.Accounts[0].Suggested != nil {
		t.Fatalf("named by the file: %+v", p.Accounts[0].Suggested)
	}
}

func TestAnAccountTheFileNamesIsNotMadeAgain(t *testing.T) {
	b := newBook(t)
	b.newAccount(b.Alice, "A", ibanJoint, "0")
	p := b.preview(b.Alice, camt(ibanJoint, 100000, 1, 31, january))
	_, err := b.ChooseImport(ctx, b.Alice, ledger.ImportChoices{Accounts: []ledger.AccountChoice{createFor(p)}})
	invalidField(t, err, "accounts")

	p = b.previewCSV(b.Alice, bankCSV("02.01.2026;Shop;-5.00;CHF"))
	_, err = b.ChooseImport(ctx, b.Alice, ledger.ImportChoices{Accounts: []ledger.AccountChoice{createFor(p), createFor(p)}})
	invalidField(t, err, "accounts")
}

func TestACategoryDeletedSinceTheChoiceIsNoChoice(t *testing.T) {
	b := newBook(t)
	data, err := os.ReadFile("../../statement/testdata/camt053.xml")
	b.must(err)
	b.makeAccounts(b.Alice, b.preview(b.Alice, data))
	b.choose(b.Alice,
		ledger.RowChoice{Position: 1, Choice: ledger.Choice{Category: ledger.Set(&b.Fees)}},
		ledger.RowChoice{Position: 2, Choice: ledger.Choice{Category: ledger.Set(&b.Fees)}})
	_, err = b.db.Super.Exec(ctx, "DELETE FROM talent.category WHERE id = $1", b.Fees)
	b.must(err)
	p, err := b.CurrentPreview(ctx, b.Alice)
	b.must(err)
	if r := b.commit(b.Alice, p); r.Added != 2 || r.Uncategorised != 2 {
		t.Fatalf("result = %+v", r)
	}
}

// « Défaire » on an import says what it would take back without trying it, so without the lock of the
// space: nobody waits for it.
func TestNextUndoOfAnImportHoldsNoLock(t *testing.T) {
	b := newBook(t)
	_, r := b.load(b.Alice, camt(ibanJoint, 100000, 1, 31, january))
	tx, err := b.db.Super.Begin(ctx)
	b.must(err)
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, "SELECT FROM talent.space WHERE id = $1 FOR UPDATE", b.Alice.Space)
	b.must(err)
	short, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	next, err := b.NextUndo(short, b.Alice)
	b.must(err)
	if !next.Possible || next.Import == nil || next.Import.ID != r.ID || next.Import.Operations != 3 || next.Operation == nil {
		t.Fatalf("next = %+v", next)
	}
	if next.ActionRef == uuid.Nil() {
		t.Fatal("no reference")
	}
}

// The answer is lost, the person presses again: one account.
func TestACreationSentAgainMakesOneAccount(t *testing.T) {
	b := newBook(t)
	p := b.previewCSV(b.Alice, bankCSV("02.01.2026;Shop;-5.00;CHF"))
	choice := createFor(p)
	choice.Create.ID = uuid.NewV7()
	for range 2 {
		got, err := b.ChooseImport(ctx, b.Alice, ledger.ImportChoices{Accounts: []ledger.AccountChoice{choice}})
		b.must(err)
		if made := got.Accounts[0].Account; made == nil || *made != choice.Create.ID {
			t.Fatalf("account = %+v", got.Accounts[0])
		}
	}
	var n int
	list, err := b.ListAccounts(ctx, b.Alice)
	b.must(err)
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
		OpeningBalance: amount("CHF", "0"), OpeningDate: "2026-01-01"})
	q := b.previewCSV(b.Bruno, bankCSV("03.01.2026;Shop;-6.00;CHF"))
	_, got := b.ChooseImport(ctx, b.Bruno, ledger.ImportChoices{Accounts: []ledger.AccountChoice{choice}})
	if q.ID == uuid.Nil() || err == nil || got == nil || got.Error() != err.Error() {
		t.Fatalf("got %v, at creation %v", got, err)
	}
}
