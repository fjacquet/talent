package ledger_test

import (
	"cmp"
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/store"
	"github.com/fjacquet/talent/statement"
)

// Taking over the history of another application, then the statements over it. Invented data only.

// past is one movement, on the joint account unless it says another.
type past struct {
	date           string
	cents          int
	account, label string
	category, note string
	number         string // of the operation: several rows of one number are its split
}

const historyHead = "Date;Compte;Montant;Libellé;Catégorie;Note;Numéro\n"

var historyMapping = statement.Mapping{Encoding: "utf-8", Separator: ";", Header: true, History: true, Date: 1, Account: 2,
	Amount: 3, Text: 4, Category: 5, Note: 6, Ref: 7, DateFormat: "2006-01-02", Decimal: ".", Money: "CHF"}

func history(list []past) []byte {
	var b strings.Builder
	b.WriteString(historyHead)
	for _, p := range list {
		fmt.Fprintf(&b, "%s;%s;%s;%s;%s;%s;%s\n", p.date, cmp.Or(p.account, "Courant"), francs(p.cents), p.label, p.category, p.note, p.number)
	}
	return []byte(b.String())
}

// monthly writes the camt statement of the month of the entries, whose balances start at start.
func monthly(iban, month string, start int, all []past) []byte {
	balance := func(code string, cents int) string {
		sign := "CRDT"
		if cents < 0 {
			sign, cents = "DBIT", -cents
		}
		return fmt.Sprintf(`<Bal><Tp><CdOrPrtry><Cd>%s</Cd></CdOrPrtry></Tp><Amt Ccy="CHF">%s</Amt><CdtDbtInd>%s</CdtDbtInd></Bal>`,
			code, francs(cents), sign)
	}
	opening, closing, body := start, start, ""
	for i, p := range all {
		switch m := p.date[:7]; {
		case m < month:
			opening += p.cents
			closing += p.cents
			continue
		case m > month:
			continue
		}
		closing += p.cents
		sign, cents := "CRDT", p.cents
		if cents < 0 {
			sign, cents = "DBIT", -cents
		}
		body += fmt.Sprintf(`<Ntry><Amt Ccy="CHF">%s</Amt><CdtDbtInd>%s</CdtDbtInd><Sts>BOOK</Sts><BookgDt><Dt>%s</Dt></BookgDt>`+
			`<AcctSvcrRef>%s-%d</AcctSvcrRef><AddtlNtryInf>BANK %s</AddtlNtryInf></Ntry>`, francs(cents), sign, p.date, month, i, p.label)
	}
	first, _ := time.Parse("2006-01", month)
	last := first.AddDate(0, 1, -1)
	return []byte(fmt.Sprintf(`<?xml version="1.0"?><Document xmlns="urn:iso:std:iso:20022:tech:xsd:camt.053.001.04"><BkToCstmrStmt><Stmt>`+
		`<FrToDt><FrDtTm>%sT00:00:00</FrDtTm><ToDtTm>%sT23:59:59</ToDtTm></FrToDt>`+
		`<Acct><Id><IBAN>%s</IBAN></Id><Ccy>CHF</Ccy></Acct>%s%s%s</Stmt></BkToCstmrStmt></Document>`,
		first.Format(time.DateOnly), last.Format(time.DateOnly), iban, balance("OPBD", opening), balance("CLBD", closing), body))
}

// historyPreview previews a history file with the columns of historyMapping.
func (b book) historyPreview(who store.Who, data []byte) ledger.Preview {
	b.t.Helper()
	m := historyMapping
	p, err := b.PreviewImport(ctx, who, ledger.ImportFile{Name: "history.csv", Data: data, Mapping: &m})
	b.must(err)
	return p
}

// bankAccount makes the joint account of the statements, empty of any operation.
func (b book) bankAccount(name, iban string, opening int, on string) uuid.UUID {
	b.t.Helper()
	a, err := b.CreateAccount(ctx, b.Alice, ledger.AccountInput{Name: name, Type: "current", Currency: "CHF", IBAN: iban,
		OpeningBalance: amount("CHF", francs(opening)), OpeningDate: on})
	b.must(err)
	return a.ID
}

// onto answers every unknown account of a preview with id.
func (b book) into(who store.Who, p ledger.Preview, ids map[string]uuid.UUID) ledger.Preview {
	b.t.Helper()
	var in ledger.ImportChoices
	for _, a := range p.Accounts {
		if a.Account == nil {
			id := ids[a.Key]
			in.Accounts = append(in.Accounts, ledger.AccountChoice{Key: a.Key, Currency: a.Currency, Account: &id})
		}
	}
	if len(in.Accounts) == 0 {
		return p
	}
	p, err := b.ChooseImport(ctx, who, in)
	b.must(err)
	return p
}

