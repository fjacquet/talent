package store_test

import (
	"strings"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

var importTables = []string{"import", "import_row", "import_account", "bank_line", "allocation"}

// A bank line and its link follow the level on their account.
func TestBankLinesByPerson(t *testing.T) {
	l := newLedger(t)
	imp := preview(l, l.Alice)
	type account struct {
		id   uuid.UUID
		op   entry
		line bankLine
	}
	accounts := map[string]*account{"Private": {id: l.Private}, "Joint": {id: l.Joint}, "Savings": {id: l.Savings}}
	for _, a := range accounts {
		a.op, a.line = simple(a.id, "-20"), newLine(imp, a.id, "-10")
		must(t, l.write(l.Alice, func(tx pgx.Tx) error {
			if err := addOp(tx, a.op); err != nil {
				return err
			}
			if err := addBankLine(tx, a.line); err != nil {
				return err
			}
			return allocate(tx, a.line, a.op, "-10")
		}))
	}
	mine := map[store.Who]uuid.UUID{l.Alice: imp, l.Bruno: preview(l, l.Bruno), l.Chloe: preview(l, l.Chloe)}
	people := []struct {
		name        string
		who         store.Who
		account     string
		read, write bool
	}{
		{"holder", l.Alice, "Joint", true, true},
		{"edit", l.Bruno, "Joint", true, true},
		{"read", l.Chloe, "Joint", true, false},
		{"balance", l.Bruno, "Savings", false, false},
		{"none", l.Bruno, "Private", false, false},
	}
	for _, c := range people {
		a := accounts[c.account]
		want := 0
		if c.read {
			want = 1
		}
		for _, table := range []string{"bank_line", "allocation"} {
			if got := seen(l, c.who, table, a.id); got != want {
				t.Errorf("%s: %d rows of %s, want %d", c.name, got, table, want)
			}
		}
	}
	for _, c := range people {
		a := accounts[c.account]
		again := func(tx pgx.Tx) error { return addBankLine(tx, newLine(mine[c.who], a.id, "-1")) }
		link := func(tx pgx.Tx) error {
			b := newLine(mine[c.who], a.id, "-1")
			if err := addBankLine(tx, b); err != nil {
				return err
			}
			return allocate(tx, b, a.op, "-1")
		}
		if c.write {
			must(t, l.write(c.who, link))
			continue
		}
		code(t, l.write(c.who, again), "42501")
		code(t, l.write(c.who, func(tx pgx.Tx) error { return allocate(tx, a.line, a.op, "-1") }), "42501")
		for _, table := range []string{"allocation", "bank_line"} {
			if n := l.affected(c.who, "DELETE FROM "+table+" WHERE account_id = $1", a.id); n != 0 {
				t.Errorf("%s: deleted %d rows of %s", c.name, n, table)
			}
		}
	}
	// Someone who edits signs a link with their own name.
	b := newLine(imp, l.Joint, "-1")
	must(t, l.write(l.Alice, func(tx pgx.Tx) error { return addBankLine(tx, b) }))
	code(t, l.run(l.Bruno, `INSERT INTO allocation (space_id, line_id, operation_id, account_id, currency, amount, method, author)
		VALUES (`+curSpace+`, $1, $2, $3, 'CHF', -1, 'manual', $4)`, b.ID, accounts["Joint"].op.ID, l.Joint, l.Alice.User), "42501")

	david := l.David
	david.Space = l.Alice.Space
	_, err := l.db.Super.Exec(t.Context(), "DELETE FROM talent.membership WHERE user_id = $1", l.Bruno.User)
	must(t, err)
	for name, who := range map[string]store.Who{"other space": l.David, "guessed space": david, "former member": l.Bruno} {
		for _, table := range importTables {
			if got := get[int](l, who, "SELECT count(*) FROM "+table); got != 0 {
				t.Errorf("%s: %d rows of %s", name, got, table)
			}
		}
		// David may have imports of his own, in his own space.
		if who != l.David {
			code(t, l.write(who, func(tx pgx.Tx) error { return addImport(tx, uuid.NewV7()) }), "42501")
		}
	}
}

const rowSQL = "INSERT INTO import_row (space_id, import_id, position, account_id, data, decision, reason) VALUES (" +
	curSpace + ", $1, $2, $3, '{}', 'new', '')"

const accountSQL = "INSERT INTO import_account (space_id, import_id, key, account_id, currency) VALUES (" +
	curSpace + ", $1, $2, $3, 'CHF')"

// Acceptance test 8, for a preview: it belongs to its author, holder of the account or not.
func TestImportIsForItsAuthor(t *testing.T) {
	l := newLedger(t)
	imp := preview(l, l.Bruno)
	must(t, l.run(l.Bruno, rowSQL, imp, 1, l.Joint))
	must(t, l.run(l.Bruno, accountSQL, imp, "a", l.Joint))
	tables := []string{"import", "import_row", "import_account"}
	for _, table := range tables {
		if got := get[int](l, l.Bruno, "SELECT count(*) FROM "+table); got != 1 {
			t.Errorf("author: %d rows of %s", got, table)
		}
		for name, who := range map[string]store.Who{"holder": l.Alice, "reader": l.Chloe} {
			if got := get[int](l, who, "SELECT count(*) FROM "+table); got != 0 {
				t.Errorf("%s: %d rows of %s", name, got, table)
			}
			if n := l.affected(who, "DELETE FROM "+table); n != 0 {
				t.Errorf("%s: deleted %d rows of %s", name, n, table)
			}
		}
	}
	if n := l.affected(l.Alice, "UPDATE import SET mapping = '{}'"); n != 0 {
		t.Fatal("Alice changed the import of Bruno")
	}
	code(t, l.run(l.Alice, rowSQL, imp, 2, nil), "42501")
	code(t, l.run(l.Alice, accountSQL, imp, "b", nil), "42501")
	code(t, l.run(l.Alice, `INSERT INTO import (space_id, id, author, state, format, file_name, file_hash)
		VALUES (`+curSpace+`, uuidv7(), $1, 'preview', 'csv', 'a', $2)`, l.Chloe.User, fileHash), "42501")

	// A row names only an account its author edits: hidden, read or unknown, one answer.
	for _, account := range []uuid.UUID{l.Private, l.Savings, uuid.NewV7()} {
		code(t, l.run(l.Bruno, rowSQL, imp, 2, account), "42501")
		code(t, l.run(l.Bruno, accountSQL, imp, "b", account), "42501")
		code(t, l.run(l.Bruno, "UPDATE import_row SET account_id = $1", account), "42501")
		code(t, l.run(l.Bruno, "UPDATE import_account SET account_id = $1", account), "42501")
	}
	must(t, l.run(l.Bruno, `UPDATE import_row SET decision = 'link', targets = ARRAY[uuidv7()], choice = '{"a":1}'`))
	code(t, l.run(l.Bruno, "UPDATE import_row SET data = '{}'"), "42501")
	code(t, l.run(l.Bruno, "UPDATE import SET file_hash = $1", fileHash), "42501")
	// They follow their import.
	must(t, l.run(l.Bruno, "DELETE FROM import WHERE id = $1", imp))
	if n := l.superCount("SELECT (SELECT count(*) FROM talent.import_row) + (SELECT count(*) FROM talent.import_account)"); n != 0 {
		t.Fatalf("%d rows left", n)
	}
}

// An account may go while someone's preview names it: the preview says nothing and holds nothing back.
func TestPreviewDoesNotHoldAnAccount(t *testing.T) {
	l := newLedger(t)
	imp := preview(l, l.Bruno)
	must(t, l.run(l.Bruno, rowSQL, imp, 1, l.Joint))
	must(t, l.run(l.Bruno, accountSQL, imp, "a", l.Joint))
	must(t, l.run(l.Alice, "DELETE FROM account WHERE id = $1", l.Joint))
	for _, table := range []string{"import_row", "import_account"} {
		if !get[bool](l, l.Bruno, "SELECT account_id IS NULL FROM "+table) {
			t.Errorf("%s keeps the account", table)
		}
	}
}

// A reader of an account learns the id of an import from its lines, and nothing more.
func TestImportIdSaysNothing(t *testing.T) {
	l := newLedger(t)
	imp := preview(l, l.Alice)
	must(t, l.write(l.Alice, func(tx pgx.Tx) error { return addBankLine(tx, newLine(imp, l.Joint, "-1")) }))
	preview(l, l.Bruno)
	for _, id := range []uuid.UUID{imp, uuid.NewV7()} {
		refused(t, l.write(l.Bruno, func(tx pgx.Tx) error { return addBankLine(tx, newLine(id, l.Joint, "-1")) }), "not_found")
	}
}

func TestAuthRoleSeesNoImport(t *testing.T) {
	l := newLedger(t)
	for _, table := range importTables {
		code(t, l.db.Auth.Read(t.Context(), l.Alice, func(tx pgx.Tx) error {
			_, err := tx.Exec(t.Context(), "SELECT FROM "+table)
			return err
		}), "42501")
	}
}

func TestBackupDumpsTheImports(t *testing.T) {
	l := newLedger(t)
	imp := preview(l, l.Alice)
	b := newLine(imp, l.Private, "-7654321.09")
	must(t, l.write(l.Alice, func(tx pgx.Tx) error { return addBankLine(tx, b) }))
	if out := l.db.Dump(t); !strings.Contains(out, "-7654321.09") || !strings.Contains(out, "march.csv") {
		t.Error("imports missing from the dump")
	}
}
