package imports

import (
	"errors"
	"testing"

	"github.com/fjacquet/go-bankfiles/statement"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/shopspring/decimal"
)

// Invented data only.

func ruleCode(err error) string {
	var rule *terms.ErrRule
	if errors.As(err, &rule) {
		return rule.Code
	}
	return ""
}

func TestErrorsOfAPDFHaveTheirCode(t *testing.T) {
	for want, err := range map[string]error{
		"encrypted_file":  statement.ErrEncrypted,
		"unreliable_file": statement.ErrUnreliable,
		"import_format":   statement.ErrUnknownDocument,
		"too_large":       statement.ErrTooLarge,
	} {
		// Columns given with a PDF change nothing: the file is to blame.
		if got := ruleCode(refusedFile(ImportFile{Mapping: &statement.Mapping{}}, err)); got != want {
			t.Errorf("%v: %q, want %q", err, got, want)
		}
	}
}

// pdfDraft is the draft of a document of which one row was read and one rejected.
func pdfDraft(res statement.Result) *importDraft {
	d := &importDraft{format: res.Format}
	stored := savedProof(res)
	d.checks, d.unproven = stored.Checks, stored.Unproven
	_, rows := readImport(res)
	for i, data := range rows {
		r := &importRow{position: i + 1, data: data}
		r.read()
		if r.decision == "" {
			r.decision = "known"
		}
		d.rows = append(d.rows, r)
	}
	return d
}

func TestPreviewOfADocumentSaysWhereItStands(t *testing.T) {
	printed, read, lost := decimal.RequireFromString("30.00"), decimal.RequireFromString("10.50"), decimal.RequireFromString("-19.50")
	res := statement.Result{Format: "viseca-pdf", Unproven: true,
		Statements: []statement.Statement{{Account: "1234", Currency: "CHF", Rows: []statement.Row{{Line: 1, OperatedOn: "2026-01-02", Amount: read, Currency: "CHF"}}}},
		Rejected:   []statement.Rejection{{Line: 2, Raw: "03.01.26 ???", Reason: "row", Amount: &lost, Currency: "CHF"}},
		Checks:     []statement.Check{{Line: 9, Printed: printed, Read: read, Currency: "CHF"}},
	}
	d := pdfDraft(res)
	p := d.preview()
	if !p.Unproven || len(p.Checks) != 1 || p.Checks[0] != (PreviewCheck{Line: 9, Printed: "30", Read: "10.5", Gap: "19.5", Currency: "CHF"}) {
		t.Fatalf("checks: %+v, unproven %v", p.Checks, p.Unproven)
	}
	if p.ReadRows != 1 || len(p.Sums) != 1 || p.Sums[0].String() != "10.50" {
		t.Fatalf("read %d, sums %v", p.ReadRows, p.Sums)
	}
	if r := p.Rows[1]; r.Amount == nil || r.Amount.String() != "-19.50" || r.Currency != "CHF" {
		t.Fatalf("rejected row: %+v", r)
	}
	digest := p.Digest
	d.unproven = false
	if d.preview().Digest == digest {
		t.Fatal("the digest does not cover unproven")
	}
	d.unproven = true
	d.checks[0].Printed = "31"
	if d.preview().Digest == digest {
		t.Fatal("the digest does not cover the checks")
	}
}

func TestAnUnprovenDocumentNeedsTheComparison(t *testing.T) {
	d := &importDraft{unproven: true}
	if got := ruleCode(d.confirmed(false)); got != "unproven_unconfirmed" {
		t.Fatalf("got %q", got)
	}
	if err := d.confirmed(true); err != nil {
		t.Fatal(err)
	}
	if err := (&importDraft{}).confirmed(false); err != nil {
		t.Fatal(err)
	}
}

func TestOtherFilesHaveNoProof(t *testing.T) {
	p := pdfDraft(statement.Result{Format: "viseca"}).preview()
	if p.Unproven || p.Checks != nil || p.Sums != nil || p.ReadRows != 0 {
		t.Fatalf("%+v", p)
	}
}

func TestARefusedRowIsNotCountedAsRead(t *testing.T) {
	row := func(line int, amount string) statement.Row {
		return statement.Row{Line: line, OperatedOn: "2026-01-02", Amount: decimal.RequireFromString(amount), Currency: "CHF"}
	}
	// The books hold no seven decimals of a franc.
	p := pdfDraft(statement.Result{Format: "reka", Unproven: true,
		Statements: []statement.Statement{{Account: "1234", Currency: "CHF", Rows: []statement.Row{row(1, "10.50"), row(2, "1.2345678")}}},
	}).preview()
	if p.Counts["rejected"] != 1 || p.ReadRows != 1 || len(p.Sums) != 1 || p.Sums[0].String() != "10.50" {
		t.Fatalf("counts %v, read %d, sums %v", p.Counts, p.ReadRows, p.Sums)
	}
}

func TestTheProofKeepsTheColumnsOfTheFile(t *testing.T) {
	columns := savedMapping{Header: []string{"date", "amount"}}
	got := withProof(columns, statement.Result{Unproven: true}).(savedMapping)
	if !got.Unproven || len(got.Header) != 2 {
		t.Fatalf("%+v", got)
	}
	if got := withProof(nil, statement.Result{}); got != nil {
		t.Fatalf("%+v", got)
	}
}
