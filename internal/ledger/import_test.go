package ledger_test

import (
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/store"
	"github.com/fjacquet/talent/statement"
)

// Invented data only.

func count(b ledgertest.Book, who store.Who, account uuid.UUID) int {
	b.T.Helper()
	page, err := b.ListOperations(ctx, who, ledger.ListFilter{Account: &account})
	b.Must(err)
	return page.Count
}

func Test02SameFileTwice(t *testing.T) {
	b := ledgertest.New(t)
	file := ledgertest.Camt(ledgertest.IbanJoint, 100000, 1, 31, ledgertest.January)
	p, r := b.Load(b.Alice, file)
	ledgertest.Want(t, ledgertest.Decisions(p), "new", "new", "new")
	ledgertest.Golden(t, r)
	account := *p.Accounts[0].Account
	if r.Added != 3 || len(r.Accounts) != 1 || b.Balance(b.Alice, account) != "1150.00" || count(b, b.Alice, account) != 3 {
		t.Fatalf("first = %+v", r)
	}
	op := b.Accounts(b.Alice)
	if a := ledgertest.Find(t, op, account); a.IBANLast4 != "2957" || a.OpeningBalance.String() != "1000.00" || a.OpeningDate != "2026-01-01" {
		t.Fatalf("account = %+v", a)
	}
	p, r = b.Load(b.Alice, file)
	ledgertest.Want(t, ledgertest.Decisions(p), "known", "known", "known")
	ledgertest.Golden(t, r)
	if r.Added != 0 || r.Known != 3 || count(b, b.Alice, account) != 3 {
		t.Fatalf("second = %+v", r)
	}
	list, err := b.Imports(ctx, b.Alice)
	b.Must(err)
	if len(list) != 2 || list[0].Known != 3 || list[1].Added != 3 {
		t.Fatalf("imports = %+v", list)
	}
	// Nothing was added by the second: undoing it takes nothing away, and frees nothing.
	b.Must(b.UndoImport(ctx, b.Alice, list[0].ID))
	if count(b, b.Alice, account) != 3 {
		t.Fatal("undoing an import of known rows removed something")
	}
}

const revolutHead = "Type,Product,Started Date,Completed Date,Description,Amount,Fee,Currency,State,Balance\n"

func revolut(rows ...string) []byte { return []byte(revolutHead + strings.Join(rows, "\n") + "\n") }

func Test03RevolutExchangeInBothOrders(t *testing.T) {
	chf := revolut("Exchange,Current,2026-01-05 10:00:01,2026-01-05 10:00:01,Exchanged to EUR,-30.00,0.50,CHF,COMPLETED,69.50")
	eur := revolut("Exchange,Current,2026-01-05 10:00:01,2026-01-05 10:00:01,Exchanged to EUR,31.00,0.00,EUR,COMPLETED,31.00")
	both := revolut(
		"Exchange,Current,2026-01-05 10:00:01,2026-01-05 10:00:01,Exchanged to EUR,-30.00,0.50,CHF,COMPLETED,69.50",
		"Exchange,Current,2026-01-05 10:00:01,2026-01-05 10:00:01,Exchanged to EUR,31.00,0.00,EUR,COMPLETED,31.00")
	for name, files := range map[string][][]byte{"chf first": {chf, eur, chf, eur}, "eur first": {eur, chf}, "one file": {both, chf, eur}} {
		t.Run(name, func(t *testing.T) {
			b := ledgertest.New(t)
			var accounts []uuid.UUID
			for _, f := range files {
				p, r := b.Load(b.Alice, f)
				ledgertest.Golden(t, r)
				for _, a := range p.Accounts {
					if !slices.Contains(accounts, *a.Account) {
						accounts = append(accounts, *a.Account)
					}
				}
			}
			var ids []uuid.UUID
			for _, a := range accounts {
				page, err := b.ListOperations(ctx, b.Alice, ledger.ListFilter{Account: &a})
				b.Must(err)
				if page.Count != 1 || page.Operations[0].Transfer == nil || page.Operations[0].Transfer.State != "complete" {
					t.Fatalf("operations = %+v", page.Operations)
				}
				ids = append(ids, page.Operations[0].Transfer.ID)
			}
			if len(ids) != 2 || ids[0] != ids[1] {
				t.Fatalf("one exchange, linked once: %v", ids)
			}
		})
	}
}

