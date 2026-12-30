package ledger_test

import (
	"bytes"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/export"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/reports"
	"github.com/fjacquet/talent/internal/ledger/securities"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/store"
)

func TestTradeAndItsMoneyLiveTogether(t *testing.T) {
	b, h := ledgertest.InvestBook(t)
	start := b.Balance(b.Alice, b.Joint) // 500.00
	buy := b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-02", "buy", "10", "100.00", "5.00"))
	op := b.Get(b.Alice, *buy.Operation)
	if op.Amount.String() != "-105.00" || len(op.Splits) != 1 || op.Splits[0].Kind != "trade" || op.Trade.Name != "Sample Fund" {
		t.Fatalf("operation = %+v", op)
	}
	if got := b.Balance(b.Alice, b.Joint); got != "395.00" || start != "500.00" {
		t.Fatalf("balance = %s from %s", got, start)
	}
	// Neither spending nor income.
	sum, err := b.Entries.Summary(ctx, b.Alice, "2026-01-01", "2026-12-31")
	b.Must(err)
	report, err := b.Reports.Spending(ctx, b.Alice, reports.SpendingQuery{From: "2026-01-01", To: "2026-12-31", By: "category"})
	b.Must(err)
	if len(sum.Currencies) != 0 || len(report.Currencies) != 0 {
		t.Fatalf("summary = %+v, report = %+v", sum, report)
	}

	// The operation is changed only through the movement.
	m := ledgertest.Amount("CHF", "-1.00")
	_, err = b.Entries.UpdateOperation(ctx, b.Alice, op.ID, 1, entries.OperationPatch{Amount: &m})
	ledgertest.Code(t, err, "operation_of_trade")
	_, err = b.Entries.UpdateOperation(ctx, b.Alice, op.ID, 1, entries.OperationPatch{OperatedOn: entries.Set(ledgertest.Date("2026-02-03"))})
	ledgertest.Code(t, err, "operation_of_trade")
	_, err = b.Entries.DeleteOperation(ctx, b.Alice, op.ID, 1)
	ledgertest.Code(t, err, "operation_of_trade")
	_, err = b.Entries.Transition(ctx, b.Alice, op.ID, 1, "cancel")
	ledgertest.Code(t, err, "operation_of_trade")
	// What says nothing about the movement is free, and its undo too.
	note := "from the broker"
	b.Patch(b.Alice, op.ID, 1, entries.OperationPatch{Note: &note})
	b.TakeBack(b.Alice)
	b.Move(b.Alice, b.Get(b.Alice, op.ID), "clear")
	b.TakeBack(b.Alice)

	// Edit: the operation follows.
	out, err := b.Securities.UpdateTrade(ctx, b.Alice, buy.ID, 1, ledgertest.Deal(h, "2026-02-03", "buy", "10", "200.00", ""))
	b.Must(err)
	edited := out.Trades[0]
	if got := b.Balance(b.Alice, b.Joint); got != "300.00" || edited.Version != 2 {
		t.Fatalf("balance = %s after the edit, %+v", got, edited)
	}
	if o := b.Get(b.Alice, op.ID); *o.OperatedOn != "2026-02-03" || o.Amount.String() != "-200.00" {
		t.Fatalf("operation = %+v", o)
	}
	_, err = b.Securities.UpdateTrade(ctx, b.Alice, buy.ID, 1, ledgertest.Deal(h, "2026-02-03", "buy", "10", "1.00", ""))
	ledgertest.Code(t, err, "version_conflict")
	b.TakeBack(b.Alice)
	if got := b.Balance(b.Alice, b.Joint); got != "395.00" {
		t.Fatalf("balance = %s after the undo of the edit", got)
	}

	// Cancel and restore.
	version := b.TradeOf(buy.ID).Version
	out, err = b.Securities.TransitionTrade(ctx, b.Alice, buy.ID, version, "cancel")
	b.Must(err)
	if got := b.Balance(b.Alice, b.Joint); got != "500.00" || b.Get(b.Alice, op.ID).State != "cancelled" {
		t.Fatalf("balance = %s when cancelled", got)
	}
	_, err = b.Securities.TransitionTrade(ctx, b.Alice, buy.ID, out.Trades[0].Version, "restore")
	b.Must(err)
	if got := b.Balance(b.Alice, b.Joint); got != "395.00" {
		t.Fatalf("balance = %s when restored", got)
	}

	// Delete, undo the delete, undo back to the entry.
	b.Must(b.Securities.DeleteTrade(ctx, b.Alice, buy.ID, b.TradeOf(buy.ID).Version))
	if n := b.RowCount("SELECT count(*) FROM talent.operation"); n != 0 || b.Balance(b.Alice, b.Joint) != "500.00" {
		t.Fatalf("%d operations after the delete", n)
	}
	b.TakeBack(b.Alice)
	if got := b.Balance(b.Alice, b.Joint); got != "395.00" || b.TradeOf(buy.ID).Quantity != "10" {
		t.Fatalf("balance = %s after the undo of the delete", got)
	}
	b.TakeBack(b.Alice) // the restore
	b.TakeBack(b.Alice) // the cancel
	p := b.TakeBack(b.Alice)
	if p.Action != "create" || p.Trade == nil || p.Trade.Name != "Sample Fund" {
		t.Fatalf("preview = %+v", p)
	}
	if n := b.RowCount("SELECT count(*) FROM talent.trade") + b.RowCount("SELECT count(*) FROM talent.operation"); n != 0 {
		t.Fatalf("%d left after the undo of the entry", n)
	}
}

