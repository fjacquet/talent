//go:build volume

// go test -tags volume -count=1 -v -run TestVolumeSecurities ./internal/ledger/
package ledger_test

import (
	"fmt"
	"testing"
	"time"
	"uuid"
)

// 5 000 movements on 200 holdings, each with its money, and a price per holding per week: the page of
// the account asks for the accounts and for the positions.
func TestVolumeSecurities(t *testing.T) {
	b, _ := investBook(t)
	super := func(sql string, args ...any) {
		t.Helper()
		_, err := b.db.Super.Exec(ctx, sql, args...)
		b.must(err)
	}
	space, account := b.Alice.Space, b.Joint
	for i := range 200 {
		id := uuid.NewV7()
		super(`INSERT INTO talent.holding (space_id, id, account_id, name, symbol, nature, currency)
			VALUES ($1, $2, $3, $4, $4, 'security', 'CHF')`, space, id, account, fmt.Sprintf("H%03d", i))
		super(`WITH n AS (SELECT gen_random_uuid() AS op, gen_random_uuid() AS id, i FROM generate_series(1, 25) i),
			o AS (INSERT INTO talent.operation (space_id, id, account_id, currency, amount, operated_on, state, created_by)
				SELECT $1, op, $3, 'CHF', -10, date '2026-01-01' + i * 3, 'posted', $4 FROM n),
			s AS (INSERT INTO talent.split (space_id, id, operation_id, account_id, currency, amount, kind)
				SELECT $1, gen_random_uuid(), op, $3, 'CHF', -10, 'trade' FROM n)
			INSERT INTO talent.trade (space_id, id, holding_id, account_id, currency, day, kind, quantity, amount, operation_id)
			SELECT $1, id, $2, $3, 'CHF', date '2026-01-01' + i * 3, 'buy', 1.5, 10, op FROM n`, space, id, account, b.Alice.User)
		super(`INSERT INTO talent.price (space_id, holding_id, account_id, currency, day, price, source)
			SELECT $1, $2, $3, 'CHF', date '2026-01-01' + w * 7, 7.25, 'file' FROM generate_series(0, 14) w`, space, id, account)
	}
	super("ANALYZE")
	worst := func(name string, fn func() error) {
		var max time.Duration
		for range 8 {
			start := time.Now()
			b.must(fn())
			if d := time.Since(start); d > max {
				max = d
			}
		}
		t.Logf("%s: %v", name, max)
		if max > 500*time.Millisecond {
			t.Errorf("%s takes %v", name, max)
		}
	}
	worst("accounts with values", func() error { _, err := b.ListAccounts(ctx, b.Alice); return err })
	worst("positions", func() error {
		p, err := b.Portfolio(ctx, b.Alice, account)
		if err == nil && len(p.Positions) != 201 {
			err = fmt.Errorf("%d positions", len(p.Positions))
		}
		return err
	})
	worst("net worth by month", func() error { _, err := b.NetWorth(ctx, b.Alice, "", "", "month"); return err })
}
