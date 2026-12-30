//go:build volume

// go test -tags volume -count=1 -v -run TestImportOnAFullFamily ./internal/ledger/
package ledger_test

import (
	"fmt"
	"testing"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/imports"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/names"
)

// A second file of 5,000 rows, on an account that holds 5,000 operations already, in a family of
// 100,000: the preview in less than 5 s, the commit and either undo in less than 20 s, and « Défaire »
// says what it would take back in less than 1 s.
func TestImportOnAFullFamily(t *testing.T) {
	b := ledgertest.New(t)
	b.Must(b.Names.SetKnownLabel(ctx, b.Alice, names.KnownLabel{Kind: "word", Sense: "both", Label: "shop", Category: b.Food}))
	file := func(ref string) []byte {
		list := make([]ledgertest.BankEntry, 5000)
		for i := range list {
			list[i] = ledgertest.BankEntry{Day: 1 + i%28, Cents: -100 - i%700, Ref: fmt.Sprintf("%s%d", ref, i), Info: fmt.Sprintf("PMT CARTE SHOP %c%c", 'A'+i%26, 'A'+i/26%26)}
		}
		return ledgertest.Camt(ledgertest.IbanJoint, 100_000_000, 1, 31, list)
	}
	b.Load(b.Alice, file("A"))

	// The rest of the family: over six years and four accounts, the same amounts as the file, and the
	// opposite ones now and then.
	super := func(sql string, args ...any) {
		t.Helper()
		_, err := b.DB.Super.Exec(ctx, sql, args...)
		b.Must(err)
	}
	// Loaded without triggers, which check one by one what is built right here.
	super("SET session_replication_role = replica")
	super(`INSERT INTO talent.operation (space_id, id, account_id, currency, amount, operated_on, state, created_by)
		SELECT $1, gen_random_uuid(), ($3::uuid[])[1 + n % 4], 'CHF',
		  CASE WHEN n % 97 = 0 THEN 1 ELSE -1 END * round((100 + n % 700) / 100.0, 2), '2020-02-01'::date + (n % 2200), 'posted', $2
		FROM generate_series(1, 95000) n`, b.Alice.Space, b.Alice.User, []uuid.UUID{b.Joint, b.Private, b.Savings, b.NewAccount(b.Alice, "Fourth", "", "0")})
	super(`INSERT INTO talent.split (space_id, id, operation_id, account_id, currency, amount, kind)
		SELECT o.space_id, gen_random_uuid(), o.id, o.account_id, o.currency, o.amount, 'category' FROM talent.operation o
		WHERE NOT EXISTS (SELECT FROM talent.split s WHERE s.operation_id = o.id)`)
	// The history of each, as the services write it.
	super(`INSERT INTO talent.change_log (space_id, seq, object, object_id, account_id, action, author, after, version)
		SELECT o.space_id, 1000 + row_number() OVER (), 'operation', o.id, o.account_id, 'create', $1, jsonb_build_object(
		  'id', o.id, 'account_id', o.account_id, 'amount', jsonb_build_object('amount', o.amount::text, 'currency', o.currency),
		  'operated_on', o.operated_on, 'state', o.state, 'version', 1, 'splits', '[]'::jsonb), 1
		FROM talent.operation o WHERE NOT EXISTS (SELECT FROM talent.change_log c WHERE c.object_id = o.id)`, b.Alice.User)
	super("UPDATE talent.space SET last_seq = 200000 WHERE id = $1", b.Alice.Space)
	super("SET session_replication_role = origin")
	super("ANALYZE")

	timed := func(what string, budget time.Duration, f func()) {
		start := time.Now()
		f()
		d := time.Since(start)
		t.Logf("%s: %v", what, d.Round(time.Millisecond))
		if d > budget {
			t.Errorf("%s took %v, budget %v", what, d, budget)
		}
	}
	next := func() (u entries.UndoPreview) {
		timed("next undo", time.Second, func() {
			var err error
			u, err = b.NextUndo(ctx, b.Alice)
			b.Must(err)
		})
		if u.Import == nil || !u.Possible || u.Import.Operations != 5000 {
			t.Fatalf("undo = %+v", u)
		}
		return u
	}
	var p imports.Preview
	var r imports.ImportResult
	for _, how := range []string{"undo", "undo import"} {
		timed("preview", 5*time.Second, func() { p = b.PreviewFile(b.Alice, file("B")) })
		if p.Counts["new"] != 5000 {
			t.Fatalf("counts = %v", p.Counts)
		}
		timed("commit", 20*time.Second, func() { r = b.Commit(b.Alice, p) })
		u := next()
		timed(how, 20*time.Second, func() {
			if how == "undo" {
				_, err := b.Undo(ctx, b.Alice, u.ActionRef)
				b.Must(err)
			} else {
				b.Must(b.Imports.UndoImport(ctx, b.Alice, r.ID))
			}
		})
	}
	timed("same file again", 5*time.Second, func() { p = b.PreviewFile(b.Alice, file("A")) })
	if p.Counts["known"] != 5000 {
		t.Fatalf("counts = %v", p.Counts)
	}
}