func TestSellingMoreThanHeldIsRefusedByTheBooks(t *testing.T) {
	b, h := ledgertest.InvestBook(t)
	buy := b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-02", "buy", "10", "100.00", ""))
	sell := b.Trade(b.Alice, ledgertest.Deal(h, "2026-03-02", "sell", "8", "90.00", ""))
	// An older sale that makes a later one impossible.
	_, err := b.Securities.CreateTrade(ctx, b.Alice, ledgertest.Deal(h, "2026-02-10", "sell", "3", "30.00", ""))
	ledgertest.Code(t, err, "oversold")
	_, err = b.Securities.UpdateTrade(ctx, b.Alice, buy.ID, 1, ledgertest.Deal(h, "2026-02-02", "buy", "7", "70.00", ""))
	ledgertest.Code(t, err, "oversold")
	ledgertest.Code(t, b.Securities.DeleteTrade(ctx, b.Alice, buy.ID, 1), "oversold")
	_, err = b.Securities.TransitionTrade(ctx, b.Alice, buy.ID, 1, "cancel")
	ledgertest.Code(t, err, "oversold")
	// The undo of the buy would do the same: it waits behind the sale, which is undone first.
	if p := b.TakeBack(b.Alice); p.Trade.Kind != "sell" {
		t.Fatalf("undone = %+v", p.Trade)
	}
	_ = sell
	if n := b.RowCount("SELECT count(*) FROM talent.trade"); n != 1 {
		t.Fatalf("%d trades", n)
	}
	// A split in the middle of the history.
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-20", "split", "2", "", ""))
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-03-02", "sell", "20", "90.00", ""))
}

func TestSwapAndOpeningMovements(t *testing.T) {
	b, h := ledgertest.InvestBook(t)
	other := b.Holding(b.Alice, b.Joint, "Sample Coin", "COIN", "CHF")
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-02", "in", "1.000000000000000001", "50.00", ""))
	swap := ledgertest.Deal(h, "2026-02-03", "swap", "1", "80.00", "")
	swap.To, swap.ToQuantity = &other.ID, "0.00012345"
	out, err := b.Securities.CreateTrade(ctx, b.Alice, swap)
	b.Must(err)
	again, err := b.Securities.CreateTrade(ctx, b.Alice, swap)
	b.Must(err)
	if len(out.Trades) != 2 || !again.Replayed() || out.Trades[0].Operation != nil || b.RowCount("SELECT count(*) FROM talent.operation") != 0 {
		t.Fatalf("swap = %+v, again %+v", out, again)
	}
	p, err := b.Securities.Portfolio(ctx, b.Alice, &b.Joint)
	b.Must(err)
	var got []string
	for _, x := range p.Positions {
		got = append(got, x.Name+" "+x.Quantity+" "+x.Cost.String())
	}
	if want := []string{"Sample Coin 0.00012345 80.00", "Sample Fund 0.000000000000000001 0.00"}; !slices.Equal(got, want) {
		t.Fatalf("positions = %v", got)
	}
	// Both sides go together, from either of them, and come back together.
	b.Must(b.Securities.DeleteTrade(ctx, b.Alice, out.Trades[1].ID, 1))
	if n := b.RowCount("SELECT count(*) FROM talent.trade"); n != 1 {
		t.Fatalf("%d trades", n)
	}
	b.TakeBack(b.Alice)
	if n := b.RowCount("SELECT count(*) FROM talent.trade"); n != 3 {
		t.Fatalf("%d trades", n)
	}
	ledgertest.Code(t, b.Securities.DeleteHolding(ctx, b.Alice, h.ID), "holding_in_use")
	ledgertest.Code(t, b.Accounts.DeleteAccount(ctx, b.Alice, b.Joint, false), "account_in_use")
	ledgertest.Code(t, b.Accounts.CloseAccount(ctx, b.Alice, b.Joint), "has_positions")
	kind := "current"
	_, err = b.Accounts.UpdateAccount(ctx, b.Alice, b.Joint, accounts.AccountPatch{Type: &kind})
	ledgertest.Code(t, err, "has_positions")
	b.Must(b.Accounts.DeleteAccount(ctx, b.Alice, b.Joint, true))
	if n := b.RowCount("SELECT count(*) FROM talent.trade") + b.RowCount("SELECT count(*) FROM talent.holding"); n != 0 {
		t.Fatalf("%d rows left", n)
	}
}

