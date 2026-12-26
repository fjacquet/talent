package store_test

import (
	"fmt"
	"math/rand/v2"
	"os"
	"strconv"
	"testing"
	"uuid"

	"github.com/jackc/pgx/v5"
)

func TestOperationMustBalance(t *testing.T) {
	l := newLedger(t)
	short := simple(l.Joint, "-10.00")
	short.Lines = []line{{Amount: "-9.00"}}
	refused(t, l.add(l.Alice, short), "operation_unbalanced")
	bare := simple(l.Joint, "-10.00")
	bare.Lines = nil
	refused(t, l.add(l.Alice, bare), "operation_unbalanced")
	// Even of zero, an operation has a line.
	zero := simple(l.Joint, "0")
	zero.Lines = nil
	refused(t, l.add(l.Alice, zero), "operation_unbalanced")

	ok := simple(l.Joint, "-10.00")
	must(t, l.add(l.Alice, ok))
	refused(t, l.run(l.Alice, "UPDATE operation SET amount = -11 WHERE id = $1", ok.ID), "operation_unbalanced")
	refused(t, l.run(l.Alice, "UPDATE split SET amount = -11 WHERE operation_id = $1", ok.ID), "operation_unbalanced")
	refused(t, l.run(l.Alice, "DELETE FROM split WHERE operation_id = $1", ok.ID), "operation_unbalanced")
}

// Each of two transactions leaves a line; together they would leave none.
func TestConcurrentLinesStayBalanced(t *testing.T) {
	l := newLedger(t)
	e := entry{ID: uuid.NewV7(), Account: l.Joint, Amount: "0", Lines: []line{{Amount: "0", Category: l.Food}, {Amount: "0", Category: l.Fees}}}
	must(t, l.add(l.Alice, e))
	drop := func(category uuid.UUID) func(pgx.Tx) error {
		return func(tx pgx.Tx) error {
			_, err := tx.Exec(t.Context(), "DELETE FROM split WHERE operation_id = $1 AND category_id = $2", e.ID, category)
			return err
		}
	}
	errs := l.together(l.Alice, drop(l.Food), drop(l.Fees))
	if (errs[0] == nil) == (errs[1] == nil) {
		t.Fatalf("errors = %v, want exactly one", errs)
	}
}

// seeded returns a random source; TEST_SEED replays a failure.
func seeded(t *testing.T) *rand.Rand {
	seed := rand.Uint64()
	if s := os.Getenv("TEST_SEED"); s != "" {
		var err error
		seed, err = strconv.ParseUint(s, 10, 64)
		must(t, err)
	}
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("TEST_SEED=%d", seed)
		}
	})
	return rand.New(rand.NewPCG(seed, 0))
}

func cents(n int) string {
	sign := ""
	if n < 0 {
		sign, n = "-", -n
	}
	return fmt.Sprintf("%s%d.%02d", sign, n/100, n%100)
}

// random is an operation of one to four lines, of every kind.
func random(r *rand.Rand, l ledger, account uuid.UUID, currency string) entry {
	e := entry{ID: uuid.NewV7(), Account: account, Currency: currency,
		State:    []string{"posted", "posted", "posted", "planned", "cancelled"}[r.IntN(5)],
		Operated: fmt.Sprintf("2026-%02d-%02d", 2+r.IntN(4), 1+r.IntN(28))}
	total := 0
	for i := range 1 + r.IntN(4) {
		n := r.IntN(2_000_000) - 1_000_000
		total += n
		li := line{Amount: cents(n)}
		switch r.IntN(4) {
		case 0:
			li.Category = l.Food
		case 1:
			li.Adjustment = true
		case 2:
			if i == 0 {
				li.Transfer = uuid.NewV7()
			}
		}
		e.Lines = append(e.Lines, li)
	}
	e.Amount = cents(total)
	return e
}

func randomHistory(t *testing.T, l ledger, count int) {
	t.Helper()
	r := seeded(t)
	accounts := []struct {
		id       uuid.UUID
		currency string
	}{{l.Private, "CHF"}, {l.Joint, "CHF"}, {l.Savings, "CHF"}, {l.Euros, "EUR"}, {l.Dollars, "USD"}}
	var entries []entry
	for range count {
		i := r.IntN(len(accounts))
		a := accounts[i]
		entries = append(entries, random(r, l, a.id, a.currency))
		// Now and then a complete transfer: between francs, or an exchange.
		if r.IntN(10) == 0 {
			id, n := uuid.NewV7(), 1+r.IntN(100_000)
			from, to := accounts[r.IntN(3)], accounts[3+r.IntN(2)]
			in := n + r.IntN(1000)
			if r.IntN(2) == 0 {
				to, in = accounts[r.IntN(3)], n
				if to.id == from.id {
					continue
				}
			}
			out := side(from.id, cents(-n), id)
			back := side(to.id, cents(in), id)
			out.Currency, back.Currency = from.currency, to.currency
			entries = append(entries, out, back)
		}
	}
	must(t, l.add(l.Alice, entries...))
}

