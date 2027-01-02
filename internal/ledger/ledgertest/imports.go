package ledgertest

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/fjacquet/go-bankfiles/statement"
	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/imports"
	"github.com/fjacquet/talent/internal/store"
)

// StatementFile writes the camt.053 statement of the days first to last, with rows in the order given.
func StatementFile(first, last time.Time, rows []Movement) []byte {
	body := ""
	for _, m := range rows {
		sign, cents := "CRDT", m.Cents
		if cents < 0 {
			sign, cents = "DBIT", -cents
		}
		body += fmt.Sprintf(`<Ntry><Amt Ccy="CHF">%s</Amt><CdtDbtInd>%s</CdtDbtInd><Sts>BOOK</Sts><BookgDt><Dt>%s</Dt></BookgDt>`+
			`<AcctSvcrRef>M%d</AcctSvcrRef><AddtlNtryInf>BANK %d</AddtlNtryInf></Ntry>`, Francs(cents), sign, m.Booked.Format(time.DateOnly), m.ID, m.ID)
	}
	return []byte(fmt.Sprintf(`<?xml version="1.0"?><Document xmlns="urn:iso:std:iso:20022:tech:xsd:camt.053.001.04"><BkToCstmrStmt><Stmt>`+
		`<FrToDt><FrDtTm>%sT00:00:00</FrDtTm><ToDtTm>%sT23:59:59</ToDtTm></FrToDt>`+
		`<Acct><Id><IBAN>%s</IBAN></Id><Ccy>CHF</Ccy></Acct>%s</Stmt></BkToCstmrStmt></Document>`,
		first.Format(time.DateOnly), last.Format(time.DateOnly), IbanJoint, body))
}

type Movement struct {
	ID, Cents    int
	Made, Booked time.Time
}

// Past is one movement, on the joint account unless it says another.
type Past struct {
	Date           string
	Cents          int
	Account, Label string
	Category, Note string
	Number         string // of the operation: several rows of one number are its split
}

const historyHead = "Date;Compte;Montant;Libellé;Catégorie;Note;Numéro\n"

var HistoryMapping = statement.Mapping{Encoding: "utf-8", Separator: ";", Header: true, History: true, Date: 1, Account: 2,
	Amount: 3, Text: 4, Category: 5, Note: 6, Ref: 7, DateFormat: "2006-01-02", Decimal: ".", Money: "CHF"}

func HistoryFile(list []Past) []byte {
	var b strings.Builder
	b.WriteString(historyHead)
	for _, p := range list {
		fmt.Fprintf(&b, "%s;%s;%s;%s;%s;%s;%s\n", p.Date, cmp.Or(p.Account, "Courant"), Francs(p.Cents), p.Label, p.Category, p.Note, p.Number)
	}
	return []byte(b.String())
}

// Monthly writes the camt statement of the month of the entries, whose balances start at start.
func Monthly(iban, month string, start int, all []Past) []byte {
	balance := func(code string, cents int) string {
		sign := "CRDT"
		if cents < 0 {
			sign, cents = "DBIT", -cents
		}
		return fmt.Sprintf(`<Bal><Tp><CdOrPrtry><Cd>%s</Cd></CdOrPrtry></Tp><Amt Ccy="CHF">%s</Amt><CdtDbtInd>%s</CdtDbtInd></Bal>`,
			code, Francs(cents), sign)
	}
	opening, closing, body := start, start, ""
	for i, p := range all {
		switch m := p.Date[:7]; {
		case m < month:
			opening += p.Cents
			closing += p.Cents
			continue
		case m > month:
			continue
		}
		closing += p.Cents
		sign, cents := "CRDT", p.Cents
		if cents < 0 {
			sign, cents = "DBIT", -cents
		}
		body += fmt.Sprintf(`<Ntry><Amt Ccy="CHF">%s</Amt><CdtDbtInd>%s</CdtDbtInd><Sts>BOOK</Sts><BookgDt><Dt>%s</Dt></BookgDt>`+
			`<AcctSvcrRef>%s-%d</AcctSvcrRef><AddtlNtryInf>BANK %s</AddtlNtryInf></Ntry>`, Francs(cents), sign, p.Date, month, i, p.Label)
	}
	first, _ := time.Parse("2006-01", month)
	last := first.AddDate(0, 1, -1)
	return []byte(fmt.Sprintf(`<?xml version="1.0"?><Document xmlns="urn:iso:std:iso:20022:tech:xsd:camt.053.001.04"><BkToCstmrStmt><Stmt>`+
		`<FrToDt><FrDtTm>%sT00:00:00</FrDtTm><ToDtTm>%sT23:59:59</ToDtTm></FrToDt>`+
		`<Acct><Id><IBAN>%s</IBAN></Id><Ccy>CHF</Ccy></Acct>%s%s%s</Stmt></BkToCstmrStmt></Document>`,
		first.Format(time.DateOnly), last.Format(time.DateOnly), iban, balance("OPBD", opening), balance("CLBD", closing), body))
}