func TestPositionsAreExportedAsSeen(t *testing.T) {
	b, h := ledgertest.InvestBook(t)
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-02", "buy", "10", "100.00", "5.00"))
	b.Must(b.Securities.SetPrice(ctx, b.Alice, h.ID, "2026-02-03", "11"))
	for _, x := range []struct {
		who  store.Who
		want int
	}{{b.Alice, 1}, {b.Chloe, 1}, {b.David, 0}} {
		var zip bytes.Buffer
		b.Must(b.Export.Export(ctx, x.who, "en", &zip))
		a, err := export.ReadExport(bytes.NewReader(zip.Bytes()), int64(zip.Len()))
		b.Must(err)
		d := a.Document
		if len(d.Holdings) != x.want || len(d.Trades) != x.want || len(d.Prices) != x.want {
			t.Fatalf("exported %d %d %d, want %d", len(d.Holdings), len(d.Trades), len(d.Prices), x.want)
		}
	}
}

func TestValueInTotalsAndNetWorth(t *testing.T) {
	b, h := ledgertest.InvestBook(t) // the clock says 2026-04-15
	coin := b.Holding(b.Alice, b.Joint, "Sample Coin", "COIN", "USD")
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-02", "buy", "10", "100.00", "5.00"))
	b.Trade(b.Alice, ledgertest.Deal(coin, "2026-03-02", "in", "0.5", "10.00", ""))

	list := b.AccountList(b.Alice)
	joint := ledgertest.Find(t, list, b.Joint)
	// Money 500 - 105, ten units at the price of the buy, and a coin without price.
	if joint.Balance.String() != "395.00" || len(joint.Values) != 1 || joint.Values[0].String() != "100.00" ||
		!slices.Equal(joint.Unpriced, []accounts.Unpriced{{Currency: "USD", Name: "Sample Coin"}}) {
		t.Fatalf("joint = %+v", joint)
	}
	if !slices.Contains(ledgertest.Totals(list), "3495.00 CHF") || !slices.Equal(list.Unpriced, joint.Unpriced) {
		t.Fatalf("totals = %v, unpriced %v", ledgertest.Totals(list), list.Unpriced)
	}
	b.Must(b.Securities.SetPrice(ctx, b.Alice, coin.ID, "2026-04-01", "30"))

	// The balance level: money and total values, never a name.
	b.Must(b.Accounts.SetAccess(ctx, b.Alice, b.Joint, b.Bruno.User, terms.LevelBalance))
	seen := ledgertest.Find(t, b.AccountList(b.Bruno), b.Joint)
	if len(seen.Values) != 2 || seen.Values[0].String() != "100.00" || seen.Values[1].String() != "15.00" || seen.Unpriced != nil {
		t.Fatalf("balance level = %+v", seen)
	}
	b.Must(b.Securities.SetPrice(ctx, b.Alice, h.ID, "2026-04-14", "12"))
	_, err := b.Securities.Portfolio(ctx, b.Bruno, &b.Joint)
	if !errors.Is(err, terms.ErrForbidden) {
		t.Fatalf("portfolio = %v", err)
	}

	// Change of net worth = category + adjustment + transfer + trade lines + change of the values.
	report, err := b.Reports.NetWorth(ctx, b.Alice, reports.NetWorthQuery{From: "2026-01-31", To: "2026-04-15", Step: "month"})
	b.Must(err)
	var got []string
	for _, line := range report.Currencies {
		if line.Currency == "EUR" {
			continue
		}
		for _, p := range line.Points {
			got = append(got, line.Currency+" "+string(p.Date)+" "+p.Balance.String()+" "+strings.Join(p.Unpriced, ","))
		}
	}
	want := []string{
		"CHF 2026-01-31 3500.00 ", "CHF 2026-02-28 3495.00 ", "CHF 2026-03-31 3495.00 ", "CHF 2026-04-15 3515.00 ",
		// Alice's dollars, and the coin from its first movement.
		"USD 2026-01-31 0.00 ", "USD 2026-02-28 0.00 ", "USD 2026-03-31 0.00 Sample Coin", "USD 2026-04-15 15.00 ",
	}
	if !slices.Equal(got, want) {
		t.Fatalf("net worth = %q", got)
	}
	// 3515 - 3500 = lines of the period (-105 of trade) + values (120).
	if n := b.RowCount("SELECT (sum(amount))::int FROM talent.split"); n != -105 || n+120 != 3515-3500 {
		t.Fatalf("lines = %d", n)
	}
}

