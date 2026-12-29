package ledger_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/fjacquet/talent/internal/testdb"
	"github.com/jackc/pgx/v5"
)

var ctx = context.Background()

type book struct {
	t  *testing.T
	db *testdb.DB
	*ledger.Service
	testdb.Family
}

func newBook(t *testing.T) book {
	db := testdb.New(t)
	return book{t, db, ledger.New(db.App, time.Now), testdb.Seed(t, db)}
}

func (b book) must(err error) {
	b.t.Helper()
	if err != nil {
		b.t.Fatal(err)
	}
}

func (b book) exec(who store.Who, sql string, args ...any) {
	b.t.Helper()
	b.must(b.db.App.Write(ctx, who, func(tx pgx.Tx) error { _, err := tx.Exec(ctx, sql, args...); return err }))
}

// operation writes one operation with one line. No service writes them yet.
func (b book) operation(account uuid.UUID, currency, amount, state string, cleared bool, payee, category any) uuid.UUID {
	b.t.Helper()
	id := uuid.NewV7()
	b.must(b.db.App.Write(ctx, b.Alice, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO operation
			(space_id, id, account_id, currency, amount, operated_on, state, cleared_by, cleared_at, payee_id, created_by)
			VALUES ($1, $2, $3, $4, $5::text::numeric, '2026-02-01', $6, CASE WHEN $7 THEN $8::uuid END,
			  CASE WHEN $7 THEN now() END, $9, $8)`,
			b.Alice.Space, id, account, currency, amount, state, cleared, b.Alice.User, payee)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO split (space_id, id, operation_id, account_id, currency, amount, kind, category_id)
			VALUES ($1, $2, $3, $4, $5, $6::text::numeric, 'category', $7)`,
			b.Alice.Space, uuid.NewV7(), id, account, currency, amount, category)
		return err
	}))
	return id
}

func (b book) accounts(who store.Who) ledger.Accounts {
	b.t.Helper()
	list, err := b.ListAccounts(ctx, who)
	b.must(err)
	return list
}

func find(t *testing.T, list ledger.Accounts, id uuid.UUID) ledger.Account {
	t.Helper()
	for _, a := range list.Accounts {
		if a.ID == id {
			return a
		}
	}
	t.Fatalf("account %s is not listed", id)
	return ledger.Account{}
}

func totals(list ledger.Accounts) (s []string) {
	for _, m := range list.Totals {
		s = append(s, m.String()+" "+m.Currency)
	}
	return s
}

// code checks a refusal of the service.
func code(t *testing.T, err error, want string) {
	t.Helper()
	var rule *ledger.ErrRule
	var conflict *ledger.ErrConflict
	got := ""
	switch {
	case errors.As(err, &rule):
		got = rule.Code
	case errors.As(err, &conflict):
		got = conflict.Code
	case err != nil:
		got = err.Error()
	}
	if got != want {
		t.Fatalf("refusal = %q, want %q", got, want)
	}
}

func cash(currency, opening string) ledger.AccountInput {
	m, err := money.Parse(opening, currency)
	if err != nil {
		panic(err)
	}
	return ledger.AccountInput{Name: "Wallet", Type: "cash", Currency: currency, OpeningBalance: m, OpeningDate: "2026-01-01"}
}

