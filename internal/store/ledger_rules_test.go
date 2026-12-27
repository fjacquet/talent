package store_test

import (
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// relines replaces the lines of e, as an editor of the ventilation does.
func relines(t *testing.T, e entry, lines ...line) func(pgx.Tx) error {
	return func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), "DELETE FROM split WHERE operation_id = $1 AND kind <> 'transfer'", e.ID); err != nil {
			return err
		}
		for i, li := range lines {
			if err := addLine(tx, e, i+1, li); err != nil {
				return err
			}
		}
		return nil
	}
}

// frozen is an operation of 30.00 sent out, 25.00 by transfer and 5.00 of fees.
func frozen(l ledger) entry {
	return entry{ID: uuid.NewV7(), Account: l.Joint, Amount: "-30.00", Booked: "2026-02-01",
		Lines: []line{{Amount: "-25.00", Transfer: uuid.NewV7()}, {Amount: "-5.00", Category: l.Fees}}}
}

// checkFrozen runs every change that a locked operation and a closed account both refuse.
func checkFrozen(t *testing.T, l ledger, e entry, message string) {
	t.Helper()
	for _, set := range []string{
		"amount = -31", "account_id = '" + l.Savings.String() + "'", "operated_on = '2026-02-02'",
		"booked_on = '2026-02-02'", "value_on = '2026-02-02'", "state = 'cancelled'",
	} {
		refused(t, l.run(l.Alice, "UPDATE operation SET "+set+" WHERE id = $1", e.ID), message)
	}
	// Never granted: a currency does not change.
	code(t, l.run(l.Alice, "UPDATE operation SET currency = 'EUR' WHERE id = $1", e.ID), "42501")
	refused(t, l.run(l.Alice, "DELETE FROM operation WHERE id = $1", e.ID), message)
	refused(t, l.run(l.Alice, "DELETE FROM split WHERE operation_id = $1", e.ID), message)
	refused(t, l.run(l.Alice, "DELETE FROM split WHERE operation_id = $1 AND kind = 'category'", e.ID), message)
	refused(t, l.run(l.Alice, "UPDATE split SET amount = -6 WHERE operation_id = $1 AND kind = 'category'", e.ID), message)
	refused(t, l.run(l.Alice, "DELETE FROM split WHERE operation_id = $1 AND kind = 'transfer'", e.ID), message)
	refused(t, l.run(l.Alice, "UPDATE split SET transfer_id = uuidv7() WHERE operation_id = $1 AND kind = 'transfer'", e.ID), message)
	// The kind of a line is frozen, or an expense would leave the reports.
	refused(t, l.run(l.Alice, "UPDATE split SET kind = 'adjustment', category_id = NULL WHERE operation_id = $1 AND kind = 'category'", e.ID), message)
	refused(t, l.write(l.Alice, relines(t, e, line{Amount: "-5.00", Adjustment: true})), message)
	// The transfer line cannot shrink, even if the total holds.
	refused(t, l.run(l.Alice, `UPDATE split SET amount = CASE kind WHEN 'transfer' THEN -24 ELSE -6 END
		WHERE operation_id = $1`, e.ID), message)

	// Notes and categories stay free, and the lines may be rearranged.
	must(t, l.run(l.Alice, "UPDATE operation SET note = 'x', version = version + 1 WHERE id = $1", e.ID))
	must(t, l.run(l.Alice, "UPDATE split SET category_id = $2, note = 'y' WHERE operation_id = $1 AND kind = 'category'", e.ID, l.Food))
	must(t, l.write(l.Alice, relines(t, e, line{Amount: "-3.00", Category: l.Food}, line{Amount: "-2.00"})))
	payee := uuid.NewV7()
	must(t, l.run(l.Alice, "INSERT INTO payee (space_id, id, name, owner_id) VALUES ("+curSpace+", $1, 'P', "+curUser+")", payee))
	must(t, l.run(l.Alice, "UPDATE operation SET payee_id = $2 WHERE id = $1", e.ID, payee))
}

func TestLockedOperation(t *testing.T) {
	l := newLedger(t)
	e := frozen(l)
	must(t, l.add(l.Alice, e))
	exec(t, l.db.Super, "UPDATE talent.operation SET statement_id = uuidv7() WHERE id = '"+e.ID.String()+"'")
	checkFrozen(t, l, e, "operation_locked")
	// Nothing but a superuser sets it yet.
	code(t, l.run(l.Alice, "UPDATE operation SET statement_id = NULL WHERE id = $1", e.ID), "42501")

	// The trigger refuses by itself, whatever the grants: a superuser has them all.
	super := func(sql string) error {
		_, err := l.db.Super.Exec(t.Context(), sql)
		return err
	}
	where := " WHERE id = '" + e.ID.String() + "'"
	for _, set := range []string{"amount = -31", "booked_on = '2026-02-03'", "state = 'planned'",
		"account_id = '" + l.Euros.String() + "', currency = 'EUR'"} {
		refused(t, super("UPDATE talent.operation SET "+set+where), "operation_locked")
	}
	refused(t, super("DELETE FROM talent.operation"+where), "operation_locked")
	planned := simple(l.Joint, "-1.00")
	planned.State = "planned"
	must(t, l.add(l.Alice, planned))
	refused(t, super("UPDATE talent.operation SET statement_id = uuidv7() WHERE id = '"+planned.ID.String()+"'"), "operation_locked")
}

