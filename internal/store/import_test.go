package store_test

import (
	"context"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

const fileHash = "0000000000000000000000000000000000000000000000000000000000000000"

func addImport(tx pgx.Tx, id uuid.UUID) error {
	_, err := tx.Exec(context.Background(), `INSERT INTO import (space_id, id, author, state, format, file_name, file_hash)
		VALUES (`+curSpace+`, $1, `+curUser+`, 'preview', 'csv', 'march.csv', $2)`, id, fileHash)
	return err
}

// preview opens the one pending import of who.
func preview(l ledger, who store.Who) uuid.UUID {
	l.t.Helper()
	id := uuid.NewV7()
	must(l.t, l.write(who, func(tx pgx.Tx) error { return addImport(tx, id) }))
	return id
}

// bankLine is booked on 2026-02-01; by default in CHF, with a fingerprint of its own.
type bankLine struct {
	ID, Account, Import           uuid.UUID
	Currency, Amount, Fingerprint string
}

func newLine(imp, account uuid.UUID, amount string) bankLine {
	return bankLine{ID: uuid.NewV7(), Account: account, Import: imp, Amount: amount}
}

func addBankLine(tx pgx.Tx, b bankLine) error {
	if b.Currency == "" {
		b.Currency = "CHF"
	}
	if b.Fingerprint == "" {
		b.Fingerprint = "ref:1:" + b.ID.String()
	}
	_, err := tx.Exec(context.Background(), `INSERT INTO bank_line
		(space_id, id, account_id, import_id, currency, amount, booked_on, text, fingerprint)
		VALUES (`+curSpace+`, $1, $2, $3, $4, $5::text::numeric, '2026-02-01', 'SHOP', $6)`,
		b.ID, b.Account, b.Import, b.Currency, b.Amount, b.Fingerprint)
	return err
}

// allocate ties amount of the line b to the operation e, under the account and currency of b.
func allocate(tx pgx.Tx, b bankLine, e entry, amount string) error {
	if b.Currency == "" {
		b.Currency = "CHF"
	}
	_, err := tx.Exec(context.Background(), `INSERT INTO allocation
		(space_id, line_id, operation_id, account_id, currency, amount, method, author)
		VALUES (`+curSpace+`, $1, $2, $3, $4, $5::text::numeric, 'manual', `+curUser+`)`,
		b.ID, e.ID, b.Account, b.Currency, amount)
	return err
}

type part struct {
	line, op int
	amount   string
}

// books writes, as Alice, operations and bank lines of Joint, then returns them.
func books(l ledger, imp uuid.UUID, ops, lines []string) (es []entry, bs []bankLine) {
	l.t.Helper()
	must(l.t, l.write(l.Alice, func(tx pgx.Tx) error {
		for _, a := range ops {
			e := simple(l.Joint, a)
			es = append(es, e)
			if err := addOp(tx, e); err != nil {
				return err
			}
		}
		for _, a := range lines {
			b := newLine(imp, l.Joint, a)
			bs = append(bs, b)
			if err := addBankLine(tx, b); err != nil {
				return err
			}
		}
		return nil
	}))
	return es, bs
}

func (l ledger) link(b bankLine, e entry, amount string) error {
	return l.write(l.Alice, func(tx pgx.Tx) error { return allocate(tx, b, e, amount) })
}

// The three examples of allocations.md.
func TestAllocationExamples(t *testing.T) {
	l := newLedger(t)
	imp := preview(l, l.Alice)
	for _, c := range []struct {
		name       string
		ops, lines []string
		parts      []part
	}{
		{"one line, two operations", []string{"-100", "-50"}, []string{"-150"},
			[]part{{0, 0, "-100"}, {0, 1, "-50"}}},
		{"two lines, three operations", []string{"-50", "-70", "-30"}, []string{"-90", "-60"},
			[]part{{0, 0, "-50"}, {0, 1, "-40"}, {1, 1, "-30"}, {1, 2, "-30"}}},
		{"partial link", []string{"-300"}, []string{"-150"}, []part{{0, 0, "-150"}}},
	} {
		es, bs := books(l, imp, c.ops, c.lines)
		must(t, l.write(l.Alice, func(tx pgx.Tx) error {
			for _, p := range c.parts {
				if err := allocate(tx, bs[p.line], es[p.op], p.amount); err != nil {
					t.Fatalf("%s: %v", c.name, err)
				}
			}
			return nil
		}))
	}
}

func TestAllocationSums(t *testing.T) {
	l := newLedger(t)
	imp := preview(l, l.Alice)
	es, bs := books(l, imp, []string{"-100", "50", "-200", "-500"}, []string{"-150", "-150", "-40"})
	// An operation: its sign, and no more than its amount.
	refused(t, l.link(bs[0], es[0], "-101"), "allocation_sum")
	refused(t, l.link(bs[0], es[1], "-10"), "allocation_sum")
	refused(t, l.link(bs[0], es[0], "10"), "allocation_sum")
	must(t, l.link(bs[0], es[0], "-60"))
	refused(t, l.link(bs[1], es[0], "-41"), "allocation_sum")
	must(t, l.link(bs[1], es[0], "-40"))
	// A line: the remainder never takes the other sign.
	refused(t, l.link(bs[2], es[3], "-41"), "allocation_sum")
	refused(t, l.link(bs[0], es[3], "-91"), "allocation_sum")
	// A purchase and what was taken back on one line.
	_, mixed := books(l, imp, nil, []string{"-150"})
	must(t, l.write(l.Alice, func(tx pgx.Tx) error {
		if err := allocate(tx, mixed[0], es[2], "-200"); err != nil {
			return err
		}
		return allocate(tx, mixed[0], es[1], "50")
	}))
	// Alone, the purchase would leave the line with a remainder of +50.
	refused(t, l.run(l.Alice, "DELETE FROM allocation WHERE line_id = $1 AND operation_id = $2", mixed[0].ID, es[1].ID), "allocation_sum")
	must(t, l.run(l.Alice, "DELETE FROM allocation WHERE line_id = $1", mixed[0].ID))
	code(t, l.link(bs[2], es[3], "0"), "23514")
	refused(t, l.link(bs[2], es[3], "-1.001"), "amount_scale")
}

func TestImportConstraints(t *testing.T) {
	l := newLedger(t)
	imp := preview(l, l.Alice)
	es, bs := books(l, imp, []string{"-10"}, []string{"-10"})
	add := func(b bankLine) error {
		return l.write(l.Alice, func(tx pgx.Tx) error { return addBankLine(tx, b) })
	}
	// Same account and currency on both sides.
	euro := newLine(imp, l.Joint, "-1")
	euro.Currency = "EUR"
	code(t, add(euro), "23503")
	wrong := bs[0]
	wrong.Account = l.Savings
	code(t, l.link(wrong, es[0], "-1"), "23503")
	wrong = bs[0]
	wrong.Currency = "EUR"
	code(t, l.link(wrong, es[0], "-1"), "23503")

	refused(t, add(newLine(imp, l.Joint, "-1.001")), "amount_scale")
	refused(t, add(newLine(imp, l.Joint, "NaN")), "amount_range")
	for _, f := range []string{"abc", "ref:2:x", "row:1:"} {
		bad := newLine(imp, l.Joint, "-1")
		bad.Fingerprint = f
		code(t, add(bad), "23514")
	}
	again := newLine(imp, l.Joint, "-10")
	again.Fingerprint = "ref:1:" + bs[0].ID.String()
	code(t, add(again), "23505")
	// One fingerprint per account, not per space.
	again.Account = l.Private
	must(t, add(again))
	code(t, l.run(l.Alice, "INSERT INTO bank_line (space_id, id, account_id, import_id, currency, amount, text, fingerprint) VALUES ("+
		curSpace+", uuidv7(), $1, $2, 'CHF', 1, '', 'ref:1:nodate')", l.Joint, imp), "23514")
	// A line may keep the time its file gives, with no zone.
	must(t, l.run(l.Alice, "INSERT INTO bank_line (space_id, id, account_id, import_id, currency, amount, booked_on, at, text, fingerprint) VALUES ("+
		curSpace+", uuidv7(), $1, $2, 'CHF', 1, '2026-02-01', '2026-02-01 13:45:07', '', 'ref:1:timed')", l.Joint, imp))
	if got := get[string](l, l.Alice, "SELECT at::text FROM bank_line WHERE at IS NOT NULL"); got != "2026-02-01 13:45:07" {
		t.Fatalf("at = %s", got)
	}
	// One key of a file may hold two currencies, each once.
	account := func(currency string) error {
		return l.run(l.Alice, "INSERT INTO import_account (space_id, import_id, key, currency) VALUES ("+curSpace+", $1, 'pocket', $2)", imp, currency)
	}
	must(t, account("CHF"))
	must(t, account("EUR"))
	code(t, account("EUR"), "23505")
	// One preview per author and space.
	code(t, l.write(l.Alice, func(tx pgx.Tx) error { return addImport(tx, uuid.NewV7()) }), "23505")
	code(t, l.run(l.Alice, "UPDATE import SET state = 'done' WHERE id = $1", imp), "23514")
	must(t, l.run(l.Alice, "UPDATE import SET state = 'done', seq = 1, done_at = now() WHERE id = $1", imp))
	preview(l, l.Alice)
	// An import keeps its lines: only their removal lets it go.
	code(t, l.run(l.Alice, "DELETE FROM import WHERE id = $1", imp), "23503")
}

func TestLinkedOperationIsFrozen(t *testing.T) {
	l := newLedger(t)
	imp := preview(l, l.Alice)
	es, bs := books(l, imp, []string{"-100"}, []string{"-60", "-40"})
	op := es[0]
	must(t, l.link(bs[0], op, "-60"))
	set := func(s string) error { return l.run(l.Alice, "UPDATE operation SET "+s+" WHERE id = $1", op.ID) }
	frozen := func() {
		t.Helper()
		for _, s := range []string{"amount = -101", "account_id = '" + l.Savings.String() + "'", "state = 'cancelled'", "state = 'planned'"} {
			refused(t, set(s), "operation_linked")
		}
		refused(t, l.run(l.Alice, "DELETE FROM operation WHERE id = $1", op.ID), "operation_linked")
	}
	frozen()
	// Partly linked, its dates are still free.
	must(t, set("booked_on = '2026-02-02', value_on = '2026-02-02'"))
	must(t, l.link(bs[1], op, "-40"))
	frozen()
	refused(t, set("booked_on = '2026-02-03'"), "operation_linked")
	refused(t, set("value_on = '2026-02-03'"), "operation_linked")
	must(t, set("note = 'x', operated_on = '2026-02-01'"))

	// The transaction that adds an allocation takes the dates of the bank, before or after.
	const unlink = "DELETE FROM allocation WHERE line_id = $1"
	const date = "UPDATE operation SET booked_on = $2::text::date WHERE id = $1"
	must(t, l.run(l.Alice, unlink, bs[1].ID))
	for i, dateFirst := range []bool{true, false} {
		must(t, l.write(l.Alice, func(tx pgx.Tx) error {
			move := func() error {
				_, err := tx.Exec(t.Context(), date, op.ID, []string{"2026-02-04", "2026-02-05"}[i])
				return err
			}
			if dateFirst {
				if err := move(); err != nil {
					return err
				}
			}
			if err := allocate(tx, bs[1], op, "-40"); err != nil {
				return err
			}
			if !dateFirst {
				return move()
			}
			return nil
		}))
		// And the one that removes it.
		must(t, l.write(l.Alice, func(tx pgx.Tx) error {
			if _, err := tx.Exec(t.Context(), unlink, bs[1].ID); err != nil {
				return err
			}
			_, err := tx.Exec(t.Context(), date, op.ID, "2026-02-06")
			return err
		}))
	}
	// Detached first, it may change, be linked again, or go.
	must(t, l.write(l.Alice, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), "DELETE FROM allocation WHERE operation_id = $1", op.ID); err != nil {
			return err
		}
		if _, err := tx.Exec(t.Context(), "DELETE FROM split WHERE operation_id = $1", op.ID); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), "DELETE FROM operation WHERE id = $1", op.ID)
		return err
	}))

	// Only a posted operation is linked; the same transaction may post it.
	planned := simple(l.Joint, "-5")
	planned.State = "planned"
	cancelled := simple(l.Joint, "-5")
	cancelled.State = "cancelled"
	must(t, l.add(l.Alice, planned, cancelled))
	_, more := books(l, imp, nil, []string{"-5"})
	refused(t, l.link(more[0], planned, "-5"), "operation_linked")
	refused(t, l.link(more[0], cancelled, "-5"), "operation_linked")
	must(t, l.write(l.Alice, func(tx pgx.Tx) error {
		if err := allocate(tx, more[0], planned, "-5"); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), "UPDATE operation SET state = 'posted' WHERE id = $1", planned.ID)
		return err
	}))
}