func TestTotalsPerCurrency(t *testing.T) {
	b := newBook(t)
	b.operation(b.Joint, "CHF", "-10.00", "posted", true, nil, nil)
	b.operation(b.Joint, "CHF", "-1.00", "posted", false, nil, nil)
	b.operation(b.Joint, "CHF", "-100.00", "planned", false, nil, nil)
	b.operation(b.Joint, "CHF", "-200.00", "cancelled", false, nil, nil)

	list := b.accounts(b.Alice)
	joint := find(t, list, b.Joint)
	if joint.Balance.String() != "489.00" || joint.ClearedBalance.String() != "490.00" || joint.Level != "holder" {
		t.Fatalf("joint = %s cleared %s level %s", joint.Balance, joint.ClearedBalance, joint.Level)
	}
	// One total per currency, never a sum across them: 1000 + 489 + 2000.
	if want := []string{"3489.00 CHF", "3000.00 EUR", "0.00 USD"}; !slices.Equal(totals(list), want) {
		t.Fatalf("totals = %v", totals(list))
	}

	// Excluded from the total by its owner's arrangement, and closed.
	b.must(b.SetView(ctx, b.Alice, []ledger.View{{Account: b.Private, InTotal: new(false)}}))
	b.must(b.CloseAccount(ctx, b.Alice, b.Dollars))
	if want := []string{"2489.00 CHF", "3000.00 EUR"}; !slices.Equal(totals(b.accounts(b.Alice)), want) {
		t.Fatalf("totals = %v", totals(b.accounts(b.Alice)))
	}
	// Hiding is for display only; in_total is true unless said otherwise.
	b.must(b.SetView(ctx, b.Alice, []ledger.View{{Account: b.Private, Hidden: true}}))
	if want := []string{"3489.00 CHF", "3000.00 EUR"}; !slices.Equal(totals(b.accounts(b.Alice)), want) {
		t.Fatalf("totals = %v", totals(b.accounts(b.Alice)))
	}

	// The balance level: the balance, and nothing of what is private.
	savings := find(t, b.accounts(b.Bruno), b.Savings)
	if savings.Balance.String() != "2000.00" || savings.ClearedBalance != nil || savings.IBANLast4 != "" || savings.OpeningBalance != nil {
		t.Fatalf("savings = %+v", savings)
	}
}

// Sharing an account with a huge balance must not take away the other's list.
func TestFigureOutOfRange(t *testing.T) {
	b := newBook(t)
	huge, err := b.CreateAccount(ctx, b.Alice, cash("CHF", "999999999999999.00"))
	b.must(err)
	b.operation(huge.ID, "CHF", "1.00", "posted", true, nil, nil)
	b.must(b.SetAccess(ctx, b.Alice, huge.ID, b.Bruno.User, 2))
	list := b.accounts(b.Bruno)
	a := find(t, list, huge.ID)
	if a.Balance != nil || a.ClearedBalance != nil || !a.BalanceOutOfRange || a.OpeningBalance == nil {
		t.Fatalf("account = %+v", a)
	}
	// An incomplete total would be a wrong one.
	if len(totals(list)) != 0 || !slices.Equal(list.TotalsOutOfRange, []string{"CHF"}) {
		t.Fatalf("totals = %v, out of range %v", totals(list), list.TotalsOutOfRange)
	}
	// Each figure in range, their sum not; the other currencies keep their total.
	b.must(b.SetAccess(ctx, b.Alice, huge.ID, b.Bruno.User, 0))
	b.must(b.SetAccess(ctx, b.Alice, b.Euros, b.Bruno.User, 2))
	big, err := b.CreateAccount(ctx, b.Bruno, cash("CHF", "999999999999999.00"))
	b.must(err)
	list = b.accounts(b.Bruno)
	if a := find(t, list, big.ID); a.Balance == nil || a.BalanceOutOfRange {
		t.Fatalf("account = %+v", a)
	}
	if !slices.Equal(totals(list), []string{"3000.00 EUR"}) || !slices.Equal(list.TotalsOutOfRange, []string{"CHF"}) {
		t.Fatalf("totals = %v, out of range %v", totals(list), list.TotalsOutOfRange)
	}
}

func TestCurrencyFrozen(t *testing.T) {
	b := newBook(t)
	usd, jpy := "USD", "JPY"
	// Without operations it may change; the opening amount keeps its figures.
	a, err := b.UpdateAccount(ctx, b.Alice, b.Savings, ledger.AccountPatch{Currency: &jpy})
	b.must(err)
	if a.Currency != "JPY" || a.OpeningBalance.String() != "2000" {
		t.Fatalf("account = %+v", a)
	}
	// A given opening balance replaces it, whatever its decimals.
	m, _ := money.Parse("5.50", "USD")
	a, err = b.UpdateAccount(ctx, b.Alice, b.Savings, ledger.AccountPatch{Currency: &usd, OpeningBalance: &m})
	b.must(err)
	if a.OpeningBalance.String() != "5.50" {
		t.Fatalf("account = %+v", a)
	}
	_, err = b.UpdateAccount(ctx, b.Alice, b.Savings, ledger.AccountPatch{Currency: &jpy})
	code(t, err, "amount_scale")

	b.operation(b.Joint, "CHF", "-1.00", "planned", false, nil, nil)
	_, err = b.UpdateAccount(ctx, b.Alice, b.Joint, ledger.AccountPatch{Currency: &usd})
	code(t, err, "currency_frozen")
}

