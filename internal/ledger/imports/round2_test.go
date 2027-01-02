package imports_test

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/imports"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
)

// What the second review found, each case with invented data.

func TestAKnownLayoutReadsEveryLineOfTheNextFile(t *testing.T) {
	b := ledgertest.New(t)
	head := "Date;Libellé;Montant;Devise"
	first := []byte("Export;x\nPériode;janvier\n\n" + head + "\n02.01.2026;Coffee;-4.50;CHF\n")
	b.Commit(b.Alice, b.Onto(b.Alice, b.PreviewCSV(b.Alice, first), b.Joint))
	// No title lines this time, and another encoding.
	second := []byte("Date;Libell\xe9;Montant;Devise\n03.01.2026;Caf\xe9;-1.00;CHF\n04.01.2026;Bread;-2.00;CHF\n05.01.2026;Milk;-3.00;CHF\n")
	p := b.PreviewFile(b.Alice, second)
	ledgertest.Want(t, ledgertest.Decisions(p), "new", "new", "new")
	if p.Rows[0].Text != "Café" {
		t.Fatalf("text = %q", p.Rows[0].Text)
	}
}

func TestAMappingThatPassesOverRowsIsRefused(t *testing.T) {
	b := ledgertest.New(t)
	file := []byte("Date;Libellé;Montant;Devise\n02.01.2026;One;-1.00;CHF\n03.01.2026;Two;-2.00;CHF\n04.01.2026;Three;-3.00;CHF\n")
	m := b.PreviewFile(b.Alice, file).NeedsMapping.Mapping
	m.Skip += 2
	_, err := b.Imports.PreviewImport(ctx, b.Alice, imports.ImportFile{Name: "f.csv", Data: file, Mapping: &m})
	ledgertest.Code(t, err, "unreadable_file")
}

func TestTheCurrencyOfAFileWithoutOneIsAskedWhenThereAreSeveral(t *testing.T) {
	b := ledgertest.New(t)
	file := []byte("Date;Libellé;Montant\n02.01.2026;One;-1.00\n")
	m := b.PreviewFile(b.Alice, file).NeedsMapping.Mapping
	m.Money = "CHF"
	p, err := b.Imports.PreviewImport(ctx, b.Alice, imports.ImportFile{Name: "f.csv", Data: file, Mapping: &m})
	b.Must(err)
	b.Commit(b.Alice, b.Onto(b.Alice, p, b.Joint))
	// Alice has accounts in three currencies: asked again, filled in.
	p = b.PreviewFile(b.Alice, file)
	if p.NeedsMapping == nil || p.NeedsMapping.Mapping.Money != "CHF" || p.NeedsMapping.Mapping.Text != m.Text {
		t.Fatalf("preview = %+v", p.NeedsMapping)
	}
	// Who edits accounts of one currency is not asked.
	only := b.NewAccount(b.Bruno, "Mine", "", "0")
	revoke(b, b.Joint, b.Bruno)
	p, err = b.Imports.PreviewImport(ctx, b.Bruno, imports.ImportFile{Name: "f.csv", Data: file, Mapping: &m})
	b.Must(err)
	b.Commit(b.Bruno, b.Onto(b.Bruno, p, only))
	if p = b.PreviewFile(b.Bruno, file); p.NeedsMapping != nil {
		t.Fatal("asked again with one currency")
	}
}

func TestAWrongMappingCanBeCorrected(t *testing.T) {
	b := ledgertest.New(t)
	file := ledgertest.BankCSV("02.01.2026;Coffee;-4.50;CHF")
	wrong := b.PreviewFile(b.Alice, file).NeedsMapping.Mapping
	wrong.Text, wrong.Payee = 4, 0
	p, err := b.Imports.PreviewImport(ctx, b.Alice, imports.ImportFile{Name: "f.csv", Data: file, Mapping: &wrong})
	b.Must(err)
	// Not validated, it is not remembered.
	if again := b.PreviewFile(b.Alice, file); again.NeedsMapping == nil {
		t.Fatal("a mapping that nothing validated was remembered")
	}
	asked, err := b.Imports.PreviewImport(ctx, b.Alice, imports.ImportFile{Name: "f.csv", Data: file, Remap: true})
	b.Must(err)
	if asked.NeedsMapping == nil || asked.NeedsMapping.Mapping.Text != 4 {
		t.Fatalf("the columns of the preview, filled in: %+v", asked.NeedsMapping)
	}
	// The preview still waits.
	if now, err := b.Imports.CurrentPreview(ctx, b.Alice); err != nil || now.ID != p.ID {
		t.Fatal(now, err)
	}
	// Validated, then corrected: an undone import is forgotten, and the columns can still be asked for.
	r := b.Commit(b.Alice, b.Onto(b.Alice, p, b.Joint))
	asked, err = b.Imports.PreviewImport(ctx, b.Alice, imports.ImportFile{Name: "f.csv", Data: file, Remap: true})
	b.Must(err)
	if asked.NeedsMapping == nil || asked.NeedsMapping.Mapping.Text != 4 {
		t.Fatalf("the columns of the last import: %+v", asked.NeedsMapping)
	}
	b.Must(b.Imports.UndoImport(ctx, b.Alice, r.ID))
	if again := b.PreviewFile(b.Alice, file); again.NeedsMapping == nil {
		t.Fatal("the mapping of an undone import was remembered")
	}
}

