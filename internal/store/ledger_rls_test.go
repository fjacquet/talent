package store_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

var ledgerTables = []string{"account", "account_private", "account_access", "account_view", "category",
	"payee", "operation", "split", "change_log", "posting", "space", "membership", "app_user"}

// logRow records a change tied to account, or to owner, or to neither, as the application does:
// under the number that next_seq has just given. An outsider gets none.
func logRow(tx pgx.Tx, author uuid.UUID, account, owner any) error {
	var seq int64
	if err := tx.QueryRow(context.Background(), "SELECT coalesce(next_seq(), 0)").Scan(&seq); err != nil {
		return err
	}
	return logAt(tx, seq, author, account, owner)
}

func logAt(tx pgx.Tx, seq int64, author uuid.UUID, account, owner any) error {
	_, err := tx.Exec(context.Background(), `INSERT INTO change_log
		(space_id, seq, object, object_id, account_id, owner_id, action, author)
		VALUES (`+curSpace+`, $1, 'x', uuidv7(), $2, $3, 'create', $4)`, seq, account, owner, author)
	return err
}

// fill puts a row of every kind in the first space, most of them on Private.
func fill(t *testing.T, l ledger) (op entry, payee uuid.UUID) {
	t.Helper()
	payee = uuid.NewV7()
	must(t, l.run(l.Alice, "INSERT INTO payee (space_id, id, name, owner_id) VALUES ("+curSpace+", $1, 'Secret', "+curUser+")", payee))
	op = simple(l.Private, "-33.00")
	op.Payee = payee
	must(t, l.add(l.Alice, op))
	must(t, l.run(l.Alice, "INSERT INTO account_view (space_id, user_id, account_id) VALUES ("+curSpace+", "+curUser+", $1)", l.Private))
	must(t, l.write(l.Alice, func(tx pgx.Tx) error { return logRow(tx, l.Alice.User, l.Private, nil) }))
	return op, payee
}

// seen counts the rows of table that belong to account.
func seen(l ledger, who store.Who, table string, account uuid.UUID) int {
	l.t.Helper()
	return get[int](l, who, "SELECT count(*) FROM "+table+" x WHERE to_jsonb(x)::text LIKE '%' || $1::text || '%'", account.String())
}

// Acceptance test 8.
func TestPrivateAccountInvisible(t *testing.T) {
	l := newLedger(t)
	fill(t, l)
	for _, table := range ledgerTables {
		if got := seen(l, l.Bruno, table, l.Private); got != 0 {
			t.Errorf("Bruno sees %d rows of %s about Private", got, table)
		}
	}
	for _, table := range []string{"account", "account_private", "account_access", "account_view", "operation", "split", "change_log", "posting"} {
		if seen(l, l.Alice, table, l.Private) == 0 {
			t.Errorf("Alice sees nothing of Private in %s: the test proves nothing", table)
		}
	}
	if !get[bool](l, l.Bruno, "SELECT balance_today($1) IS NULL", l.Private) {
		t.Error("Bruno reads the balance of Private")
	}
	for _, sql := range []string{
		"UPDATE account SET name = 'x' WHERE id = $1",
		"DELETE FROM account WHERE id = $1",
		"UPDATE account_private SET note = 'x' WHERE account_id = $1",
		"UPDATE account_access SET level = 1 WHERE account_id = $1",
		"DELETE FROM account_access WHERE account_id = $1",
		"UPDATE operation SET note = 'x' WHERE account_id = $1",
		"DELETE FROM operation WHERE account_id = $1",
		"UPDATE split SET note = 'x' WHERE account_id = $1",
		"DELETE FROM split WHERE account_id = $1",
	} {
		if n := l.affected(l.Bruno, sql, l.Private); n != 0 {
			t.Errorf("%s: %d rows", sql, n)
		}
	}
	code(t, l.run(l.Bruno, "INSERT INTO account_access (space_id, account_id, user_id, level) VALUES ("+curSpace+", $1, "+curUser+", 4)", l.Private), "42501")
	code(t, l.run(l.Bruno, "INSERT INTO account_view (space_id, user_id, account_id) VALUES ("+curSpace+", "+curUser+", $1)", l.Private), "42501")
	code(t, l.add(l.Bruno, simple(l.Private, "-1.00")), "42501")
	// The same answer for an account that does not exist.
	code(t, l.add(l.Bruno, simple(uuid.NewV7(), "-1.00")), "42501")
	// Neither a locked nor a closed state of it shows.
	must(t, l.run(l.Alice, "UPDATE account SET closed_at = now() WHERE id = $1", l.Private))
	code(t, l.add(l.Bruno, simple(l.Private, "-1.00")), "42501")
	early := simple(l.Private, "-1.00")
	early.Booked = "2000-01-01"
	code(t, l.add(l.Bruno, early), "42501")
}