func TestDeleteUsedAccount(t *testing.T) {
	b := newBook(t)
	b.operation(b.Joint, "CHF", "-1.00", "cancelled", false, nil, nil)
	code(t, b.DeleteAccount(ctx, b.Alice, b.Joint, false), "account_in_use")
	b.must(b.DeleteAccount(ctx, b.Alice, b.Savings, false))
	code(t, b.DeleteAccount(ctx, b.Alice, b.Savings, false), "not_found")
}

// With force, all that the account holds goes, and the other accounts keep their balance.
func TestDeleteAccountWithAllItHolds(t *testing.T) {
	b := newBook(t)
	data := camt(ibanJoint, 100000, 1, 31, january)
	p, first := b.load(b.Alice, data)
	account := *p.Accounts[0].Account
	_, err := b.CreateTransfer(ctx, b.Alice, ledger.TransferInput{ID: uuid.NewV7(), OutID: uuid.NewV7(), InID: uuid.NewV7(),
		From: account, To: b.Joint, Sent: amount("CHF", "20.00"), Received: amount("CHF", "20.00"), Date: "2026-02-05"})
	b.must(err)
	balance := func() string {
		for _, a := range b.accounts(b.Alice).Accounts {
			if a.ID == b.Joint {
				return a.Balance.String()
			}
		}
		return "gone"
	}
	before := balance()
	code(t, b.DeleteAccount(ctx, b.Bruno, account, true), "not_found")
	b.must(b.DeleteAccount(ctx, b.Alice, account, true))
	for _, table := range []string{"operation", "split", "bank_line", "allocation"} {
		if n := b.rowCount("SELECT count(*) FROM talent."+table+" WHERE account_id = $1", account); n != 0 {
			t.Errorf("%d rows left in %s", n, table)
		}
	}
	if got := balance(); got != before {
		t.Errorf("the other side: %s, was %s", got, before)
	}
	for _, o := range b.operationsOf(b.Alice, b.Joint) {
		if o.Transfer == nil || o.Transfer.Counterpart != "awaited" {
			t.Errorf("the other side: %+v", o)
		}
	}
	// The list of the imports, and what it had kept of the file, went along.
	if list, err := b.Imports(ctx, b.Alice); err != nil || len(list) != 0 {
		t.Errorf("imports left: %+v %v", list, err)
	}
	if n := b.rowCount("SELECT count(*) FROM talent.import_row"); n != 0 {
		t.Errorf("%d lines of the file are still there", n)
	}
	// What can be undone is asked without a failure, and the same file is read again as new.
	_, err = b.NextUndo(ctx, b.Alice)
	b.must(err)
	if _, again := b.load(b.Alice, data); again.Added != first.Added {
		t.Errorf("read again: %d added, was %d", again.Added, first.Added)
	}
}

func TestCloseNeedsZeroBalance(t *testing.T) {
	b := newBook(t)
	code(t, b.CloseAccount(ctx, b.Alice, b.Joint), "balance_not_zero")
	b.operation(b.Joint, "CHF", "-500.00", "posted", false, nil, nil)
	// Planned operations would stay stuck: the database refuses to touch them once closed.
	planned := b.operation(b.Joint, "CHF", "-1.00", "planned", false, nil, nil)
	code(t, b.CloseAccount(ctx, b.Alice, b.Joint), "has_planned_operations")
	b.exec(b.Alice, "DELETE FROM operation WHERE id = $1", planned)
	b.must(b.CloseAccount(ctx, b.Alice, b.Joint))
	code(t, b.CloseAccount(ctx, b.Alice, b.Joint), "account_closed")
	// The balance of a closed account stays zero.
	m, _ := money.Parse("1.00", "CHF")
	_, err := b.UpdateAccount(ctx, b.Alice, b.Joint, ledger.AccountPatch{OpeningBalance: &m})
	code(t, err, "account_closed")
	b.must(b.ReopenAccount(ctx, b.Alice, b.Joint))
	code(t, b.ReopenAccount(ctx, b.Alice, b.Joint), "account_open")
	_, err = b.UpdateAccount(ctx, b.Alice, b.Joint, ledger.AccountPatch{OpeningBalance: &m})
	b.must(err)
}

