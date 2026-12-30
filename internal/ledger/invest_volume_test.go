//go:build volume

// go test -tags volume -count=1 -v -run TestVolumeSecurities ./internal/ledger/
package ledger_test

import (
	"fmt"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/reports"
	"github.com/fjacquet/talent/internal/ledger/terms"
)

func aYearAgo() terms.Date {
	return terms.Date(time.Now().AddDate(-1, 0, 0).Format(time.DateOnly))
}

// 5 000 movements on 200 holdings, each with its money, and a price per holding per week: the page of
// the account asks for the accounts and for the positions.
func TestVolumeSecurities(t *testing.T) {
	b, _ := ledgertest.InvestBook(t)
	super := func(sql string, args ...any) {
		t.Helper()
		_, err := b.DB.Super.Exec(ctx, sql, args...)
		b.Must(err)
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
			b.Must(fn())
			if d := time.Since(start); d > max {
				max = d
			}
		}
		t.Logf("%s: %v", name, max)
		if max > 500*time.Millisecond {
			t.Errorf("%s takes %v", name, max)
		}
	}
	worst("accounts with values", func() error { _, err := b.Accounts.ListAccounts(ctx, b.Alice); return err })
	worst("positions", func() error {
		p, err := b.Securities.Portfolio(ctx, b.Alice, &account)
		if err == nil && len(p.Positions) != 201 {
			err = fmt.Errorf("%d positions", len(p.Positions))
		}
		return err
	})
	worst("positions of all", func() error { _, err := b.Securities.Portfolio(ctx, b.Alice, nil); return err })
	worst("situation with securities", func() error { _, err := b.Reports.Situation(ctx, b.Alice); return err })
	worst("net worth by month", func() error {
		_, err := b.Reports.NetWorth(ctx, b.Alice, reports.NetWorthQuery{Step: "month"})
		return err
	})
	worst("net worth by week", func() error {
		_, err := b.Reports.NetWorth(ctx, b.Alice, reports.NetWorthQuery{Step: "week"})
		return err
	})
	worst("net worth, ten years by month", func() error {
		_, err := b.Reports.NetWorth(ctx, b.Alice, reports.NetWorthQuery{From: "2016-05-01", Step: "month"})
		return err
	})
	worst("net worth by day over a year", func() error {
		_, err := b.Reports.NetWorth(ctx, b.Alice, reports.NetWorthQuery{From: aYearAgo(), Step: "day"})
		return err
	})
	worst("net worth, all", func() error {
		_, err := b.Reports.NetWorth(ctx, b.Alice, reports.NetWorthQuery{Step: "auto"})
		return err
	})
}

// 5 000 movements on one holding, buys and sales in turn: the page, the totals and one more movement,
// which checks the whole history under the lock of the family. And a file of 20 000 prices.
func TestVolumeSecuritiesOneHolding(t *testing.T) {
	b, h := ledgertest.InvestBook(t)
	_, err := b.DB.Super.Exec(ctx, `INSERT INTO talent.trade (space_id, id, holding_id, account_id, currency, day, kind, quantity, amount, fee)
		SELECT $1, gen_random_uuid(), $2, $3, 'CHF', date '2012-01-01' + i, CASE WHEN i % 2 = 0 THEN 'buy' ELSE 'sell' END,
		CASE WHEN i % 2 = 0 THEN 7.3 ELSE 3.1 END, CASE WHEN i % 2 = 0 THEN 1013.17 ELSE 517.01 END, 0.07
		FROM generate_series(0, 4999) i`, b.Alice.Space, h.ID, b.Joint)
	b.Must(err)
	_, err = b.DB.Super.Exec(ctx, "UPDATE talent.account_private SET opening_date = '2012-01-01' WHERE account_id = $1", b.Joint)
	b.Must(err)
	_, err = b.DB.Super.Exec(ctx, "ANALYZE")
	b.Must(err)
	timed := func(name string, limit time.Duration, fn func() error) {
		start := time.Now()
		b.Must(fn())
		d := time.Since(start)
		t.Logf("%s: %v", name, d)
		if d > limit {
			t.Errorf("%s takes %v", name, d)
		}
	}
	timed("accounts with values", budget, func() error { _, err := b.Accounts.ListAccounts(ctx, b.Alice); return err })
	timed("positions", budget, func() error { _, err := b.Securities.Portfolio(ctx, b.Alice, &b.Joint); return err })
	timed("net worth by month", budget, func() error {
		_, err := b.Reports.NetWorth(ctx, b.Alice, reports.NetWorthQuery{Step: "month"})
		return err
	})
	timed("net worth by week", budget, func() error {
		_, err := b.Reports.NetWorth(ctx, b.Alice, reports.NetWorthQuery{Step: "week"})
		return err
	})
	timed("net worth, ten years by month", budget, func() error {
		_, err := b.Reports.NetWorth(ctx, b.Alice, reports.NetWorthQuery{From: "2016-05-01", Step: "month"})
		return err
	})
	timed("net worth by day over a year", budget, func() error {
		_, err := b.Reports.NetWorth(ctx, b.Alice, reports.NetWorthQuery{From: aYearAgo(), Step: "day"})
		return err
	})
	timed("net worth, all", budget, func() error {
		_, err := b.Reports.NetWorth(ctx, b.Alice, reports.NetWorthQuery{Step: "auto"})
		return err
	})
	timed("one more movement", budget, func() error {
		_, err := b.Securities.CreateTrade(ctx, b.Alice, ledgertest.Deal(h, "2026-04-01", "in", "1", "1.00", ""))
		return err
	})
	b.Must(b.Accounts.SetAccess(ctx, b.Alice, b.Joint, b.Bruno.User, 1))
	timed("accounts at the balance level", budget, func() error { _, err := b.Accounts.ListAccounts(ctx, b.Bruno); return err })
	var file strings.Builder
	file.WriteString("symbol;day;price;currency\n")
	for i := range 20_000 {
		file.WriteString("SMPL;" + time.Date(1970, 1, 1+i, 0, 0, 0, 0, time.UTC).Format(time.DateOnly) + ";12.5;CHF\n")
	}
	timed("20 000 prices", 5*time.Second, func() error {
		out, err := b.Securities.ImportPrices(ctx, b.Alice, file.String())
		if err == nil && out.Prices != 20_000 {
			err = fmt.Errorf("%d prices", out.Prices)
		}
		return err
	})
	timed("positions after the prices", budget, func() error { _, err := b.Securities.Portfolio(ctx, b.Alice, &b.Joint); return err })
}
