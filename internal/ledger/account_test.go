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
	code(t, b.DeleteAccount(ctx, b.Alice, b.Joint), "account_in_use")
	b.must(b.DeleteAccount(ctx, b.Alice, b.Savings))
	code(t, b.DeleteAccount(ctx, b.Alice, b.Savings), "not_found")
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
	if strings.Contains(string(out), "0076") || strings.Contains(string(out), first.ID.String()) {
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
	} {
		in.IBAN = number
		_, err := b.CreateAccount(ctx, b.Alice, in)
		var rule *ledger.ErrRule
		if ok != (err == nil) || !ok && (!errors.As(err, &rule) || rule.Field != "iban") {
			t.Errorf("%q: %v", number, err)
		}
	}
}

func TestDeleteUsedCategory(t *testing.T) {
	b := newBook(t)
	b.operation(b.Private, "CHF", "-5.00", "posted", false, nil, b.Food)
	// A locked line, on the same hidden account, is reclassified like the others.
	_, err := b.db.Super.Exec(ctx, "UPDATE talent.operation SET statement_id = uuidv7()")
	b.must(err)
	child, err := b.CreateCategory(ctx, b.Bruno, ledger.CategoryInput{Name: "Snacks", Sense: "expense", Parent: &b.Food})
	b.must(err)
	code(t, b.DeleteCategory(ctx, b.Bruno, b.Food, &b.Fees), "category_has_children")
	b.must(b.DeleteCategory(ctx, b.Bruno, child.ID, nil))

	income, err := b.CreateCategory(ctx, b.Bruno, ledger.CategoryInput{Name: "Pay", Sense: "income"})
	b.must(err)
	unknown := uuid.NewV7()
	for _, r := range []uuid.UUID{b.Food, income.ID, unknown} {
		code(t, b.DeleteCategory(ctx, b.Bruno, b.Food, &r), "category_replacement")
	}
	// Bruno reclassifies what he does not see, and learns nothing: not even whether there was any.
	b.must(b.DeleteCategory(ctx, b.Bruno, b.Food, &b.Fees))
	var category uuid.UUID
	b.must(b.db.Super.QueryRow(ctx, "SELECT category_id FROM talent.split").Scan(&category))
	if category != b.Fees {
		t.Fatalf("category = %s", category)
	}
	var seen string
	b.must(b.db.App.Read(ctx, b.Bruno, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT coalesce(string_agg(c::text, ' '), '') FROM change_log c").Scan(&seen)
	}))
	if strings.Contains(seen, b.Private.String()) || !strings.Contains(seen, b.Food.String()) {
		t.Fatalf("Bruno reads %s", seen)
	}
}

func TestSeedCategories(t *testing.T) {
	b := newBook(t)
	// Something exists already: no effect.
	b.must(b.SeedCategories(ctx, b.Alice, "fr"))
	list, err := b.Categories(ctx, b.Alice)
	b.must(err)
	if len(list) != 2 {
		t.Fatalf("%d categories", len(list))
	}
	for language, word := range map[string]string{"fr": "Alimentation", "en": "Food"} {
		_, err := b.db.Super.Exec(ctx, "DELETE FROM talent.category")
		b.must(err)
		b.must(b.SeedCategories(ctx, b.David, language))
		list, err := b.Categories(ctx, b.David)
		b.must(err)
		names, children := []string{}, 0
		for _, c := range list {
			names = append(names, c.Name)
			if c.Parent != nil {
				children++
			}
		}
		if len(list) != 16 || children == 0 || !slices.Contains(names, word) {
			t.Fatalf("%s: %d children in %q", language, children, names)
		}
	}
	code(t, b.SeedCategories(ctx, b.David, "de"), "invalid_request")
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
		code(t, b.DeleteAccount(ctx, b.David, b.Joint), "not_found")
		code(t, b.SetAccess(ctx, b.David, b.Joint, b.David.User, 4), "not_found")
		_, err := b.SharePreview(ctx, b.David, b.Joint)
		code(t, err, "not_found")
		_, err = b.Access(ctx, b.David, b.Joint)
		code(t, err, "not_found")
	}
	b.SkipAccessChecks = false
	code(t, b.DeleteAccount(ctx, b.Bruno, b.Joint), "forbidden")
}
