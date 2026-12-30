package ledger_test

// testdata/old_books.json holds every table of one invented family as the code of commit cd52bd2 wrote
// it (dumped row by row by a throwaway program, never by hand): its change_log is what servers hold.
// The test must read it unchanged, whatever package writes such rows now.

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/store"
	"github.com/fjacquet/talent/internal/testdb"
	"github.com/jackc/pgx/v5"
)

// loadOldBooks writes the frozen rows as they are, without triggers. Only the columns that the old rows
// name are written, so that a later column takes its default.
func loadOldBooks(t *testing.T, db *testdb.DB) {
	t.Helper()
	text, err := os.ReadFile("testdata/old_books.json")
	if err != nil {
		t.Fatal(err)
	}
	var tables map[string][]map[string]json.RawMessage
	if err := json.Unmarshal(text, &tables); err != nil {
		t.Fatal(err)
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := db.Super.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec("SET session_replication_role = replica")
	for name, rows := range tables {
		columns := strings.Join(slices.Sorted(maps.Keys(rows[0])), ", ")
		data, err := json.Marshal(rows)
		if err != nil {
			t.Fatal(err)
		}
		table := pgx.Identifier{"talent", name}.Sanitize()
		exec("INSERT INTO "+table+" ("+columns+") SELECT "+columns+" FROM jsonb_populate_recordset(NULL::"+table+", $1::text::jsonb)",
			string(data))
	}
	exec("SET session_replication_role = origin")
}

func TestChangeLogReadsBack(t *testing.T) {
	db := testdb.New(t)
	loadOldBooks(t, db)
	id := uuid.MustParse
	alice := store.Who{Space: id("00000000-0000-7000-8000-000000000001"), User: id("00000000-0000-7000-8000-000000000002")}
	private, joint, securities := id("00000000-0000-7000-8000-000000000010"), id("00000000-0000-7000-8000-000000000011"),
		id("00000000-0000-7000-8000-000000000012")
	bakery := id("00000000-0000-7000-8000-000000000130")
	linked, occurrence, bought := id("01a2c79a-875b-7c6a-a21f-44d1fef12487"), id("01a2c79a-878c-7fb2-b950-29885f331881"),
		id("01a2c79a-87be-7ca3-ab71-723b1531717f")
	b := ledgertest.Book{T: t, DB: db, Family: testdb.Family{Alice: alice}}.At("2026-04-15T10:00:00Z")

	side := func(o *entries.Operation) string {
		if o == nil {
			return "none"
		}
		day := o.OperatedOn
		if day == nil {
			day = o.BookedOn
		}
		return fmt.Sprintf("%s %s %s %s", o.Amount.String(), *day, o.Payee, o.Status)
	}
	for _, c := range []struct {
		operation uuid.UUID
		entries   []string
	}{
		{id("00000000-0000-7000-8000-000000000100"), []string{
			"update: -50.00 2026-04-02 Corner Shop entered > -65.00 2026-04-02 Corner Shop entered",
			"create: none > -50.00 2026-04-02 Corner Shop entered"}},
		{id("00000000-0000-7000-8000-000000000111"), []string{"create: none > -200.00 2026-04-03  entered"}},
		{id("00000000-0000-7000-8000-000000000112"), []string{"create: none > 200.00 2026-04-03  entered"}},
		{linked, []string{
			"match: -40.00 2026-04-06 Shop One entered > -40.00 2026-04-06 Shop One cleared",
			"detach: -40.00 2026-04-06 Shop One cleared > -40.00 2026-04-06 Shop One entered",
			"create: none > -40.00 2026-04-06 Shop One cleared"}},
		{occurrence, []string{
			"update: -100.00 2026-05-01 Landlord planned > -120.00 2026-05-01 Landlord planned",
			"create: none > -100.00 2026-05-01 Landlord planned"}},
		{bought, []string{"create: none > -105.00 2026-04-08  entered"}},
		{bakery, []string{"create: none > -8.00 2026-04-09 Bakery Old entered"}},
	} {
		history, err := b.History(ctx, alice, c.operation)
		b.Must(err)
		var got []string
		for _, e := range history {
			got = append(got, e.Action+": "+side(e.Before)+" > "+side(e.After))
		}
		ledgertest.Want(t, got, c.entries...)
	}

	// books says the balances of Private, Joint and Securities, then what a balance does not show: the
	// payee of the merged operation, the series, the linked operation and what is held.
	books := func() string {
		list := b.AccountList(alice)
		out := []string{}
		for _, account := range []uuid.UUID{private, joint, securities} {
			out = append(out, ledgertest.Find(t, list, account).Balance.String())
		}
		gone := func(err error) {
			t.Helper()
			if err != nil && !errors.Is(err, terms.ErrGone) {
				t.Fatal(err)
			}
		}
		payee := "-"
		o, err := b.Entries.GetOperation(ctx, alice, bakery)
		if gone(err); err == nil {
			payee = o.Payee
		}
		series := "-"
		schedules, err := b.Plan.Schedules(ctx, alice, "2026-05-31")
		b.Must(err)
		for _, s := range schedules {
			series = s.Amount.String()
		}
		status := "-"
		o, err = b.Entries.GetOperation(ctx, alice, linked)
		if gone(err); err == nil {
			status = o.Status
		}
		held := "-"
		portfolio, err := b.Securities.Portfolio(ctx, alice, &securities)
		b.Must(err)
		for _, p := range portfolio.Positions {
			held = p.Quantity
		}
		return strings.Join(append(out, payee, series, status, held), " | ")
	}
	ledgertest.Want(t, []string{books()}, "718.00 | 660.00 | 1895.00 | Bakery New | -120.00 | cleared | 10")

	for _, step := range []struct{ action, books string }{
		{"merge", "718.00 | 660.00 | 1895.00 | Bakery Old | -120.00 | cleared | 10"},
		{"create", "727.00 | 660.00 | 1895.00 | Bakery Old | -120.00 | cleared | 10"},
		{"create", "735.00 | 660.00 | 1895.00 | - | -120.00 | cleared | 10"},
		{"create", "735.00 | 660.00 | 2000.00 | - | -120.00 | cleared | 0"}, // the movement of securities
		{"update", "735.00 | 660.00 | 2000.00 | - | -100.00 | cleared | 0"}, // the series
		{"create", "735.00 | 660.00 | 2000.00 | - | - | cleared | 0"},       // the series
		{"match", "735.00 | 660.00 | 2000.00 | - | - | entered | 0"},
		{"detach", "735.00 | 660.00 | 2000.00 | - | - | cleared | 0"},
		{"create", "735.00 | 700.00 | 2000.00 | - | - | - | 0"},  // the import
		{"create", "935.00 | 500.00 | 2000.00 | - | - | - | 0"},  // the transfer
		{"update", "950.00 | 500.00 | 2000.00 | - | - | - | 0"},  // the expense
		{"create", "1000.00 | 500.00 | 2000.00 | - | - | - | 0"}, // the expense
	} {
		next := b.Next(alice)
		if !next.Possible || next.Action != step.action {
			t.Fatalf("next = %+v, want %q before %q", next, step.action, step.books)
		}
		_, err := b.Undo(ctx, alice, next.ActionRef)
		b.Must(err)
		ledgertest.Want(t, []string{books()}, step.books)
	}
	if next := b.Next(alice); next.Possible || next.Reason != "nothing" {
		t.Fatalf("next = %+v, want nothing left", next)
	}
}