// Acceptance test 16.
func TestPrivateTransfer(t *testing.T) {
	l := newLedger(t)
	id := uuid.NewV7()
	in := side(l.Joint, "500.00", id)
	must(t, l.add(l.Alice, side(l.Private, "-500.00", id), in))
	if got := get[string](l, l.Bruno, "SELECT string_agg(account_id::text, ',') FROM split WHERE transfer_id = $1", id); got != l.Joint.String() {
		t.Fatalf("Bruno sees sides on %s", got)
	}
	if got := get[string](l, l.Bruno, "SELECT transfer_state($1)", id); got != "complete" {
		t.Fatalf("state = %s", got)
	}
	// Chloe reads Joint too; David does not belong here.
	david := l.David
	david.Space = l.Alice.Space
	if !get[bool](l, david, "SELECT transfer_state($1) IS NULL", id) {
		t.Fatal("an outsider learns of the transfer")
	}

	// Bruno cannot change the amount of a transfer whose other side he cannot edit.
	refused(t, l.write(l.Bruno, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), "UPDATE operation SET amount = 400 WHERE id = $1", in.ID); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), "UPDATE split SET amount = 400 WHERE operation_id = $1", in.ID)
		return err
	}), "transfer_invalid")
	// He may add a fee around it, and break the link.
	must(t, l.write(l.Bruno, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), "UPDATE operation SET amount = 495 WHERE id = $1", in.ID); err != nil {
			return err
		}
		return addLine(tx, in, 1, line{Amount: "-5.00", Category: l.Fees})
	}))
	fresh := uuid.NewV7()
	must(t, l.run(l.Bruno, "UPDATE split SET transfer_id = $2 WHERE operation_id = $1 AND kind = 'transfer'", in.ID, fresh))
	if got := get[string](l, l.Bruno, "SELECT transfer_state($1)", fresh); got != "awaiting" {
		t.Fatalf("state = %s", got)
	}
}

func TestHiddenTransferCannotBeJoined(t *testing.T) {
	l := newLedger(t)
	id := uuid.NewV7()
	must(t, l.add(l.Alice, side(l.Private, "-33.00", id)))
	refused(t, l.add(l.Bruno, side(l.Joint, "33.00", id)), "transfer_invalid")
	refused(t, l.add(l.Bruno, side(l.Joint, "1.00", id)), "transfer_invalid")
	refused(t, l.add(l.Bruno, side(l.Joint, "-33.00", id)), "transfer_invalid")
	if !get[bool](l, l.Bruno, "SELECT transfer_state($1) IS NULL", id) {
		t.Fatal("Bruno learns the state of a hidden transfer")
	}
}

func TestBalanceOnly(t *testing.T) {
	l := newLedger(t)
	must(t, l.add(l.Alice, simple(l.Savings, "-10.00")))
	planned := simple(l.Savings, "-1.00")
	planned.State = "planned"
	must(t, l.add(l.Alice, planned))
	if got := get[string](l, l.Bruno, "SELECT balance_today($1)::text", l.Savings); got != "1990.00" {
		t.Fatalf("balance = %s", got)
	}
	if got := get[string](l, l.Bruno, "SELECT name FROM account WHERE id = $1", l.Savings); got != "Savings" {
		t.Fatalf("name = %s", got)
	}
	for _, table := range []string{"account_private", "operation", "split", "posting", "change_log"} {
		if got := seen(l, l.Bruno, table, l.Savings); got != 0 {
			t.Errorf("Bruno sees %d rows of %s", got, table)
		}
	}
}

