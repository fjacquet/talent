package imports_test

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/fjacquet/go-bankfiles/statement"
	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/imports"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/store"
)

// Taking over the history of another application, then the statements over it. Invented data only.

func categoryName(b ledgertest.Book, id uuid.UUID) string {
	b.T.Helper()
	list, err := b.Names.Categories(ctx, b.Alice)
	b.Must(err)
	for _, c := range list {
		if c.ID == id {
			return c.Name
		}
	}
	return ""
}

// fiveYears is sixty months with amounts that come back every month, several on one day.
func fiveYears() (all []ledgertest.Past, months []string) {
	r := rand.New(rand.NewPCG(7, 24))
	for m := range 60 {
		month := time.Date(2021, time.Month(1+m), 1, 0, 0, 0, 0, time.UTC).Format("2006-01")
		months = append(months, month)
		add := func(day, cents int, label, category string) {
			all = append(all, ledgertest.Past{Date: fmt.Sprintf("%s-%02d", month, day), Cents: cents, Label: label, Category: category})
		}
		add(1, -180000, "Rent", "Housing")
		add(25, 520000, "Wages", "Salary")
		add(3, -5000, "Phone", "Bills")
		// The same amount several times, on one day and on neighbouring ones.
		for range 2 + r.IntN(3) {
			add(10, -450, "Coffee", "Food")
		}
		for range 3 {
			add(12+r.IntN(5), -2000, "Fuel", "Car")
		}
	}
	return all, months
}

// Test 24, the history: after the export of the other application then the statements, each operation
// is there once and keeps its category. Test 1: each month, the balance is that of the statement.
func Test24HistoryThenStatements_Test01MonthlyBalances(t *testing.T) {
	b := ledgertest.New(t)
	all, months := fiveYears()
	account := b.BankAccount("Joint", ledgertest.IbanJoint, 1_000_000, "2020-12-01")
	// The history in one file, its rows in any order; the bank dates one in ten a day later.
	shuffled := slices.Clone(all)
	rand.New(rand.NewPCG(1, 2)).Shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
	p := b.Into(b.Alice, b.HistoryPreview(b.Alice, ledgertest.HistoryFile(shuffled)), map[string]uuid.UUID{"Courant": account})
	if p.Counts["new"] != len(all) || p.Counts["check"] != 0 || p.Counts["rejected"] != 0 {
		t.Fatalf("history counts = %v of %d", p.Counts, len(all))
	}
	r := b.Commit(b.Alice, p)
	if r.Added != len(all) {
		t.Fatalf("history = %+v", r)
	}
	bank := slices.Clone(all)
	for i := range bank {
		if i%10 == 0 && !strings.HasSuffix(bank[i].Date, "25") && !strings.HasSuffix(bank[i].Date, "01") {
			day, _ := time.Parse(time.DateOnly, bank[i].Date)
			bank[i].Date = day.AddDate(0, 0, 1).Format(time.DateOnly)
		}
	}
	// The monthly files come in any order, and are sorted by their period before anything is written.
	var files [][]byte
	for _, month := range months {
		files = append(files, ledgertest.Monthly(ledgertest.IbanJoint, month, 1_000_000, bank))
	}
	rand.New(rand.NewPCG(3, 4)).Shuffle(len(files), func(i, j int) { files[i], files[j] = files[j], files[i] })
	from := map[string][]byte{}
	for _, f := range files {
		p, err := b.Imports.PreviewImport(ctx, b.Alice, imports.ImportFile{Name: "f", Data: f, Peek: true})
		b.Must(err)
		from[p.From] = f
	}
	linked := 0
	for _, day := range slices.Sorted(maps.Keys(from)) {
		month := day[:7]
		p := b.PreviewFile(b.Alice, from[day])
		if p.Counts["check"] != 0 || p.Counts["new"] != 0 {
			t.Fatalf("%s: %v %q", month, p.Counts, ledgertest.Decisions(p))
		}
		r := b.Commit(b.Alice, p)
		linked += r.Linked
		if len(r.Accounts) != 1 {
			t.Fatalf("%s: no balance compared", month)
		}
		ledgertest.Golden(t, r)
	}
	if linked != len(all) {
		t.Fatalf("linked %d of %d", linked, len(all))
	}
	ops := b.OperationsOf(b.Alice, account)
	if len(ops) != len(all) {
		t.Fatalf("%d operations for %d movements", len(ops), len(all))
	}
	// Each keeps the category it came with.
	got, expected := map[string]int{}, map[string]int{}
	for _, o := range ops {
		got[fmt.Sprintf("%s %s", o.Amount.String(), categoryName(b, *o.Splits[0].Category))]++
	}
	for _, x := range all {
		expected[fmt.Sprintf("%s %s", ledgertest.Francs(x.Cents), x.Category)]++
	}
	for k, n := range expected {
		if got[k] != n {
			t.Fatalf("%s: %d instead of %d", k, got[k], n)
		}
	}
	check, err := b.Imports.HistoryCheck(ctx, b.Alice)
	b.Must(err)
	if len(check) != 1 || check[0].Account != account || len(check[0].Months) != 60 {
		t.Fatalf("check = %d accounts", len(check))
	}
	for _, m := range check[0].Months {
		if m.Missing || m.Unmatched != 0 || m.Bank == nil || m.Bank.String() != m.Talent.String() {
			t.Fatalf("month = %+v", m)
		}
	}
	// The history given again adds nothing.
	p = b.HistoryPreview(b.Alice, ledgertest.HistoryFile(all))
	if p.Counts["new"] != 0 || p.Counts["check"] != 0 || p.Counts["known"] != len(all) {
		t.Fatalf("history again = %v", p.Counts)
	}
}

