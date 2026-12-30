package plan_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/auth"
	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/plan"
	"github.com/fjacquet/talent/internal/store"
	"github.com/fjacquet/talent/internal/testdb"
)

func TestRegularsPrivacy(t *testing.T) {
	for _, skip := range []bool{false, true} {
		t.Run(fmt.Sprint("without Go checks ", skip), func(t *testing.T) {
			b := ledgertest.New(t).At("2026-03-20T12:00:00Z")
			b.SetSkipAccessChecks(skip)
			for _, day := range []string{"2026-01-05", "2026-02-05", "2026-03-05"} {
				spent(b, b.Joint, day, "-12.00", "Stream")
				spent(b, b.Private, day, "-777.00", "Secret club")
			}
			at := func(who store.Who) plan.RegularBook {
				t.Helper()
				out, err := b.Plan.Regulars(ctx, who)
				b.Must(err)
				return out
			}
			said := func(book plan.RegularBook) (s string) {
				for _, r := range book.Regulars {
					s += r.Name + " " + r.Last.String() + "; "
				}
				for _, m := range book.Yearly {
					s += m.String() + " " + m.Currency
				}
				return s
			}
			wants := func(who store.Who, want string) {
				t.Helper()
				if got := said(at(who)); got != want {
					t.Fatalf("regulars = %q, want %q", got, want)
				}
			}
			wants(b.Alice, "Secret club 777.00; Stream 12.00; 9468.00 CHF")
			wants(b.Bruno, "Stream 12.00; 144.00 CHF")
			raw, err := json.Marshal(at(b.Bruno))
			b.Must(err)
			for _, hidden := range []string{"Secret", "777.00", "9324.00", b.Private.String()} {
				if strings.Contains(string(raw), hidden) {
					t.Fatalf("leaks %s: %s", hidden, raw)
				}
			}

			all := at(b.Alice).Regulars
			secret, stream := all[0], all[1]
			// A hidden pair and a missing one answer the same.
			ledgertest.Code(t, b.Plan.IgnoreRegular(ctx, b.Bruno, secret.Account, secret.Payee, true), "not_found")
			ledgertest.Code(t, b.Plan.IgnoreRegular(ctx, b.Bruno, b.Joint, secret.Payee, true), "not_found")
			ledgertest.Code(t, b.Plan.IgnoreRegular(ctx, b.Bruno, b.Joint, uuid.NewV7(), true), "not_found")
			// Set aside by one, it is still proposed to the other; twice is the same as once.
			for range 2 {
				b.Must(b.Plan.IgnoreRegular(ctx, b.Alice, stream.Account, stream.Payee, true))
			}
			wants(b.Alice, "Secret club 777.00; 9324.00 CHF")
			wants(b.Bruno, "Stream 12.00; 144.00 CHF")

			// An export brings back what was set aside.
			var file bytes.Buffer
			b.Must(b.Export.Export(ctx, b.Alice, "en", &file))
			db := testdb.New(t)
			signer, err := auth.New(db.Auth, "http://localhost:8080", time.Now)
			b.Must(err)
			books := ledger.New(db.App, time.Now)
			_, err = ledger.ImportExport(ctx, signer, books, bytes.NewReader(file.Bytes()), int64(file.Len()))
			b.Must(err)
			restored, err := ledgertest.Book{T: t, DB: db, Service: books, Family: b.Family}.At("2026-03-20T12:00:00Z").Plan.Regulars(ctx, b.Alice)
			b.Must(err)
			if got := said(restored); got != "Secret club 777.00; 9324.00 CHF" {
				t.Fatalf("restored = %q", got)
			}

			b.Must(b.Plan.IgnoreRegular(ctx, b.Alice, stream.Account, stream.Payee, false))
			wants(b.Alice, "Secret club 777.00; Stream 12.00; 9468.00 CHF")

			// Repeated, it is in the schedules and not proposed; a year of the series counts instead.
			_, err = b.Plan.CreateSchedule(ctx, b.Alice, plan.ScheduleInput{ID: uuid.NewV7(), From: &stream.Operation,
				Rule: plan.Rule{Every: 1, Unit: "month"}})
			b.Must(err)
			wants(b.Alice, "Secret club 777.00; 9468.00 CHF")
			wants(b.Bruno, "144.00 CHF")
		})
	}
}

// The row-level conditions make the planner expect one row, with fresh statistics or not. It then crossed
// every payment with every payee, and the time limit of the statements cut the reading.
func TestRegularsWithManyPayees(t *testing.T) {
	b := ledgertest.New(t)
	super := func(sql string, args ...any) {
		t.Helper()
		_, err := b.DB.Super.Exec(ctx, sql, args...)
		b.Must(err)
	}
	super("SET session_replication_role = replica")
	super(`INSERT INTO talent.payee (space_id, id, name, owner_id, shared)
		SELECT $1, uuidv7(), 'Shop ' || g, $2, true FROM generate_series(1, 300) g`, b.Alice.Space, b.Alice.User)
	super(`INSERT INTO talent.operation (space_id, id, account_id, currency, amount, operated_on, state, payee_id, created_by)
		SELECT $1, uuidv7(), $2, 'CHF', -1 - g % 90, current_date - g % 1000, 'posted', p.ids[1 + g % 300], $3
		FROM generate_series(1, 2000) g, (SELECT array_agg(id) AS ids FROM talent.payee WHERE name LIKE 'Shop %') p`,
		b.Alice.Space, b.Joint, b.Alice.User)
	super("SET session_replication_role = origin")
	_, err := b.Plan.Regulars(ctx, b.Alice)
	b.Must(err)
	super("ANALYZE")
	_, err = b.Plan.Regulars(ctx, b.Alice)
	b.Must(err)
}