func changed(out reports.Situation) (s []string) {
	for _, l := range out.Currencies {
		change := "-"
		if l.Change != nil {
			change = l.Change.String()
		}
		s = append(s, l.Currency+" "+change+" "+strconv.Itoa(l.AddedAccounts)+" "+strconv.Itoa(l.AddedHoldings)+" "+strconv.Itoa(l.Unpriced))
	}
	return s
}

// sinceThen is the change of each currency that the curve of the net worth says between since and now.
func sinceThen(b ledgertest.Book, who store.Who, since terms.Date) (s []string) {
	b.T.Helper()
	out, err := b.Reports.NetWorth(ctx, who, reports.NetWorthQuery{From: since, Step: "day"})
	b.Must(err)
	for _, line := range out.Currencies {
		d, err := line.Points[len(line.Points)-1].Balance.Add(line.Points[0].Balance.Neg())
		b.Must(err)
		s = append(s, line.Currency+" "+d.String()+" 0 0 0")
	}
	return s
}

func TestSituation(t *testing.T) {
	b, h := ledgertest.InvestBook(t)
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-02", "buy", "10", "100.00", "5.00"))
	b.Must(b.Securities.SetPrice(ctx, b.Alice, h.ID, "2026-04-14", "12"))
	spend := b.Spend(b.Private, "-70.00")
	spend.OperatedOn = ledgertest.Date("2026-04-01")
	b.Create(b.Alice, spend)
	// A split inside the month: twice the units at half the price is no change.
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-04-15", "split", "2", "", ""))
	got := b.SituationOf(b.Alice)
	if want := sinceThen(b, b.Alice, got.Since); got.Since != "2026-03-15" || got.LeftOut != 0 || !slices.Equal(changed(got), want) {
		t.Fatalf("%s %v, net worth %v", got.Since, changed(got), want)
	}

	// An account added since, one closed, a holding entered and one never priced.
	in := ledgertest.Cash("CHF", "5000.00")
	in.OpeningDate = "2026-04-02"
	added, err := b.Accounts.CreateAccount(ctx, b.Alice, in)
	b.Must(err)
	spend = b.Spend(added.ID, "-80.00")
	spend.OperatedOn = ledgertest.Date("2026-04-03")
	b.Create(b.Alice, spend)
	gone, err := b.Accounts.CreateAccount(ctx, b.Alice, ledgertest.Cash("CHF", "40.00"))
	b.Must(err)
	_, err = b.DB.Super.Exec(ctx, "UPDATE talent.account SET closed_at = '2026-04-08T10:00:00Z' WHERE id = $1", gone.ID)
	b.Must(err)
	coin := b.Holding(b.Alice, b.Joint, "Sample Coin", "COIN", "USD")
	b.Trade(b.Alice, ledgertest.Deal(coin, "2026-04-02", "in", "0.5", "10.00", ""))
	old := b.Holding(b.Alice, b.Joint, "Old Coin", "OLD", "GBP")
	b.Trade(b.Alice, ledgertest.Deal(old, "2026-02-02", "in", "1", "10.00", ""))
	after := b.SituationOf(b.Alice)
	lines := changed(after)
	// 120 - 100 of value, 70 and 80 spent; the buy is before. The account closed by hand with money on it
	// counts for the 40 it held, and nothing today.
	if !slices.Contains(lines, "CHF -170.00 1 0 0") || !slices.Contains(lines, "USD 0.00 0 1 0") || !slices.Contains(lines, "GBP - 0 0 1") {
		t.Fatalf("%v (before %v)", lines, changed(got))
	}

	// 31 March: since the last day of February.
	b = b.At("2026-03-31T10:00:00Z")
	if got := b.SituationOf(b.Alice); got.Since != "2026-02-28" {
		t.Fatalf("since %s", got.Since)
	}

	// The balance level counts the account and says no figure of it. Bruno sees Savings so from the
	// start; Private, hidden from him, leaves no trace, not even in the count.
	b = b.At("2026-04-15T10:00:00Z")
	hidden := b.SituationOf(b.Bruno)
	b.Must(b.Accounts.SetAccess(ctx, b.Alice, b.Joint, b.Bruno.User, terms.LevelBalance))
	seen := b.SituationOf(b.Bruno)
	if hidden.LeftOut != 1 || seen.LeftOut != 2 || len(seen.Currencies) != 0 {
		t.Fatalf("hidden %d %v, seen %d %v", hidden.LeftOut, changed(hidden), seen.LeftOut, changed(seen))
	}

	// Everything opened on 3 April: since then.
	// Closed before since, it is on neither side.
	_, err = b.DB.Super.Exec(ctx, "UPDATE talent.account SET closed_at = '2026-02-01T10:00:00Z' WHERE id = $1", gone.ID)
	b.Must(err)
	_, err = b.DB.Super.Exec(ctx, "UPDATE talent.account_private SET opening_date = '2026-04-03' WHERE account_id <> $1", gone.ID)
	b.Must(err)
	if got := b.SituationOf(b.Alice); got.Since != "2026-04-03" {
		t.Fatalf("since %s", got.Since)
	}
	// Everything opened today: since today.
	_, err = b.DB.Super.Exec(ctx, "UPDATE talent.account_private SET opening_date = '2026-04-15' WHERE account_id <> $1", gone.ID)
	b.Must(err)
	if got := b.SituationOf(b.Alice); got.Since != "2026-04-15" {
		t.Fatalf("since %s", got.Since)
	}
}