func TestHistoryEntriesAreLinkedInLots(t *testing.T) {
	entry := func(day, cents int) ledgertest.Past {
		return ledgertest.Past{Date: fmt.Sprintf("2026-01-%02d", day), Cents: cents, Label: "x"}
	}
	// decided imports the history, previews the statement and gives the decisions of its rows.
	decided := func(t *testing.T, entries, bank []ledgertest.Past) []string {
		b := ledgertest.New(t)
		account := b.BankAccount("Joint", ledgertest.IbanJoint, 100_000, "2025-12-01")
		b.Commit(b.Alice, b.Into(b.Alice, b.HistoryPreview(b.Alice, ledgertest.HistoryFile(entries)), map[string]uuid.UUID{"Courant": account}))
		return ledgertest.Decisions(b.PreviewFile(b.Alice, ledgertest.Monthly(ledgertest.IbanJoint, "2026-01", 100_000, bank)))
	}
	t.Run("equal dates", func(t *testing.T) {
		list := []ledgertest.Past{entry(10, -500), entry(10, -500), entry(12, -500)}
		ledgertest.Want(t, decided(t, list, list), "link:match", "link:match", "link:match")
	})
	t.Run("nearest date when as many", func(t *testing.T) {
		ledgertest.Want(t, decided(t, []ledgertest.Past{entry(10, -500), entry(11, -500)}, []ledgertest.Past{entry(12, -500), entry(13, -500)}),
			"link:match", "link:match")
	})
	t.Run("not as many", func(t *testing.T) {
		ledgertest.Want(t, decided(t, []ledgertest.Past{entry(10, -500), entry(11, -500), entry(11, -500)}, []ledgertest.Past{entry(12, -500), entry(13, -500)}),
			"check:several", "check:several")
	})
	t.Run("more lines than entries", func(t *testing.T) {
		ledgertest.Want(t, decided(t, []ledgertest.Past{entry(10, -500)}, []ledgertest.Past{entry(10, -500), entry(10, -500)}), "check:several", "check:several")
	})
	t.Run("too far is new", func(t *testing.T) {
		ledgertest.Want(t, decided(t, []ledgertest.Past{entry(10, -500)}, []ledgertest.Past{entry(20, -500)}), "new")
	})
}

// A CSV export of the bank after a statement, over a history: the entry still free is linked and not
// asked as coming from another source, and the movement the statement already holds is not added again.
func TestHistoryThenStatementThenCSVOfTheBank(t *testing.T) {
	b := ledgertest.New(t)
	account := b.BankAccount("Joint", ledgertest.IbanJoint, 100_000, "2025-12-01")
	ids := map[string]uuid.UUID{"Courant": account}
	entries := []ledgertest.Past{{Date: "2026-01-10", Cents: -500, Label: "x"}, {Date: "2026-01-11", Cents: -500, Label: "y"}}
	b.Commit(b.Alice, b.Into(b.Alice, b.HistoryPreview(b.Alice, ledgertest.HistoryFile(entries)), ids))
	b.Commit(b.Alice, b.PreviewFile(b.Alice, ledgertest.Monthly(ledgertest.IbanJoint, "2026-01", 100_000, entries[:1])))
	m := statement.Mapping{Encoding: "utf-8", Separator: ";", Header: true, Date: 1, Amount: 2, Text: 3,
		DateFormat: "2006-01-02", Decimal: ".", Money: "CHF"}
	p, err := b.Imports.PreviewImport(ctx, b.Alice, imports.ImportFile{Name: "bank.csv", Mapping: &m,
		Data: []byte("Date;Amount;Text\n2026-01-10;-5.00;BANK x\n2026-01-11;-5.00;BANK y\n")})
	b.Must(err)
	p = b.Into(b.Alice, p, map[string]uuid.UUID{p.Accounts[0].Key: account})
	ledgertest.Want(t, ledgertest.Decisions(p), "check:other_source", "link:match")
}

