package imports_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/names"
)

// Invented data only.

// camtcsvFile is what camt-csv writes of entries of January 2026 of one account.
func camtcsvFile(category string, entries []ledgertest.BankEntry) []byte {
	out := "Status,Date,ValueDate,Name,PartyName,PartyIBAN,Description,RemittanceInfo,Amount,CreditDebit,Currency,Product," +
		"AmountExclTax,TaxRate,InvestmentType,Number,Category,Type,Fund,NumberOfShares,Fees,IBAN,EntryReference,Reference," +
		"AccountServicer,BankTxCode,OriginalCurrency,OriginalAmount,ExchangeRate\n"
	for _, e := range entries {
		sign := "CRDT"
		if e.Cents < 0 {
			sign = "DBIT"
		}
		name := strings.TrimPrefix(e.Info, "PMT CARTE ")
		out += fmt.Sprintf("BOOK,%02d.01.2026,,%s,%s,,%s,,%s,%s,CHF,,0.00,0.00,,,%s,,,0,0.00,%s,,,%s,,,0.00,0.00\n",
			e.Day, name, name, e.Info, ledgertest.Francs(e.Cents), sign, category, ledgertest.IbanJoint, e.Ref)
	}
	return []byte(out)
}

// The same entries from the bank and from camt-csv are written once, whichever comes first.
func TestCamtCSVAndCamtOfTheBankAddOnce(t *testing.T) {
	bank, converted := ledgertest.Camt(ledgertest.IbanJoint, 100000, 1, 31, ledgertest.January), camtcsvFile("Uncategorized", ledgertest.January)
	for name, files := range map[string][2][]byte{"bank first": {bank, converted}, "camt-csv first": {converted, bank}} {
		t.Run(name, func(t *testing.T) {
			b := ledgertest.New(t)
			p, _ := b.Load(b.Alice, files[0])
			account := *p.Accounts[0].Account
			p, r := b.Load(b.Alice, files[1])
			ledgertest.Want(t, ledgertest.Decisions(p), "known", "known", "known")
			if r.Added != 0 || b.OperationCount(b.Alice, account) != 3 {
				t.Fatalf("second = %+v", r)
			}
		})
	}
}

// Without the reference of the bank, nothing says for sure: Talent asks, and two purchases stay two.
func TestCamtCSVWithoutReferenceAsks(t *testing.T) {
	coffees := []ledgertest.BankEntry{{Day: 2, Cents: -450, Ref: "", Info: "PMT CARTE CAFE"}, {Day: 2, Cents: -450, Ref: "", Info: "PMT CARTE CAFE"}}
	b := ledgertest.New(t)
	referenced := []ledgertest.BankEntry{{Day: 2, Cents: -450, Ref: "R1", Info: "PMT CARTE CAFE"}, {Day: 2, Cents: -450, Ref: "R2", Info: "PMT CARTE CAFE"}}
	b.Load(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 1, 31, referenced))
	p := b.PreviewFile(b.Alice, camtcsvFile("", coffees))
	ledgertest.Want(t, ledgertest.Decisions(p), "check:other_source", "check:other_source")

	b = ledgertest.New(t)
	p, _ = b.Load(b.Alice, camtcsvFile("", coffees))
	account := *p.Accounts[0].Account
	ledgertest.Want(t, ledgertest.Decisions(p), "new", "new")
	p, r := b.Load(b.Alice, camtcsvFile("", coffees))
	ledgertest.Want(t, ledgertest.Decisions(p), "known", "known")
	if r.Added != 0 || b.OperationCount(b.Alice, account) != 2 {
		t.Fatalf("twice = %+v", r)
	}
	p = b.PreviewFile(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 1, 31, referenced))
	ledgertest.Want(t, ledgertest.Decisions(p), "check:other_source", "check:other_source")
}

// foodName is the name of the category Food, as a file would write it.
func foodName(b ledgertest.Book) string {
	b.T.Helper()
	list, err := b.Names.Categories(ctx, b.Alice)
	b.Must(err)
	return list[slices.IndexFunc(list, func(c names.Category) bool { return c.ID == b.Food })].Name
}

func TestCamtCSVCategory(t *testing.T) {
	b := ledgertest.New(t)
	food := foodName(b)
	p := b.PreviewFile(b.Alice, camtcsvFile(strings.ToUpper(food), ledgertest.January[:1]))
	if p.Format != "camt-csv" || p.Rows[0].Category == nil || *p.Rows[0].Category != b.Food {
		t.Fatalf("a known category = %+v", p.Rows[0])
	}
	p = b.PreviewFile(b.Alice, camtcsvFile("No such category", ledgertest.January[:1]))
	if p.Rows[0].Category != nil || p.Rows[0].CategoryName != "" {
		t.Fatalf("an unknown category = %+v", p.Rows[0])
	}
}

// A row of camt-csv under the columns of a card (no product) or of a Revolut pocket.
func camtcsvRow(product, date, value, name, amount string) []byte {
	return []byte("Status,Date,ValueDate,Name,PartyName,Description,RemittanceInfo,Amount,CreditDebit,Currency,Product,Category,Type," +
		"Fund,NumberOfShares,IBAN,EntryReference,AccountServicer,OriginalCurrency,OriginalAmount\n" +
		"COMPLETED," + date + "," + value + "," + name + ",,,," + amount + ",DBIT,CHF," + product + ",,CARD_PAYMENT,,0,,,,,0.00\n")
}

// A card or a pocket through camt-csv has no reference: what its own export wrote is asked, never doubled
// in silence, in both orders.
func TestCamtCSVAndOwnExportsAsk(t *testing.T) {
	revolutOwn := revolut("Card Payment,Current,2026-01-05 10:00:01,2026-01-06 10:00:01,Cafe,-4.50,0.00,CHF,COMPLETED,95.50")
	viseca := []byte("TransactionId,CardId,Date,ValutaDate,Amount,Currency,MerchantName,StateType,Details,Type\n" +
		"T1,C1,2026-01-05 10:00:01,2026-01-06,4.50,CHF,Cafe,BOOKED,Cafe,merchant\n")
	for name, files := range map[string][2][]byte{
		"revolut": {revolutOwn, camtcsvRow("CURRENT", "06.01.2026", "05.01.2026", "Cafe", "-4.50")},
		"viseca":  {viseca, camtcsvRow("merchant", "05.01.2026", "06.01.2026", "Cafe", "-4.50")},
	} {
		for order, pair := range map[string][2][]byte{"own first": files, "camt-csv first": {files[1], files[0]}} {
			t.Run(name+" "+order, func(t *testing.T) {
				b := ledgertest.New(t)
				p, _ := b.Load(b.Alice, pair[0])
				account := *p.Accounts[0].Account
				p = b.PreviewFile(b.Alice, pair[1])
				if name == "revolut" && (p.Accounts[0].Account == nil || *p.Accounts[0].Account != account) {
					t.Fatalf("the pocket is not found: %+v", p.Accounts[0])
				}
				if p.Accounts[0].Account == nil {
					p = b.Onto(b.Alice, p, account)
				}
				ledgertest.Want(t, ledgertest.Decisions(p), "check:other_source")
			})
		}
	}
}
