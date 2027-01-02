package imports_test

import (
	"bytes"
	"fmt"
	"strings"
	"testing"

	"github.com/fjacquet/talent/internal/ledger/imports"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
)

// pdfOf is a PDF file of one page, one line of text below the other. Invented data only.
func pdfOf(lines ...string) []byte {
	// A character of the fonts of WinAnsi is one byte: the accents of French are those of Latin-1.
	latin := func(s string) string {
		out := make([]byte, 0, len(s))
		for _, r := range s {
			out = append(out, byte(r))
		}
		return strings.NewReplacer(`\`, `\\`, `(`, `\(`, `)`, `\)`).Replace(string(out))
	}
	var content strings.Builder
	content.WriteString("BT /F1 10 Tf")
	for i, line := range lines {
		fmt.Fprintf(&content, " 1 0 0 1 20 %d Tm (%s) Tj", 800-14*i, latin(line))
	}
	content.WriteString(" ET")
	objects := []string{
		"<< /Type /Catalog /Pages 2 0 R >>",
		"<< /Type /Pages /Kids [4 0 R] /Count 1 >>",
		"<< /Type /Font /Subtype /Type1 /BaseFont /Courier /Encoding /WinAnsiEncoding >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 595 842] /Contents 5 0 R /Resources << /Font << /F1 3 0 R >> >> >>",
		fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", content.Len(), content.String()),
	}
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	offsets := make([]int, len(objects))
	for i, o := range objects {
		offsets[i] = b.Len()
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(objects)+1)
	for _, off := range offsets {
		fmt.Fprintf(&b, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(objects)+1, xref)
	return b.Bytes()
}

// visecaPDF is a statement of a card of n equal payments of 10, whose total it prints as total.
func visecaPDF(total string, n int) []byte {
	lines := []string{"Date valeur Détails Monnaie Montant CHF", "1234 56XX XXXX 7890 Visa Gold, Jeanne Exemple"}
	for range n {
		lines = append(lines, "03.03.26 04.03.26 EXAMPLE SHOP, BERN CH 10.00")
	}
	return pdfOf(append(lines, "Total en faveur de Viseca "+total)...)
}

// visecaCSV is the same month as the bank exports it: n equal payments of 10 of each card.
func visecaCSV(n int, cards ...string) []byte {
	out := "TransactionId,CardId,Date,ValutaDate,Amount,Currency,OriginalAmount,OriginalCurrency,MerchantName,MerchantPlace,MerchantCountry,StateType,Details,Type,Exchange Rate\n"
	for _, card := range cards {
		for i := range n {
			out += fmt.Sprintf("%s-%d,%s,2026-03-03 10:30:00,2026-03-04 00:00:00,10.00,CHF,,,Example Shop,Bern,CH,BOOKED,Example Shop,merchant,\n", card, i, card)
		}
	}
	return []byte(out)
}

func TestAPDFStatementFromPreviewToASecondImport(t *testing.T) {
	b := ledgertest.New(t)
	// The printed total is not that of the rows: nothing is written without the comparison.
	p := b.MakeAccounts(b.Alice, b.PreviewFile(b.Alice, visecaPDF("30.00", 2)))
	if p.Format != "viseca-pdf" || !p.Unproven || len(p.Checks) != 1 || p.Checks[0].Gap != "10" || p.ReadRows != 2 {
		t.Fatalf("format %q, unproven %v, checks %+v, read %d", p.Format, p.Unproven, p.Checks, p.ReadRows)
	}
	ledgertest.Want(t, ledgertest.Decisions(p), "new", "new")
	_, err := b.Imports.CommitImport(ctx, b.Alice, p.Digest, false)
	ledgertest.Code(t, err, "unproven_unconfirmed")
	r, err := b.Imports.CommitImport(ctx, b.Alice, p.Digest, true)
	b.Must(err)
	if r.Added != 2 {
		t.Fatalf("added %d", r.Added)
	}
	ledgertest.Want(t, ledgertest.Decisions(b.PreviewFile(b.Alice, visecaPDF("30.00", 2))), "known", "known")
}

func TestARejectedRowOfAPDFKeepsItsDay(t *testing.T) {
	b := ledgertest.New(t)
	p := b.PreviewFile(b.Alice, pdfOf("Date valeur Détails Monnaie Montant CHF",
		"03.03.26 04.03.26 EXAMPLE SHOP, BERN CH 10.00", "05.03.26 06.03.26 10.00", "Total en faveur de Viseca 20.00"))
	ledgertest.Want(t, ledgertest.Decisions(p), "new", "rejected:row")
	if r := p.Rows[1]; r.BookedOn != "2026-03-06" || r.Amount == nil || r.Amount.String() != "-10.00" {
		t.Fatalf("rejected row: %+v", r)
	}
}

func TestTheSameMonthByCSVAndByPDF(t *testing.T) {
	csv := func(n int) []byte { return visecaCSV(n, "CARD-A") }
	pdf := func(n int) []byte { return visecaPDF(fmt.Sprintf("%d0.00", n), n) }
	for name, files := range map[string][2]func(int) []byte{"CSV first": {csv, pdf}, "PDF first": {pdf, csv}} {
		t.Run(name, func(t *testing.T) {
			b := ledgertest.New(t)
			_, r := b.Load(b.Alice, files[0](2))
			account := r.Accounts
			p := b.PreviewFile(b.Alice, files[1](3))
			// The account chosen for the other format is proposed.
			if a := p.Accounts[0].Account; a == nil || len(account) > 0 && *a != account[0].Account {
				t.Fatalf("account proposed: %+v", p.Accounts[0])
			}
			// Two lines match the two operations, and are asked; the third is new.
			ledgertest.Want(t, ledgertest.Decisions(p), "check:other_source", "check:other_source", "new")
		})
	}
}

func TestSeveralCardsOfTheOtherFormatAreAsked(t *testing.T) {
	b := ledgertest.New(t)
	b.Load(b.Alice, visecaCSV(1, "CARD-A", "CARD-B"))
	p := b.PreviewFile(b.Alice, visecaPDF("10.00", 1))
	if p.Accounts[0].Account != nil {
		t.Fatalf("account proposed: %+v", p.Accounts[0])
	}
}

// With one card in the other format, its account is proposed, and it may be another card's: the preview
// says that it is unsure, at which a batch stops, until the person has answered or an import is done.
func TestTheAccountOfTheOtherFormatIsUnsureUntilChosen(t *testing.T) {
	for _, confirm := range []string{"chosen", "imported"} {
		t.Run(confirm, func(t *testing.T) {
			b := ledgertest.New(t)
			_, r := b.Load(b.Alice, visecaCSV(1, "CARD-A"))
			account := r.Accounts
			unsure := func(p imports.Preview, want bool) {
				t.Helper()
				a := p.Accounts[0]
				if p.Unproven || a.Account == nil || len(account) > 0 && *a.Account != account[0].Account || a.Unsure != want {
					t.Fatalf("unproven %v, account %+v, want unsure %v", p.Unproven, a, want)
				}
			}
			p := b.PreviewFile(b.Alice, visecaPDF("10.00", 1))
			unsure(p, true)
			again, err := b.Imports.CurrentPreview(ctx, b.Alice)
			b.Must(err)
			unsure(again, true)
			// The same file given again is no answer.
			p = b.PreviewFile(b.Alice, visecaPDF("10.00", 1))
			unsure(p, true)
			if confirm == "chosen" {
				p = b.Onto(b.Alice, p, *p.Accounts[0].Account)
				unsure(p, false)
				unsure(b.PreviewFile(b.Alice, visecaPDF("10.00", 1)), false)
				return
			}
			b.Commit(b.Alice, b.Choose(b.Alice, imports.RowChoice{Position: 1, Choice: imports.Choice{Ignore: true}}))
			unsure(b.PreviewFile(b.Alice, visecaPDF("20.00", 2)), false)
		})
	}
}

// A row beyond the lines of the books is new without a question only when it says what an asked row
// says, the same day: any other near a line may be the one that the books hold.
func TestARowNearALineIsAskedUnlessItRepeatsAnAskedOne(t *testing.T) {
	csv := func(day int) []byte {
		return []byte("TransactionId,CardId,Date,ValutaDate,Amount,Currency,OriginalAmount,OriginalCurrency,MerchantName,MerchantPlace,MerchantCountry,StateType,Details,Type,Exchange Rate\n" +
			"T0,CARD-A,2026-03-01 10:30:00,2026-03-01 00:00:00,2.00,CHF,,,Cafe,Bern,CH,BOOKED,Cafe,merchant,\n" +
			fmt.Sprintf("T1,CARD-A,2026-03-%02d 10:30:00,2026-03-%02d 00:00:00,10.00,CHF,,,Kiosque,Bern,CH,BOOKED,Kiosque,merchant,\n", day, day+1))
	}
	pdf := func(bakery, kiosk int) []byte {
		return pdfOf("Date valeur Détails Monnaie Montant CHF", "1234 56XX XXXX 7890 Visa Gold, Jeanne Exemple",
			fmt.Sprintf("%02d.03.26 %02d.03.26 BOULANGERIE, BERN CH 10.00", bakery, bakery+1),
			fmt.Sprintf("%02d.03.26 %02d.03.26 KIOSQUE, BERN CH 10.00", kiosk, kiosk+1),
			"Total en faveur de Viseca 20.00")
	}
	for name, c := range map[string]struct{ held, bakery, kiosk int }{"the same day": {3, 3, 3}, "days around the line": {5, 3, 6}} {
		t.Run(name, func(t *testing.T) {
			b := ledgertest.New(t)
			b.Load(b.Alice, csv(c.held))
			ledgertest.Want(t, ledgertest.Decisions(b.PreviewFile(b.Alice, pdf(c.bakery, c.kiosk))), "check:other_source", "check:other_source")
		})
	}
	t.Run("camt-csv after camt.053", func(t *testing.T) {
		b := ledgertest.New(t)
		b.Load(b.Alice, ledgertest.Camt(ledgertest.IbanJoint, 100000, 1, 31, []ledgertest.BankEntry{{Day: 1, Cents: -200, Info: "PMT CARTE CAFE"}, {Day: 5, Cents: -1000, Info: "PMT CARTE KIOSQUE"}}))
		p := b.PreviewFile(b.Alice, camtcsvFile("", []ledgertest.BankEntry{{Day: 3, Cents: -1000, Info: "PMT CARTE BOULANGERIE"}, {Day: 6, Cents: -1000, Info: "PMT CARTE KIOSQUE"}}))
		ledgertest.Want(t, ledgertest.Decisions(p), "check:other_source", "check:other_source")
	})
}

// The key of a payment of an unknown bank holds its first line alone: one already there is said to be
// doubted, as in any file without a reference whose days another file may cut.
func TestAPaymentOfAnUnknownBankTakenForOneThereIsMarked(t *testing.T) {
	pdf := func(shop string) []byte {
		return pdfOf("Banque Exemple", "15.01.2026 Achat carte 5.00 CHF", shop)
	}
	b := ledgertest.New(t)
	p := b.MakeAccounts(b.Alice, b.PreviewFile(b.Alice, pdf("MIGROS")))
	if p.Format != "pdf-generic" {
		t.Fatalf("format %q", p.Format)
	}
	_, err := b.Imports.CommitImport(ctx, b.Alice, p.Digest, true)
	b.Must(err)
	p = b.PreviewFile(b.Alice, pdf("COOP"))
	ledgertest.Want(t, ledgertest.Decisions(p), "known:edge_day")
	if p.EdgeDay != 1 {
		t.Fatalf("edge day %d", p.EdgeDay)
	}
}