// HistoryPreview previews a history file with the columns of HistoryMapping.
func (b Book) HistoryPreview(who store.Who, data []byte) imports.Preview {
	b.T.Helper()
	m := HistoryMapping
	p, err := b.Imports.PreviewImport(ctx, who, imports.ImportFile{Name: "history.csv", Data: data, Mapping: &m})
	b.Must(err)
	return p
}

// BankAccount makes the joint account of the statements, empty of any operation.
func (b Book) BankAccount(name, iban string, opening int, on string) uuid.UUID {
	b.T.Helper()
	a, err := b.Accounts.CreateAccount(ctx, b.Alice, accounts.AccountInput{Name: name, Type: "current", Currency: "CHF", IBAN: iban,
		OpeningBalance: Amount("CHF", Francs(opening)), OpeningDate: on})
	b.Must(err)
	return a.ID
}

// Into answers every unknown account of a preview with id.
func (b Book) Into(who store.Who, p imports.Preview, ids map[string]uuid.UUID) imports.Preview {
	b.T.Helper()
	var in imports.ImportChoices
	for _, a := range p.Accounts {
		if a.Account == nil {
			id := ids[a.Key]
			in.Accounts = append(in.Accounts, imports.AccountChoice{Key: a.Key, Currency: a.Currency, Account: &id})
		}
	}
	if len(in.Accounts) == 0 {
		return p
	}
	p, err := b.Imports.ChooseImport(ctx, who, in)
	b.Must(err)
	return p
}

func (b Book) OperationsOf(who store.Who, account uuid.UUID) (out []entries.Operation) {
	b.T.Helper()
	f := entries.ListFilter{Account: &account, Limit: 500}
	for {
		page, err := b.Entries.ListOperations(ctx, who, f)
		b.Must(err)
		out = append(out, page.Operations...)
		if f.Cursor = page.NextCursor; f.Cursor == "" {
			return out
		}
	}
}

func Ptr[T any](v T) *T { return &v }

func (b Book) NewAccount(who store.Who, name, iban, opening string) uuid.UUID {
	b.T.Helper()
	a, err := b.Accounts.CreateAccount(ctx, who, accounts.AccountInput{Name: name, Type: "current", Currency: "CHF", IBAN: iban,
		OpeningBalance: Amount("CHF", opening), OpeningDate: "2026-01-01"})
	b.Must(err)
	return a.ID
}

func (b Book) Paid(who store.Who, account uuid.UUID, value, payee string) entries.Operation {
	b.T.Helper()
	in := b.Spend(account, value)
	in.Payee = payee
	return b.Create(who, in)
}

const CoinHead = "Symbol,Type,Quantity,Price,Value,Fees,Date\n"

// CoinMoney is a file of accounts with the lines that paid trades of crypto: each a moment and an amount.
func CoinMoney(lines ...[2]string) []byte {
	out := "Type,Product,Started Date,Completed Date,Description,Amount,Fee,Currency,State,Balance\n"
	for i, l := range lines {
		// The balance only tells the lines apart.
		out += "Exchange,Current," + l[0] + "," + l[0] + ",Transfer to the crypto account," + l[1] + ",0.00,CHF,COMPLETED," + strconv.Itoa(1000+i) + ".00\n"
	}
	return []byte(out)
}

const (
	IbanJoint = "CH9300762011623852957"
	IbanOther = "CH5604835012345678009"
)

type BankEntry struct {
	Day   int // of January 2026
	Cents int
	Ref   string
	Info  string
}

func Francs(cents int) string {
	sign := ""
	if cents < 0 {
		sign, cents = "-", -cents
	}
	return fmt.Sprintf("%s%d.%02d", sign, cents/100, cents%100)
}

// Camt writes a statement of the days from to to of a list of entries, with its true balances.
func Camt(iban string, start, from, to int, all []BankEntry) []byte {
	balance := func(code string, cents int) string {
		sign := "CRDT"
		if cents < 0 {
			sign, cents = "DBIT", -cents
		}
		return fmt.Sprintf(`<Bal><Tp><CdOrPrtry><Cd>%s</Cd></CdOrPrtry></Tp><Amt Ccy="CHF">%s</Amt><CdtDbtInd>%s</CdtDbtInd></Bal>`,
			code, Francs(cents), sign)
	}
	opening, closing, body := start, start, ""
	for _, e := range all {
		if e.Day < from {
			opening += e.Cents
		}
		if e.Day <= to {
			closing += e.Cents
		}
		if e.Day < from || e.Day > to {
			continue
		}
		sign, cents := "CRDT", e.Cents
		if cents < 0 {
			sign, cents = "DBIT", -cents
		}
		body += fmt.Sprintf(`<Ntry><Amt Ccy="CHF">%s</Amt><CdtDbtInd>%s</CdtDbtInd><Sts>BOOK</Sts><BookgDt><Dt>2026-01-%02d</Dt></BookgDt>`+
			`<AcctSvcrRef>%s</AcctSvcrRef><AddtlNtryInf>%s</AddtlNtryInf></Ntry>`, Francs(cents), sign, e.Day, e.Ref, e.Info)
	}
	return []byte(fmt.Sprintf(`<?xml version="1.0"?><Document xmlns="urn:iso:std:iso:20022:tech:xsd:camt.053.001.04"><BkToCstmrStmt><Stmt>`+
		`<FrToDt><FrDtTm>2026-01-%02dT00:00:00</FrDtTm><ToDtTm>2026-01-%02dT23:59:59</ToDtTm></FrToDt>`+
		`<Acct><Id><IBAN>%s</IBAN></Id><Ccy>CHF</Ccy></Acct>%s%s%s</Stmt></BkToCstmrStmt></Document>`,
		from, to, iban, balance("OPBD", opening), balance("CLBD", closing), body))
}

