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
	"github.com/fjacquet/talent/internal/store"
	"github.com/fjacquet/talent/statement"
)

// Invented data only.

const (
	ibanJoint = "CH9300762011623852957"
	ibanOther = "CH5604835012345678009"
)

type bankEntry struct {
	day   int // of January 2026
	cents int
	ref   string
	info  string
}

func francs(cents int) string {
	sign := ""
	if cents < 0 {
		sign, cents = "-", -cents
	}
	return fmt.Sprintf("%s%d.%02d", sign, cents/100, cents%100)
}

// camt writes a statement of the days from to to of a list of entries, with its true balances.
func camt(iban string, start, from, to int, all []bankEntry) []byte {
	balance := func(code string, cents int) string {
		sign := "CRDT"
		if cents < 0 {
			sign, cents = "DBIT", -cents
		}
		return fmt.Sprintf(`<Bal><Tp><CdOrPrtry><Cd>%s</Cd></CdOrPrtry></Tp><Amt Ccy="CHF">%s</Amt><CdtDbtInd>%s</CdtDbtInd></Bal>`,
			code, francs(cents), sign)
	}
	opening, closing, body := start, start, ""
	for _, e := range all {
		if e.day < from {
			opening += e.cents
		}
		if e.day <= to {
			closing += e.cents
		}
		if e.day < from || e.day > to {
			continue
		}
		sign, cents := "CRDT", e.cents
		if cents < 0 {
			sign, cents = "DBIT", -cents
		}
		body += fmt.Sprintf(`<Ntry><Amt Ccy="CHF">%s</Amt><CdtDbtInd>%s</CdtDbtInd><Sts>BOOK</Sts><BookgDt><Dt>2026-01-%02d</Dt></BookgDt>`+
			`<AcctSvcrRef>%s</AcctSvcrRef><AddtlNtryInf>%s</AddtlNtryInf></Ntry>`, francs(cents), sign, e.day, e.ref, e.info)
	}
	return []byte(fmt.Sprintf(`<?xml version="1.0"?><Document xmlns="urn:iso:std:iso:20022:tech:xsd:camt.053.001.04"><BkToCstmrStmt><Stmt>`+
		`<FrToDt><FrDtTm>2026-01-%02dT00:00:00</FrDtTm><ToDtTm>2026-01-%02dT23:59:59</ToDtTm></FrToDt>`+
		`<Acct><Id><IBAN>%s</IBAN></Id><Ccy>CHF</Ccy></Acct>%s%s%s</Stmt></BkToCstmrStmt></Document>`,
		from, to, iban, balance("OPBD", opening), balance("CLBD", closing), body))
}

func (b book) preview(who store.Who, data []byte) ledger.Preview {
	b.t.Helper()
	p, err := b.PreviewImport(ctx, who, ledger.ImportFile{Name: "file", Data: data})
	b.must(err)
	return p
}

// makeAccounts creates every unknown account of a preview.
func (b book) makeAccounts(who store.Who, p ledger.Preview) ledger.Preview {
	b.t.Helper()
	var in ledger.ImportChoices
	for _, a := range p.Accounts {
		if a.Account == nil {
			in.Accounts = append(in.Accounts, ledger.AccountChoice{Key: a.Key, Currency: a.Currency,
				Create: &ledger.NewAccount{Name: a.Suggested.Name, Type: a.Suggested.Type}})
		}
	}
	if len(in.Accounts) == 0 {
		return p
	}
	p, err := b.ChooseImport(ctx, who, in)
	b.must(err)
	return p
}

func (b book) choose(who store.Who, rows ...ledger.RowChoice) ledger.Preview {
	b.t.Helper()
	p, err := b.ChooseImport(ctx, who, ledger.ImportChoices{Rows: rows})
	b.must(err)
	return p
}

func (b book) commit(who store.Who, p ledger.Preview) ledger.ImportResult {
	b.t.Helper()
	r, err := b.CommitImport(ctx, who, p.Digest)
	b.must(err)
	return r
}

func (b book) load(who store.Who, data []byte) (ledger.Preview, ledger.ImportResult) {
	b.t.Helper()
	p := b.makeAccounts(who, b.preview(who, data))
	return p, b.commit(who, p)
}

