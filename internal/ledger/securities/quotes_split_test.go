package securities_test

import (
	"errors"
	"testing"
	"uuid"

	"github.com/cockroachdb/apd/v3"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/reports"
	"github.com/fjacquet/talent/internal/ledger/securities"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/quotes"
	"github.com/fjacquet/talent/internal/store"
)

// In the net worth, nothing of the euros is added to the francs.
func TestNetWorthKeepsTheCurrencyOfAQuote(t *testing.T) {
	base, h := ledgertest.InvestBook(t)
	f := &fakeSource{listings: map[string]quotes.History{"SMPL.DE": listing("SMPL.DE", "EUR", "2026-03-02", "8")}}
	b := quotesFrom(base, f, today)
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-02", "buy", "10", "100.00", ""))
	before := b.LastWorth()
	confirm(b, h.ID, "SMPL.DE")
	refresh(b)
	after := b.LastWorth()
	for currency, change := range map[string]string{"CHF": "-100", "EUR": "80"} {
		var got apd.Decimal
		if _, err := apd.BaseContext.WithPrecision(38).Sub(&got, after[currency], before[currency]); err != nil {
			t.Fatal(err)
		}
		want, _, err := apd.NewFromString(change)
		b.Must(err)
		if got.Cmp(want) != 0 {
			t.Errorf("%s changed by %s, want %s", currency, got.Text('f'), change)
		}
	}
}

// The move is that of the prices: what a purchase paid is none of them.
func TestPositionMove(t *testing.T) {
	base, h := ledgertest.InvestBook(t)
	quoted := listing("AAA", "CHF", "2026-04-13", "100", "2026-04-14", "102")
	f := &fakeSource{listings: map[string]quotes.History{"AAA": quoted}}
	b := quotesFrom(base, f, today)
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-02", "buy", "2", "160.00", ""))
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-04-14", "buy", "1", "90.00", ""))
	confirm(b, h.ID, "AAA")
	refresh(b)
	check := func(m *securities.Move) {
		t.Helper()
		if m == nil || m.Change.Amount.Text('f') != "6.00" || m.Before.Amount.Text('f') != "300.00" ||
			m.Ratio != "0.020000" || m.Day != "2026-04-14" {
			t.Fatalf("move = %+v", m)
		}
	}
	check(detail(b, h.ID).Move)
	for _, account := range []*uuid.UUID{&b.Joint, nil} {
		list, err := b.Securities.Portfolio(ctx, b.Alice, account)
		b.Must(err)
		check(list.Positions[0].Move)
	}
	// Nothing held, nothing moved.
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-04-15", "sell", "3", "306.00", ""))
	if m := detail(b, h.ID).Move; m != nil {
		t.Fatalf("move of nothing = %+v", m)
	}
}

// A split that the source announces and no movement says is told, until entered or dismissed. Entered on
// a neighbouring day, the prices are brought back once, on the day of the source.
func TestAnnouncedSplit(t *testing.T) {
	base, h := ledgertest.InvestBook(t)
	split := listing("AAA", "CHF", "2026-04-10", "400", "2026-04-14", "100")
	split.Splits = []quotes.Split{{Day: "2026-01-05", Numerator: "2", Denominator: "1"},
		{Day: "2026-04-13", Numerator: "4", Denominator: "1"}}
	f := &fakeSource{listings: map[string]quotes.History{"AAA": split}}
	b := quotesFrom(base, f, today)
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-02", "buy", "10", "4000.00", ""))
	confirm(b, h.ID, "AAA")
	refresh(b)
	// The one before the first movement is of no concern.
	want := securities.AnnouncedSplit{Day: "2026-04-13", Numerator: "4", Denominator: "1"}
	d := detail(b, h.ID)
	if d.Announced == nil || *d.Announced != want || d.Value.Amount.Text('f') != "1000.00" {
		t.Fatalf("announced = %+v %+v", d.Announced, d.Position)
	}
	// It would show a false fall.
	if d.Move != nil {
		t.Fatalf("move = %+v", d.Move)
	}
	list, err := b.Securities.Portfolio(ctx, b.Alice, &b.Joint)
	b.Must(err)
	if list.Positions[0].Announced == nil {
		t.Fatal("not on the account")
	}
	// Booked two days later: 40 units, and the price of the 14th is not divided again.
	entered := b.Trade(b.Alice, ledgertest.Deal(h, "2026-04-15", "split", "4", "", ""))
	d = detail(b, h.ID)
	if d.Announced != nil || d.Price != "100" || d.Value.Amount.Text('f') != "4000.00" || d.Quantity != "40" {
		t.Fatalf("entered = %+v %+v", d.Announced, d.Position)
	}
	// 400 before a split of 4 is the 100 of since.
	if d.Move == nil || d.Move.Ratio != "0.000000" || d.Move.Before.Amount.Text('f') != "4000.00" {
		t.Fatalf("move after the split = %+v", d.Move)
	}
	// The days between too, for a reader and for the balance level.
	b.Must(b.Accounts.SetAccess(ctx, b.Alice, b.Joint, b.Bruno.User, terms.LevelBalance))
	for _, who := range []store.Who{b.Alice, b.Bruno} {
		if v := ledgertest.Find(t, b.AccountList(who), b.Joint).Values; len(v) != 1 || v[0].Amount.Text('f') != "4000.00" {
			t.Fatalf("values = %v", v)
		}
	}
	at := func(day string) string {
		worth, err := b.Reports.NetWorth(ctx, b.Alice, reports.NetWorthQuery{From: "2026-04-01", To: terms.Date(day), Step: "month"})
		b.Must(err)
		for _, c := range worth.Currencies {
			if c.Currency == "CHF" {
				return c.Points[len(c.Points)-1].Balance.Amount.Text('f')
			}
		}
		return ""
	}
	before, between := at("2026-04-10"), at("2026-04-14")
	if before != between {
		t.Fatalf("net worth %s before the split, %s after it", before, between)
	}

	// "It is not so": hidden for good.
	_, err = b.Securities.TransitionTrade(ctx, b.Alice, entered.ID, 1, "cancel")
	b.Must(err)
	if detail(b, h.ID).Announced == nil {
		t.Fatal("announced again once the movement is cancelled")
	}
	_, err = b.Securities.UpdateHolding(ctx, b.Chloe, h.ID, securities.HoldingPatch{DismissSplit: ledgertest.Ptr(terms.Date("2026-04-13"))})
	if !errors.Is(err, terms.ErrForbidden) {
		t.Fatal(err)
	}
	_, err = b.Securities.UpdateHolding(ctx, b.Alice, h.ID, securities.HoldingPatch{DismissSplit: ledgertest.Ptr(terms.Date("2026-04-13"))})
	b.Must(err)
	b = quotesFrom(b, f, "2026-04-16T10:00:00Z")
	refresh(b)
	if d := detail(b, h.ID); d.Announced != nil {
		t.Fatalf("said again: %+v", d.Announced)
	}
	// Another listing and back: still hidden.
	confirm(b, h.ID, "-")
	confirm(b, h.ID, "AAA")
	refresh(b)
	if d := detail(b, h.ID); d.Announced != nil || !d.Quoted {
		t.Fatalf("said again: %+v", d.Announced)
	}
	_, err = b.Securities.UpdateHolding(ctx, b.Alice, h.ID, securities.HoldingPatch{DismissSplit: ledgertest.Ptr(terms.Date("2026-04-09"))})
	ledgertest.InvalidField(t, err, "dismiss_split")
}

