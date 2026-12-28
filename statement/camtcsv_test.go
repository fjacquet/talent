package statement_test

import (
	"context"
	"encoding/csv"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/fjacquet/talent/statement"
)

// Invented data only.

var camtcsvColumns = strings.Split("Status,Date,ValueDate,Name,PartyName,PartyIBAN,Description,RemittanceInfo,Amount,CreditDebit,"+
	"Currency,Product,AmountExclTax,TaxRate,InvestmentType,Number,Category,Type,Fund,NumberOfShares,Fees,IBAN,EntryReference,"+
	"Reference,AccountServicer,BankTxCode,OriginalCurrency,OriginalAmount,ExchangeRate", ",")

// camtcsv writes rows as camt-csv does, under the columns in the order given.
func camtcsv(order []string, rows ...map[string]string) []byte {
	var out strings.Builder
	w := csv.NewWriter(&out)
	_ = w.Write(order)
	for _, row := range rows {
		full := map[string]string{"Status": "BOOK", "Date": "05.01.2026", "ValueDate": "06.01.2026", "Name": "Shop", "Amount": "-12.50",
			"CreditDebit": "DBIT", "Currency": "CHF", "NumberOfShares": "0", "OriginalAmount": "0.00", "Category": "Uncategorized"}
		for k, v := range row {
			full[k] = v
		}
		record := make([]string, len(order))
		for i, name := range order {
			record[i] = full[name]
		}
		_ = w.Write(record)
	}
	w.Flush()
	return []byte(out.String())
}

func parseCamtCSV(t *testing.T, data []byte) statement.Result {
	t.Helper()
	res, err := statement.Parse(context.Background(), "camt-csv", strings.NewReader(string(data)), nil)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestCamtCSVIsDetectedInAnyOrder(t *testing.T) {
	reversed := slices.Clone(camtcsvColumns)
	slices.Reverse(reversed)
	for _, order := range [][]string{camtcsvColumns, reversed} {
		data := camtcsv(order, map[string]string{"IBAN": "CH9300762011623852957"})
		if f, ok := statement.Detect(data); !ok || f != "camt-csv" {
			t.Fatalf("detected %q", f)
		}
		res := parseCamtCSV(t, data)
		if len(res.Rejected) != 0 || res.Statements[0].Account != "CH9300762011623852957" || res.Statements[0].Rows[0].Amount.String() != "-12.5" {
			t.Fatalf("read %+v", res)
		}
	}
	without := slices.DeleteFunc(slices.Clone(camtcsvColumns), func(c string) bool { return c == "CreditDebit" })
	data := camtcsv(without, nil)
	if f, _ := statement.Detect(data); f != "csv" {
		t.Fatalf("a missing column, detected %q", f)
	}
	if _, err := statement.Parse(context.Background(), "camt-csv", strings.NewReader(string(data)), nil); err == nil {
		t.Fatal("a missing column is read")
	}
}

func TestOtherFormatsAreNotCamtCSV(t *testing.T) {
	heads := []string{"Date,Description,Bookkeeping No.,Fund,Amount,Currency,Number of Shares\n",
		"Date,Ticker,Type,Quantity,Price per share,Total Amount,Currency,FX Rate\n",
		"Symbol,Type,Quantity,Price,Value,Fees,Date\n", "Date;Libellé;Montant;Devise\n"}
	for _, name := range []string{"camt053.xml", "revolut_en.csv", "revolut_fr.csv", "viseca.csv"} {
		data, err := os.ReadFile("testdata/" + name)
		if err != nil {
			t.Fatal(err)
		}
		heads = append(heads, string(data))
	}
	for _, head := range heads {
		if f, _ := statement.Detect([]byte(head)); f == "camt-csv" {
			t.Fatalf("taken for camt-csv: %q", head)
		}
	}
}

func TestCamtCSVRows(t *testing.T) {
	res := parseCamtCSV(t, camtcsv(camtcsvColumns,
		// two accounts, both signs, the reference of the bank, a category with accents
		map[string]string{"IBAN": "CH9300762011623852957", "AccountServicer": "R1", "Reference": "MSG", "Category": "Santé"},
		map[string]string{"IBAN": "CH5604835012345678009", "Amount": "300.00", "CreditDebit": "CRDT", "Category": "Non Classé",
			"Name": "'=1+1", "Description": "'+41 text", "RemittanceInfo": "'quoted'", "Currency": "EUR",
			"OriginalCurrency": "USD", "OriginalAmount": "330.00", "ExchangeRate": "0.91"},
		// cards and pockets
		map[string]string{"Product": "merchant"},
		map[string]string{"Product": "CURRENT", "Type": "EXCHANGE", "OriginalCurrency": "CHF", "OriginalAmount": "12.50"},
		// what is not carried
		map[string]string{"Fund": "CH0000000000-Fund", "NumberOfShares": "1.5"},
		map[string]string{"NumberOfShares": "2"},
		// unreadable
		map[string]string{"Amount": "12.50"},
		map[string]string{"Date": "2026-01-05"},
		map[string]string{"Status": "PDNG"},
	))
	var reasons []string
	for _, r := range res.Rejected {
		reasons = append(reasons, r.Reason)
	}
	if !slices.Equal(reasons, []string{"investment", "investment", "amount", "date"}) {
		t.Fatalf("rejected %v", reasons)
	}
	var rows []statement.Row
	accounts := map[string]bool{}
	for _, st := range res.Statements {
		rows = append(rows, st.Rows...)
		accounts[st.Account+" "+st.Currency] = true
	}
	for _, a := range []string{"CH9300762011623852957 CHF", "CH5604835012345678009 EUR", " CHF", "revolut:current:CHF CHF"} {
		if !accounts[a] {
			t.Fatalf("no account %q in %v", a, accounts)
		}
	}
	slices.SortFunc(rows, func(a, b statement.Row) int { return a.Line - b.Line })
	bank, foreign, card, pocket, pending := rows[0], rows[1], rows[2], rows[3], rows[4]
	if bank.Ref != "R1" || bank.Category != "Santé" || bank.BookedOn != "2026-01-05" || bank.OperatedOn != "" {
		t.Fatalf("bank %+v", bank)
	}
	if foreign.Category != "" || foreign.Payee != "=1+1" || foreign.Text != "+41 text 'quoted'" || foreign.Amount.String() != "300" ||
		foreign.OriginalAmount.String() != "330" || foreign.Rate != nil {
		t.Fatalf("foreign %+v", foreign)
	}
	if card.OperatedOn != "2026-01-05" || card.BookedOn != "2026-01-06" {
		t.Fatalf("card %+v", card)
	}
	if pocket.OperatedOn != "2026-01-06" || pocket.BookedOn != "2026-01-05" || pocket.Kind != "exchange" || pocket.OriginalAmount != nil {
		t.Fatalf("pocket %+v", pocket)
	}
	if pending.Pending != "pending" {
		t.Fatalf("pending %+v", pending)
	}
}