func TestHistoryTransferSplitNoteAndCategories(t *testing.T) {
	b := ledgertest.New(t)
	ids := map[string]uuid.UUID{"Courant": b.BankAccount("Joint", ledgertest.IbanJoint, 0, "2025-12-01"),
		"Epargne": b.BankAccount("Epargne", ledgertest.IbanOther, 0, "2025-12-01")}
	list := []ledgertest.Past{
		{Date: "2026-01-05", Cents: -10000, Label: "To savings"},
		{Date: "2026-01-05", Cents: 10000, Account: "Epargne", Label: "From current"},
		{Date: "2026-01-06", Cents: -3000, Label: "Market", Category: "Food", Number: "12"},
		{Date: "2026-01-06", Cents: -700, Label: "Market", Category: "Flowers", Note: "for her", Number: "12"},
		{Date: "2026-01-07", Cents: -900, Label: "Kiosk", Category: "Newspapers", Note: "weekly"},
		// Opposite amounts that their categories tell apart are no transfer.
		{Date: "2026-01-08", Cents: -5000, Label: "Gift", Category: "Gifts"},
		{Date: "2026-01-08", Cents: 5000, Account: "Epargne", Label: "Interest", Category: "Interest"},
	}
	p := b.Into(b.Alice, b.HistoryPreview(b.Alice, ledgertest.HistoryFile(list)), ids)
	if len(p.Rows) != 6 || p.Counts["new"] != 6 || p.Counts["rejected"] != 0 {
		t.Fatalf("counts = %v %q", p.Counts, ledgertest.Decisions(p))
	}
	named := map[string]bool{}
	for _, c := range p.Categories {
		named[c.Name] = c.New
	}
	// "Food" is there already; the others would be made, and one is refused.
	if len(named) != 5 || named["Food"] || !named["Flowers"] || !named["Newspapers"] {
		t.Fatalf("categories = %+v", p.Categories)
	}
	before, err := b.Names.Categories(ctx, b.Alice)
	b.Must(err)
	p, err = b.Imports.ChooseImport(ctx, b.Alice, imports.ImportChoices{Categories: []imports.CategoryChoice{
		{Name: "Newspapers", Category: entries.Set[uuid.UUID](nil)}, {Name: "Gifts", Category: entries.Set(&b.Fees)}}})
	b.Must(err)
	b.Commit(b.Alice, p)
	after, err := b.Names.Categories(ctx, b.Alice)
	b.Must(err)
	if len(after) != len(before)+2 {
		t.Fatalf("made %d categories, want Flowers and Interest", len(after)-len(before))
	}
	byLabel := map[string]entries.Operation{}
	for _, id := range ids {
		for _, o := range b.OperationsOf(b.Alice, id) {
			byLabel[o.Payee] = o
		}
	}
	out, in := byLabel["To savings"], byLabel["From current"]
	if out.Splits[0].Transfer == nil || in.Splits[0].Transfer == nil || *out.Splits[0].Transfer != *in.Splits[0].Transfer {
		t.Fatalf("no transfer: %+v %+v", out.Splits, in.Splits)
	}
	market := byLabel["Market"]
	if len(market.Splits) != 2 || market.Amount.String() != "-37.00" || categoryName(b, *market.Splits[1].Category) != "Flowers" ||
		market.Splits[1].Note != "for her" {
		t.Fatalf("split = %+v", market)
	}
	kiosk := byLabel["Kiosk"]
	if kiosk.Splits[0].Category != nil || kiosk.Note != "weekly" {
		t.Fatalf("kiosk = %+v", kiosk)
	}
	if byLabel["Gift"].Splits[0].Category == nil || *byLabel["Gift"].Splits[0].Category != b.Fees {
		t.Fatalf("gift = %+v", byLabel["Gift"])
	}
	// Remembered for the next file: nothing to answer again, nothing made twice.
	p = b.HistoryPreview(b.Alice, ledgertest.HistoryFile([]ledgertest.Past{{Date: "2026-02-01", Cents: -100, Label: "Kiosk", Category: "Newspapers"},
		{Date: "2026-02-01", Cents: -200, Label: "Gift", Category: "Gifts"}}))
	p = b.Into(b.Alice, p, ids)
	for _, c := range p.Categories {
		if c.New || c.Name == "Gifts" && (c.Category == nil || *c.Category != b.Fees) || c.Name == "Newspapers" && c.Category != nil {
			t.Fatalf("not remembered: %+v", c)
		}
	}
}

// The family keeps accounts in several currencies and the file names none: the columns come back as
// they were answered, history and all, to be confirmed.
func TestHistoryLayoutIsRemembered(t *testing.T) {
	b := ledgertest.New(t)
	ids := map[string]uuid.UUID{"Courant": b.BankAccount("Joint", ledgertest.IbanJoint, 0, "2025-12-01")}
	b.Commit(b.Alice, b.Into(b.Alice, b.HistoryPreview(b.Alice, ledgertest.HistoryFile([]ledgertest.Past{{Date: "2026-01-05", Cents: -100, Label: "a"}})), ids))
	p := b.PreviewFile(b.Alice, ledgertest.HistoryFile([]ledgertest.Past{{Date: "2026-02-05", Cents: -100, Label: "a"}}))
	if p.NeedsMapping == nil || p.NeedsMapping.Mapping != ledgertest.HistoryMapping {
		t.Fatalf("preview = %+v", p.NeedsMapping)
	}
	// Proposed for a file of an unknown layout that has a category column.
	fresh := ledgertest.New(t)
	q := fresh.PreviewFile(fresh.Alice, ledgertest.HistoryFile([]ledgertest.Past{{Date: "2026-02-05", Cents: -100, Label: "a"}}))
	if q.NeedsMapping == nil || !q.NeedsMapping.Mapping.History {
		t.Fatalf("mapping = %+v", q.NeedsMapping)
	}
}

