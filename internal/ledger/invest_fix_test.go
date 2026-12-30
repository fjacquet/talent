package ledger_test

import (
	"fmt"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/cockroachdb/apd/v3"
	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/reports"
	"github.com/fjacquet/talent/internal/ledger/securities"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

func position(b ledgertest.Book, who store.Who, account, holding uuid.UUID) securities.Position {
	b.T.Helper()
	p, err := b.Securities.Portfolio(ctx, who, &account)
	b.Must(err)
	i := slices.IndexFunc(p.Positions, func(x securities.Position) bool { return x.ID == holding })
	if i < 0 {
		b.T.Fatal("no position")
	}
	return p.Positions[i]
}

// points are the net worth of one currency, "day figure".
func points(b ledgertest.Book, who store.Who, currency string) (out []string) {
	b.T.Helper()
	report, err := b.Reports.NetWorth(ctx, who, reports.NetWorthQuery{From: "2026-01-31", To: "2026-04-15", Step: "month"})
	b.Must(err)
	for _, line := range report.Currencies {
		if line.Currency != currency {
			continue
		}
		for _, p := range line.Points {
			figure := "unknown"
			if p.Balance != nil {
				figure = p.Balance.String()
			}
			out = append(out, string(p.Date)+" "+figure)
		}
	}
	return out
}

func TestASplitChangesNoValue(t *testing.T) {
	b, h := ledgertest.InvestBook(t)
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-02", "buy", "10", "1000.00", ""))
	check := func(quantity, price string) {
		t.Helper()
		p := position(b, b.Alice, b.Joint, h.ID)
		if p.Quantity != quantity || p.Price != price || p.Value.String() != "1000.00" || p.Unrealised.String() != "0.00" {
			t.Fatalf("position = %s at %s, %s, gain %s", p.Quantity, p.Price, p.Value, p.Unrealised)
		}
		list := b.AccountList(b.Alice)
		if v := ledgertest.Find(t, list, b.Joint).Values; len(v) != 1 || v[0].String() != "1000.00" || !slices.Contains(ledgertest.Totals(list), "3500.00 CHF") {
			t.Fatalf("values = %v, totals %v", v, ledgertest.Totals(list))
		}
		want := []string{"2026-01-31 3500.00", "2026-02-28 3500.00", "2026-03-31 3500.00", "2026-04-15 3500.00"}
		if got := points(b, b.Alice, "CHF"); !slices.Equal(got, want) {
			t.Fatalf("net worth = %v", got)
		}
	}
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-03-02", "split", "4", "", ""))
	check("40", "25")
	if got := position(b, b.Alice, b.Joint, h.ID).SplitDay; got != "2026-03-02" {
		t.Fatalf("split day = %q", got)
	}
	reverse := ledgertest.Deal(h, "2026-04-01", "split", "1", "", "")
	reverse.Per = "8"
	b.Trade(b.Alice, reverse)
	check("5", "200")
}

// Positions of a closed account are in the net worth while it was open, and no longer.
func TestClosedAccountLeavesTheNetWorth(t *testing.T) {
	b, h := ledgertest.InvestBook(t)
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-02", "in", "1", "10.00", ""))
	b.Must(b.Securities.SetPrice(ctx, b.Alice, h.ID, "2026-02-02", "10"))
	empty := ledgertest.Amount("CHF", "-500.00")
	b.Create(b.Alice, entries.OperationInput{ID: uuid.NewV7(), Account: b.Joint, Amount: empty, OperatedOn: ledgertest.Date("2026-02-05")})
	// Closed with its position, as an account written by another way could be.
	_, err := b.DB.Super.Exec(ctx, "UPDATE talent.account SET closed_at = '2026-03-15' WHERE id = $1", b.Joint)
	b.Must(err)
	want := []string{"2026-01-31 3500.00", "2026-02-28 3010.00", "2026-03-31 3000.00", "2026-04-15 3000.00"}
	if got := points(b, b.Alice, "CHF"); !slices.Equal(got, want) {
		t.Fatalf("net worth = %v", got)
	}
}

// The undo of a buy whose units another has sold since is refused.
func TestUndoNeverOversells(t *testing.T) {
	b, h := ledgertest.InvestBook(t)
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-02", "in", "10", "10.00", ""))
	b.Trade(b.Bruno, ledgertest.Deal(h, "2026-02-03", "out", "8", "", ""))
	p, err := b.NextUndo(ctx, b.Alice)
	b.Must(err)
	if p.Possible || p.Reason != "changed" {
		t.Fatalf("preview = %+v", p)
	}
	_, err = b.Undo(ctx, b.Alice, p.ActionRef)
	ledgertest.Code(t, err, "undo_blocked")
}

// A currency of which nothing has a price has no figure: not zero.
func TestNetWorthOfNothingKnown(t *testing.T) {
	b, _ := ledgertest.InvestBook(t)
	coin := b.Holding(b.Alice, b.Joint, "Sample Coin", "COIN", "GBP")
	b.Trade(b.Alice, ledgertest.Deal(coin, "2026-03-02", "in", "1", "1.00", ""))
	want := []string{"2026-03-31 unknown", "2026-04-15 unknown"}
	if got := points(b, b.Alice, "GBP"); !slices.Equal(got, want) {
		t.Fatalf("net worth = %v", got)
	}
}

// The database adds up for the balance level what the program adds up for the others: the same figures,
// half a cent included.
func TestBalanceLevelSeesTheSameTotals(t *testing.T) {
	b, _ := ledgertest.InvestBook(t)
	b.Must(b.Accounts.SetAccess(ctx, b.Alice, b.Joint, b.Bruno.User, terms.LevelBalance))
	r := rand.New(rand.NewPCG(5, 6))
	super := func(sql string, args ...any) {
		t.Helper()
		_, err := b.DB.Super.Exec(ctx, sql, args...)
		b.Must(err)
	}
	number := func(n, places int) string {
		return strconv.Itoa(r.IntN(n)) + "." + fmt.Sprintf("%0*d", places, r.IntN(pow(places)))
	}
	// The money of the account, which the movements of this test do not touch.
	cash := lastWorth(b)
	compare := func(round string) {
		t.Helper()
		full, seen := ledgertest.Find(t, b.AccountList(b.Alice), b.Joint), ledgertest.Find(t, b.AccountList(b.Bruno), b.Joint)
		lacks := func(a accounts.Account) (out []string) {
			for _, u := range a.Unpriced {
				out = append(out, u.Currency)
			}
			return slices.Compact(out)
		}
		text := func(a accounts.Account) string {
			var s []string
			for _, v := range a.Values {
				s = append(s, v.String()+" "+v.Currency)
			}
			return strings.Join(s, ", ") + " without " + strings.Join(lacks(a), ",")
		}
		// The pages of the positions add up to the total of the account, and the net worth to both.
		list, err := b.Securities.Portfolio(ctx, b.Alice, &b.Joint)
		b.Must(err)
		pages, totals := map[string]*apd.Decimal{}, map[string]*apd.Decimal{}
		add := func(into map[string]*apd.Decimal, currency string, v *apd.Decimal) {
			if into[currency] == nil {
				into[currency] = new(apd.Decimal)
			}
			_, err := apd.BaseContext.WithPrecision(38).Add(into[currency], into[currency], v)
			b.Must(err)
		}
		for _, p := range list.Positions {
			if p.Value != nil {
				add(pages, p.Value.Currency, &p.Value.Amount)
			}
		}
		for _, v := range full.Values {
			add(totals, v.Currency, &v.Amount)
		}
		worth := lastWorth(b)
		for _, currency := range []string{"CHF", "USD", "EUR", "JPY"} {
			want := new(apd.Decimal)
			if totals[currency] != nil {
				want = totals[currency]
			}
			page, net := new(apd.Decimal), new(apd.Decimal)
			if pages[currency] != nil {
				page = pages[currency]
			}
			if worth[currency] != nil {
				net.Set(worth[currency])
			}
			if cash[currency] != nil {
				_, err := apd.BaseContext.WithPrecision(38).Sub(net, net, cash[currency])
				b.Must(err)
			}
			if page.Cmp(want) != 0 || net.Cmp(want) != 0 {
				t.Fatalf("%s %s: pages %s, account %s, net worth %s", round, currency, page.Text('f'), want.Text('f'), net.Text('f'))
			}
		}
		if text(full) != text(seen) {
			t.Fatalf("%s: the balance level sees %s, a reader %s", round, text(seen), text(full))
		}
	}
	for round := range 60 {
		super("DELETE FROM talent.trade")
		super("DELETE FROM talent.holding")
		for i := range 1 + r.IntN(4) {
			id := uuid.NewV7()
			currency := []string{"CHF", "USD", "JPY"}[r.IntN(3)]
			super(`INSERT INTO talent.holding (space_id, id, account_id, name, symbol, nature, currency)
				VALUES ($1, $2, $3, $4, $4, 'security', $5)`, b.Alice.Space, id, b.Joint, "H"+strconv.Itoa(i), currency)
			super(`INSERT INTO talent.trade (space_id, id, holding_id, account_id, currency, day, kind, quantity)
				VALUES ($1, gen_random_uuid(), $2, $3, $4, '2025-12-01', 'in', 1000000000)`, b.Alice.Space, id, b.Joint, currency)
			for j := range r.IntN(12) {
				day := time.Date(2026, 1, 1+r.IntN(100), 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
				kind := []string{"buy", "buy", "in", "reward", "split", "sell", "out", "fee", "dividend"}[r.IntN(9)]
				quantity, per, amount := number(20, 8), "1", number(5000, 2)
				// As the program writes them: in the decimals of the currency.
				if currency == "JPY" {
					amount, _, _ = strings.Cut(amount, ".")
				}
				switch kind {
				case "split":
					quantity, per = strconv.Itoa(1+r.IntN(7)), strconv.Itoa(1+r.IntN(7))
				case "sell", "out", "fee":
					quantity = number(1, 8)
				case "dividend":
					quantity = "0"
				}
				if r.IntN(8) == 0 {
					amount = "0"
				}
				super(`INSERT INTO talent.trade (space_id, id, holding_id, account_id, currency, day, kind, quantity, per, amount,
					cancelled, entered) VALUES ($1, gen_random_uuid(), $2, $3, $4, $5::text::date, $6, $7::text::numeric,
					$8::text::numeric, $9::text::numeric, $10, now() + make_interval(secs => $11))`,
					b.Alice.Space, id, b.Joint, currency, day, kind, quantity, per, amount, r.IntN(10) == 0, j)
				// The source announces most of them, on the day or near it, with the ratio or another.
				if kind == "split" && r.IntN(4) != 0 {
					said, _ := time.Parse(time.DateOnly, day)
					ratio := quantity
					if r.IntN(5) == 0 {
						ratio = "9"
					}
					super(`INSERT INTO talent.quote_split (space_id, holding_id, account_id, day, numerator, denominator)
						VALUES ($1, $2, $3, $4::text::date, $5::text::numeric, $6::text::numeric) ON CONFLICT DO NOTHING`,
						b.Alice.Space, id, b.Joint, said.AddDate(0, 0, r.IntN(7)-3).Format(time.DateOnly), ratio, per)
				}
			}
			for range r.IntN(3) {
				day := time.Date(2026, 1, 1+r.IntN(100), 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
				super(`INSERT INTO talent.price (space_id, holding_id, account_id, currency, day, price, source)
					VALUES ($1, $2, $3, $4, $5::text::date, $6::text::numeric, 'manual') ON CONFLICT DO NOTHING`,
					b.Alice.Space, id, b.Joint, currency, day, number(300, 1+r.IntN(12)))
			}
			// Quotes in any currency, on days that may have a price too, and splits of the source.
			unit := []string{"CHF", "USD", "EUR"}[r.IntN(3)]
			for _, table := range []string{"quote (space_id, holding_id, account_id, currency, day, price) VALUES ($1, $2, $3, $4, $5::text::date, $6::text::numeric)",
				"quote_split (space_id, holding_id, account_id, day, numerator, denominator) VALUES ($1, $2, $3, $5::text::date, $6::text::numeric, $4::text::numeric)"} {
				for range r.IntN(3) {
					day := time.Date(2026, 1, 1+r.IntN(100), 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
					first := unit
					if strings.HasPrefix(table, "quote_split") {
						first = strconv.Itoa(1 + r.IntN(4))
					}
					super("INSERT INTO talent."+table+" ON CONFLICT DO NOTHING", b.Alice.Space, id, b.Joint, first, day, number(300, 2))
				}
			}
		}
		compare("round " + strconv.Itoa(round))
	}
	// Half a cent goes to the even neighbour, for everybody.
	super("DELETE FROM talent.trade")
	super("DELETE FROM talent.holding")
	for _, price := range []string{"0.125", "0.135"} {
		h := b.Holding(b.Alice, b.Joint, price, price, "CHF")
		b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-02", "in", "1", "1.00", ""))
		b.Must(b.Securities.SetPrice(ctx, b.Alice, h.ID, "2026-02-02", price))
	}
	compare("half a cent")
	if v := ledgertest.Find(t, b.AccountList(b.Bruno), b.Joint).Values; len(v) != 1 || v[0].String() != "0.26" {
		t.Fatalf("values = %v", v)
	}
	// Below the read level the database answers totals and no movement.
	b.Exec(b.Bruno, "SELECT positions_worth($1, '2026-04-15')", b.Joint)
	var n int
	b.Must(b.DB.App.Read(ctx, b.Bruno, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT count(*) FROM valuation_facts($1)", b.Joint).Scan(&n)
	}))
	if n != 0 {
		t.Fatalf("%d facts at the balance level", n)
	}
}

func pow(n int) int {
	p := 1
	for range n {
		p *= 10
	}
	return p
}