func Test07UnreadableRowIsRejectedWithItsReason(t *testing.T) {
	b := ledgertest.New(t)
	data, err := os.ReadFile("../../statement/testdata/camt053.xml")
	b.Must(err)
	p := b.MakeAccounts(b.Alice, b.PreviewFile(b.Alice, data))
	ledgertest.Want(t, ledgertest.Decisions(p), "new", "new", "ignored:pending", "rejected:amount", "rejected:date", "rejected:currency")
	if p.Rows[3].Text == "" || p.Counts["rejected"] != 3 || p.Accounts[0].Key != "•••• 2957" {
		t.Fatalf("preview = %+v", p)
	}
	r := b.Commit(b.Alice, p)
	ledgertest.Golden(t, r)
	// The grouped bankEntry keeps one line per payment.
	page, err := b.ListOperations(ctx, b.Alice, ledger.ListFilter{Account: p.Accounts[0].Account})
	b.Must(err)
	if r.Added != 2 || r.Rejected != 3 || r.Ignored != 1 || len(page.Operations[0].Splits) != 2 || r.Uncategorised != 2 {
		t.Fatalf("result = %+v, %+v", r, page.Operations)
	}
}

func Test13TypedThenImportedExistsOnceAndKeepsItsCategory(t *testing.T) {
	b := ledgertest.New(t)
	b.Load(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 1, 1, nil))
	p := b.PreviewFile(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 1, 31, ledgertest.January[:1]))
	account := *p.Accounts[0].Account
	in := b.Spend(account, "-50.00")
	in.OperatedOn, in.Payee, in.Note = ledgertest.Date("2026-01-01"), "The shop", "bread"
	typed := b.Create(b.Alice, in)

	p, err := b.CurrentPreview(ctx, b.Alice)
	b.Must(err)
	ledgertest.Want(t, ledgertest.Decisions(p), "link:match")
	if p.Rows[0].Targets[0].Operation == nil || *p.Rows[0].Targets[0].Operation != typed.ID {
		t.Fatalf("targets = %+v", p.Rows[0].Targets)
	}
	r := b.Commit(b.Alice, p)
	ledgertest.Golden(t, r)
	got := b.Get(b.Alice, typed.ID)
	if r.Linked != 1 || r.Added != 0 || count(b, b.Alice, account) != 1 || *got.Splits[0].Category != b.Food || got.Note != "bread" ||
		got.Payee != "The shop" || got.Status != "cleared" || *got.OperatedOn != "2026-01-01" || *got.BookedOn != "2026-01-02" {
		t.Fatalf("linked = %+v", got)
	}
	// The link holds: neither unclear nor delete.
	_, err = b.Transition(ctx, b.Alice, got.ID, got.Version, "unclear")
	ledgertest.Code(t, err, "operation_linked")
	_, err = b.DeleteOperation(ctx, b.Alice, got.ID, got.Version)
	ledgertest.Code(t, err, "invalid_state")
	other := ledgertest.Amount("CHF", "-51.00")
	_, err = b.UpdateOperation(ctx, b.Alice, got.ID, got.Version, ledger.OperationPatch{Amount: &other})
	ledgertest.Code(t, err, "operation_linked")
	// Nor does its account go, or change currency, though it holds nothing but the line.
	ledgertest.Code(t, b.DeleteAccount(ctx, b.Alice, account, false), "account_in_use")
	// An operation that goes leaves no line behind: undo first, then both may.
	eur := "EUR"
	_, err = b.UpdateAccount(ctx, b.Alice, account, ledger.AccountPatch{Currency: &eur})
	ledgertest.Code(t, err, "currency_frozen")
}

func Test14TwoLanguagesAddNothing(t *testing.T) {
	b := ledgertest.New(t)
	en, err := os.ReadFile("../../statement/testdata/revolut_en.csv")
	b.Must(err)
	fr, err := os.ReadFile("../../statement/testdata/revolut_fr.csv")
	b.Must(err)
	_, r := b.Load(b.Alice, en)
	ledgertest.Golden(t, r)
	p, again := b.Load(b.Alice, fr)
	ledgertest.Golden(t, again)
	// The top-up is in other words, and is the same row.
	if again.Added != 0 || again.Known != r.Added || p.Counts["new"] != 0 {
		t.Fatalf("first %+v, second %+v %q", r, again, ledgertest.Decisions(p))
	}
}