// What the books hold already is asked, never counted twice nor dropped.
func TestHistoryOverOperationsOfTheBooks(t *testing.T) {
	b := ledgertest.New(t)
	account := b.BankAccount("Joint", ledgertest.IbanJoint, 100_000, "2025-12-01")
	b.Enter(account, "-5.00", "2026-01-10", "2026-01-10")
	p := b.Into(b.Alice, b.HistoryPreview(b.Alice, ledgertest.HistoryFile([]ledgertest.Past{{Date: "2026-01-10", Cents: -500, Label: "x"},
		{Date: "2026-01-10", Cents: -500, Label: "x"}})), map[string]uuid.UUID{"Courant": account})
	ledgertest.Want(t, ledgertest.Decisions(p), "check:in_books", "check:in_books")
	if _, err := b.Imports.CommitImport(ctx, b.Alice, p.Digest, false); err == nil {
		t.Fatal("written with a doubt")
	}
}

func TestHistoryIsTakenBack(t *testing.T) {
	b := ledgertest.New(t)
	account := b.BankAccount("Joint", ledgertest.IbanJoint, 100_000, "2025-12-01")
	ids := map[string]uuid.UUID{"Courant": account}
	list := []ledgertest.Past{{Date: "2026-01-05", Cents: -100, Label: "a"}}
	r := b.Commit(b.Alice, b.Into(b.Alice, b.HistoryPreview(b.Alice, ledgertest.HistoryFile(list)), ids))
	b.Must(b.Imports.UndoImport(ctx, b.Alice, r.ID))
	if n := b.OperationCount(b.Alice, account); n != 0 {
		t.Fatalf("%d operations left", n)
	}
	ledgertest.Want(t, ledgertest.Decisions(b.Into(b.Alice, b.HistoryPreview(b.Alice, ledgertest.HistoryFile(list)), ids)), "new")
}

func TestHistoryCheckShowsWhatIsMissing(t *testing.T) {
	b := ledgertest.New(t)
	account := b.BankAccount("Joint", ledgertest.IbanJoint, 100_000, "2025-12-01")
	list := []ledgertest.Past{{Date: "2026-01-05", Cents: -100, Label: "a"}, {Date: "2026-01-09", Cents: -999, Label: "only in the history"},
		{Date: "2026-02-05", Cents: -200, Label: "b"}, {Date: "2026-03-05", Cents: -300, Label: "c"}}
	b.Commit(b.Alice, b.Into(b.Alice, b.HistoryPreview(b.Alice, ledgertest.HistoryFile(list)), map[string]uuid.UUID{"Courant": account}))
	bank := []ledgertest.Past{list[0], list[2], list[3]}
	b.Commit(b.Alice, b.PreviewFile(b.Alice, ledgertest.Monthly(ledgertest.IbanJoint, "2026-01", 100_000, bank)))
	b.Commit(b.Alice, b.PreviewFile(b.Alice, ledgertest.Monthly(ledgertest.IbanJoint, "2026-03", 100_000, bank)))
	check, err := b.Imports.HistoryCheck(ctx, b.Alice)
	b.Must(err)
	months := check[0].Months
	if len(months) != 3 || months[0].Month != "2026-01" || months[0].Unmatched != 1 || months[0].Bank.String() == months[0].Talent.String() ||
		!months[1].Missing || months[1].Bank != nil || months[2].Missing || months[2].Unmatched != 0 {
		t.Fatalf("months = %+v", months)
	}
	page, err := b.Entries.ListOperations(ctx, b.Alice, entries.ListFilter{Account: &account, Only: "unmatched",
		From: "2026-01-01", To: "2026-01-31"})
	b.Must(err)
	if page.Count != 1 || page.Operations[0].Amount.String() != "-9.99" {
		t.Fatalf("unmatched = %+v", page.Operations)
	}
}

// Nothing of an account out of reach shows, in a match, a count, a refusal or the control screen.
func TestHistoryKeepsPrivateAccountsApart(t *testing.T) {
	b := ledgertest.New(t)
	private := b.BankAccount("Secret", ledgertest.IbanJoint, 100_000, "2025-12-01")
	list := []ledgertest.Past{{Date: "2026-01-05", Cents: -100, Label: "hidden"}}
	b.Commit(b.Alice, b.Into(b.Alice, b.HistoryPreview(b.Alice, ledgertest.HistoryFile(list)), map[string]uuid.UUID{"Courant": private}))
	check, err := b.Imports.HistoryCheck(ctx, b.Bruno)
	b.Must(err)
	if len(check) != 0 {
		t.Fatalf("check = %+v", check)
	}
	own, err := b.Accounts.CreateAccount(ctx, b.Bruno, accounts.AccountInput{Name: "Own", Type: "current", Currency: "CHF",
		OpeningBalance: ledgertest.Amount("CHF", "0"), OpeningDate: "2025-12-01"})
	b.Must(err)
	p := b.HistoryPreview(b.Bruno, ledgertest.HistoryFile(list))
	p = b.Into(b.Bruno, p, map[string]uuid.UUID{"Courant": own.ID})
	ledgertest.Want(t, ledgertest.Decisions(p), "new")
	page, err := b.Entries.ListOperations(ctx, b.Bruno, entries.ListFilter{Only: "unmatched"})
	b.Must(err)
	if page.Count != 0 {
		t.Fatal("sees the entries of another")
	}
}