// golden checks that the books hold at the end of each statement what the bank does.
func golden(t *testing.T, r ledger.ImportResult) {
	t.Helper()
	for _, a := range r.Accounts {
		if a.Bank.String() != a.Talent.String() {
			t.Fatalf("at %s the bank holds %s and the books %s", a.Date, a.Bank.String(), a.Talent.String())
		}
	}
}

func decisions(p ledger.Preview) (s []string) {
	for _, r := range p.Rows {
		s = append(s, strings.TrimSuffix(r.Decision+":"+r.Reason, ":"))
	}
	return s
}

func want(t *testing.T, got []string, expected ...string) {
	t.Helper()
	if !slices.Equal(got, expected) {
		t.Fatalf("got %q, want %q", got, expected)
	}
}

func (b book) count(who store.Who, account uuid.UUID) int {
	b.t.Helper()
	page, err := b.ListOperations(ctx, who, ledger.ListFilter{Account: &account})
	b.must(err)
	return page.Count
}

var january = []bankEntry{{2, -5000, "R1", "PMT CARTE SHOP ONE"}, {5, -10000, "R2", "PMT CARTE SHOP TWO"}, {20, 30000, "R3", "Wages"}}

func Test02SameFileTwice(t *testing.T) {
	b := newBook(t)
	file := camt(ibanJoint, 100000, 1, 31, january)
	p, r := b.load(b.Alice, file)
	want(t, decisions(p), "new", "new", "new")
	golden(t, r)
	account := *p.Accounts[0].Account
	if r.Added != 3 || len(r.Accounts) != 1 || b.balance(b.Alice, account) != "1150.00" || b.count(b.Alice, account) != 3 {
		t.Fatalf("first = %+v", r)
	}
	op := b.accounts(b.Alice)
	if a := find(t, op, account); a.IBANLast4 != "2957" || a.OpeningBalance.String() != "1000.00" || a.OpeningDate != "2026-01-01" {
		t.Fatalf("account = %+v", a)
	}
	p, r = b.load(b.Alice, file)
	want(t, decisions(p), "known", "known", "known")
	golden(t, r)
	if r.Added != 0 || r.Known != 3 || b.count(b.Alice, account) != 3 {
		t.Fatalf("second = %+v", r)
	}
	list, err := b.Imports(ctx, b.Alice)
	b.must(err)
	if len(list) != 2 || list[0].Known != 3 || list[1].Added != 3 {
		t.Fatalf("imports = %+v", list)
	}
	// Nothing was added by the second: undoing it takes nothing away, and frees nothing.
	b.must(b.UndoImport(ctx, b.Alice, list[0].ID))
	if b.count(b.Alice, account) != 3 {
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
			b := newBook(t)
			var accounts []uuid.UUID
			for _, f := range files {
				p, r := b.load(b.Alice, f)
				golden(t, r)
				for _, a := range p.Accounts {
					if !slices.Contains(accounts, *a.Account) {
						accounts = append(accounts, *a.Account)
					}
				}
			}
			var ids []uuid.UUID
			for _, a := range accounts {
				page, err := b.ListOperations(ctx, b.Alice, ledger.ListFilter{Account: &a})
				b.must(err)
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
	b := newBook(t)
	data, err := os.ReadFile("../../statement/testdata/camt053.xml")
	b.must(err)
	p := b.makeAccounts(b.Alice, b.preview(b.Alice, data))
	want(t, decisions(p), "new", "new", "ignored:pending", "rejected:amount", "rejected:date", "rejected:currency")
	if p.Rows[3].Text == "" || p.Counts["rejected"] != 3 || p.Accounts[0].Key != "•••• 2957" {
		t.Fatalf("preview = %+v", p)
	}
	r := b.commit(b.Alice, p)
	golden(t, r)
	// The grouped bankEntry keeps one line per payment.
	page, err := b.ListOperations(ctx, b.Alice, ledger.ListFilter{Account: p.Accounts[0].Account})
	b.must(err)
	if r.Added != 2 || r.Rejected != 3 || r.Ignored != 1 || len(page.Operations[0].Splits) != 2 || r.Uncategorised != 2 {
		t.Fatalf("result = %+v, %+v", r, page.Operations)
	}
}

func Test13TypedThenImportedExistsOnceAndKeepsItsCategory(t *testing.T) {
	b := newBook(t)
	b.load(b.Alice, camt(ibanJoint, 100000, 1, 1, nil))
	p := b.preview(b.Alice, camt(ibanJoint, 100000, 1, 31, january[:1]))
	account := *p.Accounts[0].Account
	in := b.spend(account, "-50.00")
	in.OperatedOn, in.Payee, in.Note = date("2026-01-01"), "The shop", "bread"
	typed := b.create(b.Alice, in)

	p, err := b.CurrentPreview(ctx, b.Alice)
	b.must(err)
	want(t, decisions(p), "link:match")
	if p.Rows[0].Targets[0].Operation == nil || *p.Rows[0].Targets[0].Operation != typed.ID {
		t.Fatalf("targets = %+v", p.Rows[0].Targets)
	}
	r := b.commit(b.Alice, p)
	golden(t, r)
	got := b.get(b.Alice, typed.ID)
	if r.Linked != 1 || r.Added != 0 || b.count(b.Alice, account) != 1 || *got.Splits[0].Category != b.Food || got.Note != "bread" ||
		got.Payee != "The shop" || got.Status != "cleared" || *got.OperatedOn != "2026-01-01" || *got.BookedOn != "2026-01-02" {
		t.Fatalf("linked = %+v", got)
	}
	// The link holds: neither unclear nor delete.
	_, err = b.Transition(ctx, b.Alice, got.ID, got.Version, "unclear")
	code(t, err, "operation_linked")
	_, err = b.DeleteOperation(ctx, b.Alice, got.ID, got.Version)
	code(t, err, "invalid_state")
	other := amount("CHF", "-51.00")
	_, err = b.UpdateOperation(ctx, b.Alice, got.ID, got.Version, ledger.OperationPatch{Amount: &other})
	code(t, err, "operation_linked")
	// Nor does its account go, or change currency, though it holds nothing but the line.
	code(t, b.DeleteAccount(ctx, b.Alice, account, false), "account_in_use")
	// An operation that goes leaves no line behind: undo first, then both may.
	eur := "EUR"
	_, err = b.UpdateAccount(ctx, b.Alice, account, ledger.AccountPatch{Currency: &eur})
	code(t, err, "currency_frozen")
}

func Test14TwoLanguagesAddNothing(t *testing.T) {
	b := newBook(t)
	en, err := os.ReadFile("../../statement/testdata/revolut_en.csv")
	b.must(err)
	fr, err := os.ReadFile("../../statement/testdata/revolut_fr.csv")
	b.must(err)
	_, r := b.load(b.Alice, en)
	golden(t, r)
	p, again := b.load(b.Alice, fr)
	golden(t, again)
	// The top-up is in other words, and is the same row.
	if again.Added != 0 || again.Known != r.Added || p.Counts["new"] != 0 {
		t.Fatalf("first %+v, second %+v %q", r, again, decisions(p))
	}
}

var csvLayout = []byte("Date;Libellé;Montant;Devise\n")

func bankCSV(rows ...string) []byte {
	return append(slices.Clone(csvLayout), strings.Join(rows, "\n")+"\n"...)
}

func (b book) previewCSV(who store.Who, data []byte) ledger.Preview {
	b.t.Helper()
	p := b.preview(who, data)
	if p.NeedsMapping == nil {
		return p
	}
	m := p.NeedsMapping.Mapping
	p, err := b.PreviewImport(ctx, who, ledger.ImportFile{Name: "bank.csv", Data: data, Mapping: &m})
	b.must(err)
	return p
}

func (b book) onto(who store.Who, p ledger.Preview, account uuid.UUID) ledger.Preview {
	b.t.Helper()
	p, err := b.ChooseImport(ctx, who, ledger.ImportChoices{Accounts: []ledger.AccountChoice{
		{Key: p.Accounts[0].Key, Currency: p.Accounts[0].Currency, Account: &account}}})
	b.must(err)
	return p
}

// A text that spells the escape of a NUL is a text like another.
func TestTextThatSpellsANul(t *testing.T) {
	b := newBook(t)
	p := b.onto(b.Alice, b.previewCSV(b.Alice, bankCSV(`02.01.2026;C:\new\u0000;-4.50;CHF`, "03.01.2026;Bread;-3.00;CHF")), b.Joint)
	if len(p.Rows) != 2 || !strings.Contains(p.Rows[0].Text, `\new\u0000`) {
		t.Fatalf("rows = %+v", p.Rows)
	}
}

func Test15TwoIdenticalLinesStayTwo(t *testing.T) {
	b := newBook(t)
	row := "02.01.2026;Coffee;-4.50;CHF"
	file := bankCSV(row, row, "03.01.2026;Bread;-3.00;CHF")
	p := b.preview(b.Alice, file)
	if p.NeedsMapping == nil || len(p.NeedsMapping.Header) != 4 || p.Digest != "" {
		t.Fatalf("an unknown layout = %+v", p)
	}
	if _, err := b.CurrentPreview(ctx, b.Alice); !errors.Is(err, ledger.ErrNotFound) {
		t.Fatalf("nothing is stored: %v", err)
	}
	p = b.onto(b.Alice, b.previewCSV(b.Alice, file), b.Joint)
	want(t, decisions(p), "new", "new", "new")
	b.commit(b.Alice, p)
	if b.balance(b.Alice, b.Joint) != "488.00" {
		t.Fatal(b.balance(b.Alice, b.Joint))
	}
	// The layout is remembered, and the account.
	p = b.preview(b.Alice, file)
	want(t, decisions(p), "known:edge_day", "known:edge_day", "known:edge_day")
	b.commit(b.Alice, p)
	// Three in a later file: one more.
	p = b.preview(b.Alice, bankCSV(row, row, row))
	want(t, decisions(p), "known:edge_day", "known:edge_day", "new")
	b.commit(b.Alice, p)
	if b.count(b.Alice, b.Joint) != 4 {
		t.Fatal(b.count(b.Alice, b.Joint))
	}
}

func Test18UndoingAnImportRestoresWhatItTouched(t *testing.T) {
	for _, how := range []string{"import", "last action"} {
		t.Run(how, func(t *testing.T) {
			b := newBook(t)
			b.load(b.Alice, camt(ibanJoint, 100000, 10, 10, nil))
			first := b.preview(b.Alice, camt(ibanJoint, 100000, 10, 10, nil))
			account := *first.Accounts[0].Account
			in := b.spend(account, "300.00")
			in.OperatedOn, in.Splits = date("2026-01-19"), nil
			typed := b.create(b.Alice, in)
			typed = b.get(b.Alice, typed.ID)

			// The file starts before the account: the opening moves back.
			file := camt(ibanJoint, 100000+15000, 1, 31, january)
			p, r := b.load(b.Alice, file)
			want(t, decisions(p), "new", "new", "link:match")
			golden(t, r)
			if how == "import" {
				b.must(b.UndoImport(ctx, b.Alice, r.ID))
				code(t, b.UndoImport(ctx, b.Alice, r.ID), "not_found")
			} else {
				next, err := b.NextUndo(ctx, b.Alice)
				b.must(err)
				if !next.Possible {
					t.Fatalf("next = %+v", next)
				}
				_, err = b.Undo(ctx, b.Alice, next.ActionRef)
				b.must(err)
			}
			got := b.get(b.Alice, typed.ID)
			a := find(t, b.accounts(b.Alice), account)
			if b.count(b.Alice, account) != 1 || got.Status != "entered" || got.BookedOn != nil || got.ClearedBy != nil ||
				*got.OperatedOn != "2026-01-19" || a.OpeningDate != "2026-01-10" || a.OpeningBalance.String() != "1000.00" {
				t.Fatalf("after = %+v, %+v", got, a)
			}
			// Importing the file again proposes it in full.
			p = b.preview(b.Alice, file)
			want(t, decisions(p), "new", "new", "link:match")
		})
	}
}

func TestOpeningMovesBackOnlyWithTheProofOfTheFile(t *testing.T) {
	b := newBook(t)
	_, r := b.load(b.Alice, camt(ibanJoint, 100000, 10, 31, january))
	golden(t, r)
	// Days 1 to 5 alone do not reach the opening of day 10: day 8 is missing.
	all := append(slices.Clone(january), bankEntry{8, -100, "R4", "Shop"})
	p := b.preview(b.Alice, camt(ibanJoint, 100100, 1, 5, all))
	want(t, decisions(p), "rejected:before_opening", "rejected:before_opening")
	_, r = b.load(b.Alice, camt(ibanJoint, 100100, 1, 31, all))
	golden(t, r)
	account := *p.Accounts[0].Account
	if a := find(t, b.accounts(b.Alice), account); a.OpeningDate != "2026-01-01" || r.Added != 3 {
		t.Fatalf("account = %+v, %+v", a, r)
	}
}

func Test28UndoIsRefusedOnceSomeoneChangedAnOperation(t *testing.T) {
	b := newBook(t)
	b.load(b.Alice, camt(ibanJoint, 100000, 1, 1, nil))
	p := b.preview(b.Alice, camt(ibanJoint, 100000, 1, 31, january))
	account := *p.Accounts[0].Account
	b.exec(b.Alice, "INSERT INTO account_access (space_id, account_id, user_id, level) VALUES ($1, $2, $3, 3)",
		b.Alice.Space, account, b.Bruno.User)
	r := b.commit(b.Alice, p)
	page, err := b.ListOperations(ctx, b.Bruno, ledger.ListFilter{Account: &account})
	b.must(err)
	note := "mine"
	b.patch(b.Bruno, page.Operations[0].ID, page.Operations[0].Version, ledger.OperationPatch{Note: &note})
	code(t, b.UndoImport(ctx, b.Alice, r.ID), "undo_changed")
	if b.count(b.Alice, account) != 3 {
		t.Fatal("something was removed")
	}
	// Another's import is not to be seen.
	code(t, b.UndoImport(ctx, b.Bruno, r.ID), "not_found")
}

func Test29OverlappingExportsNeitherOmitNorDouble(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 5))
	for round := range 6 {
		b := newBook(t)
		var all []bankEntry
		for i := range 30 {
			// Few amounts and days, so that identical rows are common.
			all = append(all, bankEntry{1 + r.IntN(28), -100 * (1 + r.IntN(3)), fmt.Sprintf("R%d", i), "Shop"})
		}
		slices.SortStableFunc(all, func(a, b bankEntry) int { return a.day - b.day })
		var files [][]byte
		for from := 1; from <= 28; {
			to := min(28, from+3+r.IntN(10))
			files = append(files, camt(ibanJoint, 100000, max(1, from-r.IntN(5)), to, all))
			from = to + 1
		}
		r.Shuffle(len(files), func(i, j int) { files[i], files[j] = files[j], files[i] })
		var account uuid.UUID
		// A file that does not reach the opening yet is given again, once the files between are in.
		for pending := files; len(pending) > 0; {
			var again [][]byte
			for _, f := range pending {
				p := b.makeAccounts(b.Alice, b.preview(b.Alice, f))
				var rows []ledger.RowChoice
				for _, row := range p.Rows {
					if row.Decision == "check" {
						t.Fatalf("round %d: a question on %+v", round, row)
					}
				}
				if len(rows) > 0 {
					p = b.choose(b.Alice, rows...)
				}
				res := b.commit(b.Alice, p)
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
			end += e.cents
		}
		for _, f := range files {
			_, res := b.load(b.Alice, f)
			golden(t, res)
			if res.Added != 0 {
				t.Fatalf("round %d: added again: %+v", round, res)
			}
		}
		if b.count(b.Alice, account) != len(all) || b.balance(b.Alice, account) != francs(end) {
			t.Fatalf("round %d: %d operations, %s", round, b.count(b.Alice, account), b.balance(b.Alice, account))
		}
	}
}

func Test31TwoImportsOfOneFileCountEachRowOnce(t *testing.T) {
	b := newBook(t)
	b.load(b.Alice, camt(ibanJoint, 100000, 1, 1, nil))
	file := camt(ibanJoint, 100000, 1, 31, january)
	p := b.preview(b.Alice, file)
	account := *p.Accounts[0].Account
	b.exec(b.Alice, "INSERT INTO account_access (space_id, account_id, user_id, level) VALUES ($1, $2, $3, 3)",
		b.Alice.Space, account, b.Bruno.User)
	whos := []store.Who{b.Alice, b.Bruno}
	digests := []string{p.Digest, b.preview(b.Bruno, file).Digest}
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
	code(t, errs[1-loser], "")
	code(t, errs[loser], "preview_changed")
	var conflict *ledger.ErrConflict
	if !errors.As(errs[loser], &conflict) {
		t.Fatal(errs[loser])
	}
	want(t, decisions(conflict.Current.(ledger.Preview)), "known", "known", "known")
	if b.count(b.Alice, account) != 3 {
		t.Fatal(b.count(b.Alice, account))
	}
}

func TestOtherHalfOfATransfer(t *testing.T) {
	b := newBook(t)
	out := []bankEntry{{5, -20000, "A1", "Order"}}
	in := []bankEntry{{6, 20000, "B1", "Order"}}
	b.load(b.Alice, camt(ibanJoint, 100000, 1, 31, out))
	// The other file: the same amount the other way, and nothing that names a category.
	p := b.makeAccounts(b.Alice, b.preview(b.Alice, camt(ibanOther, 0, 1, 31, in)))
	want(t, decisions(p), "check:same_amount")
	_, err := b.CommitImport(ctx, b.Alice, p.Digest)
	code(t, err, "import_unresolved")
	p = b.choose(b.Alice, ledger.RowChoice{Position: 1, Choice: ledger.Choice{Transfer: p.Rows[0].Targets[0].Operation}})
	r := b.commit(b.Alice, p)
	golden(t, r)
	op := b.get(b.Alice, *p.Rows[0].Targets[0].Operation)
	if op.Transfer == nil || op.Transfer.State != "complete" || r.Awaiting != 0 {
		t.Fatalf("op = %+v", op)
	}
	b.must(b.UndoImport(ctx, b.Alice, r.ID))
	if op = b.get(b.Alice, op.ID); op.Transfer != nil {
		t.Fatalf("still a transfer: %+v", op)
	}
}

func TestCardPaymentAwaitsThenTakesItsOtherHalf(t *testing.T) {
	b := newBook(t)
	card, err := os.ReadFile("../../statement/testdata/viseca.csv")
	b.must(err)
	p, r := b.load(b.Alice, card)
	// T2 pays the card, T8 too and names no card: there are two cards, so it stays apart.
	if r.Awaiting != 2 || len(p.Accounts) != 3 {
		t.Fatalf("result = %+v, accounts = %+v", r, p.Accounts)
	}
	// The debit of the bank finds the awaiting half.
	p = b.makeAccounts(b.Alice, b.preview(b.Alice, camt(ibanJoint, 100000, 1, 31, []bankEntry{{5, -20000, "A1", "Order"}})))
	want(t, decisions(p), "new:other_half")
	r = b.commit(b.Alice, p)
	golden(t, r)
	page, err := b.ListOperations(ctx, b.Alice, ledger.ListFilter{Account: p.Accounts[0].Account})
	b.must(err)
	if page.Operations[0].Transfer == nil || page.Operations[0].Transfer.State != "complete" {
		t.Fatalf("op = %+v", page.Operations[0])
	}
}

func TestCategoryOfAnImportedRow(t *testing.T) {
	b := newBook(t)
	_, err := b.ImportKnown(ctx, b.Alice, ledger.KnownFiles{Debtors: "Shop One: Food"})
	b.must(err)
	p := b.makeAccounts(b.Alice, b.preview(b.Alice, camt(ibanJoint, 100000, 1, 31, january)))
	if p.Rows[0].Category == nil || *p.Rows[0].Category != b.Food || p.Rows[1].Category != nil {
		t.Fatalf("rows = %+v", p.Rows)
	}
	payee := "Baker"
	p = b.choose(b.Alice,
		ledger.RowChoice{Position: 1, Choice: ledger.Choice{Category: ledger.Set[uuid.UUID](nil)}},
		ledger.RowChoice{Position: 2, Choice: ledger.Choice{Category: ledger.Set(&b.Fees), Payee: &payee}},
		ledger.RowChoice{Position: 3, Choice: ledger.Choice{Ignore: true}})
	if p.Rows[0].Category != nil || *p.Rows[1].Category != b.Fees || p.Rows[1].Payee != "Baker" {
		t.Fatalf("rows = %+v", p.Rows)
	}
	r := b.commit(b.Alice, p)
	if r.Added != 2 || r.Ignored != 1 || r.Uncategorised != 1 {
		t.Fatalf("result = %+v", r)
	}
	// The last category of a payee comes back.
	p = b.preview(b.Alice, camt(ibanJoint, 100000, 6, 31, []bankEntry{{25, -700, "R9", "PMT CARTE BAKER"}}))
	if p.Rows[0].Category == nil || *p.Rows[0].Category != b.Fees {
		t.Fatalf("row = %+v", p.Rows[0])
	}
}

// The number of a card terminal, which the name of the payee leaves out, is found by what the bank wrote.
func TestSearchReadsWhatTheBankWrote(t *testing.T) {
	b := newBook(t)
	p, _ := b.load(b.Alice, camt(ibanJoint, 100000, 1, 31, []bankEntry{{2, -5000, "R1", "PMT CARTE COOP-2231 MONTREUX"}, {3, -900, "R3", "PMT CARTE SHELL 45210"}, {5, -700, "R2", "PMT CARTE BAKER"}}))
	if p.Rows[0].Payee != "Coop-2231 Montreux" {
		t.Fatalf("payee = %q", p.Rows[0].Payee)
	}
	found := func(who store.Who, text string) int {
		page, err := b.ListOperations(ctx, who, ledger.ListFilter{Text: text})
		b.must(err)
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
	b := newBook(t)
	b.load(b.Alice, camt(ibanJoint, 100000, 1, 31, january[:1]))
	again := camt(ibanJoint, 100000, 1, 31, []bankEntry{january[0], {25, -700, "R1", "Other"}})
	p, r := b.load(b.Alice, again)
	want(t, decisions(p), "known", "new")
	golden(t, r)
	p = b.preview(b.Alice, again)
	want(t, decisions(p), "known", "known")
}

func TestAnotherSourceIsAskedNotDoubled(t *testing.T) {
	b := newBook(t)
	p := b.onto(b.Alice, b.previewCSV(b.Alice, bankCSV("02.01.2026;Shop One;-50.00;CHF")), b.Joint)
	b.commit(b.Alice, p)
	p = b.onto(b.Alice, b.preview(b.Alice, camt(ibanOther, 50000, 1, 31, january[:1])), b.Joint)
	want(t, decisions(p), "check:other_source")
}

func TestImportsKnowNothingOfWhatTheCallerDoesNotEdit(t *testing.T) {
	b := newBook(t)
	// Alice has an account with this IBAN, and an operation that would match.
	_, r := b.load(b.Alice, camt(ibanJoint, 100000, 1, 31, january))
	secret := r.Accounts[0].Account
	b.create(b.Alice, b.spend(b.Private, "-50.00"))
	for name, grant := range map[string]int{"no right": 0, "reader": 2} {
		t.Run(name, func(t *testing.T) {
			if grant > 0 {
				b.exec(b.Alice, "INSERT INTO account_access (space_id, account_id, user_id, level) VALUES ($1, $2, $3, $4)",
					b.Alice.Space, secret, b.Bruno.User, grant)
			}
			p := b.preview(b.Bruno, camt(ibanJoint, 100000, 1, 31, january))
			if p.Accounts[0].Account != nil {
				t.Fatalf("account = %+v", p.Accounts[0])
			}
			want(t, decisions(p), "new", "new", "new")
			for _, row := range p.Rows {
				if len(row.Targets) > 0 {
					t.Fatalf("target = %+v", row.Targets)
				}
			}
			_, err := b.ChooseImport(ctx, b.Bruno, ledger.ImportChoices{Accounts: []ledger.AccountChoice{
				{Key: p.Accounts[0].Key, Currency: "CHF", Account: &secret}}})
			code(t, err, "not_found")
			_, err = b.CommitImport(ctx, b.Bruno, p.Digest)
			code(t, err, "import_unresolved")
		})
	}
	// A preview is its author's.
	b.must(b.DropPreview(ctx, b.Bruno))
	if _, err := b.CurrentPreview(ctx, b.Chloe); !errors.Is(err, ledger.ErrNotFound) {
		t.Fatal(err)
	}
	if list, err := b.Imports(ctx, b.Bruno); err != nil || len(list) != 0 {
		t.Fatal(list, err)
	}
}

func TestImportRowCap(t *testing.T) {
	b := newBook(t)
	list := make([]bankEntry, 5001)
	for i := range list {
		list[i] = bankEntry{1, -100, fmt.Sprintf("R%d", i), "shop"}
	}
	_, err := b.PreviewImport(ctx, b.Alice, ledger.ImportFile{Name: "f", Data: camt(ibanJoint, 0, 1, 31, list)})
	var rule *ledger.ErrRule
	if !errors.As(err, &rule) || rule.Code != "too_large" {
		t.Fatalf("err = %v", err)
	}
	b.preview(b.Alice, camt(ibanJoint, 0, 1, 31, list[:5000]))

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
	b := newBook(t)
	old := bankEntry{5, -2000, "X", "shop"}
	all := []bankEntry{{1, -1000, "X", "fee"}, old}
	b.load(b.Alice, camt(ibanJoint, 100000, 5, 5, all)) // the 5th alone
	p, r := b.load(b.Alice, camt(ibanJoint, 100000, 1, 5, all))
	want(t, decisions(p), "new", "known")
	golden(t, r)
	want(t, decisions(b.preview(b.Alice, camt(ibanJoint, 100000, 1, 5, all))), "known", "known")
}

// Three rows of one reference, two of them equal in amount and day, then read again in another order.
func TestOneReferenceForThreeRowsIsHeldInAnyOrder(t *testing.T) {
	b := newBook(t)
	twin, other := bankEntry{5, -2000, "X", "shop"}, bankEntry{1, -1000, "X", "fee"}
	p, r := b.load(b.Alice, camt(ibanJoint, 100000, 1, 5, []bankEntry{twin, other, twin}))
	want(t, decisions(p), "new", "new", "new")
	golden(t, r)
	for _, order := range [][]bankEntry{{twin, other, twin}, {other, twin, twin}, {twin, twin, other}} {
		want(t, decisions(b.preview(b.Alice, camt(ibanJoint, 100000, 1, 5, order))), "known", "known", "known")
	}
	// A row held without a bank link still says so.
	b.exec(b.Alice, "DELETE FROM allocation WHERE line_id IN (SELECT id FROM bank_line WHERE amount = -10)")
	want(t, decisions(b.preview(b.Alice, camt(ibanJoint, 100000, 1, 5, []bankEntry{twin, other, twin}))), "known", "known:unlinked", "known")
}

// A reference that ends like a rank of another is not that other one.
func TestReferenceEndingLikeARankIsItsOwn(t *testing.T) {
	b := newBook(t)
	b.load(b.Alice, camt(ibanJoint, 100000, 1, 31, []bankEntry{{5, -2000, "A:2", "shop"}}))
	_, r := b.load(b.Alice, camt(ibanJoint, 98000, 1, 31, []bankEntry{{5, -2000, "A", "other"}}))
	if r.Accounts[0].Talent.String() != "960.00" {
		t.Fatalf("books = %s", r.Accounts[0].Talent.String())
	}
}

// A rank that an undo freed does not hide the one held above it, as long as the file has the rows.
func TestRankAboveAnUndoneOneIsFound(t *testing.T) {
	b := newBook(t)
	first := []bankEntry{{1, -1000, "X", "fee"}}
	_, r := b.load(b.Alice, camt(ibanJoint, 100000, 1, 1, first))
	both := camt(ibanJoint, 100000, 1, 5, append(first, bankEntry{5, -2000, "X", "shop"}))
	p, _ := b.load(b.Alice, both)
	want(t, decisions(p), "known", "new")
	b.must(b.UndoImport(ctx, b.Alice, r.ID))
	want(t, decisions(b.preview(b.Alice, both)), "new", "known")
}