func TestARowSaidNotToBeATransferIsBookedInACategory(t *testing.T) {
	b := ledgertest.New(t)
	file := revolut("Transfer,Savings,2026-01-05 10:00:00,2026-01-05 10:00:00,From CHF,20.00,0.00,CHF,COMPLETED,20.00",
		"Transfer,Current,2026-01-05 10:00:00,2026-01-05 10:00:00,To CHF Vault,-20.00,0.00,CHF,COMPLETED,80.00")
	p := b.MakeAccounts(b.Alice, b.PreviewFile(b.Alice, file))
	ledgertest.Want(t, ledgertest.Decisions(p), "new:other_half", "new:other_half")
	p = b.Choose(b.Alice, imports.RowChoice{Position: 1, Choice: imports.Choice{New: true, Category: entries.Set(&b.Food)}})
	// The other side awaits its half again, and is shown so.
	if len(p.Rows[0].Targets) != 0 || len(p.Rows[1].Targets) != 0 || p.Rows[1].Kind != "transfer" {
		t.Fatalf("rows = %+v", p.Rows)
	}
	r := b.Commit(b.Alice, p)
	page, err := b.Entries.ListOperations(ctx, b.Alice, entries.ListFilter{Category: &b.Food})
	b.Must(err)
	if r.Awaiting != 1 || page.Count != 1 || page.Operations[0].Transfer != nil {
		t.Fatalf("result = %+v, operations = %+v", r, page.Operations)
	}
}

func TestACSVWithoutAccountTakesTheLastOfItsOwnLayoutOnly(t *testing.T) {
	b := ledgertest.New(t)
	b.Commit(b.Alice, b.Onto(b.Alice, b.PreviewCSV(b.Alice, ledgertest.BankCSV("02.01.2026;Coffee;-4.50;CHF")), b.Joint))
	other := b.PreviewCSV(b.Alice, []byte("Datum;Buchung;Betrag;Währung\n03.01.2026;Bread;-2.00;CHF\n"))
	if other.Accounts[0].Account != nil {
		t.Fatalf("another layout took %v", *other.Accounts[0].Account)
	}
	same := b.PreviewFile(b.Alice, []byte("preamble;x\n\nDate;Libellé;Montant;Devise\n03.01.2026;Bread;-2.00;CHF\n"))
	if same.Accounts[0].Account == nil || *same.Accounts[0].Account != b.Joint {
		t.Fatalf("accounts = %+v", same.Accounts)
	}
}

func TestADoubtfulRowAlreadyImportedCanBeAddedAllTheSame(t *testing.T) {
	b := ledgertest.New(t)
	row := "02.01.2026;Coffee;-4.50;CHF"
	first := ledgertest.BankCSV(row, "03.01.2026;Bread;-3.00;CHF", "04.01.2026;Milk;-2.00;CHF")
	b.Commit(b.Alice, b.Onto(b.Alice, b.PreviewCSV(b.Alice, first), b.Joint))
	p := b.PreviewFile(b.Alice, ledgertest.BankCSV(row))
	ledgertest.Want(t, ledgertest.Decisions(p), "known:edge_day")
	if p.EdgeDay != 1 {
		t.Fatalf("edge days = %d", p.EdgeDay)
	}
	p = b.Choose(b.Alice, imports.RowChoice{Position: 1, Choice: imports.Choice{New: true}})
	ledgertest.Want(t, ledgertest.Decisions(p), "new:edge_day")
	if r := b.Commit(b.Alice, p); r.Added != 1 || b.OperationCount(b.Alice, b.Joint) != 4 {
		t.Fatalf("result = %+v", r)
	}
	// Both are held now.
	p = b.PreviewFile(b.Alice, ledgertest.BankCSV(row, row))
	ledgertest.Want(t, ledgertest.Decisions(p), "known:edge_day", "known:edge_day")
	// And taken back before the commit, it stays out.
	p = b.Choose(b.Alice, imports.RowChoice{Position: 1, Choice: imports.Choice{New: true}})
	p = b.Choose(b.Alice, imports.RowChoice{Position: 1})
	ledgertest.Want(t, ledgertest.Decisions(p), "known:edge_day", "known:edge_day")
}