// Several files are sorted by their period before anything is written.
func TestPeekGivesThePeriodAndWritesNothing(t *testing.T) {
	b := ledgertest.New(t)
	for _, data := range [][]byte{ledgertest.Monthly(ledgertest.IbanJoint, "2026-02", 0, nil), ledgertest.HistoryFile([]ledgertest.Past{{Date: "2026-02-01", Cents: -1}, {Date: "2026-02-28", Cents: -1}})} {
		p, err := b.Imports.PreviewImport(ctx, b.Alice, imports.ImportFile{Name: "f", Data: data, Peek: true})
		b.Must(err)
		if p.From != "2026-02-01" || p.To != "2026-02-28" || p.ID != uuid.Nil() {
			t.Fatalf("peek = %+v", p)
		}
	}
	if _, err := b.Imports.CurrentPreview(ctx, b.Alice); err == nil {
		t.Fatal("a preview was kept")
	}
}

// The account made from the history, with the balance typed for its first day, then found again by its
// name's account at the first statement: the balances are those of the bank.
func TestHistoryMakesItsAccount(t *testing.T) {
	b := ledgertest.New(t)
	entries := []ledgertest.Past{{Date: "2026-01-05", Cents: -100, Label: "a"}, {Date: "2026-02-05", Cents: -200, Label: "b"}}
	p := b.HistoryPreview(b.Alice, ledgertest.HistoryFile(entries))
	a := p.Accounts[0]
	if a.Key != "Courant" || a.Suggested.Name != "Courant" || a.Suggested.OpeningDate != "2026-01-02" {
		t.Fatalf("account = %+v %+v", a, a.Suggested)
	}
	p, err := b.Imports.ChooseImport(ctx, b.Alice, imports.ImportChoices{Accounts: []imports.AccountChoice{{Key: a.Key, Currency: a.Currency,
		Create: &imports.NewAccount{Name: "Courant", Type: "current", OpeningBalance: ledgertest.Ptr(ledgertest.Amount("CHF", "1000"))}}}})
	b.Must(err)
	b.Commit(b.Alice, p)
	id := *p.Accounts[0].Account
	for _, month := range []string{"2026-01", "2026-02"} {
		p := b.PreviewFile(b.Alice, ledgertest.Monthly(ledgertest.IbanJoint, month, 100_000, entries))
		p = b.Into(b.Alice, p, map[string]uuid.UUID{p.Accounts[0].Key: id})
		ledgertest.Want(t, ledgertest.Decisions(p), "link:match")
		ledgertest.Golden(t, b.Commit(b.Alice, p))
	}
}

// Review C1: a regular expense that the bank books a day later is not counted twice.
func TestHistoryRunBookedADayLater(t *testing.T) {
	b := ledgertest.New(t)
	var entries, bank []ledgertest.Past
	for day := 5; day <= 9; day++ {
		entries = append(entries, ledgertest.Past{Date: fmt.Sprintf("2026-01-%02d", day), Cents: -450, Label: "Coffee"})
		bank = append(bank, ledgertest.Past{Date: fmt.Sprintf("2026-01-%02d", day+1), Cents: -450, Label: "Coffee"})
	}
	account := b.BankAccount("Joint", ledgertest.IbanJoint, 100_000, "2025-12-01")
	b.Commit(b.Alice, b.Into(b.Alice, b.HistoryPreview(b.Alice, ledgertest.HistoryFile(entries)), map[string]uuid.UUID{"Courant": account}))
	p := b.PreviewFile(b.Alice, ledgertest.Monthly(ledgertest.IbanJoint, "2026-01", 100_000, bank))
	ledgertest.Want(t, ledgertest.Decisions(p), "link:match", "link:match", "link:match", "link:match", "link:match")
	ledgertest.Golden(t, b.Commit(b.Alice, p))
}

// Review C1: the only entry near a row was linked by an earlier file. Asked, and shown.
func TestHistoryEntryLinkedEarlierIsAsked(t *testing.T) {
	b := ledgertest.New(t)
	account := b.BankAccount("Joint", ledgertest.IbanJoint, 100_000, "2025-12-01")
	b.Commit(b.Alice, b.Into(b.Alice, b.HistoryPreview(b.Alice, ledgertest.HistoryFile([]ledgertest.Past{{Date: "2026-01-10", Cents: -500, Label: "x"}})),
		map[string]uuid.UUID{"Courant": account}))
	b.Commit(b.Alice, b.PreviewFile(b.Alice, ledgertest.Monthly(ledgertest.IbanJoint, "2026-01", 100_000, []ledgertest.Past{{Date: "2026-01-10", Cents: -500, Label: "x"}})))
	p := b.PreviewFile(b.Alice, ledgertest.StatementFile(day("2026-01-12"), day("2026-01-12"), []ledgertest.Movement{{ID: 9, Cents: -500, Booked: day("2026-01-12")}}))
	ledgertest.Want(t, ledgertest.Decisions(p), "check:in_books")
	if len(p.Rows[0].Targets) != 1 || p.Rows[0].Targets[0].Kind != "same" || p.Rows[0].Targets[0].Date != "2026-01-10" {
		t.Fatalf("targets = %+v", p.Rows[0].Targets)
	}
}

