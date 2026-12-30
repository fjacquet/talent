//go:build volume

// go test -tags volume -count=1 -v -run TestVolume ./internal/ledger/
package ledger_test

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"os"
	"strconv"
	"testing"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/ledger/budgets"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/imports"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/reports"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/store"
	"github.com/fjacquet/talent/internal/testdb"
	"github.com/jackc/pgx/v5"
)

const (
	volume = 100_000
	budget = 500 * time.Millisecond
)

// seedVolume adds 100 000 operations over 20 accounts and six years, each with its creation in the
// history. Alice holds the accounts, Bruno reads 15 of them; target is one he wrote.
func seedVolume(t *testing.T, b ledgertest.Book) (accounts []uuid.UUID, names []string, target uuid.UUID) {
	t.Helper()
	r := rand.New(rand.NewPCG(1, 2))
	super := func(sql string, args ...any) {
		t.Helper()
		_, err := b.DB.Super.Exec(ctx, sql, args...)
		b.Must(err)
	}
	space := b.Alice.Space
	accounts = []uuid.UUID{b.Joint, b.Private, b.Savings}
	for len(accounts) < 20 {
		id := uuid.NewV7()
		super("INSERT INTO talent.account (space_id, id, name, type, currency) VALUES ($1, $2, 'Account', 'current', 'CHF')", space, id)
		super("INSERT INTO talent.account_private (space_id, account_id, opening_balance, opening_date) VALUES ($1, $2, 0, '2020-01-01')", space, id)
		super("INSERT INTO talent.account_access (space_id, account_id, user_id, level) VALUES ($1, $2, $3, 4)", space, id, b.Alice.User)
		accounts = append(accounts, id)
	}
	// Bruno edits 10 accounts, reads 5, and does not see 5.
	super("DELETE FROM talent.account_access WHERE user_id = $1", b.Bruno.User)
	for i, a := range accounts[:15] {
		level := 3
		if i >= 10 {
			level = 2
		}
		super("INSERT INTO talent.account_access (space_id, account_id, user_id, level) VALUES ($1, $2, $3, $4)", space, a, b.Bruno.User, level)
	}

	words := []string{"Épicerie", "Boulangerie", "Café", "Pharmacie", "Garage", "Librairie", "Crèche", "Fromagerie", "Théâtre", "Bœuf"}
	var payees []uuid.UUID
	var rows [][]any
	for i := range 2000 {
		id, name := uuid.NewV7(), words[i%len(words)]+" "+strconv.Itoa(i)
		payees, names = append(payees, id), append(names, name)
		rows = append(rows, []any{space, id, name, b.Alice.User, true})
	}
	// Loaded without triggers, which check one by one what is built right here.
	super("SET session_replication_role = replica")
	load := func(table string, columns []string, rows [][]any) {
		t.Helper()
		_, err := b.DB.Super.CopyFrom(ctx, pgx.Identifier{"talent", table}, columns, pgx.CopyFromRows(rows))
		b.Must(err)
	}
	load("payee", []string{"space_id", "id", "name", "owner_id", "shared"}, rows)

	var operations, splits, history [][]any
	start := time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC)
	for i := range volume {
		id, account, p := uuid.NewV7(), accounts[r.IntN(len(accounts))], r.IntN(len(payees))
		// A few payees come back far more often than the others.
		if r.IntN(2) == 0 {
			p = r.IntN(50)
		}
		day := start.AddDate(0, 0, r.IntN(6*365))
		cents := r.IntN(40000) - 30000
		value := ledgertest.Amount("CHF", fmt.Sprintf("%.2f", float64(cents)/100))
		var note any
		if i%3 == 0 {
			note = "Réglé à la caisse, reçu n° " + strconv.Itoa(i)
		}
		author := b.Alice.User
		if i%2 == 0 && account == accounts[0] {
			author, target = b.Bruno.User, id
		}
		operations = append(operations, []any{space, id, account, "CHF", value.String(), day, "posted", payees[p], note, author})
		splits = append(splits, []any{space, uuid.NewV7(), id, account, "CHF", value.String(), "category", b.Food})
		d := terms.Date(day.Format(time.DateOnly))
		snapshot, err := json.Marshal(entries.Operation{ID: id, Account: account, Amount: value, OperatedOn: &d, Payee: names[p],
			PayeeID: &payees[p], State: "posted", Status: "entered", CreatedBy: author, Version: 1, Splits: []entries.Split{}})
		b.Must(err)
		history = append(history, []any{space, int64(i + 1), "operation", id, account, "create", author, string(snapshot), 1})
	}
	load("operation", []string{"space_id", "id", "account_id", "currency", "amount", "operated_on", "state", "payee_id", "note", "created_by"}, operations)
	load("split", []string{"space_id", "id", "operation_id", "account_id", "currency", "amount", "kind", "category_id"}, splits)
	load("change_log", []string{"space_id", "seq", "object", "object_id", "account_id", "action", "author", "after", "version"}, history)
	super("UPDATE talent.space SET last_seq = $1 WHERE id = $2", volume, space)
	super("SET session_replication_role = origin")
	super("VACUUM ANALYZE")

	return accounts, names, target
}