func TestLockedAdjustment(t *testing.T) {
	l := newLedger(t)
	e := entry{ID: uuid.NewV7(), Account: l.Joint, Amount: "-8.00",
		Lines: []line{{Amount: "-3.00", Adjustment: true}, {Amount: "-5.00", Category: l.Fees}}}
	must(t, l.add(l.Alice, e))
	exec(t, l.db.Super, "UPDATE talent.operation SET statement_id = uuidv7() WHERE id = '"+e.ID.String()+"'")
	refused(t, l.run(l.Alice, "UPDATE split SET kind = 'category' WHERE operation_id = $1 AND kind = 'adjustment'", e.ID), "operation_locked")
	refused(t, l.run(l.Alice, "DELETE FROM split WHERE operation_id = $1 AND kind = 'adjustment'", e.ID), "operation_locked")
	// The categories stay free, and one line may become two.
	must(t, l.write(l.Alice, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), "DELETE FROM split WHERE operation_id = $1 AND kind = 'category'", e.ID); err != nil {
			return err
		}
		if err := addLine(tx, e, 1, line{Amount: "-2.00", Category: l.Food}); err != nil {
			return err
		}
		return addLine(tx, e, 2, line{Amount: "-3.00", Category: l.Fees})
	}))
}

func TestClosedAccount(t *testing.T) {
	l := newLedger(t)
	e := frozen(l)
	other := simple(l.Savings, "-1.00")
	must(t, l.add(l.Alice, e, other))
	must(t, l.run(l.Alice, "UPDATE account SET closed_at = now() WHERE id = $1", l.Joint))
	checkFrozen(t, l, e, "account_closed")
	refused(t, l.add(l.Alice, simple(l.Joint, "-1.00")), "account_closed")
	// Nothing moves in.
	refused(t, l.run(l.Alice, "UPDATE operation SET account_id = $2 WHERE id = $1", other.ID, l.Joint), "account_closed")
	refused(t, l.run(l.Alice, "UPDATE operation SET cleared_by = "+curUser+", cleared_at = now() WHERE id = $1", e.ID), "account_closed")
}

func TestClosedAccountKeepsItsOpening(t *testing.T) {
	l := newLedger(t)
	must(t, l.run(l.Alice, "UPDATE account SET closed_at = now() WHERE id = $1", l.Joint))
	for _, set := range []string{"opening_balance = 99", "opening_date = '2025-01-01'"} {
		refused(t, l.run(l.Alice, "UPDATE account_private SET "+set+" WHERE account_id = $1", l.Joint), "account_closed")
	}
	// What leaves the opening as it was passes.
	must(t, l.run(l.Alice, "UPDATE account_private SET note = 'n', opening_balance = 500, opening_date = '2026-01-01' WHERE account_id = $1", l.Joint))
	must(t, l.run(l.Alice, "UPDATE account SET closed_at = NULL WHERE id = $1", l.Joint))
	must(t, l.run(l.Alice, "UPDATE account_private SET opening_balance = 99 WHERE account_id = $1", l.Joint))
}

func TestDateRange(t *testing.T) {
	l := newLedger(t)
	for _, day := range []string{"infinity", "-infinity", "1899-12-31", "2201-01-01"} {
		t.Run(day, func(t *testing.T) {
			for _, column := range []string{"operated_on", "booked_on", "value_on"} {
				e := simple(l.Joint, "-1.00")
				must(t, l.add(l.Alice, e))
				code(t, l.run(l.Alice, "UPDATE operation SET "+column+" = $2::text::date WHERE id = $1", e.ID, day), "23514")
			}
			code(t, l.run(l.Alice, "UPDATE account_private SET opening_date = $2::text::date WHERE account_id = $1", l.Savings, day), "23514")
		})
	}
	edge := simple(l.Joint, "-1.00")
	edge.Operated, edge.Booked = "1900-01-01", "2200-12-31"
	must(t, l.add(l.Alice, edge))
}