func TestLinesAndLinksNeverChange(t *testing.T) {
	l := newLedger(t)
	imp := preview(l, l.Alice)
	es, bs := books(l, imp, []string{"-10"}, []string{"-10"})
	must(t, l.link(bs[0], es[0], "-10"))
	code(t, l.run(l.Alice, "UPDATE bank_line SET text = 'x'"), "42501")
	code(t, l.run(l.Alice, "UPDATE allocation SET amount = -1"), "42501")
	// The database dates a link.
	code(t, l.run(l.Alice, `INSERT INTO allocation (space_id, line_id, operation_id, account_id, currency, amount, method, author, at)
		VALUES (`+curSpace+`, $1, $2, $3, 'CHF', -1, 'manual', `+curUser+`, now())`, bs[0].ID, es[0].ID, l.Joint), "42501")
	// A linked line stays.
	code(t, l.run(l.Alice, "DELETE FROM bank_line WHERE id = $1", bs[0].ID), "23503")
	must(t, l.run(l.Alice, "DELETE FROM allocation WHERE line_id = $1", bs[0].ID))
	must(t, l.run(l.Alice, "DELETE FROM bank_line WHERE id = $1", bs[0].ID))
}

func TestClosedAccountTakesNoBankLine(t *testing.T) {
	l := newLedger(t)
	imp := preview(l, l.Alice)
	es, bs := books(l, imp, []string{"-10", "-10"}, []string{"-10", "-10"})
	must(t, l.link(bs[0], es[0], "-10"))
	// A locked operation takes no link and keeps the one it has.
	_, err := l.db.Super.Exec(t.Context(), "UPDATE talent.operation SET statement_id = uuidv7() WHERE id = ANY ($1)",
		[]string{es[0].ID.String(), es[1].ID.String()})
	must(t, err)
	refused(t, l.link(bs[1], es[1], "-10"), "operation_locked")
	refused(t, l.run(l.Alice, "DELETE FROM allocation WHERE line_id = $1", bs[0].ID), "operation_locked")

	_, err = l.db.Super.Exec(t.Context(), "UPDATE talent.operation SET statement_id = NULL")
	must(t, err)
	must(t, l.run(l.Alice, "UPDATE account SET closed_at = now() WHERE id = $1", l.Joint))
	refused(t, l.write(l.Alice, func(tx pgx.Tx) error { return addBankLine(tx, newLine(imp, l.Joint, "-1")) }), "account_closed")
	refused(t, l.link(bs[1], es[1], "-10"), "account_closed")
	refused(t, l.run(l.Alice, "DELETE FROM allocation WHERE line_id = $1", bs[0].ID), "account_closed")
	refused(t, l.run(l.Alice, "DELETE FROM bank_line WHERE id = $1", bs[1].ID), "account_closed")
}

