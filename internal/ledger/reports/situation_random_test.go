package reports_test

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/reports"
	"github.com/fjacquet/talent/internal/ledger/securities"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
)

// On books without an account opened, nothing entered by hand and every position priced, the change since
// a month is the net worth of today less that of then, currency by currency.
func TestSituationIsTheDifferenceOfTheNetWorth(t *testing.T) {
	const first, last = "2026-03-01", "2026-06-15"
	for seed := range uint64(6) {
		t.Run(strconv.FormatUint(seed, 10), func(t *testing.T) {
			r := rand.New(rand.NewPCG(seed, 7))
			b := ledgertest.New(t).At(first + "T10:00:00Z")
			currencies := map[uuid.UUID]string{}
			var open []uuid.UUID
			for _, a := range []struct{ kind, currency string }{{"current", "CHF"}, {"current", "CHF"}, {"current", "CHF"},
				{"current", "EUR"}, {"current", "EUR"}, {"invest", "CHF"}, {"invest", "CHF"}} {
				in := ledgertest.Cash(a.currency, "1000.00")
				in.Type = a.kind
				account, err := b.Accounts.CreateAccount(ctx, b.Alice, in)
				b.Must(err)
				currencies[account.ID] = a.currency
				open = append(open, account.ID)
			}
			invest := slices.Clone(open[5:])
			var holdings []securities.Holding
			for i, account := range []uuid.UUID{invest[0], invest[0], invest[0], invest[1], invest[1]} {
				h, err := b.Securities.CreateHolding(ctx, b.Alice, securities.Holding{ID: uuid.NewV7(), Account: account, Name: "Coin " + strconv.Itoa(i),
					Symbol: "C" + strconv.Itoa(i), Nature: "crypto", Currency: "CHF"})
				b.Must(err)
				holdings = append(holdings, h)
			}
			units := map[uuid.UUID]int{}
			cents := func() string { n := 1 + r.IntN(200_000); return fmt.Sprintf("%d.%02d", n/100, n%100) }
			var day string
			// others are the open accounts of the currency of one, itself left out.
			others := func(one uuid.UUID) (out []uuid.UUID) {
				for _, a := range open {
					if a != one && currencies[a] == currencies[one] {
						out = append(out, a)
					}
				}
				return out
			}
			send := func(from, to uuid.UUID, a string) {
				c := currencies[from]
				b.Transfer(b.Alice, entries.TransferInput{ID: uuid.NewV7(), OutID: uuid.NewV7(), InID: uuid.NewV7(), From: from, To: to,
					Sent: ledgertest.Amount(c, a), Received: ledgertest.Amount(c, a), Date: terms.Date(day)})
			}
			closeOne := func(a uuid.UUID) {
				to := others(a)
				if len(to) == 0 {
					return
				}
				for _, h := range holdings {
					if h.Account == a && units[h.ID] > 0 {
						b.Trade(b.Alice, ledgertest.Deal(h, day, "sell", strconv.Itoa(units[h.ID]), cents(), ""))
						units[h.ID] = 0
					}
				}
				target := to[r.IntN(len(to))]
				if rest, negative := strings.CutPrefix(b.Balance(b.Alice, a), "-"); negative {
					send(target, a, rest)
				} else if rest != "0.00" {
					send(a, target, rest)
				}
				b.Must(b.Accounts.CloseAccount(ctx, b.Alice, a))
				open = slices.DeleteFunc(open, func(x uuid.UUID) bool { return x == a })
			}

			start, _ := time.Parse(time.DateOnly, first)
			end, _ := time.Parse(time.DateOnly, last)
			offsets := make([]int, 60)
			for i := range offsets {
				offsets[i] = r.IntN(int(end.Sub(start).Hours()/24) + 1)
			}
			slices.Sort(offsets)
			done := map[string]int{}
			for _, offset := range offsets {
				day = start.AddDate(0, 0, offset).Format(time.DateOnly)
				b = b.At(day + "T10:00:00Z")
				account := open[r.IntN(len(open))]
				h := holdings[r.IntN(len(holdings))]
				alive := slices.Contains(open, h.Account)
				switch kind := []string{"spend", "transfer", "buy", "buy", "sell", "swap", "swap", "split", "price", "close"}[r.IntN(10)]; kind {
				case "spend":
					c, a := currencies[account], cents()
					if r.IntN(2) == 0 {
						a = "-" + a
					}
					in := b.Spend(account, "1.00")
					in.Amount, in.OperatedOn, in.Splits = ledgertest.Amount(c, a), ledgertest.Date(day), []entries.SplitInput{{Amount: ledgertest.Amount(c, a)}}
					b.Create(b.Alice, in)
					done[kind]++
				case "transfer":
					if to := others(account); len(to) > 0 {
						send(account, to[r.IntN(len(to))], cents())
						done[kind]++
					}
				case "buy":
					if alive {
						n := 1 + r.IntN(5)
						b.Trade(b.Alice, ledgertest.Deal(h, day, "buy", strconv.Itoa(n), cents(), "1.00"))
						units[h.ID] += n
						done[kind]++
					}
				case "sell":
					if alive && units[h.ID] > 0 {
						n := 1 + r.IntN(units[h.ID])
						b.Trade(b.Alice, ledgertest.Deal(h, day, "sell", strconv.Itoa(n), strconv.Itoa(2+r.IntN(500)), "1.00"))
						units[h.ID] -= n
						done[kind]++
					}
				case "swap":
					to := holdings[r.IntN(len(holdings))]
					if alive && units[h.ID] > 0 && to.ID != h.ID && to.Account == h.Account {
						n, got := 1+r.IntN(units[h.ID]), 1+r.IntN(5)
						in := ledgertest.Deal(h, day, "swap", strconv.Itoa(n), cents(), "")
						in.To, in.ToQuantity = &to.ID, strconv.Itoa(got)
						b.Trade(b.Alice, in)
						units[h.ID] -= n
						units[to.ID] += got
						done[kind]++
					}
				case "split":
					if alive && units[h.ID] > 0 {
						b.Trade(b.Alice, ledgertest.Deal(h, day, "split", "2", "", ""))
						units[h.ID] *= 2
						done[kind]++
					}
				case "price":
					if alive {
						b.Must(b.Securities.SetPrice(ctx, b.Alice, h.ID, terms.Date(day), strconv.Itoa(1+r.IntN(400))))
					}
				case "close":
					if r.IntN(2) == 0 {
						closeOne(account)
						done[kind]++
					}
				}
			}
			t.Log(done)

			b = b.At(last + "T18:00:00Z")
			got := b.SituationOf(b.Alice)
			report, err := b.Reports.NetWorth(ctx, b.Alice, reports.NetWorthQuery{From: got.Since, Step: "day"})
			b.Must(err)
			want := map[string]string{}
			for _, line := range report.Currencies {
				zero, err := money.Parse("0", line.Currency)
				b.Must(err)
				then, now := zero, zero
				for _, p := range line.Points {
					if p.Date == got.Since && p.Balance != nil {
						then = *p.Balance
					}
					if p.Date == last && p.Balance != nil {
						now = *p.Balance
					}
					if len(p.Unpriced) > 0 {
						t.Fatalf("unpriced on %s: %v", p.Date, p.Unpriced)
					}
				}
				d, err := now.Add(then.Neg())
				b.Must(err)
				want[line.Currency] = d.String()
			}
			changes := map[string]string{}
			for _, l := range got.Currencies {
				zero, err := money.Parse("0", l.Currency)
				b.Must(err)
				if l.Change != nil {
					zero = *l.Change
				}
				changes[l.Currency] = zero.String()
				if l.AddedAccounts+l.AddedHoldings+l.Unpriced != 0 {
					t.Errorf("left aside: %+v", l)
				}
			}
			// A currency that one of the two does not name has not moved.
			for _, c := range slices.Sorted(maps.Keys(want)) {
				if changes[c] == "" {
					changes[c] = "0.00"
				}
			}
			if got.Since != "2026-05-15" || got.LeftOut != 0 || !maps.Equal(changes, want) {
				t.Fatalf("since %s: %v, net worth %v", got.Since, changes, want)
			}
		})
	}
}