// Every decision and reason the server gives is one the contract names: the screens have a sentence
// for each of those.
func TestEveryReasonIsInTheContract(t *testing.T) {
	contract, err := os.ReadFile("../../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	enum := regexp.MustCompile(`(?s)\n    ImportReason:.*?enum: \[([^\]]*)\]`).FindSubmatch(contract)
	if enum == nil {
		t.Fatal("no ImportReason in the contract")
	}
	named := strings.Split(strings.ReplaceAll(string(enum[1]), " ", ""), ",")
	var given []string
	// A reason stands on a line that says so, or is the second value that a reader of a row returns.
	line := regexp.MustCompile(`(?m)^.*(\breason\b|\.reason\b|refuse\(|reject\(|return [\w.]+, "[a-z_]+"$).*$`)
	word := regexp.MustCompile(`"([a-z_]+)"`)
	// Every file of the library, so that a new reader of it is not forgotten here.
	read, err := filepath.Glob(library(t) + "/statement/*.go")
	if err != nil || len(read) == 0 {
		t.Fatal("no file of the library to read", err)
	}
	read = slices.DeleteFunc(read, func(f string) bool { return strings.HasSuffix(f, "_test.go") })
	for _, file := range append(read, "decide.go", "commit.go", "history.go", "securities.go", "moment.go") {
		source, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range line.FindAll(source, -1) {
			if strings.Contains(string(l), "json:") {
				continue
			}
			for _, w := range word.FindAllSubmatch(l, -1) {
				s := string(w[1])
				if !slices.Contains([]string{"new", "link", "check", "known", "ignored", "rejected", "ref"}, s) && !slices.Contains(given, s) {
					given = append(given, s)
				}
			}
		}
	}
	// A bank names the state of a row it did not book in its own words: the preview knows these.
	for _, s := range given {
		if !slices.Contains(named, s) {
			t.Errorf("%q is given and not in the contract", s)
		}
	}
	for _, s := range named {
		if !slices.Contains(given, s) {
			t.Errorf("%q is in the contract and never given", s)
		}
	}
}

// outcome is what a screen says of a row, from the preview alone (web/src/imports/model.ts, booked).
func outcome(r imports.PreviewRow) string {
	c := r.Choice
	if c == nil {
		c = &imports.Choice{}
	}
	open := r.Decision == "new" || r.Decision == "link" || r.Decision == "check"
	switch {
	case !open || c.Ignore:
		return "none"
	case c.Link != nil || r.Decision == "link" && !c.New:
		return "link"
	case c.Transfer != nil || !c.New && (r.Kind != "" || r.Decision == "new" && len(r.Targets) > 0):
		return "transfer"
	case r.Parts > 0 && !c.Category.Present:
		return "parts"
	}
	return "category"
}

// The preview says it, the books hold it: every kind of row, with every kind of answer.
func TestTheBooksHoldWhatThePreviewSays(t *testing.T) {
	camtTest, err := os.ReadFile(library(t) + "/statement/testdata/camt053.xml")
	if err != nil {
		t.Fatal(err)
	}
	visecaTest, err := os.ReadFile(library(t) + "/statement/testdata/viseca.csv")
	if err != nil {
		t.Fatal(err)
	}
	pockets := revolut(
		"Transfer,Savings,2026-01-05 10:00:00,2026-01-05 10:00:00,From CHF,20.00,0.00,CHF,COMPLETED,20.00",
		"Transfer,Current,2026-01-05 10:00:00,2026-01-05 10:00:00,To CHF Vault,-20.00,0.00,CHF,COMPLETED,80.00",
		"Exchange,Current,2026-01-06 10:00:00,2026-01-06 10:00:00,Exchanged to EUR,-10.00,0.50,CHF,COMPLETED,69.50",
		"Card Payment,Current,2026-01-07 10:00:00,2026-01-07 10:00:00,Coffee,-4.50,0.00,CHF,COMPLETED,65.00",
		"Card Payment,Current,2026-01-08 10:00:00,,Later,-1.00,0.00,CHF,PENDING,")
	answers := map[string]func(b ledgertest.Book, r imports.PreviewRow) *imports.Choice{
		"none":   func(ledgertest.Book, imports.PreviewRow) *imports.Choice { return nil },
		"new":    func(b ledgertest.Book, _ imports.PreviewRow) *imports.Choice { return &imports.Choice{New: true} },
		"ignore": func(ledgertest.Book, imports.PreviewRow) *imports.Choice { return &imports.Choice{Ignore: true} },
		"category": func(b ledgertest.Book, _ imports.PreviewRow) *imports.Choice {
			return &imports.Choice{Category: entries.Set(&b.Fees)}
		},
		"first target": func(b ledgertest.Book, r imports.PreviewRow) *imports.Choice {
			for _, t := range r.Targets {
				if t.Operation != nil && t.Kind == "link" {
					return &imports.Choice{Link: t.Operation}
				}
				if t.Operation != nil {
					return &imports.Choice{Transfer: t.Operation}
				}
			}
			return &imports.Choice{New: true}
		},
	}
	for name, give := range answers {
		for file, data := range map[string][]byte{"camt": camtTest, "viseca": visecaTest, "revolut": pockets} {
			t.Run(name+" "+file, func(t *testing.T) {
				b := ledgertest.New(t)
				// Typed before: one to link, two alike, one that may be the other side of a transfer.
				for _, x := range []struct {
					account    uuid.UUID
					amount, on string
				}{{b.Joint, "-12.50", "2026-01-02"}, {b.Joint, "-50.00", "2026-01-02"}, {b.Joint, "-50.00", "2026-01-03"}, {b.Joint, "4.50", "2026-01-07"}} {
					in := b.Spend(x.account, x.amount)
					in.OperatedOn = ledgertest.Date(x.on)
					b.Create(b.Alice, in)
				}
				p := b.MakeAccounts(b.Alice, b.PreviewFile(b.Alice, data))
				if file == "camt" {
					p = b.Onto(b.Alice, b.PreviewFile(b.Alice, data), b.Joint)
				}
				taken := map[uuid.UUID]bool{}
				var rows []imports.RowChoice
				for _, r := range p.Rows {
					c := give(b, r)
					if r.Decision == "check" && (c == nil || !c.New && !c.Ignore && c.Link == nil && c.Transfer == nil) {
						c = &imports.Choice{New: true}
					}
					if r.Decision == "rejected" || r.Decision == "ignored" || r.Decision == "known" || c == nil {
						continue
					}
					if id := cmp2(c.Link, c.Transfer); id != nil {
						if taken[*id] {
							c = &imports.Choice{New: true}
						}
						taken[*id] = true
					}
					rows = append(rows, imports.RowChoice{Position: r.Position, Choice: *c})
				}
				if len(rows) > 0 {
					p = b.Choose(b.Alice, rows...)
				}
				b.Commit(b.Alice, p)
				for _, r := range p.Rows {
					// The row of the books, found again by its line of the bank.
					var id *uuid.UUID
					err := b.DB.Super.QueryRow(ctx, `SELECT max(a.operation_id::text)::uuid FROM talent.bank_line l
						JOIN talent.allocation a ON a.line_id = l.id
						WHERE l.import_id = $1 AND l.text = $2 AND l.amount = $3::text::numeric`,
						p.ID, r.Text, amountText(r)).Scan(&id)
					b.Must(err)
					said := outcome(r)
					if (said == "none") != (id == nil) {
						t.Fatalf("row %d: said %s, linked %v (%+v)", r.Position, said, id != nil, r)
					}
					if said == "none" {
						continue
					}
					got := b.Get(b.Alice, *id)
					transfer := slices.ContainsFunc(got.Splits, func(l entries.Split) bool { return l.Kind == "transfer" })
					if transfer != (said == "transfer") && said != "link" {
						t.Fatalf("row %d: said %s, the books hold %+v (%+v)", r.Position, said, got.Splits, r)
					}
					first := got.Splits[0]
					if (said == "category" || said == "link" && r.Category != nil) && !samePointer(first.Category, r.Category) {
						t.Fatalf("row %d: said %s in %v, the books hold %v (%+v)", r.Position, said, r.Category, first.Category, r)
					}
					if said == "parts" && len(got.Splits) != r.Parts {
						t.Fatalf("row %d: said %d parts, the books hold %+v", r.Position, r.Parts, got.Splits)
					}
				}
			})
		}
	}
}

func cmp2(a, b *uuid.UUID) *uuid.UUID {
	if a != nil {
		return a
	}
	return b
}

func samePointer(a, b *uuid.UUID) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}

func amountText(r imports.PreviewRow) string {
	if r.Amount == nil {
		return "0"
	}
	return r.Amount.String()
}
