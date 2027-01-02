package imports

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/fjacquet/go-bankfiles/statement"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/store"
)

// Invented data only.

// Workbook is an XLSX file of one sheet, every cell a text written in place: the least that the library
// reads. It is exported for the tests of the package imports_test.
func Workbook(rows ...[]string) []byte {
	var sheet strings.Builder
	sheet.WriteString(`<worksheet xmlns="http://schemas.openxmlformats.org/spreadsheetml/2006/main"><sheetData>`)
	for i, row := range rows {
		fmt.Fprintf(&sheet, `<row r="%d">`, i+1)
		for j, text := range row {
			if text == "" {
				continue
			}
			fmt.Fprintf(&sheet, `<c r="%c%d" t="inlineStr"><is><t>`, 'A'+j, i+1)
			_ = xml.EscapeText(&sheet, []byte(text))
			sheet.WriteString(`</t></is></c>`)
		}
		sheet.WriteString(`</row>`)
	}
	sheet.WriteString(`</sheetData></worksheet>`)
	return ZipOf("xl/worksheets/sheet1.xml", sheet.String())
}

// ZipOf is a zip of one file; writing to memory does not fail.
func ZipOf(name, content string) []byte {
	var out bytes.Buffer
	z := zip.NewWriter(&out)
	w, _ := z.Create(name)
	_, _ = w.Write([]byte(content))
	_ = z.Close()
	return out.Bytes()
}

// AgricoleAccount is one account as a download of Crédit Agricole writes it: its holder, number and
// balance, then its operations.
func AgricoleAccount(holder, number, balance string, operations ...[]string) [][]string {
	return append([][]string{
		{holder},
		{"Compte de Dépôt n° " + number},
		{"", "Solde au 31/01/2026", balance},
		{"Liste des opérations du compte entre le 01/01/2026 et le 31/01/2026"},
		{"Date d'opération", "Libellé", "Débit euros", "Crédit euros"},
	}, operations...)
}

// Agricole is a download of Crédit Agricole of these accounts.
func Agricole(accounts ...[][]string) []byte {
	return Workbook(append([][]string{{"Téléchargement du 31/01/2026"}}, slices.Concat(accounts...)...)...)
}

// Lendosphere is an export of Lendosphere of these lines: day, detail, amount.
func Lendosphere(lines ...[]string) []byte {
	return Workbook(append([][]string{{"Lendosphere - Mes transactions"}, {"Date transaction", "Détail", "Montant"}}, lines...)...)
}