// A text that spells the escape of a NUL is a text like another.
func TestTextThatSpellsANul(t *testing.T) {
	b := ledgertest.New(t)
	p := b.Onto(b.Alice, b.PreviewCSV(b.Alice, ledgertest.BankCSV(`02.01.2026;C:\new\u0000;-4.50;CHF`, "03.01.2026;Bread;-3.00;CHF")), b.Joint)
	if len(p.Rows) != 2 || !strings.Contains(p.Rows[0].Text, `\new\u0000`) {
		t.Fatalf("rows = %+v", p.Rows)
	}
}

func Test15TwoIdenticalLinesStayTwo(t *testing.T) {
	b := ledgertest.New(t)
	row := "02.01.2026;Coffee;-4.50;CHF"
	file := ledgertest.BankCSV(row, row, "03.01.2026;Bread;-3.00;CHF")
	p := b.PreviewFile(b.Alice, file)
	if p.NeedsMapping == nil || len(p.NeedsMapping.Header) != 4 || p.Digest != "" {
		t.Fatalf("an unknown layout = %+v", p)
	}
	if _, err := b.CurrentPreview(ctx, b.Alice); !errors.Is(err, ledger.ErrNotFound) {
		t.Fatalf("nothing is stored: %v", err)
	}
	p = b.Onto(b.Alice, b.PreviewCSV(b.Alice, file), b.Joint)
	ledgertest.Want(t, ledgertest.Decisions(p), "new", "new", "new")
	b.Commit(b.Alice, p)
	if b.Balance(b.Alice, b.Joint) != "488.00" {
		t.Fatal(b.Balance(b.Alice, b.Joint))
	}
	// The layout is remembered, and the account.
	p = b.PreviewFile(b.Alice, file)
	ledgertest.Want(t, ledgertest.Decisions(p), "known:edge_day", "known:edge_day", "known:edge_day")
	b.Commit(b.Alice, p)
	// Three in a later file: one more.
	p = b.PreviewFile(b.Alice, ledgertest.BankCSV(row, row, row))
	ledgertest.Want(t, ledgertest.Decisions(p), "known:edge_day", "known:edge_day", "new")
	b.Commit(b.Alice, p)
	if count(b, b.Alice, b.Joint) != 4 {
		t.Fatal(count(b, b.Alice, b.Joint))
	}
}

func Test18UndoingAnImportRestoresWhatItTouched(t *testing.T) {
	for _, how := range []string{"import", "last action"} {
		t.Run(how, func(t *testing.T) {
			b := ledgertest.New(t)
			b.Load(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 10, 10, nil))
			first := b.PreviewFile(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 10, 10, nil))
			account := *first.Accounts[0].Account
			in := b.Spend(account, "300.00")
			in.OperatedOn, in.Splits = ledgertest.Date("2026-01-19"), nil
			typed := b.Create(b.Alice, in)
			typed = b.Get(b.Alice, typed.ID)

			// The file starts before the account: the opening moves back.
			file := ledgertest.Camt(ledgertest.IbanJoint, 100000+15000, 1, 31, ledgertest.January)
			p, r := b.Load(b.Alice, file)
			ledgertest.Want(t, ledgertest.Decisions(p), "new", "new", "link:match")
			ledgertest.Golden(t, r)
			if how == "import" {
				b.Must(b.UndoImport(ctx, b.Alice, r.ID))
				ledgertest.Code(t, b.UndoImport(ctx, b.Alice, r.ID), "not_found")
			} else {
				next, err := b.NextUndo(ctx, b.Alice)
				b.Must(err)
				if !next.Possible {
					t.Fatalf("next = %+v", next)
				}
				_, err = b.Undo(ctx, b.Alice, next.ActionRef)
				b.Must(err)
			}
			got := b.Get(b.Alice, typed.ID)
			a := ledgertest.Find(t, b.Accounts(b.Alice), account)
			if count(b, b.Alice, account) != 1 || got.Status != "entered" || got.BookedOn != nil || got.ClearedBy != nil ||
				*got.OperatedOn != "2026-01-19" || a.OpeningDate != "2026-01-10" || a.OpeningBalance.String() != "1000.00" {
				t.Fatalf("after = %+v, %+v", got, a)
			}
			// Importing the file again proposes it in full.
			p = b.PreviewFile(b.Alice, file)
			ledgertest.Want(t, ledgertest.Decisions(p), "new", "new", "link:match")
		})
	}
}