// agree gives the value that the page of the position, the account and the net worth all say.
func agree(b ledgertest.Book, h securities.Holding) string {
	b.T.Helper()
	d := detail(b, h.ID)
	values := ledgertest.Find(b.T, b.AccountList(b.Alice), h.Account).Values
	cash := ledgertest.Find(b.T, b.AccountList(b.Alice), h.Account).Balance.Amount
	net := new(apd.Decimal)
	worth := b.LastWorth()["CHF"]
	// The joint account is the only one in francs that this book changes: its net worth, less the money
	// of every account in francs, is the value of the position.
	for _, a := range b.AccountList(b.Alice).Accounts {
		if a.Currency == "CHF" && a.Balance != nil {
			_, err := apd.BaseContext.WithPrecision(38).Add(net, net, &a.Balance.Amount)
			b.Must(err)
		}
	}
	_, err := apd.BaseContext.WithPrecision(38).Sub(net, worth, net)
	b.Must(err)
	_ = cash
	if len(values) != 1 || values[0].Amount.Cmp(&d.Value.Amount) != 0 || net.Cmp(&d.Value.Amount) != 0 {
		b.T.Fatalf("page %s, account %v, net worth %s", d.Value.Amount.Text('f'), values, net.Text('f'))
	}
	return d.Value.Amount.Text('f')
}

// A movement between the day of the source and the day entered: the entered day counts everywhere, and
// the warning stays, saying that the days differ.
func TestSplitEnteredAcrossAMovement(t *testing.T) {
	for name, x := range map[string]struct {
		entered, kind, quantity, day, value string
	}{
		"late, bought between":   {"2026-04-15", "buy", "4", "2026-04-14", "1400.00"},
		"early, sold in between": {"2026-04-10", "sell", "30", "2026-04-13", "1000.00"},
	} {
		t.Run(name, func(t *testing.T) {
			b, h := splitBook(t, fourForOne)
			split := b.Trade(b.Alice, ledgertest.Deal(h, x.entered, "split", "4", "", ""))
			b.Trade(b.Alice, ledgertest.Deal(h, x.day, x.kind, x.quantity, "400.00", ""))
			if got := agree(b, h); got != x.value {
				t.Fatalf("value = %s", got)
			}
			said := detail(b, h.ID).Announced
			if said == nil || said.Day != "2026-04-13" || string(said.Entered) != x.entered || said.Trade == nil || *said.Trade != split.ID {
				t.Fatalf("announced = %+v", said)
			}
			// Corrected to the day of the source, it is said.
			_, err := b.Securities.UpdateTrade(ctx, b.Alice, split.ID, 1, ledgertest.Deal(h, "2026-04-13", "split", "4", "", ""))
			b.Must(err)
			if d := detail(b, h.ID); d.Announced != nil {
				t.Fatalf("still said: %+v", d.Announced)
			}
			agree(b, h)
		})
	}
}