func TestConcurrentAllocationsOfOneLine(t *testing.T) {
	l := newLedger(t)
	es, bs := books(l, preview(l, l.Alice), []string{"-150", "-150"}, []string{"-150"})
	errs := l.together(l.Alice,
		func(tx pgx.Tx) error { return allocate(tx, bs[0], es[0], "-150") },
		func(tx pgx.Tx) error { return allocate(tx, bs[0], es[1], "-150") })
	oneRefused(t, errs, "allocation_sum")
}

// A new amount written without seeing a link that commits first: the check at the end refuses it.
func TestConcurrentLinkAndAmount(t *testing.T) {
	l := newLedger(t)
	es, bs := books(l, preview(l, l.Alice), []string{"-100"}, []string{"-60"})
	link, change := l.begin(l.Alice, pgx.ReadCommitted), l.begin(l.Alice, pgx.ReadCommitted)
	must(t, allocate(link, bs[0], es[0], "-60"))
	for _, table := range []string{"operation SET amount = -200 WHERE id", "split SET amount = -200 WHERE operation_id"} {
		_, err := change.Exec(t.Context(), "UPDATE "+table+" = $1", es[0].ID)
		must(t, err)
	}
	must(t, link.Commit(t.Context()))
	refused(t, change.Commit(t.Context()), "operation_linked")
}