func TestReaderCannotWrite(t *testing.T) {
	l := newLedger(t)
	op := simple(l.Joint, "-10.00")
	must(t, l.add(l.Alice, op))
	code(t, l.add(l.Chloe, simple(l.Joint, "-1.00")), "42501")
	code(t, l.write(l.Chloe, func(tx pgx.Tx) error { return addLine(tx, op, 1, line{Amount: "0.00"}) }), "42501")
	code(t, l.write(l.Chloe, func(tx pgx.Tx) error { return logRow(tx, l.Chloe.User, l.Joint, nil) }), "42501")
	code(t, l.run(l.Chloe, "INSERT INTO account_access (space_id, account_id, user_id, level) VALUES ("+curSpace+", $1, $2, 2)", l.Joint, l.David.User), "42501")
	for _, sql := range []string{
		"UPDATE account SET name = 'x' WHERE id = $1",
		"DELETE FROM account WHERE id = $1",
		"UPDATE account_private SET note = 'x' WHERE account_id = $1",
		"UPDATE account_access SET level = 4 WHERE account_id = $1",
		"DELETE FROM account_access WHERE account_id = $1",
		"UPDATE operation SET note = 'x' WHERE account_id = $1",
		"DELETE FROM operation WHERE account_id = $1",
		"UPDATE split SET note = 'x' WHERE account_id = $1",
		"DELETE FROM split WHERE account_id = $1",
	} {
		if n := l.affected(l.Chloe, sql, l.Joint); n != 0 {
			t.Errorf("%s: %d rows", sql, n)
		}
	}
}

// A row cannot cross the line between what one may edit and what one may not.
func TestRowsStayOnTheirSide(t *testing.T) {
	l := newLedger(t)
	hidden, mine := simple(l.Private, "-1.00"), simple(l.Joint, "-2.00")
	must(t, l.add(l.Alice, hidden, mine))
	move := "UPDATE operation SET account_id = $2 WHERE id = $1"
	code(t, l.run(l.Bruno, move, mine.ID, l.Private), "42501")
	code(t, l.run(l.Bruno, move, mine.ID, l.Savings), "42501")
	if n := l.affected(l.Bruno, move, hidden.ID, l.Joint); n != 0 {
		t.Fatalf("Bruno pulled %d rows out of Private", n)
	}
	// Lines move only with their operation.
	for _, set := range []string{"account_id = '" + l.Private.String() + "'", "operation_id = '" + hidden.ID.String() + "'", "space_id = uuidv7()"} {
		code(t, l.run(l.Bruno, "UPDATE split SET "+set+" WHERE operation_id = $1", mine.ID), "42501")
	}
	// Nor can one be hung on a hidden operation under an account one edits.
	graft := entry{ID: hidden.ID, Account: l.Joint}
	code(t, l.write(l.Bruno, func(tx pgx.Tx) error { return addLine(tx, graft, 1, line{Amount: "0.00"}) }), "23503")
	graft.Account = l.Private
	code(t, l.write(l.Bruno, func(tx pgx.Tx) error { return addLine(tx, graft, 1, line{Amount: "0.00"}) }), "42501")
	// Not even to learn whether a hidden operation has its transfer line.
	carrier := side(l.Private, "-3.00", uuid.NewV7())
	must(t, l.add(l.Alice, carrier))
	graft = entry{ID: carrier.ID, Account: l.Joint}
	code(t, l.write(l.Bruno, func(tx pgx.Tx) error {
		return addLine(tx, graft, 1, line{Amount: "0.00", Transfer: uuid.NewV7()})
	}), "23503")
	// Between two accounts one edits, the lines follow.
	must(t, l.run(l.Alice, move, hidden.ID, l.Savings))
	if got := get[string](l, l.Alice, "SELECT account_id::text FROM split WHERE operation_id = $1", hidden.ID); got != l.Savings.String() {
		t.Fatalf("lines on %s", got)
	}
	// An author cannot be borrowed.
	code(t, l.run(l.Bruno, "UPDATE operation SET created_by = $2 WHERE id = $1", mine.ID, l.Alice.User), "42501")
	code(t, l.run(l.Bruno, `INSERT INTO operation (space_id, id, account_id, currency, amount, operated_on, state, created_by)
		VALUES (`+curSpace+`, uuidv7(), $1, 'CHF', 0, '2026-02-01', 'posted', $2)`, l.Joint, l.Alice.User), "42501")
}