func TestAccountViewIsPersonal(t *testing.T) {
	b := newBook(t)
	order := func(who store.Who) (ids []uuid.UUID) {
		for _, a := range b.accounts(who).Accounts {
			ids = append(ids, a.ID)
		}
		return ids
	}
	before := order(b.Bruno)
	b.must(b.SetView(ctx, b.Alice, []ledger.View{
		{Account: b.Savings, Group: "Pots", Position: -2, Hidden: true, InTotal: new(false)},
		{Account: b.Joint, Position: -1},
	}))
	got := order(b.Alice)
	if got[0] != b.Savings || got[1] != b.Joint {
		t.Fatalf("order = %v", got)
	}
	if a := find(t, b.accounts(b.Alice), b.Savings); a.Group != "Pots" || !a.Hidden || a.InTotal {
		t.Fatalf("savings = %+v", a)
	}
	if !slices.Equal(order(b.Bruno), before) {
		t.Fatal("Bruno's order changed")
	}
	if a := find(t, b.accounts(b.Bruno), b.Savings); a.Group != "" || a.Hidden || !a.InTotal {
		t.Fatalf("Bruno's savings = %+v", a)
	}
	// The whole arrangement is replaced.
	b.must(b.SetView(ctx, b.Alice, nil))
	if a := find(t, b.accounts(b.Alice), b.Savings); a.Group != "" || a.Hidden || !a.InTotal {
		t.Fatalf("savings = %+v", a)
	}
	// A hidden account and one that does not exist: the same answer.
	for _, id := range []uuid.UUID{b.Private, uuid.NewV7()} {
		code(t, b.SetView(ctx, b.Bruno, []ledger.View{{Account: id}}), "not_found")
	}
}

func TestSameIBANElsewhere(t *testing.T) {
	b := newBook(t)
	in := cash("CHF", "0")
	in.IBAN = "ch93 0076 2011 6238 5295 7"
	first, err := b.CreateAccount(ctx, b.Alice, in)
	b.must(err)
	if first.IBANLast4 != "2957" {
		t.Fatalf("iban_last4 = %q", first.IBANLast4)
	}
	second, err := b.CreateAccount(ctx, b.Bruno, in)
	b.must(err)
	out, err := json.Marshal(second)
	b.must(err)
	if strings.Contains(string(out), "00762011") || strings.Contains(string(out), first.ID.String()) {
		t.Fatalf("answer = %s", out)
	}
	var stored string
	b.must(b.db.Super.QueryRow(ctx, "SELECT iban FROM talent.account_private WHERE account_id = $1", second.ID).Scan(&stored))
	if stored != "CH9300762011623852957" {
		t.Fatalf("stored %q", stored)
	}

	for number, ok := range map[string]bool{
		"CH9400762011623852957":               false, // wrong check digits
		"GB82 WEST 1234 5698 7654 32":         true,
		"12-345678-9":                         true,
		strings.Repeat("1", 34):               true,
		strings.Repeat("1", 35):               false,
		"CH93\x0000762011623852957":           false,
		"not an iban, a card ending in 1234!": false,
		// Copied from a statement or a web page.
		"CH93\u00a00076\u202f2011-6238-5295-7": true,
		"CH94\u00a00076\u202f2011-6238-5295-7": false,
	} {
		in.IBAN = number
		_, err := b.CreateAccount(ctx, b.Alice, in)
		var rule *ledger.ErrRule
		if ok != (err == nil) || !ok && (!errors.As(err, &rule) || rule.Field != "iban") {
			t.Errorf("%q: %v", number, err)
		}
	}
}

// The database bounds the dates; the service says which field is at fault.
func TestOpeningDateRange(t *testing.T) {
	b := newBook(t)
	for _, day := range []string{"1899-12-31", "2201-01-01"} {
		in := cash("CHF", "0")
		in.OpeningDate = day
		_, err := b.CreateAccount(ctx, b.Alice, in)
		code(t, err, "invalid_request")
	}
}

