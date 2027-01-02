package imports_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/fjacquet/talent/internal/ledger/imports"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/terms"
)

// Invented data only.

func agricoleBuy(day, amount string) []string {
	return []string{day, "Prélèvement - SHOP ONE", amount, ""}
}

// Two accounts in one file, two equal rows, and the same file again.
func TestImportWorkbookTwice(t *testing.T) {
	b := ledgertest.New(t)
	file := imports.Agricole(
		imports.AgricoleAccount("M. TEST PERSONNE", "12345678901", "80,00", agricoleBuy("05/01/2026", "10,00"), agricoleBuy("05/01/2026", "10,00")),
		imports.AgricoleAccount("M. TEST PERSONNE", "98765432109", "50,00", agricoleBuy("05/01/2026", "10,00")))
	p, r := b.Load(b.Alice, file)
	ledgertest.Want(t, ledgertest.Decisions(p), "new", "new", "new")
	ledgertest.Golden(t, r)
	if p.Format != "credit-agricole" || len(p.Accounts) != 2 || p.Accounts[0].Key != "•••• 8901" ||
		*p.Accounts[0].Account == *p.Accounts[1].Account || r.Added != 3 {
		t.Fatalf("first = %+v, %+v", p, r)
	}
	// Both accounts are found again.
	p = b.PreviewFile(b.Alice, file)
	ledgertest.Want(t, ledgertest.Decisions(p), "known", "known", "known")
	for _, a := range p.Accounts {
		if a.Account == nil {
			t.Fatalf("no account for %q", a.Key)
		}
	}
	b.Commit(b.Alice, p)
	list, err := b.Imports.Imports(ctx, b.Alice)
	b.Must(err)
	if len(list) != 2 || list[0].Format != "credit-agricole" {
		t.Fatalf("imports = %+v", list)
	}
}

func TestImportWorkbooksThatOverlap(t *testing.T) {
	b := ledgertest.New(t)
	old := agricoleBuy("05/01/2026", "10,00")
	_, r := b.Load(b.Alice, imports.Agricole(imports.AgricoleAccount("M. TEST", "12345678901", "80,00", old, old)))
	ledgertest.Golden(t, r)
	p, r := b.Load(b.Alice, imports.Agricole(imports.AgricoleAccount("M. TEST", "12345678901", "60,00",
		agricoleBuy("07/01/2026", "20,00"), old, old)))
	ledgertest.Want(t, ledgertest.Decisions(p), "new", "known", "known")
	ledgertest.Golden(t, r)
}

// A row that cannot be read is shown with its text, and the others are written.
func TestImportWorkbookWithARefusedRow(t *testing.T) {
	b := ledgertest.New(t)
	p, r := b.Load(b.Alice, imports.Agricole(imports.AgricoleAccount("M. TEST", "12345678901", "80,00",
		agricoleBuy("05/01/2026", "10,00"), []string{"06/01/2026", "Prélèvement - SHOP TWO", "x", ""})))
	ledgertest.Want(t, ledgertest.Decisions(p), "new", "rejected:amount")
	if !strings.Contains(p.Rows[1].Text, "SHOP TWO") || r.Added != 1 || r.Rejected != 1 {
		t.Fatalf("rows = %+v, result = %+v", p.Rows, r)
	}
}

func TestImportWorkbookOfLendosphereTwice(t *testing.T) {
	b := ledgertest.New(t)
	file := imports.Lendosphere([]string{"02/01/2026", "Crédit par carte", "100"},
		[]string{"04/01/2026", "Remboursement « Projet Test » Capital remboursé : 10,00 € · Intérêts versés : 1,00 €", "11"})
	p, r := b.Load(b.Alice, file)
	ledgertest.Want(t, ledgertest.Decisions(p), "new", "new")
	if p.Format != "lendosphere" || p.Accounts[0].Key != "lendosphere" || r.Added != 2 {
		t.Fatalf("first = %+v, %+v", p, r)
	}
	p = b.PreviewFile(b.Alice, file)
	ledgertest.Want(t, ledgertest.Decisions(p), "known", "known")
	if p.Accounts[0].Account == nil {
		t.Fatal("the account is not found again")
	}
}

func TestImportADocumentIsRefused(t *testing.T) {
	b := ledgertest.New(t)
	_, err := b.Imports.PreviewImport(ctx, b.Alice, imports.ImportFile{Name: "letter.docx",
		Data: imports.ZipOf("word/document.xml", "<w:document/>")})
	var rule *terms.ErrRule
	if !errors.As(err, &rule) || rule.Code != "import_format" {
		t.Fatalf("err = %v", err)
	}
}