// Acceptance test 22: a guessed space identifier gives nothing.
func TestOtherSpace(t *testing.T) {
	l := newLedger(t)
	_, payee := fill(t, l)
	must(t, l.write(l.Alice, func(tx pgx.Tx) error { return logRow(tx, l.Alice.User, nil, nil) }))
	david := l.David
	david.Space = l.Alice.Space
	nothing(t, l, david)
	code(t, l.add(david, simple(l.Joint, "-1.00")), "42501")
	code(t, l.run(david, "INSERT INTO category (space_id, id, name, sense) VALUES ("+curSpace+", uuidv7(), 'x', 'both')"), "42501")
	code(t, l.run(david, "INSERT INTO payee (space_id, id, name, owner_id) VALUES ("+curSpace+", uuidv7(), 'x', "+curUser+")"), "42501")
	code(t, l.write(david, func(tx pgx.Tx) error { return logRow(tx, l.David.User, nil, nil) }), "42501")
	var seq *int64
	must(t, l.write(david, func(tx pgx.Tx) error { return tx.QueryRow(t.Context(), "SELECT next_seq()").Scan(&seq) }))
	if seq != nil {
		t.Fatalf("an outsider took number %d", *seq)
	}
	// Nor does a payee of another space exist for him.
	other := simple(l.Other, "-1.00")
	other.Payee = payee
	refused(t, l.add(l.David, other), "not_found")
}

func nothing(t *testing.T, l ledger, who store.Who) {
	t.Helper()
	for _, table := range ledgerTables {
		if got := get[int](l, who, "SELECT count(*) FROM "+table); got != 0 {
			t.Errorf("%d rows of %s", got, table)
		}
	}
	if !get[bool](l, who, "SELECT balance_today($1) IS NULL", l.Joint) {
		t.Error("balance readable")
	}
}

func TestRemovedMember(t *testing.T) {
	l := newLedger(t)
	fill(t, l)
	must(t, l.add(l.Bruno, simple(l.Joint, "-1.00")))
	must(t, l.write(l.Bruno, func(tx pgx.Tx) error { return logRow(tx, l.Bruno.User, nil, l.Bruno.User) }))
	_, err := l.db.Super.Exec(t.Context(), "DELETE FROM talent.membership WHERE user_id = $1", l.Bruno.User)
	must(t, err)
	nothing(t, l, l.Bruno)
	// What he wrote stays.
	if got := get[int](l, l.Alice, "SELECT count(*) FROM operation WHERE account_id = $1", l.Joint); got != 1 {
		t.Fatalf("%d operations on Joint", got)
	}
}

func TestAccessRows(t *testing.T) {
	l := newLedger(t)
	count := "SELECT count(*) FROM account_access WHERE account_id = $1"
	for who, want := range map[store.Who]int{l.Alice: 3, l.Bruno: 1, l.Chloe: 1} {
		if got := get[int](l, who, count, l.Joint); got != want {
			t.Errorf("%d rows, want %d", got, want)
		}
	}
	// Bruno cannot promote himself.
	if n := l.affected(l.Bruno, "UPDATE account_access SET level = 4 WHERE account_id = $1", l.Joint); n != 0 {
		t.Fatal("Bruno changed his level")
	}
	code(t, l.run(l.Bruno, "UPDATE account_access SET account_id = $1 WHERE account_id = $2", l.Private, l.Joint), "42501")
}

