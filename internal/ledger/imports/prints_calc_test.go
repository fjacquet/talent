package imports

import (
	"slices"
	"testing"
	"uuid"

	"github.com/fjacquet/go-bankfiles/statement"
	"github.com/fjacquet/talent/internal/money"
)

func TestIdentifyRows(t *testing.T) {
	account, entry := uuid.NewV7(), uuid.NewV7()
	coffee, err := money.Parse("-4.50", "CHF")
	if err != nil {
		t.Fatal(err)
	}
	draft := func(format string, refs ...string) *importDraft {
		d := &importDraft{format: format}
		acct := &importAccount{from: "2026-01-01", to: "2026-01-31"}
		for i, ref := range refs {
			d.rows = append(d.rows, &importRow{position: i + 1, account: account, acct: acct, amount: &coffee, decision: "new",
				data: storedRow{Row: &statement.Row{BookedOn: "2026-01-05", Text: "coffee", Ref: ref}}})
		}
		return d
	}
	line := func(f string, linked bool) heldLine {
		return heldLine{account: account, fingerprint: f, amount: coffee, date: "2026-01-05", linked: linked}
	}
	said := func(d *importDraft) (out []string) {
		for _, r := range d.rows {
			out = append(out, r.decision+" "+r.reason)
		}
		return out
	}

	// Of three identical rows, as many as are held are known; the others take the free ranks.
	d := draft("csv", "", "", "")
	b := rowPrint("csv", d.rows[0].data.Row, coffee)
	d.history = true
	made := line(b+":2", false)
	made.operation = &entry
	held, err := d.identify([]heldLine{made})
	if err != nil {
		t.Fatal(err)
	}
	if got := said(d); !slices.Equal(got, []string{"known unlinked", "new ", "new "}) {
		t.Errorf("csv: %q", got)
	}
	if d.rows[1].fingerprint != b+":1" || d.rows[2].fingerprint != b+":3" || d.rows[0].spare != b+":4" {
		t.Errorf("ranks: %q %q, spare %q", d.rows[1].fingerprint, d.rows[2].fingerprint, d.rows[0].spare)
	}
	if !held[account][b+":2"] || !d.claimed[entry] || len(d.loose) != 1 {
		t.Errorf("held %v, claimed %v, loose %d", held, d.claimed, len(d.loose))
	}

	// A day at the edge of a CSV is a doubt.
	d = draft("csv", "")
	d.rows[0].acct.from = "2026-01-05"
	if _, err := d.identify([]heldLine{line(b+":1", true)}); err != nil || d.rows[0].reason != "edge_day" {
		t.Errorf("edge: %v %q", err, said(d))
	}

	// A reference: an undo left a gap before the rank held, and the first rank is the bare one.
	d = draft("camt053", "A", "A")
	if _, err := d.identify([]heldLine{line("ref:1:A:2", true)}); err != nil {
		t.Fatal(err)
	}
	if d.rows[0].fingerprint != "ref:1:A:2" || d.rows[0].decision != "known" || d.rows[1].fingerprint != "ref:1:A" {
		t.Errorf("reference: %q %q %q", said(d), d.rows[0].fingerprint, d.rows[1].fingerprint)
	}

	// Held with another amount, a reference names another movement.
	d = draft("camt053", "A")
	other := line("ref:1:A", true)
	other.amount = coffee.Neg()
	if _, err := d.identify([]heldLine{other}); err != nil || d.rows[0].decision != "new" || d.rows[0].fingerprint != "ref:1:A:2" {
		t.Errorf("other amount: %v %q %q", err, said(d), d.rows[0].fingerprint)
	}
}