func TestOpeningMovesBackOnlyWithTheProofOfTheFile(t *testing.T) {
	b := ledgertest.New(t)
	_, r := b.Load(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 10, 31, ledgertest.January))
	ledgertest.Golden(t, r)
	// Days 1 to 5 alone do not reach the opening of day 10: day 8 is missing.
	all := append(slices.Clone(ledgertest.January), ledgertest.BankEntry{Day: 8, Cents: -100, Ref: "R4", Info: "Shop"})
	p := b.PreviewFile(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100100, 1, 5, all))
	ledgertest.Want(t, ledgertest.Decisions(p), "rejected:before_opening", "rejected:before_opening")
	_, r = b.Load(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100100, 1, 31, all))
	ledgertest.Golden(t, r)
	account := *p.Accounts[0].Account
	if a := ledgertest.Find(t, b.Accounts(b.Alice), account); a.OpeningDate != "2026-01-01" || r.Added != 3 {
		t.Fatalf("account = %+v, %+v", a, r)
	}
}

func Test28UndoIsRefusedOnceSomeoneChangedAnOperation(t *testing.T) {
	b := ledgertest.New(t)
	b.Load(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 1, 1, nil))
	p := b.PreviewFile(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 1, 31, ledgertest.January))
	account := *p.Accounts[0].Account
	b.Exec(b.Alice, "INSERT INTO account_access (space_id, account_id, user_id, level) VALUES ($1, $2, $3, 3)",
		b.Alice.Space, account, b.Bruno.User)
	r := b.Commit(b.Alice, p)
	page, err := b.ListOperations(ctx, b.Bruno, ledger.ListFilter{Account: &account})
	b.Must(err)
	note := "mine"
	b.Patch(b.Bruno, page.Operations[0].ID, page.Operations[0].Version, ledger.OperationPatch{Note: &note})
	ledgertest.Code(t, b.UndoImport(ctx, b.Alice, r.ID), "undo_changed")
	if count(b, b.Alice, account) != 3 {
		t.Fatal("something was removed")
	}
	// Another's import is not to be seen.
	ledgertest.Code(t, b.UndoImport(ctx, b.Bruno, r.ID), "not_found")
}

func Test29OverlappingExportsNeitherOmitNorDouble(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 5))
	for round := range 6 {
		b := ledgertest.New(t)
		var all []ledgertest.BankEntry
		for i := range 30 {
			// Few amounts and days, so that identical rows are common.
			all = append(all, ledgertest.BankEntry{Day: 1 + r.IntN(28), Cents: -100 * (1 + r.IntN(3)), Ref: fmt.Sprintf("R%d", i), Info: "Shop"})
		}
		slices.SortStableFunc(all, func(a, b ledgertest.BankEntry) int { return a.Day - b.Day })
		var files [][]byte
		for from := 1; from <= 28; {
			to := min(28, from+3+r.IntN(10))
			files = append(files, ledgertest.Camt(ledgertest.IbanJoint, 100000, max(1, from-r.IntN(5)), to, all))
			from = to + 1
		}
		r.Shuffle(len(files), func(i, j int) { files[i], files[j] = files[j], files[i] })
		var account uuid.UUID
		// A file that does not reach the opening yet is given again, once the files between are in.
		for pending := files; len(pending) > 0; {
			var again [][]byte
			for _, f := range pending {
				p := b.MakeAccounts(b.Alice, b.PreviewFile(b.Alice, f))
				var rows []ledger.RowChoice
				for _, row := range p.Rows {
					if row.Decision == "check" {
						t.Fatalf("round %d: a question on %+v", round, row)
					}
				}
				if len(rows) > 0 {
					p = b.Choose(b.Alice, rows...)
				}
				res := b.Commit(b.Alice, p)
				account = *p.Accounts[0].Account
				// Out of order, the books may lack the days between: the rule holds once all are in.
				if res.Rejected > 0 {
					again = append(again, f)
				}
			}
			if len(again) == len(pending) {
				t.Fatalf("round %d: %d files never fit", round, len(again))
			}
			pending = again
		}
		end := 100000
		for _, e := range all {
			end += e.Cents
		}
		for _, f := range files {
			_, res := b.Load(b.Alice, f)
			ledgertest.Golden(t, res)
			if res.Added != 0 {
				t.Fatalf("round %d: added again: %+v", round, res)
			}
		}
		if count(b, b.Alice, account) != len(all) || b.Balance(b.Alice, account) != ledgertest.Francs(end) {
			t.Fatalf("round %d: %d operations, %s", round, count(b, b.Alice, account), b.Balance(b.Alice, account))
		}
	}
}

