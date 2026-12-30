package imports_test

import (
	"slices"
	"testing"

	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/imports"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/names"
)

// What the third review found, each case with invented data.

func TestABareQuoteInTheHeaderHidesNoRow(t *testing.T) {
	b := ledgertest.New(t)
	p := b.PreviewCSV(b.Alice, []byte("Date;Libellé \"court\";Montant;Devise\n02.01.2026;One;-1.00;CHF\n03.01.2026;Two;-2.00;CHF\n04.01.2026;Three;-3.00;CHF\n"))
	ledgertest.Want(t, ledgertest.Decisions(p), "new", "new", "new")
}

func TestATitleLineThatReadsAsAMovementIsSetAside(t *testing.T) {
	b := ledgertest.New(t)
	head := "Date;Montant;Libellé;Devise\n02.01.2026;-1.00;One;CHF\n03.01.2026;-2.00;Two;CHF\n04.01.2026;-3.00;Three;CHF\n"
	p := b.PreviewCSV(b.Alice, []byte("Solde au;Montant\n31.01.2026;1234.50\n\n"+head))
	ledgertest.Want(t, ledgertest.Decisions(p), "rejected:above_header", "new", "new", "new")
	if p.Rows[0].Text == "" {
		t.Fatalf("the line is not named: %+v", p.Rows[0])
	}
	if r := b.Commit(b.Alice, b.Onto(b.Alice, p, b.Joint)); r.Added != 3 || r.Rejected != 1 {
		t.Fatalf("result = %+v", r)
	}
}

func TestCorrectingTheColumnsKeepsTheAccountJustMade(t *testing.T) {
	b := ledgertest.New(t)
	file := ledgertest.BankCSV("02.01.2026;Coffee;-4.50;CHF")
	wrong := b.PreviewFile(b.Alice, file).NeedsMapping.Mapping
	right := wrong
	wrong.Text, wrong.Payee = 4, 0
	p, err := b.Imports.PreviewImport(ctx, b.Alice, imports.ImportFile{Name: "f.csv", Data: file, Mapping: &wrong})
	b.Must(err)
	made := b.MakeAccounts(b.Alice, p).Accounts[0].Account
	p, err = b.Imports.PreviewImport(ctx, b.Alice, imports.ImportFile{Name: "f.csv", Data: file, Mapping: &right})
	b.Must(err)
	if got := p.Accounts[0].Account; got == nil || *got != *made {
		t.Fatalf("account = %v, made %v", got, *made)
	}
	// Another file of another layout does not take it.
	other := b.PreviewCSV(b.Alice, []byte("Datum;Buchung;Betrag;Währung\n03.01.2026;Bread;-2.00;CHF\n"))
	if other.Accounts[0].Account != nil {
		t.Fatalf("another file took %v", *other.Accounts[0].Account)
	}
}

func TestTheSeparatorIsThatOfTheFileAtHand(t *testing.T) {
	b := ledgertest.New(t)
	b.Commit(b.Alice, b.Onto(b.Alice, b.PreviewCSV(b.Alice, ledgertest.BankCSV("02.01.2026;Coffee;-4.50;CHF")), b.Joint))
	p := b.PreviewFile(b.Alice, []byte("Date,Libellé,Montant,Devise\n03.01.2026,Bread,-2.00,CHF\n04.01.2026,Milk,-3.00,CHF\n"))
	ledgertest.Want(t, ledgertest.Decisions(p), "new", "new")
	if p.Accounts[0].Account == nil {
		t.Fatal("the same columns, another separator: the account is not found")
	}
}

// An answer gives the rows that changed, the answered ones included, and says whether one of them
// left its decision.
func TestAnAnswerGivesTheRowsItChanged(t *testing.T) {
	b := ledgertest.New(t)
	b.Load(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 10, 31, ledgertest.January))
	b.PreviewFile(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 1, 31, ledgertest.January))
	p := b.Choose(b.Alice, imports.RowChoice{Position: 1, Choice: imports.Choice{Category: entries.Set(&b.Fees)}})
	if positions(p.Changed) != "1" || p.Moved || *p.Changed[0].Category != b.Fees {
		t.Fatalf("changed = %+v, moved %t", p.Changed, p.Moved)
	}
	// One older row left out: the other is rejected with it.
	p = b.Choose(b.Alice, imports.RowChoice{Position: 1, Choice: imports.Choice{Ignore: true}})
	if positions(p.Changed) != "1,2" || !p.Moved {
		t.Fatalf("changed = %s, moved %t", positions(p.Changed), p.Moved)
	}
	// Sent again, the answered row comes back alone.
	p = b.Choose(b.Alice, imports.RowChoice{Position: 1, Choice: imports.Choice{Ignore: true}})
	if positions(p.Changed) != "1" || p.Moved {
		t.Fatalf("changed = %s, moved %t", positions(p.Changed), p.Moved)
	}
}

func TestARowThatIsAFeeAloneShowsNoCategoryThatIsNotWritten(t *testing.T) {
	b := ledgertest.New(t)
	b.Must(b.Names.SetKnownLabel(ctx, b.Alice, names.KnownLabel{Kind: "word", Sense: "both", Label: "plan", Category: b.Food}))
	p := b.MakeAccounts(b.Alice, b.PreviewFile(b.Alice, revolut("Fee,Current,2026-01-05 10:00:00,2026-01-05 10:00:00,Plan,0.00,3.00,CHF,COMPLETED,97.00")))
	// No category has the icon of fees.
	if p.Rows[0].Category != nil {
		t.Fatalf("row = %+v", p.Rows[0])
	}
	if r := b.Commit(b.Alice, p); r.Uncategorised != 1 {
		t.Fatalf("result = %+v", r)
	}
}

func TestAClosedAccountOffersNothingToAdd(t *testing.T) {
	b := ledgertest.New(t)
	file := ledgertest.BankCSV("02.01.2026;Coffee;-4.50;CHF", "03.01.2026;Back;4.50;CHF")
	b.Commit(b.Alice, b.Onto(b.Alice, b.PreviewCSV(b.Alice, file), b.Joint))
	_, err := b.DB.Super.Exec(ctx, "UPDATE talent.account SET closed_at = now() WHERE id = $1", b.Joint)
	b.Must(err)
	p := b.PreviewFile(b.Alice, file)
	ledgertest.Want(t, ledgertest.Decisions(p), "known", "known")
	if p.EdgeDay != 0 {
		t.Fatalf("edge days = %d", p.EdgeDay)
	}
}

func positions(rows []imports.PreviewRow) string {
	var s []byte
	ids := make([]int, len(rows))
	for i, r := range rows {
		ids[i] = r.Position
	}
	slices.Sort(ids)
	for i, n := range ids {
		if i > 0 {
			s = append(s, ',')
		}
		s = append(s, byte('0'+n))
	}
	return string(s)
}
