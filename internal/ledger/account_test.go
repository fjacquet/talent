package ledger_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

var ctx = context.Background()

func TestTotalsPerCurrency(t *testing.T) {
	b := ledgertest.New(t)
	b.Operation(b.Joint, "CHF", "-10.00", "posted", true, nil, nil)
	b.Operation(b.Joint, "CHF", "-1.00", "posted", false, nil, nil)
	b.Operation(b.Joint, "CHF", "-100.00", "planned", false, nil, nil)
	b.Operation(b.Joint, "CHF", "-200.00", "cancelled", false, nil, nil)

	list := b.Accounts(b.Alice)
	joint := ledgertest.Find(t, list, b.Joint)
	if joint.Balance.String() != "489.00" || joint.ClearedBalance.String() != "490.00" || joint.Level != "holder" {
		t.Fatalf("joint = %s cleared %s level %s", joint.Balance, joint.ClearedBalance, joint.Level)
	}
	// One total per currency, never a sum across them: 1000 + 489 + 2000.
	if want := []string{"3489.00 CHF", "3000.00 EUR", "0.00 USD"}; !slices.Equal(ledgertest.Totals(list), want) {
		t.Fatalf("totals = %v", ledgertest.Totals(list))
	}

	// Excluded from the total by its owner's arrangement, and closed.
	b.Must(b.SetView(ctx, b.Alice, []ledger.View{{Account: b.Private, InTotal: new(false)}}))
	b.Must(b.CloseAccount(ctx, b.Alice, b.Dollars))
	if want := []string{"2489.00 CHF", "3000.00 EUR"}; !slices.Equal(ledgertest.Totals(b.Accounts(b.Alice)), want) {
		t.Fatalf("totals = %v", ledgertest.Totals(b.Accounts(b.Alice)))
	}
	// Hiding is for display only; in_total is true unless said otherwise.
	b.Must(b.SetView(ctx, b.Alice, []ledger.View{{Account: b.Private, Hidden: true}}))
	if want := []string{"3489.00 CHF", "3000.00 EUR"}; !slices.Equal(ledgertest.Totals(b.Accounts(b.Alice)), want) {
		t.Fatalf("totals = %v", ledgertest.Totals(b.Accounts(b.Alice)))
	}

	// The balance level: the balance, and nothing of what is private.
	savings := ledgertest.Find(t, b.Accounts(b.Bruno), b.Savings)
	if savings.Balance.String() != "2000.00" || savings.ClearedBalance != nil || savings.IBANLast4 != "" || savings.OpeningBalance != nil {
		t.Fatalf("savings = %+v", savings)
	}
}

// Sharing an account with a huge balance must not take away the other's list.
func TestFigureOutOfRange(t *testing.T) {
	b := ledgertest.New(t)
	huge, err := b.CreateAccount(ctx, b.Alice, ledgertest.Cash("CHF", "999999999999999.00"))
	b.Must(err)
	b.Operation(huge.ID, "CHF", "1.00", "posted", true, nil, nil)
	b.Must(b.SetAccess(ctx, b.Alice, huge.ID, b.Bruno.User, 2))
	list := b.Accounts(b.Bruno)
	a := ledgertest.Find(t, list, huge.ID)
	if a.Balance != nil || a.ClearedBalance != nil || !a.BalanceOutOfRange || a.OpeningBalance == nil {
		t.Fatalf("account = %+v", a)
	}
	// An incomplete total would be a wrong one.
	if len(ledgertest.Totals(list)) != 0 || !slices.Equal(list.TotalsOutOfRange, []string{"CHF"}) {
		t.Fatalf("totals = %v, out of range %v", ledgertest.Totals(list), list.TotalsOutOfRange)
	}
	// Each figure in range, their sum not; the other currencies keep their total.
	b.Must(b.SetAccess(ctx, b.Alice, huge.ID, b.Bruno.User, 0))
	b.Must(b.SetAccess(ctx, b.Alice, b.Euros, b.Bruno.User, 2))
	big, err := b.CreateAccount(ctx, b.Bruno, ledgertest.Cash("CHF", "999999999999999.00"))
	b.Must(err)
	list = b.Accounts(b.Bruno)
	if a := ledgertest.Find(t, list, big.ID); a.Balance == nil || a.BalanceOutOfRange {
		t.Fatalf("account = %+v", a)
	}
	if !slices.Equal(ledgertest.Totals(list), []string{"3000.00 EUR"}) || !slices.Equal(list.TotalsOutOfRange, []string{"CHF"}) {
		t.Fatalf("totals = %v, out of range %v", ledgertest.Totals(list), list.TotalsOutOfRange)
	}
}