func TestSituationOfSecuritiesEnteredAndTakenOut(t *testing.T) {
	b, h := ledgertest.InvestBook(t) // the clock says 2026-04-15: since 2026-03-15
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-02", "buy", "10", "100.00", ""))
	reward := b.Holding(b.Alice, b.Joint, "Sample Coin", "COIN", "CHF")
	b.Trade(b.Alice, ledgertest.Deal(reward, "2026-02-02", "buy", "1", "10.00", ""))
	b.Trade(b.Alice, ledgertest.Deal(reward, "2026-04-01", "reward", "1", "", ""))
	line := func() string {
		for _, l := range changed(b.SituationOf(b.Alice)) {
			if strings.HasPrefix(l, "CHF") {
				return l
			}
		}
		return ""
	}
	// A reward is a gain: one more unit at 10.
	if got := line(); got != "CHF 10.00 0 0 0" {
		t.Fatalf("reward: %s", got)
	}
	for _, kind := range []string{"in", "out"} {
		total := ""
		if kind == "in" {
			total = "50.00"
		}
		tr := b.Trade(b.Alice, ledgertest.Deal(h, "2026-04-02", kind, "5", total, ""))
		if got := line(); got != "CHF 10.00 0 1 0" {
			t.Fatalf("%s: %s (%v)", kind, got, tr.Kind)
		}
		b.TakeBack(b.Alice)
	}
}