func readWorkbook(t *testing.T, data []byte) statement.Result {
	t.Helper()
	format, ok := statement.Detect(data)
	if !ok || format != "xlsx" {
		t.Fatalf("detected %q", format)
	}
	res, err := parseImport(context.Background(), format, ImportFile{Data: data}, csvLayout{skip: -1})
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func TestReadWorkbookOfTwoAccounts(t *testing.T) {
	shop := []string{"05/01/2026", "Prélèvement - SHOP ONE", "10,00", ""}
	res := readWorkbook(t, Agricole(
		AgricoleAccount("M. TEST PERSONNE", "12345678901", "980,00", shop, shop, []string{"06/01/2026", "Prélèvement - SHOP TWO", "x", ""}),
		AgricoleAccount("MME TEST EXEMPLE", "98765432109", "50,00", shop)))
	if res.Format != "credit-agricole" {
		t.Fatalf("format = %q", res.Format)
	}
	accounts, rows := readImport(res)
	if len(accounts) != 2 {
		t.Fatalf("%d accounts", len(accounts))
	}
	a, b := accounts[0], accounts[1]
	// With a row left out, the balance before the rows is not known.
	if a.key != "12345678901" || a.name != "M. TEST PERSONNE" || a.currency != "EUR" || a.from != "2026-01-01" ||
		a.closing.String() != "980.00" || a.opening != nil {
		t.Fatalf("first = %+v", a)
	}
	if b.key != "98765432109" || b.name != "MME TEST EXEMPLE" || b.closing.String() != "50.00" || b.opening.String() != "60.00" {
		t.Fatalf("second = %+v", b)
	}
	// Equal rows of one account have equal keys, and both are kept; the same row of another has its own.
	first, twin, refused, other := rows[0].Row, rows[1].Row, rows[2], rows[3].Row
	if len(rows) != 4 || first.Key == "" || first.Key != twin.Key || first.Key == other.Key || first.Ref != "" {
		t.Fatalf("rows = %+v", rows)
	}
	if refused.Rejected != "amount" || !strings.Contains(refused.Raw, "SHOP TWO") {
		t.Fatalf("refused = %+v", refused)
	}
	if got := rowPrint(res.Format, first, *amountOf(first.Amount, "EUR")); got != "row:1:"+first.Key {
		t.Fatalf("print = %q", got)
	}
}

// The same download twice, then one that shares a row, as the books would hold them.
func TestWorkbookReadAgain(t *testing.T) {
	old := []string{"05/01/2026", "Prélèvement - SHOP ONE", "10,00", ""}
	later := []string{"07/01/2026", "Prélèvement - SHOP TWO", "20,00", ""}
	account := uuid.NewV7()
	first := readWorkbook(t, Agricole(AgricoleAccount("M. TEST", "12345678901", "80,00", old, old)))
	lines, said, _ := dutyImport(t, account, first, nil)
	if want := []string{"new ", "new "}; !slices.Equal(said, want) {
		t.Fatalf("said %q", said)
	}
	lines, said, _ = dutyImport(t, account, first, lines)
	if want := []string{"known ", "known "}; !slices.Equal(said, want) {
		t.Fatalf("again: said %q", said)
	}
	second := readWorkbook(t, Agricole(AgricoleAccount("M. TEST", "12345678901", "60,00", later, old, old)))
	lines, said, _ = dutyImport(t, account, second, lines)
	if want := []string{"new ", "known ", "known "}; !slices.Equal(said, want) || len(lines) != 3 {
		t.Fatalf("overlap: said %q, %d lines", said, len(lines))
	}
}

func TestReadWorkbookOfLendosphere(t *testing.T) {
	res := readWorkbook(t, Lendosphere(
		[]string{"02/01/2026", "Crédit par carte", "100"},
		[]string{"03/01/2026", "Offre de prêt « Projet Test »", "-50"},
		[]string{"04/01/2026", "Remboursement « Projet Test » Capital remboursé : 10,00 € · Intérêts versés : 1,00 €", "11"}))
	accounts, rows := readImport(res)
	if res.Format != "lendosphere" || len(accounts) != 1 || len(rows) != 2 {
		t.Fatalf("format %q, %d accounts, %d rows", res.Format, len(accounts), len(rows))
	}
	if a := accounts[0]; a.name != "Lendosphere" || a.opening != nil || a.closing != nil || a.from != "2026-01-02" || a.to != "2026-01-04" {
		t.Fatalf("account = %+v", a)
	}
	if rows[0].Row.Kind != "transfer" || rows[0].Row.Key == "" || rows[1].Row.Kind != "" {
		t.Fatalf("rows = %+v, %+v", rows[0].Row, rows[1].Row)
	}
	// The key names the platform, not an account number: it is shown whole.
	if got := maskKey(res.Format, accounts[0].key, map[string]bool{}, "EUR"); got != "lendosphere" {
		t.Fatalf("shown = %q", got)
	}
}

// Another zip, a document or the workbook of another bank, is a format that is not known.
func TestReadWorkbookRefusals(t *testing.T) {
	for name, c := range map[string]struct {
		data []byte
		code string
	}{
		"document": {ZipOf("word/document.xml", "<w:document/>"), "import_format"},
		"other":    {Workbook([]string{"Date", "Amount"}, []string{"01/01/2026", "1"}), "import_format"},
		"large":    {Lendosphere(slices.Repeat([][]string{{"02/01/2026", "Crédit par carte", "1"}}, 5001)...), "too_large"},
	} {
		_, err := parseImport(context.Background(), "xlsx", ImportFile{Data: c.data}, csvLayout{skip: -1})
		var rule *terms.ErrRule
		if !errors.As(err, &rule) || rule.Code != c.code || rule.Field != "file" {
			t.Errorf("%s: err = %v", name, err)
		}
	}
}

// Several files are sorted by their period before any is previewed: nothing is read from the database.
func TestPeekAWorkbook(t *testing.T) {
	data := Agricole(AgricoleAccount("M. TEST", "12345678901", "80,00", []string{"05/01/2026", "Prélèvement - SHOP ONE", "10,00", ""}))
	got, err := (&Service{}).PreviewImport(context.Background(), store.Who{}, ImportFile{Data: data, Peek: true})
	if err != nil || got.From != "2026-01-01" || got.To != "2026-01-31" {
		t.Fatalf("peek = %+v, %v", got, err)
	}
}