// TestSeedRestore fills the database of deploy/test-restore-time.sh, which gives both URLs.
func TestSeedRestore(t *testing.T) {
	superURL, appURL := os.Getenv("TALENT_SEED_URL"), os.Getenv("TALENT_SEED_APP_URL")
	if superURL == "" || appURL == "" {
		t.Skip("run by deploy/test-restore-time.sh")
	}
	super, err := pgx.Connect(ctx, superURL)
	if err != nil {
		t.Fatal(err)
	}
	defer super.Close(ctx)
	app, err := store.Open(ctx, appURL)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	db := &testdb.DB{App: app, Super: super}
	seedVolume(t, ledgertest.Book{T: t, DB: db, Service: ledger.New(app, time.Now), Family: testdb.Seed(t, db)})
}

// The budgets are measured as a member who reads 15 of the accounts, through row-level security.
func TestVolume(t *testing.T) {
	b := ledgertest.New(t)
	accounts, names, target := seedVolume(t, b)
	measure := func(name string, f func() error) {
		t.Helper()
		var worst time.Duration
		// More than the five runs after which PostgreSQL may switch to a generic plan.
		for range 8 {
			begin := time.Now()
			b.Must(f())
			worst = max(worst, time.Since(begin))
		}
		t.Logf("%-36s %4d ms", name, worst.Milliseconds())
		if worst > budget {
			t.Errorf("%s takes %v, more than %v", name, worst, budget)
		}
	}
	list := func(f entries.ListFilter) func() error {
		return func() error { _, err := b.Entries.ListOperations(ctx, b.Bruno, f); return err }
	}
	measureExport(t, &b, "of all 100 000 operations", b.Alice)
	measureExport(t, &b, "of the operations Bruno reads", b.Bruno)
	first, err := b.Entries.ListOperations(ctx, b.Bruno, entries.ListFilter{})
	b.Must(err)
	t.Logf("Bruno reads %d operations", first.Count)
	aYear := terms.Date(time.Now().AddDate(-1, 0, 0).Format(time.DateOnly))
	measure("list, first page", list(entries.ListFilter{}))
	measure("list, next page", list(entries.ListFilter{Cursor: first.NextCursor}))
	measure("list of one account", list(entries.ListFilter{Account: &accounts[1]}))
	measure("list of one month", list(entries.ListFilter{From: "2024-03-01", To: "2024-03-31"}))
	measure("list of one category", list(entries.ListFilter{Category: &b.Food}))
	measure("text search, many matches", list(entries.ListFilter{Text: "epicerie"}))
	measure("text search, in the notes", list(entries.ListFilter{Text: "recu n° 999"}))
	measure("text search, no match", list(entries.ListFilter{Text: "introuvable"}))
	measure("amount over, many matches", list(entries.ListFilter{AmountGt: "50"}))
	measure("text and amount", list(entries.ListFilter{Text: "epicerie", AmountGte: "100", AmountLte: "200"}))
	measure("text or exact amount", list(entries.ListFilter{Text: "49.90", OrAmount: "49.90"}))
	measure("summary, all years", func() error { _, err := b.Entries.Summary(ctx, b.Bruno, "", ""); return err })
	measure("summary, one month", func() error { _, err := b.Entries.Summary(ctx, b.Bruno, "2024-03-01", "2024-03-31"); return err })
	for _, by := range []string{"category", "payee", "account"} {
		measure("spending by "+by+", all years", func() error {
			_, err := b.Reports.Spending(ctx, b.Bruno, reports.SpendingQuery{By: by})
			return err
		})
	}
	measure("spending by category, one month", func() error {
		_, err := b.Reports.Spending(ctx, b.Bruno, reports.SpendingQuery{From: "2024-03-01", To: "2024-03-31", By: "category"})
		return err
	})
	measure("net worth by month, six years", func() error {
		_, err := b.Reports.NetWorth(ctx, b.Bruno, reports.NetWorthQuery{From: "2021-01-01", Step: "month"})
		return err
	})
	measure("net worth by week", func() error {
		_, err := b.Reports.NetWorth(ctx, b.Bruno, reports.NetWorthQuery{Step: "week"})
		return err
	})
	measure("net worth by day over a year", func() error {
		_, err := b.Reports.NetWorth(ctx, b.Bruno, reports.NetWorthQuery{From: aYear, Step: "day"})
		return err
	})
	measure("net worth, all", func() error {
		_, err := b.Reports.NetWorth(ctx, b.Bruno, reports.NetWorthQuery{Step: "auto"})
		return err
	})
	measure("one account, all", func() error {
		_, err := b.Reports.NetWorth(ctx, b.Bruno, reports.NetWorthQuery{Step: "auto", Account: &accounts[1]})
		return err
	})
	measure("situation", func() error { _, err := b.Reports.Situation(ctx, b.Bruno); return err })
	measure("running total of a category, a year", func() error {
		_, err := b.Budgets.RunningTotal(ctx, b.Bruno, budgets.RunningQuery{From: aYear, Category: &b.Food, Side: "spent", Currency: "CHF"})
		return err
	})
	measure("running total of a category, all", func() error {
		_, err := b.Budgets.RunningTotal(ctx, b.Bruno, budgets.RunningQuery{Category: &b.Food, Side: "spent", Currency: "CHF"})
		return err
	})
	measure("list behind a report row", list(entries.ListFilter{Category: &b.Food, Subcategories: true, Side: "spent", State: "posted"}))
	measure("payee suggestions, no prefix", func() error { _, err := b.Names.SuggestPayees(ctx, b.Bruno, ""); return err })
	measure("payee suggestions, prefix", func() error { _, err := b.Names.SuggestPayees(ctx, b.Bruno, "epi"); return err })
	measure("accounts with balances", func() error { _, err := b.Accounts.ListAccounts(ctx, b.Bruno); return err })
	measure("one operation", func() error { _, err := b.Entries.GetOperation(ctx, b.Bruno, target); return err })
	measure("history of an operation", func() error { _, err := b.History(ctx, b.Bruno, target); return err })
	measure("undo preview", func() error { _, err := b.NextUndo(ctx, b.Bruno); return err })
	measure("create with a payee", func() error {
		in := b.Spend(accounts[0], "-1.00")
		in.Payee = names[1]
		_, err := b.Entries.CreateOperation(ctx, b.Bruno, in)
		return err
	})
	measure("create with a new payee", func() error {
		in := b.Spend(accounts[0], "-1.00")
		in.Payee = uuid.NewV7().String()
		_, err := b.Entries.CreateOperation(ctx, b.Bruno, in)
		return err
	})
	measure("create a transfer", func() error {
		_, err := b.Entries.CreateTransfer(ctx, b.Bruno, ledgertest.Chf(accounts[0], accounts[1], "1.00"))
		return err
	})
	// The copy of a device: its own limit, as it is asked at most once a minute.
	begin := time.Now()
	books, err := b.Export.Copy(ctx, b.Bruno)
	b.Must(err)
	took := time.Since(begin)
	body, err := json.Marshal(books)
	b.Must(err)
	var packed bytes.Buffer
	z := gzip.NewWriter(&packed)
	_, err = z.Write(body)
	b.Must(err)
	b.Must(z.Close())
	t.Logf("copy: %d operations from %s, %d ms, %d KB, %d KB compressed",
		len(books.Operations), books.From, took.Milliseconds(), len(body)/1000, packed.Len()/1000)
	measure("undo", func() error {
		p, err := b.NextUndo(ctx, b.Bruno)
		if err == nil {
			_, err = b.Undo(ctx, b.Bruno, p.ActionRef)
		}
		return err
	})
}