// Review I1: a history imported after the statements asks about every row the books may hold, whatever
// the order of its rows.
func TestHistoryAfterStatementsInAnyOrder(t *testing.T) {
	bank := []ledgertest.Past{{Date: "2026-01-05", Cents: -450, Label: "a"}, {Date: "2026-01-08", Cents: -450, Label: "b"}}
	for _, entries := range [][]ledgertest.Past{
		{{Date: "2026-01-04", Cents: -450, Label: "a"}, {Date: "2026-01-08", Cents: -450, Label: "b"}},
		{{Date: "2026-01-08", Cents: -450, Label: "b"}, {Date: "2026-01-04", Cents: -450, Label: "a"}},
	} {
		b := ledgertest.New(t)
		account := b.BankAccount("Joint", ledgertest.IbanJoint, 100_000, "2025-12-01")
		b.Commit(b.Alice, b.Into(b.Alice, b.PreviewFile(b.Alice, ledgertest.Monthly(ledgertest.IbanJoint, "2026-01", 100_000, bank)), map[string]uuid.UUID{}))
		p := b.Into(b.Alice, b.HistoryPreview(b.Alice, ledgertest.HistoryFile(entries)), map[string]uuid.UUID{"Courant": account})
		ledgertest.Want(t, ledgertest.Decisions(p), "check:in_books", "check:in_books")
		// Shown, never offered as a choice.
		if len(p.Rows[0].Targets) == 0 || slices.ContainsFunc(p.Rows[0].Targets, func(x imports.ImportTarget) bool { return x.Kind != "same" }) {
			t.Fatalf("targets = %+v", p.Rows[0].Targets)
		}
	}
}

// Review M1: a side of a transfer whose other side is not written awaits it, and is no expense.
func TestHistoryLoneSideOfATransferAwaits(t *testing.T) {
	b := ledgertest.New(t)
	ids := map[string]uuid.UUID{"Courant": b.BankAccount("Joint", ledgertest.IbanJoint, 0, "2025-12-01"),
		"Epargne": b.BankAccount("Epargne", ledgertest.IbanOther, 0, "2026-02-01")}
	p := b.Into(b.Alice, b.HistoryPreview(b.Alice, ledgertest.HistoryFile([]ledgertest.Past{{Date: "2026-01-05", Cents: -10000, Label: "out"},
		{Date: "2026-01-05", Cents: 10000, Account: "Epargne", Label: "in"}})), ids)
	ledgertest.Want(t, ledgertest.Decisions(p), "new", "rejected:before_opening")
	if p.Rows[0].Kind != "transfer" {
		t.Fatalf("row = %+v", p.Rows[0])
	}
	if r := b.Commit(b.Alice, p); r.Awaiting != 1 || r.Uncategorised != 0 {
		t.Fatalf("result = %+v", r)
	}
}

// Review M6: rows dated after today are counted, to be said before they are written.
func TestHistoryCountsRowsToCome(t *testing.T) {
	b := ledgertest.New(t)
	p := b.HistoryPreview(b.Alice, ledgertest.HistoryFile([]ledgertest.Past{{Date: "2026-01-05", Cents: -1}, {Date: "2190-01-05", Cents: -1}}))
	if p.Future != 1 {
		t.Fatalf("future = %d", p.Future)
	}
}

func day(s string) time.Time {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return t
}

// A file that names no account takes that of the last file of its titles. With several accounts of the
// currency that is a guess, which a batch may not write unseen.
func TestAccountThatNothingInTheFileNamesIsUnsure(t *testing.T) {
	b := ledgertest.New(t)
	// The family of the tests has other accounts: only those of francs count.
	m := statement.Mapping{Encoding: "utf-8", Separator: ";", Header: true, Date: 1, Amount: 2, Text: 3,
		DateFormat: "2006-01-02", Decimal: ".", Money: "CHF"}
	read := func(who store.Who, day string) imports.PreviewAccount {
		p, err := b.Imports.PreviewImport(ctx, who, imports.ImportFile{Name: "f.csv", Mapping: &m, Data: []byte("Date;Amount;Text\n" + day + ";-5.00;x\n")})
		b.Must(err)
		return p.Accounts[0]
	}
	first := b.BankAccount("Joint", ledgertest.IbanJoint, 0, "2025-12-01")
	choose := func() {
		p, err := b.Imports.ChooseImport(ctx, b.Alice, imports.ImportChoices{Accounts: []imports.AccountChoice{{Currency: "CHF", Account: &first}}})
		b.Must(err)
		b.Commit(b.Alice, p)
	}
	read(b.Alice, "2026-01-05")
	choose()
	list := b.AccountList(b.Alice)
	francs := 0
	for _, a := range list.Accounts {
		if a.Currency == "CHF" && !a.Closed && (a.Level == "edit" || a.Level == "holder") {
			francs++
		}
	}
	if francs < 2 {
		t.Fatalf("%d accounts in francs: the test proves nothing", francs)
	}
	if a := read(b.Alice, "2026-01-06"); a.Account == nil || *a.Account != first || !a.Unsure {
		t.Fatalf("account = %+v", a)
	}
	// Named by its number, it is no guess.
	p := b.PreviewFile(b.Alice, ledgertest.Monthly(ledgertest.IbanJoint, "2026-01", 0, nil))
	if p.Accounts[0].Account == nil || p.Accounts[0].Unsure {
		t.Fatalf("camt = %+v", p.Accounts[0])
	}
}