func TestEveryPostingSumsToZero(t *testing.T) {
	l := newLedger(t)
	randomHistory(t, l, 500)
	ops := get[int](l, l.Alice, "SELECT count(*) FROM operation")
	if ops < 500 {
		t.Fatalf("%d operations", ops)
	}
	if got := get[int](l, l.Alice, `SELECT count(*) FROM
		(SELECT FROM posting GROUP BY operation_id, currency HAVING sum(amount) <> 0) x`); got != 0 {
		t.Fatalf("%d operations do not sum to zero", got)
	}
	if got := get[int](l, l.Alice, "SELECT count(DISTINCT operation_id) FROM posting"); got != ops {
		t.Fatalf("posting shows %d of %d operations", got, ops)
	}
}

// Between two dates, what the balances gained equals the lines booked in between, in each currency.
func TestNetWorthIdentity(t *testing.T) {
	l := newLedger(t)
	randomHistory(t, l, 600)
	const from, to = "2026-03-01", "2026-04-01"
	for _, state := range []string{"posted", "planned", "cancelled"} {
		if get[int](l, l.Alice, "SELECT count(*) FROM operation WHERE state = $1 AND op_date > '"+from+"' AND op_date <= '"+to+"'", state) == 0 {
			t.Fatalf("no %s operation between the dates", state)
		}
	}
	// A balance at a date comes from the operations; the variation comes from the lines.
	got := get[string](l, l.Alice, `WITH at AS (
			SELECT a.currency, d.day, sum(p.opening_balance + coalesce((SELECT sum(o.amount) FROM operation o
				WHERE o.account_id = a.id AND o.state = 'posted' AND o.op_date <= d.day), 0)) AS worth
			FROM account a JOIN account_private p ON (p.space_id, p.account_id) = (a.space_id, a.id)
			CROSS JOIN (VALUES (date '`+from+`'), (date '`+to+`')) d(day) GROUP BY 1, 2),
		gain AS (SELECT currency, sum(CASE day WHEN date '`+to+`' THEN worth ELSE -worth END) AS gain FROM at GROUP BY 1),
		lines AS (
			SELECT s.currency, sum(s.amount) AS total
			FROM split s JOIN operation o ON (o.space_id, o.id) = (s.space_id, s.operation_id)
			WHERE o.state = 'posted' AND o.op_date > '`+from+`' AND o.op_date <= '`+to+`'
				AND s.kind IN ('category', 'adjustment', 'transfer') GROUP BY 1)
		SELECT count(*) FILTER (WHERE gain IS DISTINCT FROM total OR gain = 0) || ' of ' || count(*)
		FROM gain LEFT JOIN lines USING (currency)`)
	if got != "0 of 3" {
		t.Fatalf("currencies out of balance: %s", got)
	}
}

// Acceptance tests 4 and 26: an exchange with fees is no expense beyond the fees.
func TestExchangeWithFees(t *testing.T) {
	for _, c := range []struct {
		name, currency, received string
		to                       func(ledger) uuid.UUID
	}{
		{"to dollars", "USD", "1080.00", func(l ledger) uuid.UUID { return l.Dollars }},
		{"to francs", "CHF", "940.00", func(l ledger) uuid.UUID { return l.Private }},
	} {
		t.Run(c.name, func(t *testing.T) {
			l := newLedger(t)
			id := uuid.NewV7()
			out := entry{ID: uuid.NewV7(), Account: l.Euros, Currency: "EUR", Amount: "-1000.00",
				Lines: []line{{Amount: "-995.00", Transfer: id}, {Amount: "-5.00", Category: l.Fees}}}
			in := side(c.to(l), c.received, id)
			in.Currency = c.currency
			must(t, l.add(l.Alice, out, in))
			if got := get[string](l, l.Alice, "SELECT transfer_state($1)", id); got != "complete" {
				t.Fatalf("state = %s", got)
			}
			got := get[string](l, l.Alice, `SELECT string_agg(currency || ' ' || total, ', ') FROM
				(SELECT currency, sum(amount)::text AS total FROM posting WHERE ledger = 'category' GROUP BY 1) x`)
			if got != "EUR 5.00" {
				t.Fatalf("expenses = %s", got)
			}
		})
	}
}