func (b Book) PreviewFile(who store.Who, data []byte) imports.Preview {
	b.T.Helper()
	p, err := b.Imports.PreviewImport(ctx, who, imports.ImportFile{Name: "file", Data: data})
	b.Must(err)
	return p
}

// MakeAccounts creates every unknown account of a preview.
func (b Book) MakeAccounts(who store.Who, p imports.Preview) imports.Preview {
	b.T.Helper()
	var in imports.ImportChoices
	for _, a := range p.Accounts {
		if a.Account == nil {
			in.Accounts = append(in.Accounts, imports.AccountChoice{Key: a.Key, Currency: a.Currency,
				Create: &imports.NewAccount{Name: a.Suggested.Name, Type: a.Suggested.Type}})
		}
	}
	if len(in.Accounts) == 0 {
		return p
	}
	p, err := b.Imports.ChooseImport(ctx, who, in)
	b.Must(err)
	return p
}

func (b Book) Choose(who store.Who, rows ...imports.RowChoice) imports.Preview {
	b.T.Helper()
	p, err := b.Imports.ChooseImport(ctx, who, imports.ImportChoices{Rows: rows})
	b.Must(err)
	return p
}

func (b Book) Commit(who store.Who, p imports.Preview) imports.ImportResult {
	b.T.Helper()
	r, err := b.Imports.CommitImport(ctx, who, p.Digest, false)
	b.Must(err)
	return r
}

func (b Book) Load(who store.Who, data []byte) (imports.Preview, imports.ImportResult) {
	b.T.Helper()
	p := b.MakeAccounts(who, b.PreviewFile(who, data))
	return p, b.Commit(who, p)
}

// Golden checks that the books hold at the end of each statement what the bank does.
func Golden(t *testing.T, r imports.ImportResult) {
	t.Helper()
	for _, a := range r.Accounts {
		if a.Bank.String() != a.Talent.String() {
			t.Fatalf("at %s the bank holds %s and the books %s", a.Date, a.Bank.String(), a.Talent.String())
		}
	}
}

func Decisions(p imports.Preview) (s []string) {
	for _, r := range p.Rows {
		s = append(s, strings.TrimSuffix(r.Decision+":"+r.Reason, ":"))
	}
	return s
}

func Want(t *testing.T, got []string, expected ...string) {
	t.Helper()
	if !slices.Equal(got, expected) {
		t.Fatalf("got %q, want %q", got, expected)
	}
}

var January = []BankEntry{{2, -5000, "R1", "PMT CARTE SHOP ONE"}, {5, -10000, "R2", "PMT CARTE SHOP TWO"}, {20, 30000, "R3", "Wages"}}

var csvLayout = []byte("Date;Libellé;Montant;Devise\n")

func BankCSV(rows ...string) []byte {
	return append(slices.Clone(csvLayout), strings.Join(rows, "\n")+"\n"...)
}

func (b Book) PreviewCSV(who store.Who, data []byte) imports.Preview {
	b.T.Helper()
	p := b.PreviewFile(who, data)
	if p.NeedsMapping == nil {
		return p
	}
	m := p.NeedsMapping.Mapping
	p, err := b.Imports.PreviewImport(ctx, who, imports.ImportFile{Name: "bank.csv", Data: data, Mapping: &m})
	b.Must(err)
	return p
}

func (b Book) Onto(who store.Who, p imports.Preview, account uuid.UUID) imports.Preview {
	b.T.Helper()
	p, err := b.Imports.ChooseImport(ctx, who, imports.ImportChoices{Accounts: []imports.AccountChoice{
		{Key: p.Accounts[0].Key, Currency: p.Accounts[0].Currency, Account: &account}}})
	b.Must(err)
	return p
}

// SaveRule saves a new rule of filing and says how many operations it changed.
func (b Book) SaveRule(who store.Who, in imports.ImportRule, apply bool) (imports.ImportRule, int) {
	b.T.Helper()
	out, err := b.Imports.SaveImportRule(ctx, who, uuid.Nil(), in, apply)
	b.Must(err)
	return out.Rule, out.Changed
}