func TestOnlyAccountOfItsCurrencyIsSure(t *testing.T) {
	b := ledgertest.New(t)
	a, err := b.Accounts.CreateAccount(ctx, b.Alice, accounts.AccountInput{Name: "Yen", Type: "current", Currency: "JPY",
		OpeningBalance: ledgertest.Amount("JPY", "0"), OpeningDate: "2025-12-01"})
	b.Must(err)
	m := statement.Mapping{Encoding: "utf-8", Separator: ";", Header: true, Date: 1, Amount: 2, Text: 3,
		DateFormat: "2006-01-02", Decimal: ".", Money: "JPY"}
	file := imports.ImportFile{Name: "f.csv", Mapping: &m, Data: []byte("Date;Amount;Text\n2026-01-05;-5;x\n")}
	_, err = b.Imports.PreviewImport(ctx, b.Alice, file)
	b.Must(err)
	p, err := b.Imports.ChooseImport(ctx, b.Alice, imports.ImportChoices{Accounts: []imports.AccountChoice{{Currency: "JPY", Account: &a.ID}}})
	b.Must(err)
	b.Commit(b.Alice, p)
	file.Data = []byte("Date;Amount;Text\n2026-01-06;-5;x\n")
	p, err = b.Imports.PreviewImport(ctx, b.Alice, file)
	b.Must(err)
	if got := p.Accounts[0]; got.Account == nil || got.Unsure {
		t.Fatalf("account = %+v", got)
	}
}

// sameOf is the operation shown with the question of a row.
func sameOf(t *testing.T, r imports.PreviewRow) imports.ImportTarget {
	t.Helper()
	for _, x := range r.Targets {
		if x.Kind == "same" {
			return x
		}
	}
	t.Fatalf("nothing shown: %+v", r)
	return imports.ImportTarget{}
}

// Re-review N1: an entry that a line of the bank already holds is said so, with the day of that line,
// and its text to who imported it alone.
func TestHistoryQuestionNamesTheLineThatHoldsTheEntry(t *testing.T) {
	b := ledgertest.New(t)
	b.Commit(b.Alice, b.Into(b.Alice, b.HistoryPreview(b.Alice, ledgertest.HistoryFile([]ledgertest.Past{{Date: "2026-01-30", Cents: -450, Label: "coffee"}})),
		map[string]uuid.UUID{"Courant": b.Joint}))
	file := func(id int, booked string) []byte {
		return ledgertest.StatementFile(day(booked), day(booked), []ledgertest.Movement{{ID: id, Cents: -450, Booked: day(booked)}})
	}
	p := b.Into(b.Alice, b.PreviewFile(b.Alice, file(1, "2026-01-31")), map[string]uuid.UUID{b.PreviewFile(b.Alice, file(1, "2026-01-31")).Accounts[0].Key: b.Joint})
	ledgertest.Want(t, ledgertest.Decisions(p), "link:match")
	b.Commit(b.Alice, p)
	for who, text := range map[store.Who]string{b.Alice: "BANK 1", b.Bruno: ""} {
		p = b.PreviewFile(who, file(2, "2026-02-01"))
		if a := p.Accounts[0]; a.Account == nil || *a.Account != b.Joint {
			var err error
			p, err = b.Imports.ChooseImport(ctx, who, imports.ImportChoices{Accounts: []imports.AccountChoice{{Key: a.Key, Currency: a.Currency, Account: &b.Joint}}})
			b.Must(err)
		}
		ledgertest.Want(t, ledgertest.Decisions(p), "check:in_books")
		if x := sameOf(t, p.Rows[0]); x.LineDate != "2026-01-31" || x.LineText != text {
			t.Fatalf("shown = %+v, want the text %q", x, text)
		}
		b.Must(b.Imports.DropPreview(ctx, who))
	}
}

// The entry shown is the nearest, not the first within the window.
func TestHistoryQuestionShowsTheNearestEntry(t *testing.T) {
	b := ledgertest.New(t)
	account := b.BankAccount("Joint", ledgertest.IbanJoint, 100_000, "2025-12-01")
	entries := []ledgertest.Past{{Date: "2026-01-10", Cents: -500, Label: "x"}, {Date: "2026-01-13", Cents: -500, Label: "y"}}
	b.Commit(b.Alice, b.Into(b.Alice, b.HistoryPreview(b.Alice, ledgertest.HistoryFile(entries)), map[string]uuid.UUID{"Courant": account}))
	b.Commit(b.Alice, b.PreviewFile(b.Alice, ledgertest.Monthly(ledgertest.IbanJoint, "2026-01", 100_000, entries)))
	p := b.PreviewFile(b.Alice, ledgertest.StatementFile(day("2026-01-13"), day("2026-01-13"), []ledgertest.Movement{{ID: 9, Cents: -500, Booked: day("2026-01-13")}}))
	if x := sameOf(t, p.Rows[0]); x.Date != "2026-01-13" {
		t.Fatalf("shown = %+v", x)
	}
}