// More than two sides cannot be written; if they ever are, no answer is better than a wrong one.
func TestTransferStateOfThreeSides(t *testing.T) {
	l := newLedger(t)
	id := uuid.NewV7()
	must(t, l.add(l.Alice, side(l.Private, "-10.00", id), side(l.Joint, "10.00", id)))
	spare := side(l.Savings, "10.00", uuid.NewV7())
	must(t, l.add(l.Alice, spare))
	exec(t, l.db.Super, "SET session_replication_role = replica; UPDATE talent.split SET transfer_id = '"+
		id.String()+"' WHERE operation_id = '"+spare.ID.String()+"'; RESET session_replication_role")
	err := l.db.App.Read(t.Context(), l.Alice, func(tx pgx.Tx) error {
		var state string
		return tx.QueryRow(t.Context(), "SELECT transfer_state($1)", id).Scan(&state)
	})
	refused(t, err, "transfer_invalid")
}

func TestAccountWithOperations(t *testing.T) {
	l := newLedger(t)
	must(t, l.add(l.Alice, simple(l.Joint, "-1.00")))
	code(t, l.run(l.Alice, "DELETE FROM account WHERE id = $1", l.Joint), "23503")
	code(t, l.run(l.Alice, "UPDATE account SET currency = 'EUR' WHERE id = $1", l.Joint), "23503")
	// Without any, both work, and the rights go with the account.
	must(t, l.run(l.Alice, "UPDATE account SET currency = 'EUR' WHERE id = $1", l.Savings))
	must(t, l.run(l.Alice, "DELETE FROM account WHERE id = $1", l.Savings))
	if got := get[int](l, l.Bruno, "SELECT count(*) FROM account_access WHERE account_id = $1", l.Savings); got != 0 {
		t.Fatalf("%d rights left", got)
	}
}

func TestCategoryDepth(t *testing.T) {
	l := newLedger(t)
	child, other := uuid.NewV7(), uuid.NewV7()
	add := "INSERT INTO category (space_id, id, name, sense, parent_id) VALUES (" + curSpace + ", $1, 'c', 'expense', $2)"
	must(t, l.run(l.Bruno, add, child, l.Food))
	refused(t, l.run(l.Bruno, add, other, child), "category_depth")
	refused(t, l.run(l.Bruno, add, other, other), "category_depth")
	parent := "UPDATE category SET parent_id = $2 WHERE id = $1"
	refused(t, l.run(l.Alice, parent, l.Food, l.Fees), "category_depth") // Food has a child.
	refused(t, l.run(l.Alice, parent, l.Food, child), "category_depth")  // A cycle.
	// A parent of another space is no parent.
	foreign := uuid.NewV7()
	must(t, l.run(l.David, add, foreign, nil))
	code(t, l.run(l.Alice, parent, l.Fees, foreign), "23503")
	// Each sees the other top level; together they would nest three deep.
	a, b, c := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	for _, id := range []uuid.UUID{a, b, c} {
		must(t, l.run(l.Alice, add, id, nil))
	}
	set := func(id, to uuid.UUID) func(pgx.Tx) error {
		return func(tx pgx.Tx) error {
			_, err := tx.Exec(t.Context(), parent, id, to)
			return err
		}
	}
	errs := make(chan error, 2)
	for _, fn := range []func(pgx.Tx) error{set(a, b), set(b, c)} {
		go func() { errs <- l.write(l.Alice, fn) }()
	}
	first, second := <-errs, <-errs
	if (first == nil) == (second == nil) {
		t.Fatalf("errors = %v, %v, want exactly one", first, second)
	}
}

func TestLastHolder(t *testing.T) {
	l := newLedger(t)
	remove := "DELETE FROM account_access WHERE account_id = $1 AND user_id = $2"
	level := "UPDATE account_access SET level = $3 WHERE account_id = $1 AND user_id = $2"
	refused(t, l.run(l.Alice, remove, l.Joint, l.Alice.User), "last_holder")
	refused(t, l.run(l.Alice, level, l.Joint, l.Alice.User, 3), "last_holder")
	// Leaving the space takes the right with it.
	// Alice is also the only administrator: with a second one, only the accounts stand in the way.
	_, err := l.db.Super.Exec(t.Context(), "UPDATE talent.membership SET role = 'admin' WHERE user_id = $1", l.Chloe.User)
	must(t, err)
	_, err = l.db.Super.Exec(t.Context(), "DELETE FROM talent.membership WHERE user_id = $1", l.Alice.User)
	refused(t, err, "last_holder")

	// With a second holder, the first may go.
	must(t, l.run(l.Alice, level, l.Joint, l.Bruno.User, 4))
	// Both holders leaving at once would leave nobody.
	leave := func(user uuid.UUID) func(pgx.Tx) error {
		return func(tx pgx.Tx) error {
			_, err := tx.Exec(t.Context(), remove, l.Joint, user)
			return err
		}
	}
	errs := l.together(l.Alice, leave(l.Alice.User), leave(l.Bruno.User))
	if (errs[0] == nil) == (errs[1] == nil) {
		t.Fatalf("errors = %v, want exactly one", errs)
	}
}