func Test31TwoImportsOfOneFileCountEachRowOnce(t *testing.T) {
	b := ledgertest.New(t)
	b.Load(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 1, 1, nil))
	file := ledgertest.Camt(ledgertest.IbanJoint, 100000, 1, 31, ledgertest.January)
	p := b.PreviewFile(b.Alice, file)
	account := *p.Accounts[0].Account
	b.Exec(b.Alice, "INSERT INTO account_access (space_id, account_id, user_id, level) VALUES ($1, $2, $3, 3)",
		b.Alice.Space, account, b.Bruno.User)
	whos := []store.Who{b.Alice, b.Bruno}
	digests := []string{p.Digest, b.PreviewFile(b.Bruno, file).Digest}
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := range whos {
		wg.Go(func() { _, errs[i] = b.CommitImport(ctx, whos[i], digests[i]) })
	}
	wg.Wait()
	loser := 0
	if errs[0] == nil {
		loser = 1
	}
	ledgertest.Code(t, errs[1-loser], "")
	ledgertest.Code(t, errs[loser], "preview_changed")
	var conflict *ledger.ErrConflict
	if !errors.As(errs[loser], &conflict) {
		t.Fatal(errs[loser])
	}
	ledgertest.Want(t, ledgertest.Decisions(conflict.Current.(ledger.Preview)), "known", "known", "known")
	if count(b, b.Alice, account) != 3 {
		t.Fatal(count(b, b.Alice, account))
	}
}

func TestOtherHalfOfATransfer(t *testing.T) {
	b := ledgertest.New(t)
	out := []ledgertest.BankEntry{{Day: 5, Cents: -20000, Ref: "A1", Info: "Order"}}
	in := []ledgertest.BankEntry{{Day: 6, Cents: 20000, Ref: "B1", Info: "Order"}}
	b.Load(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 1, 31, out))
	// The other file: the same amount the other way, and nothing that names a category.
	p := b.MakeAccounts(b.Alice, b.PreviewFile(b.Alice, ledgertest.Camt(ledgertest.IbanOther, 0, 1, 31, in)))
	ledgertest.Want(t, ledgertest.Decisions(p), "check:same_amount")
	_, err := b.CommitImport(ctx, b.Alice, p.Digest)
	ledgertest.Code(t, err, "import_unresolved")
	p = b.Choose(b.Alice, ledger.RowChoice{Position: 1, Choice: ledger.Choice{Transfer: p.Rows[0].Targets[0].Operation}})
	r := b.Commit(b.Alice, p)
	ledgertest.Golden(t, r)
	op := b.Get(b.Alice, *p.Rows[0].Targets[0].Operation)
	if op.Transfer == nil || op.Transfer.State != "complete" || r.Awaiting != 0 {
		t.Fatalf("op = %+v", op)
	}
	b.Must(b.UndoImport(ctx, b.Alice, r.ID))
	if op = b.Get(b.Alice, op.ID); op.Transfer != nil {
		t.Fatalf("still a transfer: %+v", op)
	}
}

func TestCardPaymentAwaitsThenTakesItsOtherHalf(t *testing.T) {
	b := ledgertest.New(t)
	card, err := os.ReadFile("../../statement/testdata/viseca.csv")
	b.Must(err)
	p, r := b.Load(b.Alice, card)
	// T2 pays the card, T8 too and names no card: there are two cards, so it stays apart.
	if r.Awaiting != 2 || len(p.Accounts) != 3 {
		t.Fatalf("result = %+v, accounts = %+v", r, p.Accounts)
	}
	// The debit of the bank finds the awaiting half.
	p = b.MakeAccounts(b.Alice, b.PreviewFile(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 1, 31, []ledgertest.BankEntry{{Day: 5, Cents: -20000, Ref: "A1", Info: "Order"}})))
	ledgertest.Want(t, ledgertest.Decisions(p), "new:other_half")
	r = b.Commit(b.Alice, p)
	ledgertest.Golden(t, r)
	page, err := b.ListOperations(ctx, b.Alice, ledger.ListFilter{Account: p.Accounts[0].Account})
	b.Must(err)
	if page.Operations[0].Transfer == nil || page.Operations[0].Transfer.State != "complete" {
		t.Fatalf("op = %+v", page.Operations[0])
	}
}

