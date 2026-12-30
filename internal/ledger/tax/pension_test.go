package tax_test

import (
	"reflect"
	"slices"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	taxfile "github.com/fjacquet/talent/internal/ledger/tax"
)

func TestContributions(t *testing.T) {
	b := ledgertest.New(t)
	open := func(name string) uuid.UUID {
		in := ledgertest.Cash("CHF", "0")
		in.Name, in.Type, in.Pension = name, "savings", "3a"
		a, err := b.Accounts.CreateAccount(ctx, b.Alice, in)
		b.Must(err)
		return a.ID
	}
	pillar, other := open("Pillar"), open("Pillar two")
	paid := func(who string, year int, list []taxfile.Contribution, account uuid.UUID, want, ceiling string, alone bool) {
		t.Helper()
		for _, c := range list {
			if !slices.Contains(c.Accounts, account) {
				continue
			}
			got := ""
			if c.Ceiling != nil {
				got = c.Ceiling.String()
			}
			if c.Paid.String() != want || got != ceiling || (c.User != uuid.Nil()) == alone {
				t.Fatalf("%s %d = %s of %q, user %s", who, year, c.Paid, got, c.User)
			}
			return
		}
		t.Fatalf("%s %d: account missing from %+v", who, year, list)
	}
	read := func(year int) []taxfile.Contribution {
		t.Helper()
		out, err := b.Tax.Pension(ctx, b.Alice, year)
		b.Must(err)
		return out.Contributions
	}
	send := func(from, to uuid.UUID, amount string) {
		in := ledgertest.Chf(from, to, amount)
		in.Date = "2026-03-01"
		b.Transfer(b.Alice, in)
	}

	send(b.Private, pillar, "2000.00")
	send(b.Private, pillar, "2000.00")
	paid("two payments", 2026, read(2026), pillar, "4000.00", "7258.00", false)
	send(pillar, b.Private, "500.00")
	paid("a return", 2026, read(2026), pillar, "3500.00", "7258.00", false)
	// Between two 3a, and an interest: nothing changes, and the two accounts are one person's.
	send(pillar, other, "1000.00")
	b.Operation(pillar, "CHF", "12.00", "posted", true, nil, nil)
	paid("3a to 3a", 2026, read(2026), pillar, "3500.00", "7258.00", false)
	paid("3a to 3a", 2026, read(2026), other, "3500.00", "7258.00", false)
	// A year the file does not have: what was paid, without a ceiling.
	paid("no ceiling", 2024, read(2024), pillar, "0.00", "", false)

	// The other side is still awaited: counted.
	awaited := b.Operation(other, "CHF", "100.00", "posted", false, nil, nil)
	b.Exec(b.Alice, "UPDATE split SET kind = 'transfer', transfer_id = $2, category_id = NULL WHERE operation_id = $1", awaited, uuid.NewV7())
	paid("awaited", 2026, read(2026), other, "3600.00", "7258.00", false)

	// Bruno reads one of the two 3a and not the other: what came from it counts, and he is told neither
	// whose account it is nor a ceiling. At the balance level he is told nothing.
	b.Must(b.Accounts.SetAccess(ctx, b.Alice, other, b.Bruno.User, 2))
	b.Must(b.Accounts.SetAccess(ctx, b.Alice, pillar, b.Bruno.User, 1))
	out, err := b.Tax.Pension(ctx, b.Bruno, 2026)
	b.Must(err)
	if len(out.Contributions) != 1 {
		t.Fatalf("Bruno = %+v", out.Contributions)
	}
	paid("Bruno", 2026, out.Contributions, other, "1100.00", "", true)
	// The database alone says the same.
	b.SetSkipAccessChecks(true)
	bare, err := b.Tax.Pension(ctx, b.Bruno, 2026)
	b.Must(err)
	b.SetSkipAccessChecks(false)
	if !reflect.DeepEqual(bare, out) {
		t.Fatalf("without the Go checks = %+v", bare)
	}

	// Two holders: the account alone, without a person or a ceiling.
	b.Must(b.Accounts.SetAccess(ctx, b.Alice, other, b.Chloe.User, 4))
	// For Alice, who reads both, what came from the other 3a still does not count.
	paid("two holders", 2026, read(2026), other, "100.00", "", true)
	paid("the other", 2026, read(2026), pillar, "3500.00", "7258.00", false)
}
