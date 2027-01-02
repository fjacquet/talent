package httpapi

// Deleting a family, its purge after 30 days, and deleting one's own account.

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/auth"
	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/budgets"
	"github.com/fjacquet/talent/internal/ledger/claims"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/imports"
	"github.com/fjacquet/talent/internal/ledger/loans"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/plan"
	"github.com/fjacquet/talent/internal/ledger/reports"
	"github.com/fjacquet/talent/internal/ledger/securities"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/fjacquet/talent/internal/testdb"
	"github.com/jackc/pgx/v5"
)

func (w *world) exec(sql string, args ...any) {
	w.t.Helper()
	if _, err := w.db.Super.Exec(context.Background(), sql, args...); err != nil {
		w.t.Fatal(err)
	}
}

// key gives user a way to sign in.
func (w *world) key(user uuid.UUID) {
	w.t.Helper()
	w.exec(`INSERT INTO talent.credential (id, user_id, data, device, created_at, last_used_at)
		VALUES ($1, $2, '{}', '', now(), now())`, []byte(user.String()), user)
}

func (w *world) texts(sql string, args ...any) []string {
	w.t.Helper()
	rows, err := w.db.Super.Query(context.Background(), sql, args...)
	if err != nil {
		w.t.Fatal(err)
	}
	list, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		w.t.Fatal(err)
	}
	return list
}

// deletedSince moves the moment a family was deleted into the past, by the clock of the database.
func (w *world) deletedSince(space uuid.UUID, ago string) {
	w.t.Helper()
	w.exec("UPDATE talent.space SET deleted_at = now() - $2::interval WHERE id = $1", space, ago)
}

// tables is every table of the schema, with whether its rows belong to a space.
func (w *world) tables() map[string]bool {
	w.t.Helper()
	rows, err := w.db.Super.Query(context.Background(), `SELECT c.relname::text, EXISTS (SELECT FROM pg_attribute a
		WHERE a.attrelid = c.oid AND a.attname = 'space_id' AND NOT a.attisdropped)
		FROM pg_class c WHERE c.relnamespace = 'talent'::regnamespace AND c.relkind IN ('r', 'p')`)
	if err != nil {
		w.t.Fatal(err)
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var name string
		var spaced bool
		if err := rows.Scan(&name, &spaced); err != nil {
			w.t.Fatal(err)
		}
		out[name] = spaced
	}
	if rows.Err() != nil {
		w.t.Fatal(rows.Err())
	}
	return out
}

// The tables without a space_id: the space itself, what belongs to people, the currencies and the server.
var personTables = []string{"app_user", "ceremony", "credential", "currency", "last_backup", "quote_stop", "recovery_code", "session", "space"}

// rowsOf is every row of one family, table by table. A table that is new here is either of a family,
// with a space_id, or listed in personTables.
func (w *world) rowsOf(space uuid.UUID) map[string]string {
	w.t.Helper()
	out := map[string]string{}
	for table, spaced := range w.tables() {
		column := "space_id"
		if table == "space" {
			column = "id"
		} else if !spaced {
			if !slices.Contains(personTables, table) {
				w.t.Errorf("table %s has no space_id: say in personTables whose rows it holds, or give it one", table)
			}
			continue
		}
		out[table] = w.texts("SELECT coalesce(string_agg(x::text, ';' ORDER BY x::text), '') FROM talent."+table+
			" x WHERE "+column+" = $1", space)[0]
	}
	return out
}

// quoted confirms symbol for a holding and stores a close of day and a split, as the search for quotes does.
func (w *world) quoted(who store.Who, holding uuid.UUID, symbol, day string) {
	w.t.Helper()
	ctx := context.Background()
	if _, err := w.ledger.Securities.UpdateHolding(ctx, who, holding, securities.HoldingPatch{QuoteSymbol: &symbol}); err != nil {
		w.t.Fatal(err)
	}
	if err := w.db.App.Write(ctx, store.Who{}, func(tx pgx.Tx) error {
		// The turns of the day, until that of this holding has had its answer.
		for {
			var claim uuid.UUID
			var asked string
			err := tx.QueryRow(ctx, "SELECT claim, symbol FROM quote_claim($1::text::date)", day).Scan(&claim, &asked)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			} else if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, "SELECT quote_store($1, 'CHF', ARRAY[$2]::text[]::date[], ARRAY[4]::numeric[],"+
				" ARRAY[$2]::text[]::date[], ARRAY[2]::numeric[], ARRAY[1]::numeric[])", claim, day); err != nil {
				return err
			}
		}
	}); err != nil {
		w.t.Fatal(err)
	}
}