func TestSituationLeavesTheMoneyOfWhatItLeavesAside(t *testing.T) {
	b, h := ledgertest.InvestBook(t) // the clock says 2026-04-15: since 2026-03-15
	coin := b.Holding(b.Alice, b.Joint, "Sample Coin", "COIN", "CHF")
	chf := func(want ...string) {
		t.Helper()
		var got []string
		for _, l := range changed(b.SituationOf(b.Alice)) {
			if strings.HasPrefix(l, "CHF") {
				got = append(got, l)
			}
		}
		if !slices.Equal(got, want) {
			t.Fatalf("%v, want %v", got, want)
		}
	}
	// Bought since for 10 000, fee included, then one entry: neither the units nor their money.
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-04-01", "buy", "10", "9995.00", "5.00"))
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-04-02", "in", "1", "900.00", ""))
	chf("CHF 0.00 0 1 0")
	// Sold in part: that money goes too. The dividend stays, less its tax.
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-04-03", "sell", "4", "4000.00", "1.00"))
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-04-04", "dividend", "", "20.00", "7.00"))
	chf("CHF 13.00 0 1 0")
	// Held before without a price of that day, bought since for 10 000: the purchase is no loss.
	b.Trade(b.Alice, ledgertest.Deal(coin, "2026-03-01", "reward", "1", "", ""))
	b.Trade(b.Alice, ledgertest.Deal(coin, "2026-04-05", "buy", "1", "10000.00", ""))
	chf("CHF 13.00 0 1 1")
}

// An account is emptied before it is closed: the money is on the other side, and nothing is gained.
func TestSituationOfClosedAccounts(t *testing.T) {
	b, _ := ledgertest.InvestBook(t) // the clock says 2026-04-15: since 2026-03-15
	open := func(kind, opening, on string) uuid.UUID {
		t.Helper()
		in := ledgertest.Cash("CHF", opening)
		in.Type, in.OpeningDate = kind, on
		a, err := b.Accounts.CreateAccount(ctx, b.Alice, in)
		b.Must(err)
		return a.ID
	}
	line := func() string {
		t.Helper()
		for _, l := range changed(b.SituationOf(b.Alice)) {
			if strings.HasPrefix(l, "CHF") {
				return l
			}
		}
		return ""
	}
	empty := func(from uuid.UUID, a, on string) {
		t.Helper()
		in := ledgertest.Chf(from, b.Joint, a)
		in.Date = terms.Date(on)
		b.Transfer(b.Alice, in)
		b.Must(b.Accounts.CloseAccount(ctx, b.Alice, from))
	}
	old := open("current", "10000.00", "2026-01-01")
	broker := open("invest", "0.00", "2026-01-01")
	h := b.Holding(b.Alice, broker, "Sold Fund", "SOLD", "CHF")
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-02", "in", "10", "100.00", ""))
	b.Must(b.Securities.SetPrice(ctx, b.Alice, h.ID, "2026-02-02", "10"))
	empty(old, "10000.00", "2026-04-10")
	if got := line(); got != "CHF 0.00 0 0 0" {
		t.Fatalf("closed: %s", got)
	}
	// Sold out, emptied and closed: the sale at 12 gains 20.
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-04-11", "sell", "10", "120.00", ""))
	empty(broker, "120.00", "2026-04-12")
	if got := line(); got != "CHF 20.00 0 0 0" {
		t.Fatalf("broker closed: %s", got)
	}
	// Opened and closed since: the money it came with is no gain.
	empty(open("current", "5000.00", "2026-04-01"), "5000.00", "2026-04-13")
	if got := line(); got != "CHF 20.00 1 0 0" {
		t.Fatalf("opened and closed since: %s", got)
	}
}

// A swap passes value from one holding to the other: with one side left aside, both are.
func TestSituationLeavesBothSidesOfASwap(t *testing.T) {
	b, _ := ledgertest.InvestBook(t)
	held := func(name, symbol string) securities.Holding {
		h, err := b.Securities.CreateHolding(ctx, b.Alice, securities.Holding{ID: uuid.NewV7(), Account: b.Joint, Name: name, Symbol: symbol, Nature: "crypto", Currency: "CHF"})
		b.Must(err)
		return h
	}
	one, two, three := held("One", "ONE"), held("Two", "TWO"), held("Three", "THR")
	b.Trade(b.Alice, ledgertest.Deal(one, "2026-02-02", "buy", "10", "1000.00", ""))
	swap := func(from, to securities.Holding, day, quantity, got string) {
		in := ledgertest.Deal(from, day, "swap", quantity, "1000.00", "")
		in.To, in.ToQuantity = &to.ID, got
		b.Trade(b.Alice, in)
	}
	swap(one, two, "2026-04-01", "10", "5")
	swap(two, three, "2026-04-02", "5", "2")
	b.Trade(b.Alice, ledgertest.Deal(three, "2026-04-03", "in", "1", "500.00", ""))
	for _, l := range changed(b.SituationOf(b.Alice)) {
		if strings.HasPrefix(l, "CHF") && l != "CHF 0.00 0 3 0" {
			t.Fatal(l)
		}
	}
}