func TestCurrencyFrozen(t *testing.T) {
	b := ledgertest.New(t)
	usd, jpy := "USD", "JPY"
	// Without operations it may change; the opening amount keeps its figures.
	a, err := b.UpdateAccount(ctx, b.Alice, b.Savings, ledger.AccountPatch{Currency: &jpy})
	b.Must(err)
	if a.Currency != "JPY" || a.OpeningBalance.String() != "2000" {
		t.Fatalf("account = %+v", a)
	}
	// A given opening balance replaces it, whatever its decimals.
	m, _ := money.Parse("5.50", "USD")
	a, err = b.UpdateAccount(ctx, b.Alice, b.Savings, ledger.AccountPatch{Currency: &usd, OpeningBalance: &m})
	b.Must(err)
	if a.OpeningBalance.String() != "5.50" {
		t.Fatalf("account = %+v", a)
	}
	_, err = b.UpdateAccount(ctx, b.Alice, b.Savings, ledger.AccountPatch{Currency: &jpy})
	ledgertest.Code(t, err, "amount_scale")

	b.Operation(b.Joint, "CHF", "-1.00", "planned", false, nil, nil)
	_, err = b.UpdateAccount(ctx, b.Alice, b.Joint, ledger.AccountPatch{Currency: &usd})
	ledgertest.Code(t, err, "currency_frozen")
}

func TestDeleteUsedAccount(t *testing.T) {
	b := ledgertest.New(t)
	b.Operation(b.Joint, "CHF", "-1.00", "cancelled", false, nil, nil)
	ledgertest.Code(t, b.DeleteAccount(ctx, b.Alice, b.Joint, false), "account_in_use")
	b.Must(b.DeleteAccount(ctx, b.Alice, b.Savings, false))
	ledgertest.Code(t, b.DeleteAccount(ctx, b.Alice, b.Savings, false), "not_found")
}

// With force, all that the account holds goes, and the other accounts keep their balance.
func TestDeleteAccountWithAllItHolds(t *testing.T) {
	b := ledgertest.New(t)
	data := ledgertest.Camt(ledgertest.IbanJoint, 100000, 1, 31, ledgertest.January)
	p, first := b.Load(b.Alice, data)
	account := *p.Accounts[0].Account
	_, err := b.CreateTransfer(ctx, b.Alice, ledger.TransferInput{ID: uuid.NewV7(), OutID: uuid.NewV7(), InID: uuid.NewV7(),
		From: account, To: b.Joint, Sent: ledgertest.Amount("CHF", "20.00"), Received: ledgertest.Amount("CHF", "20.00"), Date: "2026-02-05"})
	b.Must(err)
	balance := func() string {
		for _, a := range b.Accounts(b.Alice).Accounts {
			if a.ID == b.Joint {
				return a.Balance.String()
			}
		}
		return "gone"
	}
	before := balance()
	ledgertest.Code(t, b.DeleteAccount(ctx, b.Bruno, account, true), "not_found")
	b.Must(b.DeleteAccount(ctx, b.Alice, account, true))
	for _, table := range []string{"operation", "split", "bank_line", "allocation"} {
		if n := b.RowCount("SELECT count(*) FROM talent."+table+" WHERE account_id = $1", account); n != 0 {
			t.Errorf("%d rows left in %s", n, table)
		}
	}
	if got := balance(); got != before {
		t.Errorf("the other side: %s, was %s", got, before)
	}
	for _, o := range b.OperationsOf(b.Alice, b.Joint) {
		if o.Transfer == nil || o.Transfer.Counterpart != "awaited" {
			t.Errorf("the other side: %+v", o)
		}
	}
	// The list of the imports, and what it had kept of the file, went along.
	if list, err := b.Imports(ctx, b.Alice); err != nil || len(list) != 0 {
		t.Errorf("imports left: %+v %v", list, err)
	}
	if n := b.RowCount("SELECT count(*) FROM talent.import_row"); n != 0 {
		t.Errorf("%d lines of the file are still there", n)
	}
	// What can be undone is asked without a failure, and the same file is read again as new.
	_, err = b.NextUndo(ctx, b.Alice)
	b.Must(err)
	if _, again := b.Load(b.Alice, data); again.Added != first.Added {
		t.Errorf("read again: %d added, was %d", again.Added, first.Added)
	}
}