// fillBooks leaves in the family of who at least one row in every table that a family has.
func fillBooks(t *testing.T, w *world, who store.Who) {
	t.Helper()
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	chf := func(a string) money.Money {
		t.Helper()
		m, err := money.Parse(a, "CHF")
		must(err)
		return m
	}
	w.exec(`INSERT INTO talent.access_token (id, token_hash, user_id, space_id, name, created_at, expires_at)
		VALUES (gen_random_uuid(), sha256(convert_to($1::text, 'UTF8')), $1::uuid, $2, 'x', now(), now() + interval '1 day')`, who.User, who.Space)
	const iban = "CH5604835012345678009"
	account, err := w.ledger.Accounts.CreateAccount(ctx, who, accounts.AccountInput{Name: "Books", Type: "current", Currency: "CHF",
		IBAN: iban, OpeningBalance: chf("10.00"), OpeningDate: "2026-01-01"})
	must(err)
	must(w.ledger.Accounts.SetView(ctx, who, []accounts.View{{Account: account.ID, Group: "g"}}))
	parent, err := w.ledger.Names.CreateCategory(ctx, who, names.CategoryInput{Name: "Parent", Sense: "expense"})
	must(err)
	child, err := w.ledger.Names.CreateCategory(ctx, who, names.CategoryInput{Name: "Child", Sense: "expense", Parent: &parent.ID})
	must(err)
	low := chf("1.00")
	_, err = w.ledger.Imports.SaveImportRule(ctx, who, uuid.Nil(), imports.ImportRule{Text: "shop", Sense: "expense", Min: &low,
		Account: &account.ID, Category: &child.ID}, false)
	must(err)
	day := terms.Date("2026-02-01")
	_, err = w.ledger.Entries.CreateOperation(ctx, who, entries.OperationInput{ID: uuid.NewV7(), Account: account.ID,
		Amount: chf("-1.00"), OperatedOn: &day, BookedOn: &day, Payee: "Shop",
		Splits: []entries.SplitInput{{Category: &child.ID, Amount: chf("-1.00")}}})
	must(err)
	_, err = w.ledger.Entries.SetLogo(ctx, who, entries.AccountLogo, account.ID, "", []byte("\x89PNG"))
	must(err)
	w.exec("INSERT INTO talent.known_label (space_id, kind, sense, label, written, category_id, position) VALUES ($1, 'name', 'expense', 'bakery', 'Bakery', $2, 1)", who.Space, child.ID)
	w.exec("INSERT INTO talent.label_once (space_id, sense, label, category_id) VALUES ($1, 'expense', 'bakery', $2)", who.Space, child.ID)
	w.exec("INSERT INTO talent.known_site (space_id, label) VALUES ($1, 'shop')", who.Space)
	w.exec(`INSERT INTO talent.invitation (token_hash, kind, space_id, created_by, expires_at)
		VALUES (sha256(convert_to($3, 'UTF8')), 'member', $1, $2, now() + interval '1 day')`, who.Space, who.User, who.Space.String())
	tickAll := func(statement uuid.UUID) {
		t.Helper()
		var ids []uuid.UUID
		for _, id := range w.texts("SELECT id::text FROM talent.operation WHERE space_id = $1 AND account_id = $2 AND statement_id IS NULL AND state = 'posted'", who.Space, account.ID) {
			ids = append(ids, uuid.MustParse(id))
		}
		_, err := w.ledger.Entries.Tick(ctx, who, statement, ids, true)
		must(err)
	}
	// A loan with an instalment recorded.
	till, err := w.ledger.Accounts.CreateAccount(ctx, who, accounts.AccountInput{Name: "Till", Type: "cash", Currency: "CHF",
		OpeningBalance: chf("10.00"), OpeningDate: "2026-01-01"})
	must(err)
	owed, err := w.ledger.Accounts.CreateAccount(ctx, who, accounts.AccountInput{Name: "Owed", Type: "loan", Currency: "CHF",
		OpeningBalance: chf("-100.00"), OpeningDate: "2026-01-01"})
	must(err)
	must(w.ledger.Loans.SetLoan(ctx, who, owed.ID, loans.LoanInput{Kind: "interest", Every: 1, FirstOn: "2026-02-01",
		Insurance: chf("0.00"), Rates: []loans.LoanRate{{From: "2026-01-01", Rate: "1"}}, Paying: entries.Set(&till.ID)}))
	_, err = w.ledger.Loans.RecordInstalment(ctx, who, owed.ID, loans.InstalmentInput{Day: "2026-02-01", Date: "2026-02-01",
		Paid: chf("2.00"), Interest: chf("1.00"), Insurance: chf("0.00"), ExpenseID: uuid.NewV7(), ID: uuid.NewV7(),
		OutID: uuid.NewV7(), InID: uuid.NewV7(), From: till.ID})
	must(err)
	// An expense to be paid back, and the money that did.
	bill, err := w.ledger.Entries.CreateOperation(ctx, who, entries.OperationInput{ID: uuid.NewV7(), Account: till.ID, Amount: chf("-1.00"), OperatedOn: &day})
	must(err)
	repaid, err := w.ledger.Entries.CreateOperation(ctx, who, entries.OperationInput{ID: uuid.NewV7(), Account: till.ID, Amount: chf("1.00"), OperatedOn: &day})
	must(err)
	must(w.ledger.Claims.SetClaim(ctx, who, bill.ID, claims.ClaimInput{Amount: chf("1.00"), From: "Shop"}))
	must(w.ledger.Claims.SetRefund(ctx, who, repaid.ID, []claims.ClaimLink{{Operation: bill.ID, Amount: chf("1.00")}}))
	// A payment that comes back, set aside.
	must(w.ledger.Plan.IgnoreRegular(ctx, who, till.ID, uuid.MustParse(w.texts("SELECT id::text FROM talent.payee WHERE space_id = $1 AND name = 'Shop'", who.Space)[0]), true))
	w.exec(`INSERT INTO talent.transfer_refused (space_id, user_id, one, two)
		SELECT $1, $2, min(id::text)::uuid, max(id::text)::uuid FROM talent.operation WHERE space_id = $1`, who.Space, who.User)
	// A position with a movement and its money, and a price.
	broker, err := w.ledger.Accounts.CreateAccount(ctx, who, accounts.AccountInput{Name: "Broker", Type: "invest", Currency: "CHF",
		OpeningBalance: chf("10.00"), OpeningDate: "2026-01-01"})
	must(err)
	held, err := w.ledger.Securities.CreateHolding(ctx, who, securities.Holding{ID: uuid.NewV7(), Account: broker.ID, Name: "Sample",
		Symbol: "SMPL", Nature: "security", Currency: "CHF"})
	must(err)
	cost := chf("2.00")
	_, err = w.ledger.Securities.CreateTrade(ctx, who, securities.TradeInput{ID: uuid.NewV7(), Holding: held.ID, Day: "2026-02-01",
		Kind: "buy", Quantity: "1", Amount: &cost})
	must(err)
	must(w.ledger.Securities.SetPrice(ctx, who, held.ID, "2026-02-02", "3"))
	w.quoted(who, held.ID, "SMPL", "2026-02-03")
	// A validated statement locks the operation; a draft holds a tick.
	v, err := w.ledger.Entries.OpenStatement(ctx, who, account.ID, entries.StatementInput{To: "2026-02-28", Closing: chf("9.00")})
	must(err)
	tickAll(v.ID)
	_, err = w.ledger.Entries.CloseStatement(ctx, who, v.ID)
	must(err)
	// A series with one occurrence, today, after the statement above.
	_, err = w.ledger.Plan.CreateSchedule(ctx, who, plan.ScheduleInput{ID: uuid.NewV7(), Account: account.ID,
		Template: plan.Template{Amount: chf("-1.00")},
		Rule:     plan.Rule{Every: 1, Unit: "year", Start: terms.Date(time.Now().Format(time.DateOnly)), Count: 1}})
	must(err)
	// An import links a bank line to an operation; then a preview stays.
	preview := func(name, day, amount string) imports.Preview {
		t.Helper()
		p, err := w.ledger.Imports.PreviewImport(ctx, who, imports.ImportFile{Name: name, Data: camtFile(iban, day, amount, "text")})
		must(err)
		return p
	}
	_, err = w.ledger.Imports.CommitImport(ctx, who, preview("one", "2026-03-02", "-2.00").Digest, false)
	must(err)
	// One operation is marked as taken over from another application.
	must(w.db.App.Write(ctx, who, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO history_entry (space_id, operation_id, account_id, import_id, fingerprint)
			SELECT i.space_id, o.id, o.account_id, i.id, 'row:1:x' FROM import i JOIN operation o USING (space_id)
			WHERE o.account_id = $1 LIMIT 1`, account.ID)
		return err
	}))
	preview("two", "2026-03-03", "-3.00")
	draft, err := w.ledger.Entries.OpenStatement(ctx, who, account.ID, entries.StatementInput{To: "2026-03-31", Closing: chf("7.00")})
	must(err)
	tickAll(draft.ID)
	// A merged payee stays as another name of its target; a merge of categories is remembered too.
	_, err = w.ledger.Entries.CreateOperation(ctx, who, entries.OperationInput{ID: uuid.NewV7(), Account: account.ID,
		Amount: chf("-1.00"), OperatedOn: &day, Payee: "Old shop"})
	must(err)
	payee := func(name string) uuid.UUID {
		t.Helper()
		return uuid.MustParse(w.texts("SELECT id::text FROM talent.payee WHERE space_id = $1 AND name = $2", who.Space, name)[0])
	}
	must(w.ledger.MergePayee(ctx, who, payee("Old shop"), payee("Shop")))
	old, err := w.ledger.Names.CreateCategory(ctx, who, names.CategoryInput{Name: "Old", Sense: "expense"})
	must(err)
	must(w.ledger.MergeCategory(ctx, who, old.ID, parent.ID))
	// A budget, shared with whoever else is there, and a goal.
	budget, err := w.ledger.Budgets.CreateBudget(ctx, who, budgets.BudgetInput{Name: "Home", Currency: "CHF", Accounts: []uuid.UUID{account.ID},
		Lines: []budgets.LineInput{{Category: &parent.ID, Side: "spent", Amount: chf("100.00"), Every: 1, Unit: "month", Starts: "2026-01-01"}}})
	must(err)
	others := w.texts("SELECT user_id::text FROM talent.membership WHERE space_id = $1 AND user_id <> $2 LIMIT 1", who.Space, who.User)
	for _, other := range others {
		must(w.ledger.Budgets.ShareBudget(ctx, who, budget, []uuid.UUID{uuid.MustParse(other)}))
	}
	back := 0
	_, err = w.ledger.Reports.SaveReport(ctx, who, reports.ReportSettings{Name: "Month", Period: "month", Back: &back, Side: "spent",
		By: "category", Accounts: &[]uuid.UUID{account.ID}})
	must(err)
	_, err = w.ledger.Budgets.SetGoal(ctx, who, uuid.Nil(), budgets.GoalInput{Name: "Trip", Account: account.ID, Target: chf("500.00")})
	must(err)
	// A closed account refuses the deletion of what it holds: the purge must get past that too.
	closed, err := w.ledger.Accounts.CreateAccount(ctx, who, accounts.AccountInput{Name: "Old", Type: "cash", Currency: "CHF",
		OpeningBalance: chf("1.00"), OpeningDate: "2026-01-01"})
	must(err)
	_, err = w.ledger.Names.CreateAlias(ctx, who, names.AliasInput{Name: "Shop", Starts: []string{"shop"}})
	must(err)
	must(w.ledger.Names.RefuseAlias(ctx, who, "kiosk"))
	// So does a project with an operation on that account.
	project, err := w.ledger.Entries.CreateProject(ctx, who, entries.ProjectInput{Name: "Works", Amount: chf("100.00")})
	must(err)
	_, err = w.ledger.Entries.CreateOperation(ctx, who, entries.OperationInput{ID: uuid.NewV7(), Account: closed.ID, Amount: chf("-1.00"), OperatedOn: &day, Project: &project})
	must(err)
	must(w.ledger.Accounts.CloseAccount(ctx, who, closed.ID))
}

// deletionStage is two families with books: Alice's, with Bruno and Chloe, and David's, which Bruno is
// in too.
func deletionStage(t *testing.T) (*world, testdb.Family) {
	t.Helper()
	w := newWorld(t)
	f := testdb.Seed(t, w.db)
	w.exec("INSERT INTO talent.membership (space_id, user_id, role) VALUES ($1, $2, 'member')", f.David.Space, f.Bruno.User)
	fillBooks(t, w, f.Alice)
	fillBooks(t, w, f.David)
	return w, f
}

// signedIn gives who a browser with a session verified now.
func (w *world) signedIn(user uuid.UUID) *client {
	w.t.Helper()
	c := w.client()
	token := "token-" + uuid.NewV7().String()
	w.exec(`INSERT INTO talent.session (id, token_hash, user_id, device, limited, created_at, used_at, verified_at, expires_at)
		VALUES ($1, sha256($2::text::bytea), $3, '', false, $4, $4, $4, $4::timestamptz + interval '1 day')`,
		uuid.NewV7(), token, user, w.now)
	c.cookies[sessionCookie] = &http.Cookie{Name: sessionCookie, Value: token}
	return c
}

func TestDeleteFamily(t *testing.T) {
	w, f := deletionStage(t)
	alice, bruno, david := w.signedIn(f.Alice.User), w.signedIn(f.Bruno.User), w.signedIn(f.David.User)
	path := "/spaces/" + f.Alice.Space.String()
	invitation := tokenOf(alice.want(alice.do("POST", path+"/invitations", nil), 201)["url"].(string))
	other := w.rowsOf(f.David.Space)

	bruno.problem(bruno.do("DELETE", path, `{"name":"Home"}`), 403, "admin_required")
	david.problem(david.do("DELETE", path, `{"name":"Home"}`), 404, "not_found")
	alice.problem(alice.do("DELETE", path, `{"name":"home"}`), 422, "name_mismatch")
	w.pass(11 * time.Minute)
	alice.problem(alice.do("DELETE", path, `{"name":"Home"}`), 403, "reauth_required")
	w.exec("UPDATE talent.session SET verified_at = $1", w.svc.Now())
	alice.want(alice.do("DELETE", path, `{"name":" Home "}`), 204)

	for name, c := range map[string]*client{"administrator": alice, "member": bruno} {
		for _, p := range []string{path, path + "/accounts", path + "/operations"} {
			c.problem(c.do("GET", p, nil), 410, "space_deleted")
		}
		c.problem(c.do("DELETE", path, `{"name":"Home"}`), 410, "space_deleted")
		me := c.want(c.do("GET", "/me", nil), 200)
		for _, s := range me["spaces"].([]any) {
			if s.(map[string]any)["id"] == f.Alice.Space.String() {
				t.Errorf("%s still has the family: %v", name, me["spaces"])
			}
		}
		gone := me["deleted_spaces"].([]any)
		if len(gone) != 1 {
			t.Fatalf("%s: deleted_spaces = %v", name, gone)
		}
		one := gone[0].(map[string]any)
		if one["name"] != "Home" || one["id"] != f.Alice.Space.String() || one["deleted_at"] == nil {
			t.Errorf("%s: deleted space = %v", name, one)
		}
		// Who may take it back is told until when.
		if until, told := one["restorable_until"]; told != (name == "administrator") {
			t.Errorf("%s: restorable_until = %v", name, until)
		}
	}
	david.problem(david.do("GET", path, nil), 404, "not_found")
	if gone := david.want(david.do("GET", "/me", nil), 200)["deleted_spaces"].([]any); len(gone) != 0 {
		t.Errorf("an outsider sees %v", gone)
	}
	stranger := w.client()
	stranger.problem(stranger.do("POST", "/invitations/inspect", map[string]string{"token": invitation}), 410, "invitation_unusable")
	stranger.problem(stranger.do("POST", "/invitations/accept/begin", acceptBody(invitation, "New")), 410, "invitation_unusable")
	david.problem(david.do("POST", "/invitations/join", map[string]string{"token": invitation, "language": "fr"}), 410, "invitation_unusable")
	bruno.want(bruno.do("GET", "/spaces/"+f.David.Space.String()+"/accounts", nil), 200)
	for table, rows := range w.rowsOf(f.David.Space) {
		if rows != other[table] {
			t.Errorf("the other family changed in %s", table)
		}
	}
}

// Whatever the Go code does, the database shows and writes nothing of a deleted family.
func TestDeletedFamilyIsOutOfReachInTheDatabase(t *testing.T) {
	w, f := deletionStage(t)
	ctx := context.Background()
	deletes := func(who store.Who) (done bool) {
		t.Helper()
		if err := w.db.App.Write(ctx, who, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, "SELECT delete_space()").Scan(&done)
		}); err != nil {
			t.Fatal(err)
		}
		return done
	}
	if deletes(f.Bruno) || deletes(store.Who{User: f.David.User, Space: f.Alice.Space}) {
		t.Fatal("who does not administer a family deleted it")
	}
	if !deletes(f.Alice) {
		t.Fatal("the administrator could not delete")
	}
	before := w.rowsOf(f.Alice.Space)
	for _, who := range []store.Who{f.Alice, f.Bruno} {
		for table, spaced := range w.tables() {
			if !spaced && table != "space" && table != "app_user" {
				continue
			}
			var n int
			err := w.db.App.Read(ctx, who, func(tx pgx.Tx) error {
				return tx.QueryRow(ctx, "SELECT count(*) FROM "+table).Scan(&n)
			})
			// The tables of sign-in are refused to this role altogether.
			if err == nil && n != 0 {
				t.Errorf("%d rows of %s are readable", n, table)
			}
		}
	}
	for _, sql := range []string{
		"UPDATE space SET deleted_at = NULL",
		"SELECT restore_space(current_setting('app.space_id')::uuid)",
		"SELECT purge_space()",
		"DELETE FROM membership WHERE space_id = current_setting('app.space_id')::uuid",
		// Without a WHERE, no read policy is asked: the delete policy must refuse on its own.
		"DELETE FROM membership",
		"UPDATE operation SET note = 'x'",
		"DELETE FROM split",
		"SELECT create_account(gen_random_uuid(), 'A', 'cash', 'CHF', NULL, NULL, 0, '2026-01-01')",
	} {
		// Bruno too: Alice is the last administrator, whose row another rule keeps.
		for _, who := range []store.Who{f.Alice, f.Bruno} {
			_ = w.db.App.Write(ctx, who, func(tx pgx.Tx) error {
				_, err := tx.Exec(ctx, sql)
				return err
			})
		}
	}
	for table, rows := range w.rowsOf(f.Alice.Space) {
		if rows != before[table] {
			t.Errorf("a deleted family changed in %s", table)
		}
	}
}

// Every route of a family, to everyone, once it is deleted.
func TestEveryRouteOfADeletedFamily(t *testing.T) {
	for _, skip := range []bool{false, true} {
		s := newStage(t, skip)
		s.t = t
		s.exec("UPDATE talent.space SET deleted_at = now() WHERE id::text = $1", s.spaces[holder])
		before := s.ledgerState(t)
		for _, r := range matrix {
			method, pattern, _ := strings.Cut(r.route, " ")
			if !strings.HasPrefix(pattern, "/api/v1/spaces/{space}") {
				continue
			}
			for person := range people {
				if person == ownSpace {
					continue
				}
				path := r.path
				res := s.clients[person].do(method, s.fill(path, person), s.fill(r.body, person))
				if !skip {
					want := 404
					switch person {
					case holder, editor, reader, balance, none, admin:
						want = 410
					case anonymous:
						want = 401
					}
					if res.Code != want {
						t.Errorf("%s as %s: %d %s, want %d", r.route, personNames[person], res.Code, res.Body, want)
					}
				} else if res.Code >= 500 {
					t.Errorf("%s as %s without the Go checks: %d %s", r.route, personNames[person], res.Code, res.Body)
				}
				s.leaks(t, person, res.Body.String())
			}
		}
		if s.ledgerState(t) != before {
			t.Error("a deleted family changed")
		}
	}
}

func purge(t *testing.T, w *world) int {
	t.Helper()
	n, err := w.svc.Purge(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// Test 25: nothing of the family is left in any table after the 30 days.
func TestPurge(t *testing.T) {
	w, f := deletionStage(t)
	for table, rows := range w.rowsOf(f.Alice.Space) {
		if rows == "" {
			t.Errorf("fillBooks leaves no row in %s: seed it, or the purge of it is not tested", table)
		}
	}
	other := w.rowsOf(f.David.Space)
	// I1: with the family go those who have no other and no way to sign in. Alice has a key, Ada a
	// code; Ben never registered; Cid left, and Dee deleted their account, so history alone names them.
	w.key(f.Alice.User)
	ada, ben, cid := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	for id, name := range map[uuid.UUID]string{ada: "Ada", ben: "Ben", cid: "Cid"} {
		w.exec("INSERT INTO talent.app_user (id, name) VALUES ($1, $2)", id, name)
		w.exec("INSERT INTO talent.membership (space_id, user_id, role) VALUES ($1, $2, 'member')", f.Alice.Space, id)
	}
	w.exec("INSERT INTO talent.recovery_code (hash, user_id) VALUES ('\\x0a', $1)", ada)
	w.exec("DELETE FROM talent.membership WHERE user_id = $1", cid)

	if n := purge(t, w); n != 0 {
		t.Fatalf("purged %d families that nobody deleted", n)
	}
	w.deletedSince(f.Alice.Space, "719 hours 59 minutes")
	if n := purge(t, w); n != 0 {
		t.Fatalf("purged %d families before the 30 days", n)
	}
	w.deletedSince(f.Alice.Space, "720 hours")
	if n := purge(t, w); n != 1 {
		t.Fatalf("purged %d families, want 1", n)
	}
	for table, rows := range w.rowsOf(f.Alice.Space) {
		if rows != "" {
			t.Errorf("%s still holds %s", table, rows)
		}
	}
	for table, rows := range w.rowsOf(f.David.Space) {
		if rows != other[table] {
			t.Errorf("the other family changed in %s", table)
		}
	}
	// Bruno is in David's family too; Chloe had no way in.
	want := []string{"Ada", "Alice", "Bruno", "David"}
	if got := w.texts("SELECT name FROM talent.app_user ORDER BY name"); !slices.Equal(got, want) {
		t.Errorf("people after the purge = %v, want %v", got, want)
	}
	if n := purge(t, w); n != 0 {
		t.Fatalf("a second run purged %d", n)
	}
	alice := w.signedIn(f.Alice.User)
	me := alice.want(alice.do("GET", "/me", nil), 200)
	if len(me["spaces"].([]any)) != 0 || len(me["deleted_spaces"].([]any)) != 0 {
		t.Errorf("profile after the purge = %v", me)
	}
	alice.problem(alice.do("GET", "/spaces/"+f.Alice.Space.String(), nil), 404, "not_found")
}

// One family that fails stays whole, and does not keep the next one; a later run takes it.
func TestPurgeInterruptedAndRunAgain(t *testing.T) {
	w, f := deletionStage(t)
	w.deletedSince(f.Alice.Space, "800 hours")
	w.deletedSince(f.David.Space, "750 hours")
	first := w.rowsOf(f.Alice.Space)
	// The older family fails at its very end.
	w.exec(`CREATE FUNCTION talent.stop() RETURNS trigger LANGUAGE plpgsql AS 'BEGIN RAISE EXCEPTION ''stop''; END';
		GRANT EXECUTE ON FUNCTION talent.stop() TO talent_policy`)
	w.exec("CREATE TRIGGER stop BEFORE DELETE ON talent.space FOR EACH ROW WHEN (OLD.id = '" + f.Alice.Space.String() + "') EXECUTE FUNCTION talent.stop()")
	n, err := w.svc.Purge(context.Background())
	if err == nil || n != 1 {
		t.Fatalf("purge with a family that fails = %d, %v", n, err)
	}
	if strings.Contains(err.Error(), "Home") {
		t.Errorf("the error names the family: %v", err)
	}
	for table, rows := range w.rowsOf(f.Alice.Space) {
		if rows != first[table] {
			t.Errorf("the family that failed is half gone: %s", table)
		}
	}
	for table, rows := range w.rowsOf(f.David.Space) {
		if rows != "" {
			t.Errorf("%s still holds %s", table, rows)
		}
	}
	w.exec("DROP TRIGGER stop ON talent.space")
	if n := purge(t, w); n != 1 {
		t.Fatalf("run again = %d", n)
	}
	for table, rows := range w.rowsOf(f.Alice.Space) {
		if rows != "" {
			t.Errorf("%s still holds %s", table, rows)
		}
	}
}

// The name that a deleted account left in one family goes with that family.
func TestPurgeForgetsADeletedAccount(t *testing.T) {
	w, f := deletionStage(t)
	bruno := w.signedIn(f.Bruno.User)
	w.exec("DELETE FROM talent.membership WHERE user_id = $1", f.Bruno.User)
	bruno.want(bruno.do("DELETE", "/me", nil), 204)
	named := func() int { return w.count("SELECT count(*) FROM talent.app_user WHERE id = $1", f.Bruno.User) }
	w.deletedSince(f.David.Space, "721 hours")
	purge(t, w)
	if named() != 1 {
		t.Fatal("the name left while the first family's history needs it")
	}
	w.deletedSince(f.Alice.Space, "721 hours")
	purge(t, w)
	if named() != 0 {
		t.Error("the name stays though no family is left that speaks of them")
	}
}

// The operator, without an identifier, reads which families can still be taken back.
func TestDeletedFamilies(t *testing.T) {
	w, f := deletionStage(t)
	ctx := context.Background()
	w.deletedSince(f.Alice.Space, "1 hour")
	w.deletedSince(f.David.Space, "721 hours")
	list, err := w.svc.DeletedFamilies(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != f.Alice.Space || list[0].Name != "Home" || list[0].Until == nil ||
		list[0].Until.Sub(list[0].Deleted) != 720*time.Hour {
		t.Fatalf("deleted families = %+v", list)
	}
}

func TestTwoServersPurgeAtOnce(t *testing.T) {
	w, f := deletionStage(t)
	ctx := context.Background()
	w.deletedSince(f.Alice.Space, "800 hours")
	w.deletedSince(f.David.Space, "750 hours")
	// The one that holds the lock is another server at work.
	held, err := w.db.Super.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := held.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('talent:purge', 0))"); err != nil {
		t.Fatal(err)
	}
	if n := purge(t, w); n != 0 {
		t.Fatalf("purged %d while another copy runs", n)
	}
	if err := held.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var counts [2]int
	for i := range counts {
		svc, err := auth.New(w.db.Auth, testOrigin, time.Now)
		if err != nil {
			t.Fatal(err)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			var err error
			if counts[i], err = svc.Purge(ctx); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if counts[0]+counts[1] != 2 {
		t.Errorf("purged %v, want 2 in all", counts)
	}
}

func TestRestoreFamily(t *testing.T) {
	w, f := deletionStage(t)
	ctx := context.Background()
	alice := w.signedIn(f.Alice.User)
	path := "/spaces/" + f.Alice.Space.String()
	before := w.rowsOf(f.Alice.Space)
	alice.want(alice.do("DELETE", path, `{"name":"Home"}`), 204)
	w.deletedSince(f.Alice.Space, "720 hours")
	if err := w.svc.RestoreSpace(ctx, f.Alice.Space); err != auth.ErrNotRestorable {
		t.Fatalf("restore after 30 days: %v", err)
	}
	w.deletedSince(f.Alice.Space, "719 hours 59 minutes")
	if err := w.svc.RestoreSpace(ctx, f.Alice.Space); err != nil {
		t.Fatal(err)
	}
	alice.want(alice.do("GET", path+"/accounts", nil), 200)
	after := w.rowsOf(f.Alice.Space)
	for table, rows := range after {
		// Deleting a family voids its invitations and tokens, and writing takes a number of the space.
		if table != "invitation" && table != "access_token" && table != "space" && rows != before[table] {
			t.Errorf("%s changed", table)
		}
	}
	if after["invitation"] != "" {
		t.Error("an old invitation came back")
	}
	if after["access_token"] != "" {
		t.Error("a token came back")
	}
	if err := w.svc.RestoreSpace(ctx, f.Alice.Space); err != auth.ErrNotRestorable {
		t.Errorf("restoring a family that is there: %v", err)
	}
	if err := w.svc.RestoreSpace(ctx, uuid.NewV7()); err != auth.ErrNotRestorable {
		t.Errorf("restoring a family that never was: %v", err)
	}
}

func TestDeleteAccount(t *testing.T) {
	w, f := deletionStage(t)
	alice, bruno, chloe := w.signedIn(f.Alice.User), w.signedIn(f.Bruno.User), w.signedIn(f.Chloe.User)
	gone := func(user uuid.UUID) {
		t.Helper()
		for _, table := range []string{"session", "credential", "recovery_code", "membership"} {
			if n := w.count("SELECT count(*) FROM talent."+table+" WHERE user_id = $1", user); n != 0 {
				t.Errorf("%d rows of %s left", n, table)
			}
		}
	}
	alice.problem(alice.do("DELETE", "/me", nil), 409, "has_family")
	alice.want(alice.do("DELETE", "/spaces/"+f.Alice.Space.String(), `{"name":"Home"}`), 204)
	// It can still be taken back: its people are still of it.
	chloe.problem(chloe.do("DELETE", "/me", nil), 409, "has_family")
	w.exec("INSERT INTO talent.recovery_code (hash, user_id) VALUES ('\\x02', $1)", f.Chloe.User)
	w.deletedSince(f.Alice.Space, "721 hours")
	purge(t, w)
	w.pass(11 * time.Minute)
	chloe.problem(chloe.do("DELETE", "/me", nil), 403, "reauth_required")
	w.exec("UPDATE talent.session SET verified_at = $1", w.svc.Now())

	// Bruno is in David's family too.
	bruno.problem(bruno.do("DELETE", "/me", nil), 409, "has_family")

	chloe.want(chloe.do("DELETE", "/me", nil), 204)
	gone(f.Chloe.User)
	if len(chloe.cookies) != 0 {
		t.Error("the cookie stays")
	}
	if n := w.count("SELECT count(*) FROM talent.app_user WHERE id = $1", f.Chloe.User); n != 0 {
		t.Error("the person stays though no family has a history of them")
	}

	// Bruno leaves David's family, where they wrote: the name stays there, as that of a former member.
	david := w.signedIn(f.David.User)
	second := "/spaces/" + f.David.Space.String()
	bruno.want(bruno.do("POST", second+"/categories", `{"name":"Mine","sense":"expense"}`), 201)
	bruno.want(bruno.do("DELETE", second+"/members/"+f.Bruno.User.String(), nil), 204)
	history := w.rowsOf(f.David.Space)
	bruno.want(bruno.do("DELETE", "/me", nil), 204)
	gone(f.Bruno.User)
	if n := w.count("SELECT count(*) FROM talent.app_user WHERE id = $1 AND name = 'Bruno'", f.Bruno.User); n != 1 {
		t.Error("the name left the history of a family")
	}
	for table, rows := range w.rowsOf(f.David.Space) {
		if rows != history[table] {
			t.Errorf("the other family changed in %s", table)
		}
	}
	david.want(david.do("GET", second+"/accounts", nil), 200)
}