func TestTransferRules(t *testing.T) {
	l := newLedger(t)
	pair := func(a, b entry) error { return l.add(l.Alice, a, b) }
	id := uuid.NewV7()
	refused(t, pair(side(l.Private, "-10.00", id), side(l.Joint, "9.00", id)), "transfer_invalid")
	refused(t, pair(side(l.Private, "-10.00", id), side(l.Joint, "-10.00", id)), "transfer_invalid")
	refused(t, pair(side(l.Private, "-10.00", id), side(l.Private, "10.00", id)), "transfer_invalid")

	out, in := side(l.Private, "-10.00", id), side(l.Joint, "10.00", id)
	must(t, pair(out, in))
	refused(t, l.add(l.Alice, side(l.Savings, "10.00", id)), "transfer_invalid")
	refused(t, l.run(l.Alice, "UPDATE operation SET account_id = $2 WHERE id = $1", out.ID, l.Joint), "transfer_invalid")

	// One side alone may wait for the other.
	half := uuid.NewV7()
	must(t, l.add(l.Alice, side(l.Private, "-7.00", half)))
	if got := get[string](l, l.Alice, "SELECT transfer_state($1)", half); got != "awaiting" {
		t.Fatalf("state = %s", got)
	}

	// Both amounts change together, or not at all.
	change := func(e entry, amount string) func(pgx.Tx) error {
		return func(tx pgx.Tx) error {
			if _, err := tx.Exec(t.Context(), "UPDATE operation SET amount = $2::text::numeric WHERE id = $1", e.ID, amount); err != nil {
				return err
			}
			_, err := tx.Exec(t.Context(), "UPDATE split SET amount = $2::text::numeric WHERE operation_id = $1", e.ID, amount)
			return err
		}
	}
	refused(t, l.write(l.Alice, change(out, "-12.00")), "transfer_invalid")
	must(t, l.write(l.Alice, func(tx pgx.Tx) error {
		if err := change(out, "-12.00")(tx); err != nil {
			return err
		}
		return change(in, "12.00")(tx)
	}))
}

func TestTransferConcurrentSecondSide(t *testing.T) {
	l := newLedger(t)
	id := uuid.NewV7()
	must(t, l.add(l.Alice, side(l.Private, "-10.00", id)))
	second := func(account uuid.UUID) func(pgx.Tx) error {
		return func(tx pgx.Tx) error { return addOp(tx, side(account, "10.00", id)) }
	}
	errs := l.together(l.Alice, second(l.Joint), second(l.Savings))
	if (errs[0] == nil) == (errs[1] == nil) {
		t.Fatalf("errors = %v, want exactly one", errs)
	}
	for _, err := range errs {
		if err != nil {
			refused(t, err, "transfer_invalid")
		}
	}
}

// Two transactions that check the same two transfers in opposite order both end.
func TestNoDeadlockBetweenTransfers(t *testing.T) {
	l := newLedger(t)
	ids := []uuid.UUID{uuid.NewV7(), uuid.NewV7()}
	var outs, ins []entry
	for _, id := range ids {
		out, in := side(l.Euros, "-10.00", id), side(l.Dollars, "11.00", id)
		out.Currency, in.Currency = "EUR", "USD"
		must(t, l.add(l.Alice, out, in))
		outs, ins = append(outs, out), append(ins, in)
	}
	change := func(amount string, entries ...entry) func(pgx.Tx) error {
		return func(tx pgx.Tx) error {
			for _, e := range entries {
				for _, q := range []string{
					"UPDATE operation SET amount = $2::text::numeric WHERE id = $1",
					"UPDATE split SET amount = $2::text::numeric WHERE operation_id = $1",
				} {
					if _, err := tx.Exec(t.Context(), q, e.ID, amount); err != nil {
						return err
					}
				}
			}
			return nil
		}
	}
	for range 5 {
		errs := l.together(l.Alice, change("-9.00", outs[0], outs[1]), change("12.00", ins[1], ins[0]))
		must(t, errs[0])
		must(t, errs[1])
	}
}