func TestCloseNeedsZeroBalance(t *testing.T) {
	b := ledgertest.New(t)
	ledgertest.Code(t, b.CloseAccount(ctx, b.Alice, b.Joint), "balance_not_zero")
	b.Operation(b.Joint, "CHF", "-500.00", "posted", false, nil, nil)
	// Planned operations would stay stuck: the database refuses to touch them once closed.
	planned := b.Operation(b.Joint, "CHF", "-1.00", "planned", false, nil, nil)
	ledgertest.Code(t, b.CloseAccount(ctx, b.Alice, b.Joint), "has_planned_operations")
	b.Exec(b.Alice, "DELETE FROM operation WHERE id = $1", planned)
	b.Must(b.CloseAccount(ctx, b.Alice, b.Joint))
	ledgertest.Code(t, b.CloseAccount(ctx, b.Alice, b.Joint), "account_closed")
	// The balance of a closed account stays zero.
	m, _ := money.Parse("1.00", "CHF")
	_, err := b.UpdateAccount(ctx, b.Alice, b.Joint, ledger.AccountPatch{OpeningBalance: &m})
	ledgertest.Code(t, err, "account_closed")
	b.Must(b.ReopenAccount(ctx, b.Alice, b.Joint))
	ledgertest.Code(t, b.ReopenAccount(ctx, b.Alice, b.Joint), "account_open")
	_, err = b.UpdateAccount(ctx, b.Alice, b.Joint, ledger.AccountPatch{OpeningBalance: &m})
	b.Must(err)
}

func TestAccountViewIsPersonal(t *testing.T) {
	b := ledgertest.New(t)
	order := func(who store.Who) (ids []uuid.UUID) {
		for _, a := range b.Accounts(who).Accounts {
			ids = append(ids, a.ID)
		}
		return ids
	}
	before := order(b.Bruno)
	b.Must(b.SetView(ctx, b.Alice, []ledger.View{
		{Account: b.Savings, Group: "Pots", Position: -2, Hidden: true, InTotal: new(false)},
		{Account: b.Joint, Position: -1},
	}))
	got := order(b.Alice)
	if got[0] != b.Savings || got[1] != b.Joint {
		t.Fatalf("order = %v", got)
	}
	if a := ledgertest.Find(t, b.Accounts(b.Alice), b.Savings); a.Group != "Pots" || !a.Hidden || a.InTotal {
		t.Fatalf("savings = %+v", a)
	}
	if !slices.Equal(order(b.Bruno), before) {
		t.Fatal("Bruno's order changed")
	}
	if a := ledgertest.Find(t, b.Accounts(b.Bruno), b.Savings); a.Group != "" || a.Hidden || !a.InTotal {
		t.Fatalf("Bruno's savings = %+v", a)
	}
	// The whole arrangement is replaced.
	b.Must(b.SetView(ctx, b.Alice, nil))
	if a := ledgertest.Find(t, b.Accounts(b.Alice), b.Savings); a.Group != "" || a.Hidden || !a.InTotal {
		t.Fatalf("savings = %+v", a)
	}
	// A hidden account and one that does not exist: the same answer.
	for _, id := range []uuid.UUID{b.Private, uuid.NewV7()} {
		ledgertest.Code(t, b.SetView(ctx, b.Bruno, []ledger.View{{Account: id}}), "not_found")
	}
}

func TestSameIBANElsewhere(t *testing.T) {
	b := ledgertest.New(t)
	in := ledgertest.Cash("CHF", "0")
	in.IBAN = "ch93 0076 2011 6238 5295 7"
	first, err := b.CreateAccount(ctx, b.Alice, in)
	b.Must(err)
	if first.IBANLast4 != "2957" {
		t.Fatalf("iban_last4 = %q", first.IBANLast4)
	}
	second, err := b.CreateAccount(ctx, b.Bruno, in)
	b.Must(err)
	out, err := json.Marshal(second)
	b.Must(err)
	if strings.Contains(string(out), "00762011") || strings.Contains(string(out), first.ID.String()) {
		t.Fatalf("answer = %s", out)
	}
	var stored string
	b.Must(b.DB.Super.QueryRow(ctx, "SELECT iban FROM talent.account_private WHERE account_id = $1", second.ID).Scan(&stored))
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
	b := ledgertest.New(t)
	for _, day := range []string{"1899-12-31", "2201-01-01"} {
		in := ledgertest.Cash("CHF", "0")
		in.OpeningDate = day
		_, err := b.CreateAccount(ctx, b.Alice, in)
		ledgertest.Code(t, err, "invalid_request")
	}
}