func TestCategoryOfAnImportedRow(t *testing.T) {
	b := ledgertest.New(t)
	_, err := b.ImportKnown(ctx, b.Alice, ledger.KnownFiles{Debtors: "Shop One: Food"})
	b.Must(err)
	p := b.MakeAccounts(b.Alice, b.PreviewFile(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 1, 31, ledgertest.January)))
	if p.Rows[0].Category == nil || *p.Rows[0].Category != b.Food || p.Rows[1].Category != nil {
		t.Fatalf("rows = %+v", p.Rows)
	}
	payee := "Baker"
	p = b.Choose(b.Alice,
		ledger.RowChoice{Position: 1, Choice: ledger.Choice{Category: ledger.Set[uuid.UUID](nil)}},
		ledger.RowChoice{Position: 2, Choice: ledger.Choice{Category: ledger.Set(&b.Fees), Payee: &payee}},
		ledger.RowChoice{Position: 3, Choice: ledger.Choice{Ignore: true}})
	if p.Rows[0].Category != nil || *p.Rows[1].Category != b.Fees || p.Rows[1].Payee != "Baker" {
		t.Fatalf("rows = %+v", p.Rows)
	}
	r := b.Commit(b.Alice, p)
	if r.Added != 2 || r.Ignored != 1 || r.Uncategorised != 1 {
		t.Fatalf("result = %+v", r)
	}
	// The last category of a payee comes back.
	p = b.PreviewFile(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 6, 31, []ledgertest.BankEntry{{Day: 25, Cents: -700, Ref: "R9", Info: "PMT CARTE BAKER"}}))
	if p.Rows[0].Category == nil || *p.Rows[0].Category != b.Fees {
		t.Fatalf("row = %+v", p.Rows[0])
	}
}

// The number of a card terminal, which the name of the payee leaves out, is found by what the bank wrote.
func TestSearchReadsWhatTheBankWrote(t *testing.T) {
	b := ledgertest.New(t)
	p, _ := b.Load(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 1, 31, []ledgertest.BankEntry{{Day: 2, Cents: -5000, Ref: "R1", Info: "PMT CARTE COOP-2231 MONTREUX"}, {Day: 3, Cents: -900, Ref: "R3", Info: "PMT CARTE SHELL 45210"}, {Day: 5, Cents: -700, Ref: "R2", Info: "PMT CARTE BAKER"}}))
	if p.Rows[0].Payee != "Coop-2231 Montreux" {
		t.Fatalf("payee = %q", p.Rows[0].Payee)
	}
	found := func(who store.Who, text string) int {
		page, err := b.ListOperations(ctx, who, ledger.ListFilter{Text: text})
		b.Must(err)
		return page.Count
	}
	for text, want := range map[string]int{"montreux": 1, "2231": 1, "coop": 1, "pmt carte": 3, "45210": 1, "sion": 0} {
		if got := found(b.Alice, text); got != want {
			t.Errorf("%q: %d found, want %d", text, got, want)
		}
	}
	if got := found(b.Bruno, "montreux"); got != 0 {
		t.Errorf("the account is private to its author, and %d found by another", got)
	}
}

func TestReferenceUsedAgainForAnotherAmountIsNotLost(t *testing.T) {
	b := ledgertest.New(t)
	b.Load(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 1, 31, ledgertest.January[:1]))
	again := ledgertest.Camt(ledgertest.IbanJoint, 100000, 1, 31, []ledgertest.BankEntry{ledgertest.January[0], {Day: 25, Cents: -700, Ref: "R1", Info: "Other"}})
	p, r := b.Load(b.Alice, again)
	ledgertest.Want(t, ledgertest.Decisions(p), "known", "new")
	ledgertest.Golden(t, r)
	p = b.PreviewFile(b.Alice, again)
	ledgertest.Want(t, ledgertest.Decisions(p), "known", "known")
}

