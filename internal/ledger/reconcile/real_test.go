package reconcile_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fjacquet/go-bankfiles/statement"
	"github.com/fjacquet/talent/internal/ledger/imports"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/reconcile"
)

// The files of Revolut of one folder, STATEMENT_REAL, imported so that nothing is tied, then repaired: the balances
// and the whole transfers are those of an import in order. Counts only are printed.
func TestRealRepair(t *testing.T) {
	folder := os.Getenv("STATEMENT_REAL")
	if folder == "" {
		t.Skip("STATEMENT_REAL is not set")
	}
	files := map[string][]byte{}
	names, err := filepath.Glob(filepath.Join(folder, "*.csv"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal("cannot read a file")
		}
		if format, ok := statement.Detect(data[:min(len(data), 4096)]); ok {
			files[format] = data
		}
	}
	load := func(b ledgertest.Book, order ...string) {
		for _, format := range order {
			p := b.MakeAccounts(b.David, b.PreviewFile(b.David, files[format]))
			var all []imports.RowChoice
			for _, r := range p.Rows {
				if r.Decision == "check" || r.Reason == "no_bank_line" && order[0] != "revolut" {
					all = append(all, imports.RowChoice{Position: r.Position, Choice: imports.Choice{New: true}})
				}
			}
			if len(all) > 0 {
				p = b.Choose(b.David, all...)
			}
			b.Commit(b.David, p)
		}
	}
	books := func(b ledgertest.Book) (balances []string, whole int) {
		for _, a := range b.AccountList(b.David).Accounts {
			balances = append(balances, a.Name+" "+a.Type+" "+a.Balance.String())
		}
		slices.Sort(balances)
		return balances, b.RowCount("SELECT count(*) FROM (SELECT 1 FROM talent.split WHERE transfer_id IS NOT NULL GROUP BY transfer_id HAVING count(*) = 2) x")
	}
	now := time.Now().UTC().Format(time.RFC3339)
	fresh := ledgertest.New(t).At(now)
	load(fresh, "revolut", "revolut-invest", "revolut-crypto")
	want, whole := books(fresh)

	b := ledgertest.New(t).At(now)
	load(b, "revolut-crypto", "revolut-invest", "revolut")
	_, err = b.DB.Super.Exec(ctx, `UPDATE talent.split s SET transfer_id = gen_random_uuid() WHERE transfer_id IS NOT NULL`)
	b.Must(err)
	start := time.Now()
	list := proposals(b, b.David)
	t.Logf("read in %s", time.Since(start).Round(time.Millisecond))
	kinds := map[string]int{}
	var sure []reconcile.Accepted
	for _, p := range list {
		k := p.Kind + " to confirm"
		if p.Sure {
			k = p.Kind + " sure"
			sure = append(sure, accepted(p))
		}
		kinds[k]++
	}
	t.Logf("proposals %v; whole transfers of an import in order %d", kinds, whole)
	start = time.Now()
	for pairs := range slices.Chunk(sure, reconcile.MaxAccepted) {
		b.Must(b.Reconcile.Apply(ctx, b.David, pairs))
	}
	got, after := books(b)
	t.Logf("tied in %s; whole transfers now %d; still proposed %d", time.Since(start).Round(time.Millisecond), after, len(proposals(b, b.David)))
	for i := range want {
		if i < len(got) && got[i] != want[i] {
			t.Logf("an account differs: %s", strings.Join(strings.Fields(want[i])[:3], " "))
		}
	}
}