// A year of 100 000 operations: the page of budgets and the list behind a line stay under 500 ms.
func TestVolumeBudgets(t *testing.T) {
	b := ledgertest.New(t)
	accounts, _, _ := seedVolume(t, b)
	var categories []uuid.UUID
	for i := range 30 {
		c, err := b.Names.CreateCategory(ctx, b.Alice, names.CategoryInput{Name: "C" + strconv.Itoa(i), Sense: "expense"})
		b.Must(err)
		categories = append(categories, c.ID)
	}
	year := time.Now().Year() - 1
	for _, sql := range []string{
		"SET session_replication_role = replica",
		fmt.Sprintf("UPDATE talent.operation SET operated_on = date '%d-01-01' + mod(abs(hashtext(id::text)), 365)", year),
		"SET session_replication_role = origin",
	} {
		_, err := b.DB.Super.Exec(ctx, sql)
		b.Must(err)
	}
	_, err := b.DB.Super.Exec(ctx, "UPDATE talent.split SET category_id = ($1::uuid[])[1 + mod(abs(hashtext(id::text)), 30)]", categories)
	b.Must(err)
	_, err = b.DB.Super.Exec(ctx, "VACUUM ANALYZE")
	b.Must(err)
	var lines []budgets.LineInput
	for _, c := range append(categories[:20], uuid.Nil()) {
		id := &c
		if c == uuid.Nil() {
			id = nil
		}
		lines = append(lines, budgets.LineInput{Category: id, Side: "spent", Amount: ledgertest.Amount("CHF", "1000"), Every: 1, Unit: "month",
			Starts: terms.Date(fmt.Sprintf("%d-01-01", year)), Carry: true})
	}
	id, err := b.Budgets.CreateBudget(ctx, b.Bruno, budgets.BudgetInput{Name: "All", Currency: "CHF", Accounts: accounts[:15], Lines: lines})
	b.Must(err)
	day := terms.Date(fmt.Sprintf("%d-12-15", year))
	var line uuid.UUID
	measure := func(name string, f func() error) {
		t.Helper()
		var worst time.Duration
		for range 8 {
			begin := time.Now()
			b.Must(f())
			worst = max(worst, time.Since(begin))
		}
		t.Logf("%-36s %4d ms", name, worst.Milliseconds())
		if worst > budget {
			t.Errorf("%s takes %v, more than %v", name, worst, budget)
		}
	}
	measure("budgets, a year carried over", func() error {
		list, err := b.Budgets.Budgets(ctx, b.Bruno, day)
		if err == nil {
			line = list[0].Lines[0].ID
		}
		return err
	})
	measure("running total of a budget line", func() error {
		_, err := b.Budgets.RunningTotal(ctx, b.Bruno, budgets.RunningQuery{Budget: &id, Line: &line, Date: day})
		return err
	})
	measure("list of a budget line", func() error {
		_, err := b.Entries.ListOperations(ctx, b.Bruno, entries.ListFilter{Budget: &id, Line: &line, Date: day})
		return err
	})
}

