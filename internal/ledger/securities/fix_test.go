package securities_test

import (
	"slices"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/securities"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

func TestPricesOfSeveralDaysFromOneFile(t *testing.T) {
	b, h := ledgertest.InvestBook(t)
	other := b.Holding(b.Alice, b.Joint, "Sample Fund again", "SMPL", "CHF")
	data := "symbol;day;price;currency\nSMPL;2026-02-02;4;CHF\nSMPL;2026-02-03;5;CHF\nSMPL;2026-02-03;6;CHF\n"
	for range 2 {
		out, err := b.Securities.ImportPrices(ctx, b.Alice, data)
		b.Must(err)
		if out.Prices != 3 {
			t.Fatalf("import = %+v", out)
		}
	}
	for _, id := range []uuid.UUID{h.ID, other.ID} {
		d, err := b.Securities.HoldingDetail(ctx, b.Alice, id)
		b.Must(err)
		want := []securities.StoredPrice{{Day: "2026-02-03", Price: "6", Source: "file"}, {Day: "2026-02-02", Price: "4", Source: "file"}}
		if !slices.Equal(d.Prices, want) {
			t.Fatalf("prices = %+v", d.Prices)
		}
	}
	// One line of history per holding and import.
	if n := b.RowCount("SELECT count(*) FROM talent.change_log WHERE object = 'price'"); n != 4 {
		t.Fatalf("%d lines of history", n)
	}
}

// Each refusal of a movement that nothing in the database would make.
func TestMovementRefusals(t *testing.T) {
	b, h := ledgertest.InvestBook(t)
	_, err := b.Securities.CreateTrade(ctx, b.Alice, ledgertest.Deal(h, "2025-12-31", "in", "1", "1.00", ""))
	ledgertest.Code(t, err, "before_opening")
	_, err = b.Securities.CreateTrade(ctx, b.Alice, ledgertest.Deal(h, "2026-04-17", "in", "1", "1.00", ""))
	ledgertest.Code(t, err, "date_in_future")
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-02", "in", "1", "1.00", ""))
	later := "2026-02-03"
	_, err = b.Accounts.UpdateAccount(ctx, b.Alice, b.Joint, accounts.AccountPatch{OpeningDate: &later})
	ledgertest.Code(t, err, "before_opening")

	// A closed account takes no movement, no price and no other name.
	gone := b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-04", "out", "1", "", ""))
	empty := ledgertest.Amount("CHF", "-500.00")
	b.Create(b.Alice, entries.OperationInput{ID: uuid.NewV7(), Account: b.Joint, Amount: empty, OperatedOn: ledgertest.Date("2026-02-05")})
	b.Must(b.Accounts.CloseAccount(ctx, b.Alice, b.Joint))
	_, err = b.Securities.CreateTrade(ctx, b.Alice, ledgertest.Deal(h, "2026-02-06", "in", "1", "1.00", ""))
	ledgertest.Code(t, err, "account_closed")
	ledgertest.Code(t, b.Securities.DeleteTrade(ctx, b.Alice, gone.ID, 1), "account_closed")
	ledgertest.Code(t, b.Securities.SetPrice(ctx, b.Alice, h.ID, "2026-02-06", "3"), "account_closed")
	name := "Renamed"
	_, err = b.Securities.UpdateHolding(ctx, b.Alice, h.ID, securities.HoldingPatch{Name: &name})
	ledgertest.Code(t, err, "account_closed")
}

func TestDividendKeepsItsCategory(t *testing.T) {
	b, h := ledgertest.InvestBook(t)
	other, err := b.Names.CreateCategory(ctx, b.Alice, names.CategoryInput{Name: "Coupons", Sense: "income"})
	b.Must(err)
	d := b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-09", "dividend", "", "10.00", ""))
	b.Patch(b.Alice, *d.Operation, 1, entries.OperationPatch{Splits: []entries.SplitInput{{Category: &other.ID, Amount: ledgertest.Amount("CHF", "10.00")}}})
	_, err = b.Securities.UpdateTrade(ctx, b.Alice, d.ID, 1, ledgertest.Deal(h, "2026-02-09", "dividend", "", "12.00", ""))
	b.Must(err)
	if l := b.Get(b.Alice, *d.Operation).Splits[0]; l.Category == nil || *l.Category != other.ID {
		t.Fatalf("line = %+v", l)
	}
}

func TestGainAndOldPrice(t *testing.T) {
	b, h := ledgertest.InvestBook(t)
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-02", "buy", "10", "100.00", ""))
	p := position(b, b.Alice, b.Joint, h.ID)
	if !p.Old {
		t.Fatalf("a price of February is not old in April: %+v", p)
	}
	b.Must(b.Securities.SetPrice(ctx, b.Alice, h.ID, "2026-04-15", "8"))
	p = position(b, b.Alice, b.Joint, h.ID)
	if p.Old || p.Unrealised.String() != "-20.00" {
		t.Fatalf("old %v, gain %s", p.Old, p.Unrealised)
	}
}

// The names of the categories of a dividend come from the file of categories, by their marks.
func TestDividendCategoriesComeFromTheFile(t *testing.T) {
	b, h := ledgertest.InvestBook(t)
	b.Must(b.Names.UseCategories([]byte("categories:\n  - {name: Coupons, sense: income, dividends: true}\n" +
		"  - {name: Retenue, sense: expense, withholding: true}\n")))
	coupons, err := b.Names.CreateCategory(ctx, b.Alice, names.CategoryInput{Name: "Coupons", Sense: "income"})
	b.Must(err)
	withheld, err := b.Names.CreateCategory(ctx, b.Alice, names.CategoryInput{Name: "Retenue", Sense: "expense"})
	b.Must(err)
	d := b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-09", "dividend", "", "10.00", "1.00"))
	lines := b.Get(b.Alice, *d.Operation).Splits
	if len(lines) != 2 || lines[0].Category == nil || *lines[0].Category != coupons.ID || lines[1].Category == nil || *lines[1].Category != withheld.ID {
		t.Fatalf("lines = %+v", lines)
	}
}

// positions_worth goes round row-level security: its own check is the only barrier.
func TestPositionsWorthAsksForARight(t *testing.T) {
	b, h := ledgertest.InvestBook(t)
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-02", "buy", "1", "10.00", ""))
	rows := func(who store.Who) (n int) {
		t.Helper()
		b.Must(b.DB.App.Read(ctx, who, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, "SELECT count(*) FROM positions_worth($1, '2026-04-15')", b.Joint).Scan(&n)
		}))
		return n
	}
	if n := rows(b.Alice); n != 1 {
		t.Fatalf("the holder gets %d rows", n)
	}
	b.Must(b.Accounts.SetAccess(ctx, b.Alice, b.Joint, b.Chloe.User, terms.LevelNone))
	outside := b.David
	outside.Space = b.Alice.Space
	for name, who := range map[string]store.Who{"no right": b.Chloe, "another family": b.David, "another family asking in this one": outside} {
		if n := rows(who); n != 0 {
			t.Errorf("%s: %d rows", name, n)
		}
	}
}