func TestHistoryFollowsAccount(t *testing.T) {
	l := newLedger(t)
	log := func(who store.Who, author uuid.UUID, account, owner any) error {
		return l.write(who, func(tx pgx.Tx) error { return logRow(tx, author, account, owner) })
	}
	// The memberships of the seed took the first numbers.
	base := get[int64](l, l.Alice, "SELECT last_seq FROM space")
	must(t, log(l.Alice, l.Alice.User, l.Private, nil))
	must(t, log(l.Alice, l.Alice.User, l.Joint, nil))
	must(t, log(l.Alice, l.Alice.User, nil, l.Alice.User))
	must(t, log(l.Alice, l.Alice.User, nil, nil))
	count := fmt.Sprintf("SELECT string_agg((seq - %d)::text, ' ' ORDER BY seq) FROM change_log WHERE object <> 'membership'", base)
	for who, want := range map[store.Who]string{l.Alice: "1 2 3 4", l.Bruno: "2 4", l.Chloe: "2 4"} {
		if got := get[string](l, who, count); got != want {
			t.Errorf("numbers %q, want %q", got, want)
		}
	}
	// Writing is as strict as reading.
	code(t, log(l.Bruno, l.Bruno.User, l.Private, nil), "42501")
	code(t, log(l.Bruno, l.Bruno.User, l.Savings, nil), "42501")
	code(t, log(l.Chloe, l.Chloe.User, l.Joint, nil), "42501")
	code(t, log(l.Bruno, l.Bruno.User, nil, l.Alice.User), "42501")
	code(t, log(l.Bruno, l.Alice.User, l.Joint, nil), "42501")
	code(t, log(l.Bruno, l.Bruno.User, l.Joint, l.Bruno.User), "23514")
	must(t, log(l.Bruno, l.Bruno.User, l.Joint, nil))
	// A row takes the number its own transaction was given: nothing is added to a past action.
	last := get[int64](l, l.Alice, "SELECT last_seq FROM space")
	for _, seq := range []int64{last, last + 1, 1} {
		code(t, l.write(l.Alice, func(tx pgx.Tx) error { return logAt(tx, seq, l.Alice.User, l.Joint, nil) }), "42501")
	}
	code(t, l.write(l.Alice, func(tx pgx.Tx) error {
		var seq int64
		if err := tx.QueryRow(t.Context(), "SELECT next_seq()").Scan(&seq); err != nil {
			return err
		}
		return logAt(tx, seq-1, l.Alice.User, l.Joint, nil)
	}), "42501")
	// Nor dated at will.
	code(t, l.write(l.Alice, func(tx pgx.Tx) error {
		var seq int64
		if err := tx.QueryRow(t.Context(), "SELECT next_seq()").Scan(&seq); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), `INSERT INTO change_log (space_id, seq, object, object_id, action, author, at)
			VALUES (`+curSpace+`, $1, 'x', uuidv7(), 'create', `+curUser+`, '2000-01-01')`, seq)
		return err
	}), "42501")
	// The past is not rewritten.
	code(t, l.run(l.Alice, "UPDATE change_log SET account_id = $1", l.Joint), "42501")
	code(t, l.run(l.Alice, "DELETE FROM change_log"), "42501")
	code(t, l.run(l.Alice, "UPDATE space SET last_seq = 0"), "42501")
}

func TestPrivatePayee(t *testing.T) {
	l := newLedger(t)
	_, payee := fill(t, l)
	visible := "SELECT count(*) FROM payee WHERE id = $1"
	if get[int](l, l.Bruno, visible, payee) != 0 {
		t.Fatal("Bruno sees a private payee")
	}
	// Unknown or hidden: one answer, and no way to make it common by guessing its id.
	for _, id := range []uuid.UUID{payee, uuid.NewV7()} {
		guess := simple(l.Joint, "-1.00")
		guess.Payee = id
		refused(t, l.add(l.Bruno, guess), "not_found")
		mine := simple(l.Joint, "-1.00")
		must(t, l.add(l.Bruno, mine))
		refused(t, l.run(l.Bruno, "UPDATE operation SET payee_id = $2 WHERE id = $1", mine.ID, id), "not_found")
	}
	if n := l.affected(l.Bruno, "UPDATE payee SET shared = true WHERE id = $1", payee); n != 0 {
		t.Fatal("Bruno changed it")
	}
	// Bruno may own one of the same name.
	add := "INSERT INTO payee (space_id, id, name, owner_id) VALUES (" + curSpace + ", $1, 'Secret', " + curUser + ")"
	must(t, l.run(l.Bruno, add, uuid.NewV7()))
	code(t, l.run(l.Bruno, "INSERT INTO payee (space_id, id, name, owner_id) VALUES ("+curSpace+", uuidv7(), 'x', $1)", l.Alice.User), "42501")

	// Used on an account others read, it becomes common, for good.
	used := simple(l.Joint, "-2.00")
	used.Payee = payee
	must(t, l.add(l.Alice, used))
	if get[int](l, l.Bruno, visible, payee) != 1 {
		t.Fatal("still private")
	}
	must(t, l.run(l.Alice, "DELETE FROM operation WHERE id = $1", used.ID))
	must(t, l.run(l.Alice, "UPDATE payee SET shared = false WHERE id = $1", payee))
	if get[int](l, l.Bruno, visible, payee) != 1 {
		t.Fatal("private again")
	}
	code(t, l.run(l.Alice, "UPDATE payee SET owner_id = $2 WHERE id = $1", payee, l.Bruno.User), "42501")
	code(t, l.run(l.Alice, "DELETE FROM payee WHERE id = $1", payee), "42501")
}

