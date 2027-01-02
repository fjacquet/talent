package imports

import (
	"maps"
	"slices"

	"github.com/cockroachdb/apd/v3"
	"github.com/fjacquet/go-bankfiles/statement"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
)

// Where a document stands: what it prints beside what was read, and whether a person must compare.

// storedCheck is a total that a document prints, at Line, beside what the rows read give; the sign is
// that of the document.
type storedCheck struct {
	Line     int    `json:"line"`
	Printed  string `json:"printed"`
	Read     string `json:"read"`
	Currency string `json:"currency"`
}

// PreviewCheck is a check of a preview; Gap is what was printed less what was read.
type PreviewCheck struct {
	Line     int    `json:"line"`
	Printed  string `json:"printed"`
	Read     string `json:"read"`
	Gap      string `json:"gap"`
	Currency string `json:"currency"`
}

// savedProof is what import.mapping keeps of a document.
func savedProof(res statement.Result) savedMapping {
	m := savedMapping{Unproven: res.Unproven}
	for _, c := range res.Checks {
		m.Checks = append(m.Checks, storedCheck{c.Line, c.Printed.String(), c.Read.String(), c.Currency})
	}
	return m
}

// withProof adds where a document stands to what is kept of its import; of another file, nothing.
func withProof(stored any, res statement.Result) any {
	proof := savedProof(res)
	if !proof.Unproven && len(proof.Checks) == 0 {
		return stored
	}
	m, _ := stored.(savedMapping)
	m.Checks, m.Unproven = proof.Checks, proof.Unproven
	return m
}

// confirmed refuses to write an unproven document that was not compared.
func (d *importDraft) confirmed(compared bool) error {
	if d.unproven && !compared {
		return &terms.ErrRule{Code: "unproven_unconfirmed"}
	}
	return nil
}

// proof puts into p where the document stands; of another file it puts nothing.
func (d *importDraft) proof(p *Preview) error {
	if !d.unproven && len(d.checks) == 0 {
		return nil
	}
	p.Unproven = d.unproven
	for _, c := range d.checks {
		var printed, read, gap apd.Decimal
		if _, _, err := printed.SetString(c.Printed); err != nil {
			return err
		}
		if _, _, err := read.SetString(c.Read); err != nil {
			return err
		}
		if _, err := base.Sum.Sub(&gap, &printed, &read); err != nil {
			return err
		}
		p.Checks = append(p.Checks, PreviewCheck{c.Line, c.Printed, c.Read, gap.Text('f'), c.Currency})
	}
	sums, unknown := map[string]*apd.Decimal{}, map[string]bool{}
	for _, r := range d.rows {
		row := r.data.Row
		// A row that the books refuse is among the rejected ones, not among those read.
		if row == nil || r.decision == "rejected" {
			continue
		}
		p.ReadRows++
		if m := amountOf(row.Amount, r.data.Currency); m != nil {
			base.AddTo(sums, r.data.Currency, &m.Amount)
		} else {
			unknown[r.data.Currency] = true
		}
	}
	// A sum that lacks a row is not said.
	for _, currency := range slices.Sorted(maps.Keys(sums)) {
		if m, err := money.Parse(sums[currency].Text('f'), currency); err == nil && !unknown[currency] {
			p.Sums = append(p.Sums, m)
		}
	}
	return nil
}