func TestAnotherSourceIsAskedNotDoubled(t *testing.T) {
	b := ledgertest.New(t)
	p := b.Onto(b.Alice, b.PreviewCSV(b.Alice, ledgertest.BankCSV("02.01.2026;Shop One;-50.00;CHF")), b.Joint)
	b.Commit(b.Alice, p)
	p = b.Onto(b.Alice, b.PreviewFile(b.Alice, ledgertest.Camt(ledgertest.IbanOther, 50000, 1, 31, ledgertest.January[:1])), b.Joint)
	ledgertest.Want(t, ledgertest.Decisions(p), "check:other_source")
}

func TestImportsKnowNothingOfWhatTheCallerDoesNotEdit(t *testing.T) {
	b := ledgertest.New(t)
	// Alice has an account with this IBAN, and an operation that would match.
	_, r := b.Load(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 1, 31, ledgertest.January))
	secret := r.Accounts[0].Account
	b.Create(b.Alice, b.Spend(b.Private, "-50.00"))
	for name, grant := range map[string]int{"no right": 0, "reader": 2} {
		t.Run(name, func(t *testing.T) {
			if grant > 0 {
				b.Exec(b.Alice, "INSERT INTO account_access (space_id, account_id, user_id, level) VALUES ($1, $2, $3, $4)",
					b.Alice.Space, secret, b.Bruno.User, grant)
			}
			p := b.PreviewFile(b.Bruno, ledgertest.Camt(ledgertest.IbanJoint, 100000, 1, 31, ledgertest.January))
			if p.Accounts[0].Account != nil {
				t.Fatalf("account = %+v", p.Accounts[0])
			}
			ledgertest.Want(t, ledgertest.Decisions(p), "new", "new", "new")
			for _, row := range p.Rows {
				if len(row.Targets) > 0 {
					t.Fatalf("target = %+v", row.Targets)
				}
			}
			_, err := b.ChooseImport(ctx, b.Bruno, ledger.ImportChoices{Accounts: []ledger.AccountChoice{
				{Key: p.Accounts[0].Key, Currency: "CHF", Account: &secret}}})
			ledgertest.Code(t, err, "not_found")
			_, err = b.CommitImport(ctx, b.Bruno, p.Digest)
			ledgertest.Code(t, err, "import_unresolved")
		})
	}
	// A preview is its author's.
	b.Must(b.DropPreview(ctx, b.Bruno))
	if _, err := b.CurrentPreview(ctx, b.Chloe); !errors.Is(err, ledger.ErrNotFound) {
		t.Fatal(err)
	}
	if list, err := b.Imports(ctx, b.Bruno); err != nil || len(list) != 0 {
		t.Fatal(list, err)
	}
}

func TestImportRowCap(t *testing.T) {
	b := ledgertest.New(t)
	list := make([]ledgertest.BankEntry, 5001)
	for i := range list {
		list[i] = ledgertest.BankEntry{Day: 1, Cents: -100, Ref: fmt.Sprintf("R%d", i), Info: "shop"}
	}
	_, err := b.PreviewImport(ctx, b.Alice, ledger.ImportFile{Name: "f", Data: ledgertest.Camt(ledgertest.IbanJoint, 0, 1, 31, list)})
	var rule *ledger.ErrRule
	if !errors.As(err, &rule) || rule.Code != "too_large" {
		t.Fatalf("err = %v", err)
	}
	b.PreviewFile(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 0, 1, 31, list[:5000]))

	// Too long is not a wrong mapping.
	_, err = b.PreviewImport(ctx, b.Alice, ledger.ImportFile{Name: "f.csv",
		Data: []byte("D;A;T\n" + strings.Repeat("01.01.2026;1;a\n", 5001)),
		Mapping: &statement.Mapping{Encoding: "utf-8", Separator: ";", Header: true, Date: 1, Amount: 2, Text: 3,
			DateFormat: "02.01.2006", Decimal: ".", Money: "CHF"}})
	if !errors.As(err, &rule) || rule.Code != "too_large" {
		t.Fatalf("csv: err = %v", err)
	}

	// Nor is one endless line, before the columns are known.
	_, err = b.PreviewImport(ctx, b.Alice, ledger.ImportFile{Name: "f.csv", Data: []byte("a;b\n" + strings.Repeat(";", 70_000))})
	if !errors.As(err, &rule) || rule.Code != "too_large" {
		t.Fatalf("line: err = %v", err)
	}

	// With the columns given too: a file that cannot be guessed is one whose lines are not counted.
	_, err = b.PreviewImport(ctx, b.Alice, ledger.ImportFile{Name: "f.csv",
		Data: []byte(strings.Repeat("x", 70_000) + "\nD;A;T\n01.01.2026;1;a\n"),
		Mapping: &statement.Mapping{Encoding: "utf-8", Separator: ";", Skip: 1, Header: true, Date: 1, Amount: 2, Text: 3,
			DateFormat: "02.01.2006", Decimal: ".", Money: "CHF"}})
	if !errors.As(err, &rule) || rule.Code != "too_large" {
		t.Fatalf("above the header: err = %v", err)
	}
}