func TestShareAccountSharesPayees(t *testing.T) {
	b := ledgertest.New(t)
	payee := uuid.NewV7()
	b.Exec(b.Alice, "INSERT INTO payee (space_id, id, name, owner_id) VALUES ($1, $2, 'Dentist', $3)", b.Alice.Space, payee, b.Alice.User)
	b.Operation(b.Private, "CHF", "-1.00", "posted", false, payee, nil)
	b.Operation(b.Private, "CHF", "-2.00", "posted", false, payee, nil)
	preview := func() int {
		n, err := b.SharePreview(ctx, b.Alice, b.Private)
		b.Must(err)
		return n
	}
	sees := func() (n int) {
		b.Must(b.DB.App.Read(ctx, b.Bruno, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, "SELECT count(*) FROM payee WHERE id = $1", payee).Scan(&n)
		}))
		return n
	}
	if preview() != 1 || sees() != 0 {
		t.Fatal("before sharing")
	}
	b.Must(b.SetAccess(ctx, b.Alice, b.Private, b.Bruno.User, 1))
	if preview() != 1 || sees() != 0 {
		t.Fatal("the balance level shares no payee")
	}
	b.Must(b.SetAccess(ctx, b.Alice, b.Private, b.Bruno.User, 2))
	if preview() != 0 || sees() != 1 {
		t.Fatal("after sharing")
	}
}

func TestAccessChangesAreRecorded(t *testing.T) {
	b := ledgertest.New(t)
	b.Must(b.SetAccess(ctx, b.Alice, b.Joint, b.Chloe.User, 3))
	b.Must(b.SetAccess(ctx, b.Alice, b.Joint, b.Chloe.User, 3)) // no change, no line
	b.Must(b.SetAccess(ctx, b.Alice, b.Joint, b.Chloe.User, 0))
	history := func(who store.Who) (s string) {
		b.Must(b.DB.App.Read(ctx, who, func(tx pgx.Tx) error {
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
	ledgertest.Code(t, b.SetAccess(ctx, b.Alice, b.Joint, b.Alice.User, 0), "last_holder")
	ledgertest.Code(t, b.SetAccess(ctx, b.Alice, b.Joint, b.Alice.User, 3), "last_holder")
	ledgertest.Code(t, b.SetAccess(ctx, b.Alice, b.Joint, b.David.User, 2), "not_found")
	// A holder may step down once there is another.
	b.Must(b.SetAccess(ctx, b.Alice, b.Joint, b.Bruno.User, 4))
	b.Must(b.SetAccess(ctx, b.Alice, b.Joint, b.Alice.User, 0))
}

// Without the Go checks the database refuses on its own, and David gets nothing with a guessed id.
func TestOutsiderAndSkippedChecks(t *testing.T) {
	b := ledgertest.New(t)
	for _, skip := range []bool{false, true} {
		b.SkipAccessChecks = skip
		want := "not_found"
		if skip {
			want = "account_closed" // the update touches no row
		}
		ledgertest.Code(t, b.CloseAccount(ctx, b.David, b.Savings), want)
		ledgertest.Code(t, b.DeleteAccount(ctx, b.David, b.Joint, false), "not_found")
		ledgertest.Code(t, b.SetAccess(ctx, b.David, b.Joint, b.David.User, 4), "not_found")
		_, err := b.SharePreview(ctx, b.David, b.Joint)
		ledgertest.Code(t, err, "not_found")
		_, err = b.Access(ctx, b.David, b.Joint)
		ledgertest.Code(t, err, "not_found")
	}
	b.SkipAccessChecks = false
	ledgertest.Code(t, b.DeleteAccount(ctx, b.Bruno, b.Joint, false), "forbidden")
}

// The id comes from the browser, which may not know that its first sending arrived.
func TestAccountSentTwice(t *testing.T) {
	b := ledgertest.New(t)
	in := ledgertest.Cash("CHF", "500")
	in.ID = uuid.NewV7()
	first, err := b.CreateAccount(ctx, b.Alice, in)
	b.Must(err)
	again, err := b.CreateAccount(ctx, b.Alice, in)
	b.Must(err)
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