func (b book) operationsOf(who store.Who, account uuid.UUID) (out []ledger.Operation) {
	b.t.Helper()
	f := ledger.ListFilter{Account: &account, Limit: 500}
	for {
		page, err := b.ListOperations(ctx, who, f)
		b.must(err)
		out = append(out, page.Operations...)
		if f.Cursor = page.NextCursor; f.Cursor == "" {
			return out
		}
	}
}

func (b book) categoryName(id uuid.UUID) string {
	b.t.Helper()
	list, err := b.Categories(ctx, b.Alice)
	b.must(err)
	for _, c := range list {
		if c.ID == id {
			return c.Name
		}
	}
	return ""
}

// fiveYears is sixty months with amounts that come back every month, several on one day.
func fiveYears() (all []past, months []string) {
	r := rand.New(rand.NewPCG(7, 24))
	for m := range 60 {
		month := time.Date(2021, time.Month(1+m), 1, 0, 0, 0, 0, time.UTC).Format("2006-01")
		months = append(months, month)
		add := func(day, cents int, label, category string) {
			all = append(all, past{date: fmt.Sprintf("%s-%02d", month, day), cents: cents, label: label, category: category})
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
	b := newBook(t)
	all, months := fiveYears()
	account := b.bankAccount("Joint", ibanJoint, 1_000_000, "2020-12-01")
	// The history in one file, its rows in any order; the bank dates one in ten a day later.
	shuffled := slices.Clone(all)
	rand.New(rand.NewPCG(1, 2)).Shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
	p := b.into(b.Alice, b.historyPreview(b.Alice, history(shuffled)), map[string]uuid.UUID{"Courant": account})
	if p.Counts["new"] != len(all) || p.Counts["check"] != 0 || p.Counts["rejected"] != 0 {
		t.Fatalf("history counts = %v of %d", p.Counts, len(all))
	}
	r := b.commit(b.Alice, p)
	if r.Added != len(all) {
		t.Fatalf("history = %+v", r)
	}
	bank := slices.Clone(all)
	for i := range bank {
		if i%10 == 0 && !strings.HasSuffix(bank[i].date, "25") && !strings.HasSuffix(bank[i].date, "01") {
			day, _ := time.Parse(time.DateOnly, bank[i].date)
			bank[i].date = day.AddDate(0, 0, 1).Format(time.DateOnly)
		}
	}
	// The monthly files come in any order, and are sorted by their period before anything is written.
	var files [][]byte
	for _, month := range months {
		files = append(files, monthly(ibanJoint, month, 1_000_000, bank))
	}
	rand.New(rand.NewPCG(3, 4)).Shuffle(len(files), func(i, j int) { files[i], files[j] = files[j], files[i] })
	from := map[string][]byte{}
	for _, f := range files {
		p, err := b.PreviewImport(ctx, b.Alice, ledger.ImportFile{Name: "f", Data: f, Peek: true})
		b.must(err)
		from[p.From] = f
	}
	linked := 0
	for _, day := range slices.Sorted(maps.Keys(from)) {
		month := day[:7]
		p := b.preview(b.Alice, from[day])
		if p.Counts["check"] != 0 || p.Counts["new"] != 0 {
			t.Fatalf("%s: %v %q", month, p.Counts, decisions(p))
		}
		r := b.commit(b.Alice, p)
		linked += r.Linked
		if len(r.Accounts) != 1 {
			t.Fatalf("%s: no balance compared", month)
		}
		golden(t, r)
	}
	if linked != len(all) {
		t.Fatalf("linked %d of %d", linked, len(all))
	}
	ops := b.operationsOf(b.Alice, account)
	if len(ops) != len(all) {
		t.Fatalf("%d operations for %d movements", len(ops), len(all))
	}
	// Each keeps the category it came with.
	got, expected := map[string]int{}, map[string]int{}
	for _, o := range ops {
		got[fmt.Sprintf("%s %s", o.Amount.String(), b.categoryName(*o.Splits[0].Category))]++
	}
	for _, x := range all {
		expected[fmt.Sprintf("%s %s", francs(x.cents), x.category)]++
	}
	for k, n := range expected {
		if got[k] != n {
			t.Fatalf("%s: %d instead of %d", k, got[k], n)
		}
	}
	check, err := b.HistoryCheck(ctx, b.Alice)
	b.must(err)
	if len(check) != 1 || check[0].Account != account || len(check[0].Months) != 60 {
		t.Fatalf("check = %d accounts", len(check))
	}
	for _, m := range check[0].Months {
		if m.Missing || m.Unmatched != 0 || m.Bank == nil || m.Bank.String() != m.Talent.String() {
			t.Fatalf("month = %+v", m)
		}
	}
	// The history given again adds nothing.
	p = b.historyPreview(b.Alice, history(all))
	if p.Counts["new"] != 0 || p.Counts["check"] != 0 || p.Counts["known"] != len(all) {
		t.Fatalf("history again = %v", p.Counts)
	}
}

func TestHistoryEntriesAreLinkedInLots(t *testing.T) {
	entry := func(day, cents int) past {
		return past{date: fmt.Sprintf("2026-01-%02d", day), cents: cents, label: "x"}
	}
	// decided imports the history, previews the statement and gives the decisions of its rows.
	decided := func(t *testing.T, entries, bank []past) []string {
		b := newBook(t)
		account := b.bankAccount("Joint", ibanJoint, 100_000, "2025-12-01")
		b.commit(b.Alice, b.into(b.Alice, b.historyPreview(b.Alice, history(entries)), map[string]uuid.UUID{"Courant": account}))
		return decisions(b.preview(b.Alice, monthly(ibanJoint, "2026-01", 100_000, bank)))
	}
	t.Run("equal dates", func(t *testing.T) {
		list := []past{entry(10, -500), entry(10, -500), entry(12, -500)}
		want(t, decided(t, list, list), "link:match", "link:match", "link:match")
	})
	t.Run("nearest date when as many", func(t *testing.T) {
		want(t, decided(t, []past{entry(10, -500), entry(11, -500)}, []past{entry(12, -500), entry(13, -500)}),
			"link:match", "link:match")
	})
	t.Run("not as many", func(t *testing.T) {
		want(t, decided(t, []past{entry(10, -500), entry(11, -500), entry(11, -500)}, []past{entry(12, -500), entry(13, -500)}),
			"check:several", "check:several")
	})
	t.Run("more lines than entries", func(t *testing.T) {
		want(t, decided(t, []past{entry(10, -500)}, []past{entry(10, -500), entry(10, -500)}), "check:several", "check:several")
	})
	t.Run("too far is new", func(t *testing.T) {
		want(t, decided(t, []past{entry(10, -500)}, []past{entry(20, -500)}), "new")
	})
}

// A CSV export of the bank after a statement, over a history: the entry still free is linked and not
// asked as coming from another source, and the movement the statement already holds is not added again.
func TestHistoryThenStatementThenCSVOfTheBank(t *testing.T) {
	b := newBook(t)
	account := b.bankAccount("Joint", ibanJoint, 100_000, "2025-12-01")
	ids := map[string]uuid.UUID{"Courant": account}
	entries := []past{{date: "2026-01-10", cents: -500, label: "x"}, {date: "2026-01-11", cents: -500, label: "y"}}
	b.commit(b.Alice, b.into(b.Alice, b.historyPreview(b.Alice, history(entries)), ids))
	b.commit(b.Alice, b.preview(b.Alice, monthly(ibanJoint, "2026-01", 100_000, entries[:1])))
	m := statement.Mapping{Encoding: "utf-8", Separator: ";", Header: true, Date: 1, Amount: 2, Text: 3,
		DateFormat: "2006-01-02", Decimal: ".", Money: "CHF"}
	p, err := b.PreviewImport(ctx, b.Alice, ledger.ImportFile{Name: "bank.csv", Mapping: &m,
		Data: []byte("Date;Amount;Text\n2026-01-10;-5.00;BANK x\n2026-01-11;-5.00;BANK y\n")})
	b.must(err)
	p = b.into(b.Alice, p, map[string]uuid.UUID{p.Accounts[0].Key: account})
	want(t, decisions(p), "check:other_source", "link:match")
}

func TestHistoryTransferSplitNoteAndCategories(t *testing.T) {
	b := newBook(t)
	ids := map[string]uuid.UUID{"Courant": b.bankAccount("Joint", ibanJoint, 0, "2025-12-01"),
		"Epargne": b.bankAccount("Epargne", ibanOther, 0, "2025-12-01")}
	list := []past{
		{date: "2026-01-05", cents: -10000, label: "To savings"},
		{date: "2026-01-05", cents: 10000, account: "Epargne", label: "From current"},
		{date: "2026-01-06", cents: -3000, label: "Market", category: "Food", number: "12"},
		{date: "2026-01-06", cents: -700, label: "Market", category: "Flowers", note: "for her", number: "12"},
		{date: "2026-01-07", cents: -900, label: "Kiosk", category: "Newspapers", note: "weekly"},
		// Opposite amounts that their categories tell apart are no transfer.
		{date: "2026-01-08", cents: -5000, label: "Gift", category: "Gifts"},
		{date: "2026-01-08", cents: 5000, account: "Epargne", label: "Interest", category: "Interest"},
	}
	p := b.into(b.Alice, b.historyPreview(b.Alice, history(list)), ids)
	if len(p.Rows) != 6 || p.Counts["new"] != 6 || p.Counts["rejected"] != 0 {
		t.Fatalf("counts = %v %q", p.Counts, decisions(p))
	}
	named := map[string]bool{}
	for _, c := range p.Categories {
		named[c.Name] = c.New
	}
	// "Food" is there already; the others would be made, and one is refused.
	if len(named) != 5 || named["Food"] || !named["Flowers"] || !named["Newspapers"] {
		t.Fatalf("categories = %+v", p.Categories)
	}
	before, err := b.Categories(ctx, b.Alice)
	b.must(err)
	p, err = b.ChooseImport(ctx, b.Alice, ledger.ImportChoices{Categories: []ledger.CategoryChoice{
		{Name: "Newspapers", Category: ledger.Set[uuid.UUID](nil)}, {Name: "Gifts", Category: ledger.Set(&b.Fees)}}})
	b.must(err)
	b.commit(b.Alice, p)
	after, err := b.Categories(ctx, b.Alice)
	b.must(err)
	if len(after) != len(before)+2 {
		t.Fatalf("made %d categories, want Flowers and Interest", len(after)-len(before))
	}
	byLabel := map[string]ledger.Operation{}
	for _, id := range ids {
		for _, o := range b.operationsOf(b.Alice, id) {
			byLabel[o.Payee] = o
		}
	}
	out, in := byLabel["To savings"], byLabel["From current"]
	if out.Splits[0].Transfer == nil || in.Splits[0].Transfer == nil || *out.Splits[0].Transfer != *in.Splits[0].Transfer {
		t.Fatalf("no transfer: %+v %+v", out.Splits, in.Splits)
	}
	market := byLabel["Market"]
	if len(market.Splits) != 2 || market.Amount.String() != "-37.00" || b.categoryName(*market.Splits[1].Category) != "Flowers" ||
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
	p = b.historyPreview(b.Alice, history([]past{{date: "2026-02-01", cents: -100, label: "Kiosk", category: "Newspapers"},
		{date: "2026-02-01", cents: -200, label: "Gift", category: "Gifts"}}))
	p = b.into(b.Alice, p, ids)
	for _, c := range p.Categories {
		if c.New || c.Name == "Gifts" && (c.Category == nil || *c.Category != b.Fees) || c.Name == "Newspapers" && c.Category != nil {
			t.Fatalf("not remembered: %+v", c)
		}
	}
}

// The family keeps accounts in several currencies and the file names none: the columns come back as
// they were answered, history and all, to be confirmed.
func TestHistoryLayoutIsRemembered(t *testing.T) {
	b := newBook(t)
	ids := map[string]uuid.UUID{"Courant": b.bankAccount("Joint", ibanJoint, 0, "2025-12-01")}
	b.commit(b.Alice, b.into(b.Alice, b.historyPreview(b.Alice, history([]past{{date: "2026-01-05", cents: -100, label: "a"}})), ids))
	p := b.preview(b.Alice, history([]past{{date: "2026-02-05", cents: -100, label: "a"}}))
	if p.NeedsMapping == nil || p.NeedsMapping.Mapping != historyMapping {
		t.Fatalf("preview = %+v", p.NeedsMapping)
	}
	// Proposed for a file of an unknown layout that has a category column.
	fresh := newBook(t)
	q := fresh.preview(fresh.Alice, history([]past{{date: "2026-02-05", cents: -100, label: "a"}}))
	if q.NeedsMapping == nil || !q.NeedsMapping.Mapping.History {
		t.Fatalf("mapping = %+v", q.NeedsMapping)
	}
}

// What the books hold already is asked, never counted twice nor dropped.
func TestHistoryOverOperationsOfTheBooks(t *testing.T) {
	b := newBook(t)
	account := b.bankAccount("Joint", ibanJoint, 100_000, "2025-12-01")
	b.enter(account, "-5.00", "2026-01-10", "2026-01-10")
	p := b.into(b.Alice, b.historyPreview(b.Alice, history([]past{{date: "2026-01-10", cents: -500, label: "x"},
		{date: "2026-01-10", cents: -500, label: "x"}})), map[string]uuid.UUID{"Courant": account})
	want(t, decisions(p), "check:in_books", "check:in_books")
	if _, err := b.CommitImport(ctx, b.Alice, p.Digest); err == nil {
		t.Fatal("written with a doubt")
	}
}

func TestHistoryIsTakenBack(t *testing.T) {
	b := newBook(t)
	account := b.bankAccount("Joint", ibanJoint, 100_000, "2025-12-01")
	ids := map[string]uuid.UUID{"Courant": account}
	list := []past{{date: "2026-01-05", cents: -100, label: "a"}}
	r := b.commit(b.Alice, b.into(b.Alice, b.historyPreview(b.Alice, history(list)), ids))
	b.must(b.UndoImport(ctx, b.Alice, r.ID))
	if n := b.count(b.Alice, account); n != 0 {
		t.Fatalf("%d operations left", n)
	}
	want(t, decisions(b.into(b.Alice, b.historyPreview(b.Alice, history(list)), ids)), "new")
}

func TestHistoryCheckShowsWhatIsMissing(t *testing.T) {
	b := newBook(t)
	account := b.bankAccount("Joint", ibanJoint, 100_000, "2025-12-01")
	list := []past{{date: "2026-01-05", cents: -100, label: "a"}, {date: "2026-01-09", cents: -999, label: "only in the history"},
		{date: "2026-02-05", cents: -200, label: "b"}, {date: "2026-03-05", cents: -300, label: "c"}}
	b.commit(b.Alice, b.into(b.Alice, b.historyPreview(b.Alice, history(list)), map[string]uuid.UUID{"Courant": account}))
	bank := []past{list[0], list[2], list[3]}
	b.commit(b.Alice, b.preview(b.Alice, monthly(ibanJoint, "2026-01", 100_000, bank)))
	b.commit(b.Alice, b.preview(b.Alice, monthly(ibanJoint, "2026-03", 100_000, bank)))
	check, err := b.HistoryCheck(ctx, b.Alice)
	b.must(err)
	months := check[0].Months
	if len(months) != 3 || months[0].Month != "2026-01" || months[0].Unmatched != 1 || months[0].Bank.String() == months[0].Talent.String() ||
		!months[1].Missing || months[1].Bank != nil || months[2].Missing || months[2].Unmatched != 0 {
		t.Fatalf("months = %+v", months)
	}
	page, err := b.ListOperations(ctx, b.Alice, ledger.ListFilter{Account: &account, Only: "unmatched",
		From: "2026-01-01", To: "2026-01-31"})
	b.must(err)
	if page.Count != 1 || page.Operations[0].Amount.String() != "-9.99" {
		t.Fatalf("unmatched = %+v", page.Operations)
	}
}

// Nothing of an account out of reach shows, in a match, a count, a refusal or the control screen.
func TestHistoryKeepsPrivateAccountsApart(t *testing.T) {
	b := newBook(t)
	private := b.bankAccount("Secret", ibanJoint, 100_000, "2025-12-01")
	list := []past{{date: "2026-01-05", cents: -100, label: "hidden"}}
	b.commit(b.Alice, b.into(b.Alice, b.historyPreview(b.Alice, history(list)), map[string]uuid.UUID{"Courant": private}))
	check, err := b.HistoryCheck(ctx, b.Bruno)
	b.must(err)
	if len(check) != 0 {
		t.Fatalf("check = %+v", check)
	}
	own, err := b.CreateAccount(ctx, b.Bruno, ledger.AccountInput{Name: "Own", Type: "current", Currency: "CHF",
		OpeningBalance: amount("CHF", "0"), OpeningDate: "2025-12-01"})
	b.must(err)
	p := b.historyPreview(b.Bruno, history(list))
	p = b.into(b.Bruno, p, map[string]uuid.UUID{"Courant": own.ID})
	want(t, decisions(p), "new")
	page, err := b.ListOperations(ctx, b.Bruno, ledger.ListFilter{Only: "unmatched"})
	b.must(err)
	if page.Count != 0 {
		t.Fatal("sees the entries of another")
	}
}

// Several files are sorted by their period before anything is written.
func TestPeekGivesThePeriodAndWritesNothing(t *testing.T) {
	b := newBook(t)
	for _, data := range [][]byte{monthly(ibanJoint, "2026-02", 0, nil), history([]past{{date: "2026-02-01", cents: -1}, {date: "2026-02-28", cents: -1}})} {
		p, err := b.PreviewImport(ctx, b.Alice, ledger.ImportFile{Name: "f", Data: data, Peek: true})
		b.must(err)
		if p.From != "2026-02-01" || p.To != "2026-02-28" || p.ID != uuid.Nil() {
			t.Fatalf("peek = %+v", p)
		}
	}
	if _, err := b.CurrentPreview(ctx, b.Alice); err == nil {
		t.Fatal("a preview was kept")
	}
}

// The account made from the history, with the balance typed for its first day, then found again by its
// name's account at the first statement: the balances are those of the bank.
func TestHistoryMakesItsAccount(t *testing.T) {
	b := newBook(t)
	entries := []past{{date: "2026-01-05", cents: -100, label: "a"}, {date: "2026-02-05", cents: -200, label: "b"}}
	p := b.historyPreview(b.Alice, history(entries))
	a := p.Accounts[0]
	if a.Key != "Courant" || a.Suggested.Name != "Courant" || a.Suggested.OpeningDate != "2026-01-02" {
		t.Fatalf("account = %+v %+v", a, a.Suggested)
	}
	p, err := b.ChooseImport(ctx, b.Alice, ledger.ImportChoices{Accounts: []ledger.AccountChoice{{Key: a.Key, Currency: a.Currency,
		Create: &ledger.NewAccount{Name: "Courant", Type: "current", OpeningBalance: ptr(amount("CHF", "1000"))}}}})
	b.must(err)
	b.commit(b.Alice, p)
	id := *p.Accounts[0].Account
	for _, month := range []string{"2026-01", "2026-02"} {
		p := b.preview(b.Alice, monthly(ibanJoint, month, 100_000, entries))
		p = b.into(b.Alice, p, map[string]uuid.UUID{p.Accounts[0].Key: id})
		want(t, decisions(p), "link:match")
		golden(t, b.commit(b.Alice, p))
	}
}

func ptr[T any](v T) *T { return &v }

// Review C1: a regular expense that the bank books a day later is not counted twice.
func TestHistoryRunBookedADayLater(t *testing.T) {
	b := newBook(t)
	var entries, bank []past
	for day := 5; day <= 9; day++ {
		entries = append(entries, past{date: fmt.Sprintf("2026-01-%02d", day), cents: -450, label: "Coffee"})
		bank = append(bank, past{date: fmt.Sprintf("2026-01-%02d", day+1), cents: -450, label: "Coffee"})
	}
	account := b.bankAccount("Joint", ibanJoint, 100_000, "2025-12-01")
	b.commit(b.Alice, b.into(b.Alice, b.historyPreview(b.Alice, history(entries)), map[string]uuid.UUID{"Courant": account}))
	p := b.preview(b.Alice, monthly(ibanJoint, "2026-01", 100_000, bank))
	want(t, decisions(p), "link:match", "link:match", "link:match", "link:match", "link:match")
	golden(t, b.commit(b.Alice, p))
}

// Review C1: the only entry near a row was linked by an earlier file. Asked, and shown.
func TestHistoryEntryLinkedEarlierIsAsked(t *testing.T) {
	b := newBook(t)
	account := b.bankAccount("Joint", ibanJoint, 100_000, "2025-12-01")
	b.commit(b.Alice, b.into(b.Alice, b.historyPreview(b.Alice, history([]past{{date: "2026-01-10", cents: -500, label: "x"}})),
		map[string]uuid.UUID{"Courant": account}))
	b.commit(b.Alice, b.preview(b.Alice, monthly(ibanJoint, "2026-01", 100_000, []past{{date: "2026-01-10", cents: -500, label: "x"}})))
	p := b.preview(b.Alice, statementFile(day("2026-01-12"), day("2026-01-12"), []movement{{id: 9, cents: -500, booked: day("2026-01-12")}}))
	want(t, decisions(p), "check:in_books")
	if len(p.Rows[0].Targets) != 1 || p.Rows[0].Targets[0].Kind != "same" || p.Rows[0].Targets[0].Date != "2026-01-10" {
		t.Fatalf("targets = %+v", p.Rows[0].Targets)
	}
}

// Review I1: a history imported after the statements asks about every row the books may hold, whatever
// the order of its rows.
func TestHistoryAfterStatementsInAnyOrder(t *testing.T) {
	bank := []past{{date: "2026-01-05", cents: -450, label: "a"}, {date: "2026-01-08", cents: -450, label: "b"}}
	for _, entries := range [][]past{
		{{date: "2026-01-04", cents: -450, label: "a"}, {date: "2026-01-08", cents: -450, label: "b"}},
		{{date: "2026-01-08", cents: -450, label: "b"}, {date: "2026-01-04", cents: -450, label: "a"}},
	} {
		b := newBook(t)
		account := b.bankAccount("Joint", ibanJoint, 100_000, "2025-12-01")
		b.commit(b.Alice, b.into(b.Alice, b.preview(b.Alice, monthly(ibanJoint, "2026-01", 100_000, bank)), map[string]uuid.UUID{}))
		p := b.into(b.Alice, b.historyPreview(b.Alice, history(entries)), map[string]uuid.UUID{"Courant": account})
		want(t, decisions(p), "check:in_books", "check:in_books")
		// Shown, never offered as a choice.
		if len(p.Rows[0].Targets) == 0 || slices.ContainsFunc(p.Rows[0].Targets, func(x ledger.ImportTarget) bool { return x.Kind != "same" }) {
			t.Fatalf("targets = %+v", p.Rows[0].Targets)
		}
	}
}

// Review M1: a side of a transfer whose other side is not written awaits it, and is no expense.
func TestHistoryLoneSideOfATransferAwaits(t *testing.T) {
	b := newBook(t)
	ids := map[string]uuid.UUID{"Courant": b.bankAccount("Joint", ibanJoint, 0, "2025-12-01"),
		"Epargne": b.bankAccount("Epargne", ibanOther, 0, "2026-02-01")}
	p := b.into(b.Alice, b.historyPreview(b.Alice, history([]past{{date: "2026-01-05", cents: -10000, label: "out"},
		{date: "2026-01-05", cents: 10000, account: "Epargne", label: "in"}})), ids)
	want(t, decisions(p), "new", "rejected:before_opening")
	if p.Rows[0].Kind != "transfer" {
		t.Fatalf("row = %+v", p.Rows[0])
	}
	if r := b.commit(b.Alice, p); r.Awaiting != 1 || r.Uncategorised != 0 {
		t.Fatalf("result = %+v", r)
	}
}

// Review M6: rows dated after today are counted, to be said before they are written.
func TestHistoryCountsRowsToCome(t *testing.T) {
	b := newBook(t)
	p := b.historyPreview(b.Alice, history([]past{{date: "2026-01-05", cents: -1}, {date: "2190-01-05", cents: -1}}))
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
	b := newBook(t)
	// The family of the tests has other accounts: only those of francs count.
	m := statement.Mapping{Encoding: "utf-8", Separator: ";", Header: true, Date: 1, Amount: 2, Text: 3,
		DateFormat: "2006-01-02", Decimal: ".", Money: "CHF"}
	read := func(who store.Who, day string) ledger.PreviewAccount {
		p, err := b.PreviewImport(ctx, who, ledger.ImportFile{Name: "f.csv", Mapping: &m, Data: []byte("Date;Amount;Text\n" + day + ";-5.00;x\n")})
		b.must(err)
		return p.Accounts[0]
	}
	first := b.bankAccount("Joint", ibanJoint, 0, "2025-12-01")
	choose := func() {
		p, err := b.ChooseImport(ctx, b.Alice, ledger.ImportChoices{Accounts: []ledger.AccountChoice{{Currency: "CHF", Account: &first}}})
		b.must(err)
		b.commit(b.Alice, p)
	}
	read(b.Alice, "2026-01-05")
	choose()
	list := b.accounts(b.Alice)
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
	p := b.preview(b.Alice, monthly(ibanJoint, "2026-01", 0, nil))
	if p.Accounts[0].Account == nil || p.Accounts[0].Unsure {
		t.Fatalf("camt = %+v", p.Accounts[0])
	}
}

func TestOnlyAccountOfItsCurrencyIsSure(t *testing.T) {
	b := newBook(t)
	a, err := b.CreateAccount(ctx, b.Alice, ledger.AccountInput{Name: "Yen", Type: "current", Currency: "JPY",
		OpeningBalance: amount("JPY", "0"), OpeningDate: "2025-12-01"})
	b.must(err)
	m := statement.Mapping{Encoding: "utf-8", Separator: ";", Header: true, Date: 1, Amount: 2, Text: 3,
		DateFormat: "2006-01-02", Decimal: ".", Money: "JPY"}
	file := ledger.ImportFile{Name: "f.csv", Mapping: &m, Data: []byte("Date;Amount;Text\n2026-01-05;-5;x\n")}
	_, err = b.PreviewImport(ctx, b.Alice, file)
	b.must(err)
	p, err := b.ChooseImport(ctx, b.Alice, ledger.ImportChoices{Accounts: []ledger.AccountChoice{{Currency: "JPY", Account: &a.ID}}})
	b.must(err)
	b.commit(b.Alice, p)
	file.Data = []byte("Date;Amount;Text\n2026-01-06;-5;x\n")
	p, err = b.PreviewImport(ctx, b.Alice, file)
	b.must(err)
	if got := p.Accounts[0]; got.Account == nil || got.Unsure {
		t.Fatalf("account = %+v", got)
	}
}

// sameOf is the operation shown with the question of a row.
func sameOf(t *testing.T, r ledger.PreviewRow) ledger.ImportTarget {
	t.Helper()
	for _, x := range r.Targets {
		if x.Kind == "same" {
			return x
		}
	}
	t.Fatalf("nothing shown: %+v", r)
	return ledger.ImportTarget{}
}

// Re-review N1: an entry that a line of the bank already holds is said so, with the day of that line,
// and its text to who imported it alone.
func TestHistoryQuestionNamesTheLineThatHoldsTheEntry(t *testing.T) {
	b := newBook(t)
	b.commit(b.Alice, b.into(b.Alice, b.historyPreview(b.Alice, history([]past{{date: "2026-01-30", cents: -450, label: "coffee"}})),
		map[string]uuid.UUID{"Courant": b.Joint}))
	file := func(id int, booked string) []byte {
		return statementFile(day(booked), day(booked), []movement{{id: id, cents: -450, booked: day(booked)}})
	}
	p := b.into(b.Alice, b.preview(b.Alice, file(1, "2026-01-31")), map[string]uuid.UUID{b.preview(b.Alice, file(1, "2026-01-31")).Accounts[0].Key: b.Joint})
	want(t, decisions(p), "link:match")
	b.commit(b.Alice, p)
	for who, text := range map[store.Who]string{b.Alice: "BANK 1", b.Bruno: ""} {
		p = b.preview(who, file(2, "2026-02-01"))
		if a := p.Accounts[0]; a.Account == nil || *a.Account != b.Joint {
			var err error
			p, err = b.ChooseImport(ctx, who, ledger.ImportChoices{Accounts: []ledger.AccountChoice{{Key: a.Key, Currency: a.Currency, Account: &b.Joint}}})
			b.must(err)
		}
		want(t, decisions(p), "check:in_books")
		if x := sameOf(t, p.Rows[0]); x.LineDate != "2026-01-31" || x.LineText != text {
			t.Fatalf("shown = %+v, want the text %q", x, text)
		}
		b.must(b.DropPreview(ctx, who))
	}
}

// The entry shown is the nearest, not the first within the window.
func TestHistoryQuestionShowsTheNearestEntry(t *testing.T) {
	b := newBook(t)
	account := b.bankAccount("Joint", ibanJoint, 100_000, "2025-12-01")
	entries := []past{{date: "2026-01-10", cents: -500, label: "x"}, {date: "2026-01-13", cents: -500, label: "y"}}
	b.commit(b.Alice, b.into(b.Alice, b.historyPreview(b.Alice, history(entries)), map[string]uuid.UUID{"Courant": account}))
	b.commit(b.Alice, b.preview(b.Alice, monthly(ibanJoint, "2026-01", 100_000, entries)))
	p := b.preview(b.Alice, statementFile(day("2026-01-13"), day("2026-01-13"), []movement{{id: 9, cents: -500, booked: day("2026-01-13")}}))
	if x := sameOf(t, p.Rows[0]); x.Date != "2026-01-13" {
		t.Fatalf("shown = %+v", x)
	}
}

// Re-review N2: a side of a transfer that was asked about and added all the same keeps its other side.
func TestHistoryAskedSideOfATransferStaysATransfer(t *testing.T) {
	b := newBook(t)
	ids := map[string]uuid.UUID{"Courant": b.bankAccount("Joint", ibanJoint, 0, "2025-12-01"),
		"Epargne": b.bankAccount("Epargne", ibanOther, 0, "2025-12-01")}
	b.enter(ids["Courant"], "-100.00", "2026-01-05", "2026-01-05")
	p := b.into(b.Alice, b.historyPreview(b.Alice, history([]past{{date: "2026-01-05", cents: -10000, label: "out"},
		{date: "2026-01-05", cents: 10000, account: "Epargne", label: "in"}})), ids)
	want(t, decisions(p), "check:in_books", "new:other_half")
	p = b.choose(b.Alice, ledger.RowChoice{Position: 1, Choice: ledger.Choice{New: true}})
	if p.Rows[0].Kind != "transfer" || !p.Rows[0].Kept || p.Rows[0].Category != nil {
		t.Fatalf("row = %+v", p.Rows[0])
	}
	if r := b.commit(b.Alice, p); r.Added != 2 || r.Awaiting != 0 || r.Uncategorised != 0 {
		t.Fatalf("result = %+v", r)
	}
	ops := b.operationsOf(b.Alice, ids["Epargne"])
	out := b.operationsOf(b.Alice, ids["Courant"])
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
	b := newBook(t)
	account := b.bankAccount("Joint", ibanJoint, 100_000, "2025-12-01")
	b.commit(b.Alice, b.into(b.Alice, b.historyPreview(b.Alice, history([]past{{date: "2026-01-05", cents: -1000, label: "x"}})),
		map[string]uuid.UUID{"Courant": account}))
	file := revolut("Card Payment,Current,2026-01-05 10:00:01,2026-01-05 10:00:01,Shop,-10.00,0.30,CHF,COMPLETED,989.70")
	p := b.preview(b.Alice, file)
	p = b.into(b.Alice, p, map[string]uuid.UUID{p.Accounts[0].Key: account})
	want(t, decisions(p), "check:in_books")
	b.commit(b.Alice, b.choose(b.Alice, ledger.RowChoice{Position: 1, Choice: ledger.Choice{Ignore: true}}))
	op := b.operationsOf(b.Alice, account)[0]
	b.patch(b.Alice, op.ID, op.Version, ledger.OperationPatch{Amount: ptr(amount("CHF", "-10.30")),
		Splits: []ledger.SplitInput{{Amount: amount("CHF", "-10.30")}}})
	p = b.preview(b.Alice, file)
	want(t, decisions(p), "link:match")
	golden(t, b.commit(b.Alice, p))
}

// A history row near several operations shows them all, so that one's own is among them.
func TestHistoryRowShowsEveryOperationNear(t *testing.T) {
	b := newBook(t)
	account := b.bankAccount("Joint", ibanJoint, 100_000, "2025-12-01")
	bank := []past{{date: "2026-01-05", cents: -450, label: "a"}, {date: "2026-01-06", cents: -450, label: "b"}}
	b.commit(b.Alice, b.into(b.Alice, b.preview(b.Alice, monthly(ibanJoint, "2026-01", 100_000, bank)), map[string]uuid.UUID{}))
	p := b.into(b.Alice, b.historyPreview(b.Alice, history(bank[1:])), map[string]uuid.UUID{"Courant": account})
	want(t, decisions(p), "check:in_books")
	if len(p.Rows[0].Targets) != 2 {
		t.Fatalf("targets = %+v", p.Rows[0].Targets)
	}
}