func TestRestoreReplacedSide(t *testing.T) {
	l := newLedger(t)
	id := uuid.NewV7()
	first := side(l.Private, "-20.00", id)
	must(t, l.add(l.Alice, first, side(l.Joint, "20.00", id)))
	must(t, l.run(l.Alice, "UPDATE operation SET state = 'cancelled' WHERE id = $1", first.ID))
	if got := get[string](l, l.Alice, "SELECT transfer_state($1)", id); got != "awaiting" {
		t.Fatalf("state = %s", got)
	}
	must(t, l.add(l.Alice, side(l.Savings, "-20.00", id)))
	refused(t, l.run(l.Alice, "UPDATE operation SET state = 'posted' WHERE id = $1", first.ID), "transfer_invalid")
}

func TestScalePerCurrency(t *testing.T) {
	l := newLedger(t)
	yen, dinar := uuid.NewV7(), uuid.NewV7()
	create := func(id uuid.UUID, currency, opening string) error {
		return l.run(l.Alice, "SELECT create_account($1, 'x', 'cash', $2, NULL, NULL, $3::text::numeric, '2026-01-01')", id, currency, opening)
	}
	refused(t, create(uuid.NewV7(), "CHF", "1.234"), "amount_scale")
	refused(t, create(uuid.NewV7(), "JPY", "1.5"), "amount_scale")
	must(t, create(yen, "JPY", "15"))
	must(t, create(dinar, "KWD", "1.234"))

	in := func(account uuid.UUID, currency, amount string) entry {
		e := simple(account, amount)
		e.Currency = currency
		return e
	}
	refused(t, l.add(l.Alice, in(l.Joint, "CHF", "1.234")), "amount_scale")
	refused(t, l.add(l.Alice, in(yen, "JPY", "1.5")), "amount_scale")
	must(t, l.add(l.Alice, in(dinar, "KWD", "1.234")))
	// On a line alone.
	e := simple(l.Joint, "1.00")
	e.Lines = []line{{Amount: "0.995"}, {Amount: "0.005"}}
	refused(t, l.add(l.Alice, e), "amount_scale")
	// The original amount follows its own currency.
	ok := simple(l.Joint, "-45.60")
	must(t, l.add(l.Alice, ok))
	original := "UPDATE operation SET original_amount = $2::text::numeric, original_currency = $3 WHERE id = $1"
	refused(t, l.run(l.Alice, original, ok.ID, "-48.001", "EUR"), "amount_scale")
	must(t, l.run(l.Alice, original, ok.ID, "-48.001", "KWD"))
	refused(t, l.run(l.Alice, "UPDATE account_private SET opening_balance = 1.001 WHERE account_id = $1", l.Joint), "amount_scale")
}

// A new currency must still hold the opening balance.
func TestCurrencyChangeKeepsOpeningBalance(t *testing.T) {
	l := newLedger(t)
	dinar := uuid.NewV7()
	must(t, l.run(l.Alice, "SELECT create_account($1, 'x', 'cash', 'KWD', NULL, NULL, 1.234, '2026-01-01')", dinar))
	refused(t, l.run(l.Alice, "UPDATE account SET currency = 'CHF' WHERE id = $1", dinar), "amount_scale")
}

func TestAmountRange(t *testing.T) {
	l := newLedger(t)
	for _, amount := range []string{"NaN", "Infinity", "-Infinity", "1000000000000000", "-1000000000000000.00"} {
		t.Run(amount, func(t *testing.T) {
			refused(t, l.add(l.Alice, simple(l.Joint, amount)), "amount_range")
			refused(t, l.run(l.Alice, "UPDATE account_private SET opening_balance = $2::text::numeric WHERE account_id = $1", l.Joint, amount), "amount_range")
		})
	}
	must(t, l.add(l.Alice, simple(l.Joint, "999999999999999.99"), simple(l.Joint, "-999999999999999.99")))
}

func TestOperationBeforeOpening(t *testing.T) {
	l := newLedger(t)
	early := simple(l.Joint, "-1.00")
	early.Booked = "2025-12-31"
	refused(t, l.add(l.Alice, early), "before_opening")
	bought := simple(l.Joint, "-1.00")
	bought.Operated = "2025-12-30"
	must(t, l.add(l.Alice, bought))
	booked := simple(l.Joint, "-1.00")
	booked.Operated, booked.Booked = "2025-12-30", "2026-01-03"
	must(t, l.add(l.Alice, booked))
	refused(t, l.run(l.Alice, "UPDATE operation SET booked_on = '2025-12-31' WHERE id = $1", booked.ID), "before_opening")
	// Nor may the opening move past what is booked.
	opening := "UPDATE account_private SET opening_date = $2::text::date WHERE account_id = $1"
	refused(t, l.run(l.Alice, opening, l.Joint, "2026-01-04"), "before_opening")
	must(t, l.run(l.Alice, opening, l.Joint, "2026-01-03"))
}