// Twelve months ahead, habits over the last six of 100 000 operations, with 200 series.
func TestVolumeForecast(t *testing.T) {
	b := ledgertest.New(t)
	accounts, _, _ := seedVolume(t, b)
	// The history ends last month, as the books of somebody who keeps them.
	for _, sql := range []string{
		"SET session_replication_role = replica",
		"UPDATE talent.operation SET operated_on = current_date - 1 - mod(abs(hashtext(id::text)), 365 * 6)",
		"SET session_replication_role = origin",
		"VACUUM ANALYZE",
	} {
		_, err := b.DB.Super.Exec(ctx, sql)
		b.Must(err)
	}
	for i := range 200 {
		b.Series(b.Alice, b.Rent(accounts[i%10], time.Now().Format(time.DateOnly)))
	}
	_, err := b.DB.Super.Exec(ctx, "VACUUM ANALYZE")
	b.Must(err)
	measure := func(name string, f func()) {
		t.Helper()
		var worst time.Duration
		for range 8 {
			begin := time.Now()
			f()
			worst = max(worst, time.Since(begin))
		}
		t.Logf("%-36s %4d ms", name, worst.Milliseconds())
		if worst > budget {
			t.Errorf("%s takes %v, more than %v", name, worst, budget)
		}
	}
	measure("forecast, twelve months", func() {
		r, err := b.Plan.Forecast(ctx, b.Bruno, 12)
		b.Must(err)
		if len(r.Lines) != 16 || r.Lines[0].Habits == nil {
			t.Fatalf("lines = %d", len(r.Lines))
		}
	})
	measure("series, two years ahead", func() {
		list, err := b.Plan.Schedules(ctx, b.Bruno, terms.Date(time.Now().AddDate(2, 0, 0).Format(time.DateOnly)))
		b.Must(err)
		if len(list) != 200 {
			t.Fatalf("series = %d", len(list))
		}
	})
}