func oneRefused(t *testing.T, errs [2]error, message string) {
	t.Helper()
	if (errs[0] == nil) == (errs[1] == nil) {
		t.Fatalf("errs = %v, want exactly one refusal", errs)
	}
	for _, err := range errs {
		if err != nil {
			refused(t, err, message)
		}
	}
}

func TestConcurrentSameFingerprint(t *testing.T) {
	l := newLedger(t)
	imp := preview(l, l.Alice)
	first := l.begin(l.Alice, pgx.ReadCommitted)
	b := newLine(imp, l.Joint, "-10")
	b.Fingerprint = "row:1:abc:1"
	must(t, addBankLine(first, b))
	second := make(chan error)
	go func() {
		again := newLine(imp, l.Joint, "-10")
		again.Fingerprint = b.Fingerprint
		second <- l.write(l.Alice, func(tx pgx.Tx) error { return addBankLine(tx, again) })
	}()
	// The second one waits for the first at the unique index.
	for l.superCount("SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'") == 0 {
		select {
		case err := <-second:
			t.Fatalf("the second did not wait: %v", err)
		default:
		}
	}
	must(t, first.Commit(t.Context()))
	code(t, <-second, "23505")
}

func TestAllocationChecksNeedReadCommitted(t *testing.T) {
	l := newLedger(t)
	es, bs := books(l, preview(l, l.Alice), []string{"-10"}, []string{"-10"})
	for _, level := range snapshotLevels {
		wantIsolation(t, finish(t, l.begin(l.Alice, level), func(tx pgx.Tx) error { return allocate(tx, bs[0], es[0], "-10") }))
		wantIsolation(t, finish(t, l.begin(l.Alice, level), func(tx pgx.Tx) error {
			return addBankLine(tx, newLine(bs[0].Import, l.Joint, "-1"))
		}))
	}
}