// Re-review N2: a side of a transfer that was asked about and added all the same keeps its other side.
func TestHistoryAskedSideOfATransferStaysATransfer(t *testing.T) {
	b := ledgertest.New(t)
	ids := map[string]uuid.UUID{"Courant": b.BankAccount("Joint", ledgertest.IbanJoint, 0, "2025-12-01"),
		"Epargne": b.BankAccount("Epargne", ledgertest.IbanOther, 0, "2025-12-01")}
	b.Enter(ids["Courant"], "-100.00", "2026-01-05", "2026-01-05")
	p := b.Into(b.Alice, b.HistoryPreview(b.Alice, ledgertest.HistoryFile([]ledgertest.Past{{Date: "2026-01-05", Cents: -10000, Label: "out"},
		{Date: "2026-01-05", Cents: 10000, Account: "Epargne", Label: "in"}})), ids)
	ledgertest.Want(t, ledgertest.Decisions(p), "check:in_books", "new:other_half")
	p = b.Choose(b.Alice, imports.RowChoice{Position: 1, Choice: imports.Choice{New: true}})
	if p.Rows[0].Kind != "transfer" || !p.Rows[0].Kept || p.Rows[0].Category != nil {
		t.Fatalf("row = %+v", p.Rows[0])
	}
	if r := b.Commit(b.Alice, p); r.Added != 2 || r.Awaiting != 0 || r.Uncategorised != 0 {
		t.Fatalf("result = %+v", r)
	}
	ops := b.OperationsOf(b.Alice, ids["Epargne"])
	out := b.OperationsOf(b.Alice, ids["Courant"])
	found := 0
	for _, o := range out {
		if l := o.Splits[0].Transfer; l != nil && *l == *ops[0].Splits[0].Transfer {
			found++
		}
	}
	if found != 1 {
		t.Fatalf("no whole transfer: %+v %+v", out, ops)
	}
}

// Re-review N3, what is done by hand, as docs/importer.md says: leave the row out, correct the entry to
// what the bank took, give the file again.
func TestHistoryEntryWithoutTheFeeIsLinkedOnceCorrected(t *testing.T) {
	b := ledgertest.New(t)
	account := b.BankAccount("Joint", ledgertest.IbanJoint, 100_000, "2025-12-01")
	b.Commit(b.Alice, b.Into(b.Alice, b.HistoryPreview(b.Alice, ledgertest.HistoryFile([]ledgertest.Past{{Date: "2026-01-05", Cents: -1000, Label: "x"}})),
		map[string]uuid.UUID{"Courant": account}))
	file := revolut("Card Payment,Current,2026-01-05 10:00:01,2026-01-05 10:00:01,Shop,-10.00,0.30,CHF,COMPLETED,989.70")
	p := b.PreviewFile(b.Alice, file)
	p = b.Into(b.Alice, p, map[string]uuid.UUID{p.Accounts[0].Key: account})
	ledgertest.Want(t, ledgertest.Decisions(p), "check:in_books")
	b.Commit(b.Alice, b.Choose(b.Alice, imports.RowChoice{Position: 1, Choice: imports.Choice{Ignore: true}}))
	op := b.OperationsOf(b.Alice, account)[0]
	b.Patch(b.Alice, op.ID, op.Version, entries.OperationPatch{Amount: ledgertest.Ptr(ledgertest.Amount("CHF", "-10.30")),
		Splits: []entries.SplitInput{{Amount: ledgertest.Amount("CHF", "-10.30")}}})
	p = b.PreviewFile(b.Alice, file)
	ledgertest.Want(t, ledgertest.Decisions(p), "link:match")
	ledgertest.Golden(t, b.Commit(b.Alice, p))
}

// A history row near several operations shows them all, so that one's own is among them.
func TestHistoryRowShowsEveryOperationNear(t *testing.T) {
	b := ledgertest.New(t)
	account := b.BankAccount("Joint", ledgertest.IbanJoint, 100_000, "2025-12-01")
	bank := []ledgertest.Past{{Date: "2026-01-05", Cents: -450, Label: "a"}, {Date: "2026-01-06", Cents: -450, Label: "b"}}
	b.Commit(b.Alice, b.Into(b.Alice, b.PreviewFile(b.Alice, ledgertest.Monthly(ledgertest.IbanJoint, "2026-01", 100_000, bank)), map[string]uuid.UUID{}))
	p := b.Into(b.Alice, b.HistoryPreview(b.Alice, ledgertest.HistoryFile(bank[1:])), map[string]uuid.UUID{"Courant": account})
	ledgertest.Want(t, ledgertest.Decisions(p), "check:in_books")
	if len(p.Rows[0].Targets) != 2 {
		t.Fatalf("targets = %+v", p.Rows[0].Targets)
	}
}
