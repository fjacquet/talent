package export_test

import (
	"testing"
	"time"

	"github.com/fjacquet/talent/internal/ledger/export"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/terms"
)

// Thirteen months, newest first, and past the limit the copy says from which day it holds everything.
func TestCopy(t *testing.T) {
	b := ledgertest.New(t)
	day := func(months, days int) string { return time.Now().UTC().AddDate(0, -months, days).Format(time.DateOnly) }
	for _, d := range []string{day(14, 0), day(2, 0), day(1, -1), day(1, 0), day(0, 0)} {
		in := b.Spend(b.Joint, "-1.00")
		date := terms.Date(d)
		in.OperatedOn = &date
		_, err := b.Entries.CreateOperation(ctx, b.Alice, in)
		b.Must(err)
	}
	days := func(c export.Copy) (out []string) {
		for _, o := range c.Operations {
			out = append(out, string(*o.OperatedOn))
		}
		return out
	}
	c, err := b.Export.Copy(ctx, b.Alice)
	b.Must(err)
	if got := days(c); len(got) != 4 || got[0] != day(0, 0) || got[3] != day(2, 0) {
		t.Fatalf("days = %v", got)
	}
	if c.User != b.Alice.User || string(c.From) != day(13, 0) || len(c.Accounts.Accounts) == 0 || len(c.Categories) == 0 {
		t.Fatalf("copy = %v from %s, %d accounts", c.User, c.From, len(c.Accounts.Accounts))
	}

	b.Export.CopyLimit = 2
	c, err = b.Export.Copy(ctx, b.Alice)
	b.Must(err)
	// The first left out is of day(1, -1).
	if got := days(c); len(got) != 2 || string(c.From) != day(1, 0) {
		t.Fatalf("days = %v from %s", got, c.From)
	}
}