func TestPricesOfAFileStayOutOfAClosedAccount(t *testing.T) {
	b, h := ledgertest.InvestBook(t)
	_, err := b.DB.Super.Exec(ctx, "UPDATE talent.account SET closed_at = now() WHERE id = $1", b.Joint)
	b.Must(err)
	out, err := b.Securities.ImportPrices(ctx, b.Alice, "symbol;day;price;currency\nSMPL;2026-02-02;4;CHF\n")
	b.Must(err)
	if n := b.RowCount("SELECT count(*) FROM talent.price WHERE holding_id = $1", h.ID); n != 0 || out.Prices != 0 || !slices.Equal(out.Unmatched, []int{2}) {
		t.Fatalf("%d prices, %+v", n, out)
	}
}

// A family whose categories have other names files a dividend as the last one of the account was.
func TestDividendFiledAsTheLastOfItsAccount(t *testing.T) {
	b, h := ledgertest.InvestBook(t)
	category := func(name, sense string) uuid.UUID {
		c, err := b.Names.CreateCategory(ctx, b.Alice, names.CategoryInput{Name: name, Sense: sense})
		b.Must(err)
		return c.ID
	}
	coupons, withheld, secret := category("Coupons", "income"), category("Retenue", "expense"), category("Autre", "income")
	kind := "invest"
	_, err := b.Accounts.UpdateAccount(ctx, b.Alice, b.Private, accounts.AccountPatch{Type: &kind})
	b.Must(err)
	hidden := b.Holding(b.Alice, b.Private, "Sample Coin", "COIN", "CHF")
	lines := func(d securities.Trade) (out []uuid.UUID) {
		for _, l := range b.Get(b.Alice, *d.Operation).Splits {
			id := uuid.Nil()
			if l.Category != nil {
				id = *l.Category
			}
			out = append(out, id)
		}
		return out
	}
	file := func(d securities.Trade, categories ...uuid.UUID) {
		t.Helper()
		op := b.Get(b.Alice, *d.Operation)
		var in []entries.SplitInput
		for i, l := range op.Splits {
			in = append(in, entries.SplitInput{Category: &categories[i], Amount: l.Amount})
		}
		b.Patch(b.Alice, op.ID, op.Version, entries.OperationPatch{Splits: in})
	}
	file(b.Trade(b.Alice, ledgertest.Deal(hidden, "2026-03-09", "dividend", "", "9.00", "")), secret)
	// Nothing yet on this account, and nothing from another one.
	first := b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-09", "dividend", "", "10.00", "1.00"))
	if got := lines(first); !slices.Equal(got, []uuid.UUID{uuid.Nil(), uuid.Nil()}) {
		t.Fatalf("first = %v", got)
	}
	file(first, coupons, withheld)
	if got := lines(b.Trade(b.Bruno, ledgertest.Deal(h, "2026-03-09", "dividend", "", "10.00", "1.00"))); !slices.Equal(got, []uuid.UUID{coupons, withheld}) {
		t.Fatalf("second = %v", got)
	}
	// One without tax in between: the tax is still that of the last that had some.
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-03-10", "dividend", "", "10.00", ""))
	if got := lines(b.Trade(b.Alice, ledgertest.Deal(h, "2026-03-11", "dividend", "", "10.00", "1.00"))); !slices.Equal(got, []uuid.UUID{coupons, withheld}) {
		t.Fatalf("after one without tax = %v", got)
	}
	// The names of the file come first.
	named := category("Revenus Financiers", "income")
	if got := lines(b.Trade(b.Alice, ledgertest.Deal(h, "2026-03-12", "dividend", "", "10.00", ""))); !slices.Equal(got, []uuid.UUID{named}) {
		t.Fatalf("named = %v", got)
	}
}