// A payee also becomes common when a reader joins an account where it is already used,
// and when the operation that carries it moves to a shared one. Balance alone reads no payee.
func TestPayeeSharedByAccess(t *testing.T) {
	l := newLedger(t)
	op, payee := fill(t, l)
	grant := "INSERT INTO account_access (space_id, account_id, user_id, level) VALUES (" + curSpace + ", $1, $2, $3)"
	shared := func() bool { return get[bool](l, l.Alice, "SELECT shared FROM payee WHERE id = $1", payee) }
	must(t, l.run(l.Alice, grant, l.Private, l.Bruno.User, 1))
	if shared() {
		t.Fatal("common for a reader of the balance alone")
	}
	must(t, l.run(l.Alice, "UPDATE account_access SET level = 2 WHERE account_id = $1 AND user_id = $2", l.Private, l.Bruno.User))
	if !shared() {
		t.Fatal("still private after a reader joined")
	}

	moved := uuid.NewV7()
	must(t, l.run(l.Alice, "INSERT INTO payee (space_id, id, name, owner_id) VALUES ("+curSpace+", $1, 'M', "+curUser+")", moved))
	other := simple(l.Euros, "-1.00")
	other.Currency, other.Payee = "EUR", moved
	must(t, l.add(l.Alice, other))
	must(t, l.run(l.Alice, "UPDATE operation SET payee_id = $2 WHERE id = $1", op.ID, moved))
	if !get[bool](l, l.Alice, "SELECT shared FROM payee WHERE id = $1", moved) {
		t.Fatal("still private after use on an account Bruno now reads")
	}

	quiet := uuid.NewV7()
	must(t, l.run(l.Alice, "INSERT INTO payee (space_id, id, name, owner_id) VALUES ("+curSpace+", $1, 'Q', "+curUser+")", quiet))
	alone := simple(l.Savings, "-1.00") // Bruno sees its balance only.
	alone.Payee = quiet
	must(t, l.add(l.Alice, alone))
	if get[bool](l, l.Alice, "SELECT shared FROM payee WHERE id = $1", quiet) {
		t.Fatal("common without any other reader")
	}
	must(t, l.run(l.Alice, "UPDATE operation SET account_id = $2 WHERE id = $1", alone.ID, l.Joint))
	if !get[bool](l, l.Alice, "SELECT shared FROM payee WHERE id = $1", quiet) {
		t.Fatal("still private after moving to Joint")
	}
}

// The sign-in role has nothing to do with the ledger.
func TestAuthRoleSeesNoLedger(t *testing.T) {
	l := newLedger(t)
	for _, table := range []string{"account", "account_private", "account_access", "account_view", "category",
		"payee", "operation", "split", "change_log", "posting"} {
		err := l.db.Auth.Read(t.Context(), l.Alice, func(tx pgx.Tx) error {
			_, err := tx.Exec(t.Context(), "SELECT FROM "+table)
			return err
		})
		code(t, err, "42501")
	}
	for _, call := range []string{"accounts_at(1::smallint)", "balance_today(uuidv7())", "transfer_state(uuidv7())", "next_seq()"} {
		err := l.db.Auth.Read(t.Context(), l.Alice, func(tx pgx.Tx) error {
			_, err := tx.Exec(t.Context(), "SELECT "+call)
			return err
		})
		code(t, err, "42501")
	}
}

// The dump holds the rows that row-level security hides.
func TestBackupDumpsTheLedger(t *testing.T) {
	l := newLedger(t)
	op := simple(l.Private, "-1234567.89")
	must(t, l.add(l.Alice, op))
	out := l.db.Dump(t)
	for _, want := range []string{"-1234567.89", "IBAN-Private"} {
		if !strings.Contains(out, want) {
			t.Errorf("%s missing from the dump", want)
		}
	}
}