func TestShareAccountSharesPayees(t *testing.T) {
	b := newBook(t)
	payee := uuid.NewV7()
	b.exec(b.Alice, "INSERT INTO payee (space_id, id, name, owner_id) VALUES ($1, $2, 'Dentist', $3)", b.Alice.Space, payee, b.Alice.User)
	b.operation(b.Private, "CHF", "-1.00", "posted", false, payee, nil)
	b.operation(b.Private, "CHF", "-2.00", "posted", false, payee, nil)
	preview := func() int {
		n, err := b.SharePreview(ctx, b.Alice, b.Private)
		b.must(err)
		return n
	}
	sees := func() (n int) {
		b.must(b.db.App.Read(ctx, b.Bruno, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, "SELECT count(*) FROM payee WHERE id = $1", payee).Scan(&n)
		}))
		return n
	}
	if preview() != 1 || sees() != 0 {
		t.Fatal("before sharing")
	}
	b.must(b.SetAccess(ctx, b.Alice, b.Private, b.Bruno.User, 1))
	if preview() != 1 || sees() != 0 {
		t.Fatal("the balance level shares no payee")
	}
	b.must(b.SetAccess(ctx, b.Alice, b.Private, b.Bruno.User, 2))
	if preview() != 0 || sees() != 1 {
		t.Fatal("after sharing")
	}
}

func TestAccessChangesAreRecorded(t *testing.T) {
	b := newBook(t)
	b.must(b.SetAccess(ctx, b.Alice, b.Joint, b.Chloe.User, 3))
	b.must(b.SetAccess(ctx, b.Alice, b.Joint, b.Chloe.User, 3)) // no change, no line
	b.must(b.SetAccess(ctx, b.Alice, b.Joint, b.Chloe.User, 0))
	history := func(who store.Who) (s string) {
		b.must(b.db.App.Read(ctx, who, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, `SELECT coalesce(string_agg((before->>'level') || '>' || (after->>'level'), ' ' ORDER BY seq), '')
				FROM change_log WHERE object = 'access'`).Scan(&s)
		}))
		return s
	}
	if got := history(b.Alice); got != "read>edit edit>none" {
		t.Fatalf("Alice reads %q", got)
	}
	// Who edits does not learn the levels of the others.
	if got := history(b.Bruno); got != "" {
		t.Fatalf("Bruno reads %q", got)
	}
	code(t, b.SetAccess(ctx, b.Alice, b.Joint, b.Alice.User, 0), "last_holder")
	code(t, b.SetAccess(ctx, b.Alice, b.Joint, b.Alice.User, 3), "last_holder")
	code(t, b.SetAccess(ctx, b.Alice, b.Joint, b.David.User, 2), "not_found")
	// A holder may step down once there is another.
	b.must(b.SetAccess(ctx, b.Alice, b.Joint, b.Bruno.User, 4))
	b.must(b.SetAccess(ctx, b.Alice, b.Joint, b.Alice.User, 0))
}

// Without the Go checks the database refuses on its own, and David gets nothing with a guessed id.
func TestOutsiderAndSkippedChecks(t *testing.T) {
	b := newBook(t)
	for _, skip := range []bool{false, true} {
		b.SkipAccessChecks = skip
		want := "not_found"
		if skip {
			want = "account_closed" // the update touches no row
		}
		code(t, b.CloseAccount(ctx, b.David, b.Savings), want)
		code(t, b.DeleteAccount(ctx, b.David, b.Joint, false), "not_found")
		code(t, b.SetAccess(ctx, b.David, b.Joint, b.David.User, 4), "not_found")
		_, err := b.SharePreview(ctx, b.David, b.Joint)
		code(t, err, "not_found")
		_, err = b.Access(ctx, b.David, b.Joint)
		code(t, err, "not_found")
	}
	b.SkipAccessChecks = false
	code(t, b.DeleteAccount(ctx, b.Bruno, b.Joint, false), "forbidden")
}

// The id comes from the browser, which may not know that its first sending arrived.
func TestAccountSentTwice(t *testing.T) {
	b := newBook(t)
	in := cash("CHF", "500")
	in.ID = uuid.NewV7()
	first, err := b.CreateAccount(ctx, b.Alice, in)
	b.must(err)
	again, err := b.CreateAccount(ctx, b.Alice, in)
	b.must(err)
	if first.ID != in.ID || again.ID != in.ID {
		t.Fatalf("ids %v and %v, want %v", first.ID, again.ID, in.ID)
	}
	other := in
	other.Name = "Another"
	var conflict *ledger.ErrConflict
	if _, err := b.CreateAccount(ctx, b.Alice, other); !errors.As(err, &conflict) || conflict.Code != "id_unavailable" {
		t.Fatalf("another account under the same id: %v", err)
	}
	// To who does not hold it, the id answers like any id in use.
	if _, err := b.CreateAccount(ctx, b.Bruno, in); !errors.As(err, &conflict) || conflict.Code != "id_unavailable" {
		t.Fatalf("the id of another: %v", err)
	}
}