func TestCreateAccount(t *testing.T) {
	l := newLedger(t)
	create := "SELECT create_account($1, 'New', 'card', 'CHF', 'IBAN-Private', 'n', 0, '2026-01-01')"
	// The IBAN of an account one does not see is no obstacle, and no hint.
	id := uuid.NewV7()
	must(t, l.run(l.Bruno, create, id))
	if got := get[int](l, l.Bruno, "SELECT level FROM account_access WHERE account_id = $1", id); got != 4 {
		t.Fatalf("level = %d", got)
	}
	if got := get[int](l, l.Alice, "SELECT count(*) FROM account WHERE id = $1", id); got != 0 {
		t.Fatal("Alice sees Bruno's new account")
	}
	// Not from outside the space.
	outsider := l.David
	outsider.Space = l.Alice.Space
	refused(t, l.run(outsider, create, uuid.NewV7()), "not_found")
	// A taken id is refused with no detail.
	err := l.run(l.Bruno, create, l.Private)
	refused(t, err, "id_unavailable")
	if d := pgError(t, err).Detail; d != "" {
		t.Fatalf("detail = %q", d)
	}
	// The id of a deleted account stays taken: its history would follow.
	must(t, l.write(l.Alice, func(tx pgx.Tx) error {
		if err := logRow(tx, l.Alice.User, l.Savings, nil); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), "DELETE FROM account WHERE id = $1", l.Savings)
		return err
	}))
	refused(t, l.run(l.Bruno, create, l.Savings), "id_unavailable")
	// There is no other way in.
	code(t, l.run(l.Alice, "INSERT INTO account (space_id, id, name, type, currency) VALUES ("+curSpace+", uuidv7(), 'x', 'cash', 'CHF')"), "42501")
	code(t, l.run(l.Alice, `INSERT INTO account_private (space_id, account_id, opening_balance, opening_date)
		VALUES (`+curSpace+`, $1, 0, '2026-01-01')`, l.Joint), "42501")
}

func TestLastAdmin(t *testing.T) {
	l := newLedger(t)
	super := func(sql string, args ...any) error {
		_, err := l.db.Super.Exec(t.Context(), sql, args...)
		return err
	}
	// A person with no account, so that only the role of the space is at stake.
	frank := uuid.NewV7()
	must(t, super("INSERT INTO talent.app_user (id, name) VALUES ($1, 'Frank')", frank))
	must(t, super("INSERT INTO talent.membership (space_id, user_id, role) VALUES ($1, $2, 'member')", l.Alice.Space, frank))
	remove := "DELETE FROM talent.membership WHERE space_id = $1 AND user_id = $2"
	role := "UPDATE talent.membership SET role = $3 WHERE space_id = $1 AND user_id = $2"

	refused(t, super(role, l.Alice.Space, l.Alice.User, "member"), "last_admin")
	// David is the only member of his space, and holds nothing that would stop him first.
	must(t, super("DELETE FROM talent.account WHERE space_id = $1", l.David.Space))
	refused(t, super(remove, l.David.Space, l.David.User), "last_admin")

	// With a second one, either may go, not both at once.
	must(t, super(role, l.Alice.Space, frank, "admin"))
	ctx := t.Context()
	tx, err := l.db.Super.Begin(ctx)
	must(t, err)
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, role, l.Alice.Space, l.Alice.User, "member")
	must(t, err)
	_, err = tx.Exec(ctx, role, l.Alice.Space, frank, "member")
	must(t, err)
	refused(t, tx.Commit(ctx), "last_admin")
	must(t, super(role, l.Alice.Space, l.Alice.User, "member"))
	refused(t, super(remove, l.Alice.Space, frank), "last_admin")
}

// One person cannot hold a connection that all the families share.
func TestPoolTimeouts(t *testing.T) {
	l := newLedger(t)
	check := func(s *store.Store) {
		t.Helper()
		must(t, s.Read(t.Context(), l.Alice, func(tx pgx.Tx) error {
			var statement, idle string
			err := tx.QueryRow(t.Context(), "SELECT current_setting('statement_timeout'), current_setting('idle_in_transaction_session_timeout')").
				Scan(&statement, &idle)
			if statement != "5s" || idle != "10s" {
				t.Errorf("statement_timeout %s, idle_in_transaction_session_timeout %s", statement, idle)
			}
			return err
		}))
	}
	check(l.db.App)
	check(l.db.Auth)
}