// A rule over 100 000 operations: what it would change and the save of it answer under a second.
func TestVolumeRules(t *testing.T) {
	b := ledgertest.New(t)
	seedVolume(t, b)
	measure := func(name string, f func()) {
		t.Helper()
		begin := time.Now()
		f()
		took := time.Since(begin)
		t.Logf("%-36s %4d ms", name, took.Milliseconds())
		if took > time.Second {
			t.Errorf("%s takes %v, more than a second", name, took)
		}
	}
	for _, c := range []struct {
		name, text string
		apply      bool
		tooMany    bool
	}{
		{"nothing matches", "introuvable", true, false},
		{"a payee seen often", "epicerie 40", true, false},
		{"more than one save takes", "rie", false, true},
	} {
		rule := imports.ImportRule{Text: c.text, Sense: "expense", Category: &b.Fees}
		measure("preview, "+c.name, func() {
			p, err := b.Imports.PreviewImportRule(ctx, b.Alice, uuid.Nil(), rule)
			b.Must(err)
			t.Logf("%d operations", p.Count)
			if p.TooMany != c.tooMany || len(p.Operations) > 100 {
				t.Fatalf("too many %v, %d shown", p.TooMany, len(p.Operations))
			}
		})
		var saved imports.SavedRule
		measure("save, "+c.name, func() {
			var err error
			saved, err = b.Imports.SaveImportRule(ctx, b.Alice, uuid.Nil(), rule, c.apply)
			b.Must(err)
		})
		// The undo goes one by one: said, not held to the second. It is what limits a save to 1000.
		if saved.Changed > 0 {
			begin := time.Now()
			p, err := b.NextUndo(ctx, b.Alice)
			b.Must(err)
			looked := time.Since(begin)
			_, err = b.Undo(ctx, b.Alice, p.ActionRef)
			b.Must(err)
			t.Logf("undo of %d: preview %v, undo %v", saved.Changed, looked, time.Since(begin)-looked)
		}
		measure("save again, "+c.name, func() {
			_, err := b.Imports.SaveImportRule(ctx, b.Alice, saved.Rule.ID, saved.Rule, c.apply)
			b.Must(err)
		})
	}
}

// Reading by id sorts in the order asked: the offline copy asks for 20 000 at once.
func TestVolumeByID(t *testing.T) {
	b := ledgertest.New(t)
	ids := make([]uuid.UUID, 20_000)
	for i := range ids {
		ids[i] = uuid.NewV7()
	}
	begin := time.Now()
	var n int
	b.Must(b.DB.App.Read(ctx, b.Alice, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT count(*) FROM (SELECT id FROM "+entries.IDsInOrder+" ORDER BY n) q", ids).Scan(&n)
	}))
	if took := time.Since(begin); n != len(ids) || took > 300*time.Millisecond {
		t.Errorf("%d ids in order in %v", n, took)
	}
}