// A reused reference met out of order: the row held already is found whatever its place in the file.
func TestReusedReferenceOutOfOrderIsWrittenOnce(t *testing.T) {
	b := ledgertest.New(t)
	old := ledgertest.BankEntry{Day: 5, Cents: -2000, Ref: "X", Info: "shop"}
	all := []ledgertest.BankEntry{{Day: 1, Cents: -1000, Ref: "X", Info: "fee"}, old}
	b.Load(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 5, 5, all)) // the 5th alone
	p, r := b.Load(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 1, 5, all))
	ledgertest.Want(t, ledgertest.Decisions(p), "new", "known")
	ledgertest.Golden(t, r)
	ledgertest.Want(t, ledgertest.Decisions(b.PreviewFile(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 1, 5, all))), "known", "known")
}

// Three rows of one reference, two of them equal in amount and day, then read again in another order.
func TestOneReferenceForThreeRowsIsHeldInAnyOrder(t *testing.T) {
	b := ledgertest.New(t)
	twin, other := ledgertest.BankEntry{Day: 5, Cents: -2000, Ref: "X", Info: "shop"}, ledgertest.BankEntry{Day: 1, Cents: -1000, Ref: "X", Info: "fee"}
	p, r := b.Load(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 1, 5, []ledgertest.BankEntry{twin, other, twin}))
	ledgertest.Want(t, ledgertest.Decisions(p), "new", "new", "new")
	ledgertest.Golden(t, r)
	for _, order := range [][]ledgertest.BankEntry{{twin, other, twin}, {other, twin, twin}, {twin, twin, other}} {
		ledgertest.Want(t, ledgertest.Decisions(b.PreviewFile(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 1, 5, order))), "known", "known", "known")
	}
	// A row held without a bank link still says so.
	b.Exec(b.Alice, "DELETE FROM allocation WHERE line_id IN (SELECT id FROM bank_line WHERE amount = -10)")
	ledgertest.Want(t, ledgertest.Decisions(b.PreviewFile(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 1, 5, []ledgertest.BankEntry{twin, other, twin}))), "known", "known:unlinked", "known")
}

// A reference that ends like a rank of another is not that other one.
func TestReferenceEndingLikeARankIsItsOwn(t *testing.T) {
	b := ledgertest.New(t)
	b.Load(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 1, 31, []ledgertest.BankEntry{{Day: 5, Cents: -2000, Ref: "A:2", Info: "shop"}}))
	_, r := b.Load(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 98000, 1, 31, []ledgertest.BankEntry{{Day: 5, Cents: -2000, Ref: "A", Info: "other"}}))
	if r.Accounts[0].Talent.String() != "960.00" {
		t.Fatalf("books = %s", r.Accounts[0].Talent.String())
	}
}

// A rank that an undo freed does not hide the one held above it, as long as the file has the rows.
func TestRankAboveAnUndoneOneIsFound(t *testing.T) {
	b := ledgertest.New(t)
	first := []ledgertest.BankEntry{{Day: 1, Cents: -1000, Ref: "X", Info: "fee"}}
	_, r := b.Load(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 1, 1, first))
	both := ledgertest.Camt(ledgertest.IbanJoint, 100000, 1, 5, append(first, ledgertest.BankEntry{Day: 5, Cents: -2000, Ref: "X", Info: "shop"}))
	p, _ := b.Load(b.Alice, both)
	ledgertest.Want(t, ledgertest.Decisions(p), "known", "new")
	b.Must(b.UndoImport(ctx, b.Alice, r.ID))
	ledgertest.Want(t, ledgertest.Decisions(b.PreviewFile(b.Alice, both)), "new", "known")
}
