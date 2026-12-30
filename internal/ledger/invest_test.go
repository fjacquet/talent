package ledger_test

import (
	"bytes"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/store"
)

// investBook is the family with the joint account turned into one of securities, which Bruno edits and
// Chloe reads, and one holding in it.
func investBook(t *testing.T) (book, ledger.Holding) {
	b := newBook(t).at("2026-04-15T10:00:00Z")
	kind := "invest"
	_, err := b.UpdateAccount(ctx, b.Alice, b.Joint, ledger.AccountPatch{Type: &kind})
	b.must(err)
	return b, b.holding(b.Alice, b.Joint, "Sample Fund", "SMPL", "CHF")
}

func (b book) holding(who store.Who, account uuid.UUID, name, symbol, currency string) ledger.Holding {
	b.t.Helper()
	h, err := b.CreateHolding(ctx, who, ledger.Holding{ID: uuid.NewV7(), Account: account, Name: name, Symbol: symbol,
		Nature: "security", Currency: currency})
	b.must(err)
	return h
}

// deal is a movement in CHF; amount and fee "" are absent.
func deal(h ledger.Holding, day, kind, quantity, total, fee string) ledger.TradeInput {
	in := ledger.TradeInput{ID: uuid.NewV7(), Holding: h.ID, Day: ledger.Date(day), Kind: kind, Quantity: quantity}
	if total != "" {
		m := amount(h.Currency, total)
		in.Amount = &m
	}
	if fee != "" {
		m := amount(h.Currency, fee)
		in.Fee = &m
	}
	return in
}

func (b book) trade(who store.Who, in ledger.TradeInput) ledger.Trade {
	b.t.Helper()
	out, err := b.CreateTrade(ctx, who, in)
	b.must(err)
	return out.Trades[0]
}

func (b book) takeBack(who store.Who) ledger.UndoPreview {
	b.t.Helper()
	p, err := b.NextUndo(ctx, who)
	b.must(err)
	if !p.Possible {
		b.t.Fatalf("undo not possible: %+v", p)
	}
	_, err = b.Undo(ctx, who, p.ActionRef)
	b.must(err)
	return p
}

func (b book) rowCount(sql string, args ...any) (n int) {
	b.t.Helper()
	b.must(b.db.Super.QueryRow(ctx, sql, args...).Scan(&n))
	return n
}

func TestTradeAndItsMoneyLiveTogether(t *testing.T) {
	b, h := investBook(t)
	start := b.balance(b.Alice, b.Joint) // 500.00
	buy := b.trade(b.Alice, deal(h, "2026-02-02", "buy", "10", "100.00", "5.00"))
	op := b.get(b.Alice, *buy.Operation)
	if op.Amount.String() != "-105.00" || len(op.Splits) != 1 || op.Splits[0].Kind != "trade" || op.Trade.Name != "Sample Fund" {
		t.Fatalf("operation = %+v", op)
	}
	if got := b.balance(b.Alice, b.Joint); got != "395.00" || start != "500.00" {
		t.Fatalf("balance = %s from %s", got, start)
	}
	// Neither spending nor income.
	sum, err := b.Summary(ctx, b.Alice, "2026-01-01", "2026-12-31")
	b.must(err)
	report, err := b.Spending(ctx, b.Alice, ledger.SpendingQuery{From: "2026-01-01", To: "2026-12-31", By: "category"})
	b.must(err)
	if len(sum.Currencies) != 0 || len(report.Currencies) != 0 {
		t.Fatalf("summary = %+v, report = %+v", sum, report)
	}

	// The operation is changed only through the movement.
	m := amount("CHF", "-1.00")
	_, err = b.UpdateOperation(ctx, b.Alice, op.ID, 1, ledger.OperationPatch{Amount: &m})
	code(t, err, "operation_of_trade")
	_, err = b.UpdateOperation(ctx, b.Alice, op.ID, 1, ledger.OperationPatch{OperatedOn: ledger.Set(date("2026-02-03"))})
	code(t, err, "operation_of_trade")
	_, err = b.DeleteOperation(ctx, b.Alice, op.ID, 1)
	code(t, err, "operation_of_trade")
	_, err = b.Transition(ctx, b.Alice, op.ID, 1, "cancel")
	code(t, err, "operation_of_trade")
	// What says nothing about the movement is free, and its undo too.
	note := "from the broker"
	b.patch(b.Alice, op.ID, 1, ledger.OperationPatch{Note: &note})
	b.takeBack(b.Alice)
	b.move(b.Alice, b.get(b.Alice, op.ID), "clear")
	b.takeBack(b.Alice)

	// Edit: the operation follows.
	out, err := b.UpdateTrade(ctx, b.Alice, buy.ID, 1, deal(h, "2026-02-03", "buy", "10", "200.00", ""))
	b.must(err)
	edited := out.Trades[0]
	if got := b.balance(b.Alice, b.Joint); got != "300.00" || edited.Version != 2 {
		t.Fatalf("balance = %s after the edit, %+v", got, edited)
	}
	if o := b.get(b.Alice, op.ID); *o.OperatedOn != "2026-02-03" || o.Amount.String() != "-200.00" {
		t.Fatalf("operation = %+v", o)
	}
	_, err = b.UpdateTrade(ctx, b.Alice, buy.ID, 1, deal(h, "2026-02-03", "buy", "10", "1.00", ""))
	code(t, err, "version_conflict")
	b.takeBack(b.Alice)
	if got := b.balance(b.Alice, b.Joint); got != "395.00" {
		t.Fatalf("balance = %s after the undo of the edit", got)
	}

	// Cancel and restore.
	version := b.tradeOf(buy.ID).Version
	out, err = b.TransitionTrade(ctx, b.Alice, buy.ID, version, "cancel")
	b.must(err)
	if got := b.balance(b.Alice, b.Joint); got != "500.00" || b.get(b.Alice, op.ID).State != "cancelled" {
		t.Fatalf("balance = %s when cancelled", got)
	}
	_, err = b.TransitionTrade(ctx, b.Alice, buy.ID, out.Trades[0].Version, "restore")
	b.must(err)
	if got := b.balance(b.Alice, b.Joint); got != "395.00" {
		t.Fatalf("balance = %s when restored", got)
	}

	// Delete, undo the delete, undo back to the entry.
	b.must(b.DeleteTrade(ctx, b.Alice, buy.ID, b.tradeOf(buy.ID).Version))
	if n := b.rowCount("SELECT count(*) FROM talent.operation"); n != 0 || b.balance(b.Alice, b.Joint) != "500.00" {
		t.Fatalf("%d operations after the delete", n)
	}
	b.takeBack(b.Alice)
	if got := b.balance(b.Alice, b.Joint); got != "395.00" || b.tradeOf(buy.ID).Quantity != "10" {
		t.Fatalf("balance = %s after the undo of the delete", got)
	}
	b.takeBack(b.Alice) // the restore
	b.takeBack(b.Alice) // the cancel
	p := b.takeBack(b.Alice)
	if p.Action != "create" || p.Trade == nil || p.Trade.Name != "Sample Fund" {
		t.Fatalf("preview = %+v", p)
	}
	if n := b.rowCount("SELECT count(*) FROM talent.trade") + b.rowCount("SELECT count(*) FROM talent.operation"); n != 0 {
		t.Fatalf("%d left after the undo of the entry", n)
	}
}

func (b book) tradeOf(id uuid.UUID) ledger.Trade {
	b.t.Helper()
	p, err := b.Portfolio(ctx, b.Alice, &b.Joint)
	b.must(err)
	for _, x := range p.Positions {
		h, err := b.HoldingDetail(ctx, b.Alice, x.ID)
		b.must(err)
		if i := slices.IndexFunc(h.Trades, func(t ledger.Trade) bool { return t.ID == id }); i >= 0 {
			return h.Trades[i]
		}
	}
	b.t.Fatal("no trade")
	return ledger.Trade{}
}

func TestSellingMoreThanHeldIsRefusedByTheBooks(t *testing.T) {
	b, h := investBook(t)
	buy := b.trade(b.Alice, deal(h, "2026-02-02", "buy", "10", "100.00", ""))
	sell := b.trade(b.Alice, deal(h, "2026-03-02", "sell", "8", "90.00", ""))
	// An older sale that makes a later one impossible.
	_, err := b.CreateTrade(ctx, b.Alice, deal(h, "2026-02-10", "sell", "3", "30.00", ""))
	code(t, err, "oversold")
	_, err = b.UpdateTrade(ctx, b.Alice, buy.ID, 1, deal(h, "2026-02-02", "buy", "7", "70.00", ""))
	code(t, err, "oversold")
	code(t, b.DeleteTrade(ctx, b.Alice, buy.ID, 1), "oversold")
	_, err = b.TransitionTrade(ctx, b.Alice, buy.ID, 1, "cancel")
	code(t, err, "oversold")
	// The undo of the buy would do the same: it waits behind the sale, which is undone first.
	if p := b.takeBack(b.Alice); p.Trade.Kind != "sell" {
		t.Fatalf("undone = %+v", p.Trade)
	}
	_ = sell
	if n := b.rowCount("SELECT count(*) FROM talent.trade"); n != 1 {
		t.Fatalf("%d trades", n)
	}
	// A split in the middle of the history.
	b.trade(b.Alice, deal(h, "2026-02-20", "split", "2", "", ""))
	b.trade(b.Alice, deal(h, "2026-03-02", "sell", "20", "90.00", ""))
}

func TestSwapAndOpeningMovements(t *testing.T) {
	b, h := investBook(t)
	other := b.holding(b.Alice, b.Joint, "Sample Coin", "COIN", "CHF")
	b.trade(b.Alice, deal(h, "2026-02-02", "in", "1.000000000000000001", "50.00", ""))
	swap := deal(h, "2026-02-03", "swap", "1", "80.00", "")
	swap.To, swap.ToQuantity = &other.ID, "0.00012345"
	out, err := b.CreateTrade(ctx, b.Alice, swap)
	b.must(err)
	again, err := b.CreateTrade(ctx, b.Alice, swap)
	b.must(err)
	if len(out.Trades) != 2 || !again.Replayed() || out.Trades[0].Operation != nil || b.rowCount("SELECT count(*) FROM talent.operation") != 0 {
		t.Fatalf("swap = %+v, again %+v", out, again)
	}
	p, err := b.Portfolio(ctx, b.Alice, &b.Joint)
	b.must(err)
	var got []string
	for _, x := range p.Positions {
		got = append(got, x.Name+" "+x.Quantity+" "+x.Cost.String())
	}
	if want := []string{"Sample Coin 0.00012345 80.00", "Sample Fund 0.000000000000000001 0.00"}; !slices.Equal(got, want) {
		t.Fatalf("positions = %v", got)
	}
	// Both sides go together, from either of them, and come back together.
	b.must(b.DeleteTrade(ctx, b.Alice, out.Trades[1].ID, 1))
	if n := b.rowCount("SELECT count(*) FROM talent.trade"); n != 1 {
		t.Fatalf("%d trades", n)
	}
	b.takeBack(b.Alice)
	if n := b.rowCount("SELECT count(*) FROM talent.trade"); n != 3 {
		t.Fatalf("%d trades", n)
	}
	code(t, b.DeleteHolding(ctx, b.Alice, h.ID), "holding_in_use")
	code(t, b.DeleteAccount(ctx, b.Alice, b.Joint, false), "account_in_use")
	code(t, b.CloseAccount(ctx, b.Alice, b.Joint), "has_positions")
	kind := "current"
	_, err = b.UpdateAccount(ctx, b.Alice, b.Joint, ledger.AccountPatch{Type: &kind})
	code(t, err, "has_positions")
	b.must(b.DeleteAccount(ctx, b.Alice, b.Joint, true))
	if n := b.rowCount("SELECT count(*) FROM talent.trade") + b.rowCount("SELECT count(*) FROM talent.holding"); n != 0 {
		t.Fatalf("%d rows left", n)
	}
}

func TestTradeInAnotherCurrencyAndDividend(t *testing.T) {
	b, _ := investBook(t)
	usd := b.holding(b.Alice, b.Joint, "Sample Inc", "SINC", "USD")
	in := deal(usd, "2026-02-02", "buy", "2", "100.00", "1.00")
	_, err := b.CreateTrade(ctx, b.Alice, in)
	code(t, err, "invalid_request")
	paid := amount("CHF", "93.40")
	in.Money = &paid
	buy := b.trade(b.Alice, in)
	op := b.get(b.Alice, *buy.Operation)
	if op.Amount.String() != "-93.40" || op.Original.String() != "-101.00" || op.Original.Currency != "USD" {
		t.Fatalf("operation = %+v", op)
	}
	category, err := b.CreateCategory(ctx, b.Alice, ledger.CategoryInput{Name: "Revenus Financiers", Sense: "income"})
	b.must(err)
	div := deal(usd, "2026-02-09", "dividend", "", "3.00", "0.45")
	got := amount("CHF", "2.30")
	div.Money = &got
	d := b.trade(b.Alice, div)
	o := b.get(b.Alice, *d.Operation)
	if o.Amount.String() != "2.30" || o.Splits[0].Kind != "category" || *o.Splits[0].Category != category.ID {
		t.Fatalf("dividend = %+v", o)
	}
	sum, err := b.Summary(ctx, b.Alice, "2026-01-01", "2026-12-31")
	b.must(err)
	if len(sum.Currencies) != 1 || sum.Currencies[0].Received.String() != "2.30" || sum.Currencies[0].Spent.String() != "0.00" {
		t.Fatalf("summary = %+v", sum)
	}
}

func TestTaxWithheldFromADividend(t *testing.T) {
	b, h := investBook(t)
	income, err := b.CreateCategory(ctx, b.Alice, ledger.CategoryInput{Name: "Revenus Financiers", Sense: "income"})
	b.must(err)
	b.trade(b.Alice, deal(h, "2026-02-02", "in", "3", "30.00", ""))
	lines := func(id uuid.UUID) (out []string) {
		for _, l := range b.get(b.Alice, id).Splits {
			name := "-"
			if l.Category != nil {
				name = "set"
				if *l.Category == income.ID {
					name = "income"
				}
			}
			out = append(out, l.Amount.String()+" "+name)
		}
		return out
	}
	// No category of the name "Impôts": the line has none, and none is made.
	d := b.trade(b.Alice, deal(h, "2026-02-09", "dividend", "", "10.00", "1.50"))
	if got := lines(*d.Operation); !slices.Equal(got, []string{"10.00 income", "-1.50 -"}) || b.get(b.Alice, *d.Operation).Amount.String() != "8.50" {
		t.Fatalf("lines = %v", got)
	}
	sum, err := b.Summary(ctx, b.Alice, "2026-01-01", "2026-12-31")
	b.must(err)
	if sum.Currencies[0].Received.String() != "10.00" || sum.Currencies[0].Spent.String() != "1.50" {
		t.Fatalf("summary = %+v", sum)
	}
	// The lines say what the movement says, and change with it, the net the same or not.
	m := amount("CHF", "8.50")
	_, err = b.UpdateOperation(ctx, b.Alice, *d.Operation, 1, ledger.OperationPatch{Splits: []ledger.SplitInput{{Category: &income.ID, Amount: m}}})
	code(t, err, "operation_of_trade")
	_, err = b.UpdateTrade(ctx, b.Alice, d.ID, 1, deal(h, "2026-02-09", "dividend", "", "11.00", "2.50"))
	b.must(err)
	if got := lines(*d.Operation); !slices.Equal(got, []string{"11.00 income", "-2.50 -"}) {
		t.Fatalf("lines = %v", got)
	}
	p, err := b.Portfolio(ctx, b.Alice, &b.Joint)
	b.must(err)
	if x := p.Positions[0]; x.Dividends.String() != "11.00" || x.Withheld.String() != "2.50" {
		t.Fatalf("position = %s %s", x.Dividends, x.Withheld)
	}
	_, err = b.UpdateTrade(ctx, b.Alice, d.ID, 2, deal(h, "2026-02-09", "dividend", "", "11.00", ""))
	b.must(err)
	if got := lines(*d.Operation); !slices.Equal(got, []string{"11.00 income"}) {
		t.Fatalf("lines = %v", got)
	}
}

func TestPricesGoToTheHoldingsOneMayChange(t *testing.T) {
	b, h := investBook(t)
	kind := "invest"
	_, err := b.UpdateAccount(ctx, b.Alice, b.Private, ledger.AccountPatch{Type: &kind})
	b.must(err)
	hidden := b.holding(b.Alice, b.Private, "Sample Fund", "SMPL", "CHF")
	b.trade(b.Alice, deal(h, "2026-02-02", "buy", "10", "100.00", ""))
	// Bruno edits the joint account and knows nothing of the private one.
	b.must(b.SetPrice(ctx, b.Bruno, h.ID, "2026-04-14", "12.5"))
	if n := b.rowCount("SELECT count(*) FROM talent.price WHERE holding_id = $1", hidden.ID); n != 0 {
		t.Fatal("priced out of sight")
	}
	b.must(b.SetPrice(ctx, b.Alice, h.ID, "2026-04-14", "13"))
	if n := b.rowCount("SELECT count(*) FROM talent.price WHERE price = 13"); n != 2 {
		t.Fatalf("%d priced", n)
	}
	out, err := b.ImportPrices(ctx, b.Bruno, "symbol;day;price;currency\nSMPL;2026-04-13;12;CHF\nSMPL;2026-04-13;12;USD\nNONE;2026-04-13;1;CHF\nSMPL;2027-01-01;1;CHF\n")
	b.must(err)
	if out.Prices != 1 || !slices.Equal(out.Unmatched, []int{3, 4}) || len(out.Rejected) != 1 || out.Rejected[0].Line != 5 {
		t.Fatalf("import = %+v", out)
	}
	for _, err := range []error{
		b.SetPrice(ctx, b.Bruno, hidden.ID, "2026-04-14", "1"),
		b.SetPrice(ctx, b.Bruno, uuid.NewV7(), "2026-04-14", "1"),
	} {
		if !errors.Is(err, ledger.ErrNotFound) {
			t.Fatalf("refusal = %v", err)
		}
	}
	if err := b.SetPrice(ctx, b.Chloe, h.ID, "2026-04-14", "1"); !errors.Is(err, ledger.ErrForbidden) {
		t.Fatalf("refusal = %v", err)
	}
}

func TestPositionsAreExportedAsSeen(t *testing.T) {
	b, h := investBook(t)
	b.trade(b.Alice, deal(h, "2026-02-02", "buy", "10", "100.00", "5.00"))
	b.must(b.SetPrice(ctx, b.Alice, h.ID, "2026-02-03", "11"))
	for _, x := range []struct {
		who  store.Who
		want int
	}{{b.Alice, 1}, {b.Chloe, 1}, {b.David, 0}} {
		var zip bytes.Buffer
		b.must(b.Export(ctx, x.who, "en", &zip))
		a, err := ledger.ReadExport(bytes.NewReader(zip.Bytes()), int64(zip.Len()))
		b.must(err)
		d := a.Document
		if len(d.Holdings) != x.want || len(d.Trades) != x.want || len(d.Prices) != x.want {
			t.Fatalf("exported %d %d %d, want %d", len(d.Holdings), len(d.Trades), len(d.Prices), x.want)
		}
	}
}

func TestStatementsAndBankLinesWorkOnTheMoneyOfAMovement(t *testing.T) {
	b, h := investBook(t)
	buy := b.trade(b.Alice, deal(h, "2026-02-02", "buy", "10", "100.00", ""))
	bankImport, line := uuid.NewV7(), uuid.NewV7()
	for _, sql := range []string{
		`INSERT INTO talent.import (space_id, id, author, state, format, file_name, file_hash, seq, done_at)
			VALUES ($1, $2, $3, 'done', 'csv', 'f', repeat('0', 64), 0, now()) RETURNING $4::uuid, $5::uuid`,
		`INSERT INTO talent.bank_line (space_id, id, account_id, import_id, currency, amount, operated_on, booked_on, text, fingerprint)
			VALUES ($1, $5, $4, $2, 'CHF', -100, '2026-02-04', '2026-02-05', 'line', 'row:1:' || $3::text)`,
	} {
		_, err := b.db.Super.Exec(ctx, sql, b.Alice.Space, bankImport, b.Alice.User, b.Joint, line)
		b.must(err)
	}
	_, err := b.Match(ctx, b.Alice, line, []ledger.LineLink{{Operation: *buy.Operation, Version: 1, Amount: amount("CHF", "-100.00")}})
	b.must(err)
	// The day of the movement stays; that of the bank is the booking.
	op := b.get(b.Alice, *buy.Operation)
	if *op.OperatedOn != "2026-02-02" || *op.BookedOn != "2026-02-05" || op.Status != "cleared" {
		t.Fatalf("linked = %+v", op)
	}
	code(t, b.DeleteTrade(ctx, b.Alice, buy.ID, 1), "operation_linked")
	_, err = b.UpdateTrade(ctx, b.Alice, buy.ID, 1, deal(h, "2026-02-02", "buy", "10", "90.00", ""))
	code(t, err, "operation_linked")
	// Opened before the account was one of securities: it is still ticked and validated.
	v := b.openedBefore(b.Joint, ledger.StatementInput{To: "2026-02-28", Closing: amount("CHF", "400.00")})
	_, err = b.Tick(ctx, b.Alice, v.ID, []uuid.UUID{op.ID}, true)
	b.must(err)
	_, err = b.CloseStatement(ctx, b.Alice, v.ID)
	b.must(err)
	code(t, b.DeleteTrade(ctx, b.Alice, buy.ID, 1), "operation_linked")
	_, err = b.TransitionTrade(ctx, b.Alice, buy.ID, 1, "cancel")
	code(t, err, "operation_locked")
}

func TestValueInTotalsAndNetWorth(t *testing.T) {
	b, h := investBook(t) // the clock says 2026-04-15
	coin := b.holding(b.Alice, b.Joint, "Sample Coin", "COIN", "USD")
	b.trade(b.Alice, deal(h, "2026-02-02", "buy", "10", "100.00", "5.00"))
	b.trade(b.Alice, deal(coin, "2026-03-02", "in", "0.5", "10.00", ""))

	list := b.accounts(b.Alice)
	joint := find(t, list, b.Joint)
	// Money 500 - 105, ten units at the price of the buy, and a coin without price.
	if joint.Balance.String() != "395.00" || len(joint.Values) != 1 || joint.Values[0].String() != "100.00" ||
		!slices.Equal(joint.Unpriced, []ledger.Unpriced{{Currency: "USD", Name: "Sample Coin"}}) {
		t.Fatalf("joint = %+v", joint)
	}
	if !slices.Contains(totals(list), "3495.00 CHF") || !slices.Equal(list.Unpriced, joint.Unpriced) {
		t.Fatalf("totals = %v, unpriced %v", totals(list), list.Unpriced)
	}
	b.must(b.SetPrice(ctx, b.Alice, coin.ID, "2026-04-01", "30"))

	// The balance level: money and total values, never a name.
	b.must(b.SetAccess(ctx, b.Alice, b.Joint, b.Bruno.User, ledger.LevelBalance))
	seen := find(t, b.accounts(b.Bruno), b.Joint)
	if len(seen.Values) != 2 || seen.Values[0].String() != "100.00" || seen.Values[1].String() != "15.00" || seen.Unpriced != nil {
		t.Fatalf("balance level = %+v", seen)
	}
	b.must(b.SetPrice(ctx, b.Alice, h.ID, "2026-04-14", "12"))
	_, err := b.Portfolio(ctx, b.Bruno, &b.Joint)
	if !errors.Is(err, ledger.ErrForbidden) {
		t.Fatalf("portfolio = %v", err)
	}

	// Change of net worth = category + adjustment + transfer + trade lines + change of the values.
	report, err := b.NetWorth(ctx, b.Alice, ledger.NetWorthQuery{From: "2026-01-31", To: "2026-04-15", Step: "month"})
	b.must(err)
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
	if n := b.rowCount("SELECT (sum(amount))::int FROM talent.split"); n != -105 || n+120 != 3515-3500 {
		t.Fatalf("lines = %d", n)
	}
}

func changed(out ledger.Situation) (s []string) {
	for _, l := range out.Currencies {
		change := "-"
		if l.Change != nil {
			change = l.Change.String()
		}
		s = append(s, l.Currency+" "+change+" "+strconv.Itoa(l.AddedAccounts)+" "+strconv.Itoa(l.AddedHoldings)+" "+strconv.Itoa(l.Unpriced))
	}
	return s
}

func (b book) situation(who store.Who) ledger.Situation {
	b.t.Helper()
	out, err := b.Situation(ctx, who)
	b.must(err)
	return out
}

// sinceThen is the change of each currency that the curve of the net worth says between since and now.
func (b book) sinceThen(who store.Who, since ledger.Date) (s []string) {
	b.t.Helper()
	out, err := b.NetWorth(ctx, who, ledger.NetWorthQuery{From: since, Step: "day"})
	b.must(err)
	for _, line := range out.Currencies {
		d, err := line.Points[len(line.Points)-1].Balance.Add(line.Points[0].Balance.Neg())
		b.must(err)
		s = append(s, line.Currency+" "+d.String()+" 0 0 0")
	}
	return s
}

func TestSituation(t *testing.T) {
	b, h := investBook(t)
	b.trade(b.Alice, deal(h, "2026-02-02", "buy", "10", "100.00", "5.00"))
	b.must(b.SetPrice(ctx, b.Alice, h.ID, "2026-04-14", "12"))
	spend := b.spend(b.Private, "-70.00")
	spend.OperatedOn = date("2026-04-01")
	b.create(b.Alice, spend)
	// A split inside the month: twice the units at half the price is no change.
	b.trade(b.Alice, deal(h, "2026-04-15", "split", "2", "", ""))
	got := b.situation(b.Alice)
	if want := b.sinceThen(b.Alice, got.Since); got.Since != "2026-03-15" || got.LeftOut != 0 || !slices.Equal(changed(got), want) {
		t.Fatalf("%s %v, net worth %v", got.Since, changed(got), want)
	}

	// An account added since, one closed, a holding entered and one never priced.
	in := cash("CHF", "5000.00")
	in.OpeningDate = "2026-04-02"
	added, err := b.CreateAccount(ctx, b.Alice, in)
	b.must(err)
	spend = b.spend(added.ID, "-80.00")
	spend.OperatedOn = date("2026-04-03")
	b.create(b.Alice, spend)
	gone, err := b.CreateAccount(ctx, b.Alice, cash("CHF", "40.00"))
	b.must(err)
	_, err = b.db.Super.Exec(ctx, "UPDATE talent.account SET closed_at = '2026-04-08T10:00:00Z' WHERE id = $1", gone.ID)
	b.must(err)
	coin := b.holding(b.Alice, b.Joint, "Sample Coin", "COIN", "USD")
	b.trade(b.Alice, deal(coin, "2026-04-02", "in", "0.5", "10.00", ""))
	old := b.holding(b.Alice, b.Joint, "Old Coin", "OLD", "GBP")
	b.trade(b.Alice, deal(old, "2026-02-02", "in", "1", "10.00", ""))
	after := b.situation(b.Alice)
	lines := changed(after)
	// 120 - 100 of value, 70 and 80 spent; the buy is before. The account closed by hand with money on it
	// counts for the 40 it held, and nothing today.
	if !slices.Contains(lines, "CHF -170.00 1 0 0") || !slices.Contains(lines, "USD 0.00 0 1 0") || !slices.Contains(lines, "GBP - 0 0 1") {
		t.Fatalf("%v (before %v)", lines, changed(got))
	}

	// 31 March: since the last day of February.
	b = b.at("2026-03-31T10:00:00Z")
	if got := b.situation(b.Alice); got.Since != "2026-02-28" {
		t.Fatalf("since %s", got.Since)
	}

	// The balance level counts the account and says no figure of it. Bruno sees Savings so from the
	// start; Private, hidden from him, leaves no trace, not even in the count.
	b = b.at("2026-04-15T10:00:00Z")
	hidden := b.situation(b.Bruno)
	b.must(b.SetAccess(ctx, b.Alice, b.Joint, b.Bruno.User, ledger.LevelBalance))
	seen := b.situation(b.Bruno)
	if hidden.LeftOut != 1 || seen.LeftOut != 2 || len(seen.Currencies) != 0 {
		t.Fatalf("hidden %d %v, seen %d %v", hidden.LeftOut, changed(hidden), seen.LeftOut, changed(seen))
	}

	// Everything opened on 3 April: since then.
	// Closed before since, it is on neither side.
	_, err = b.db.Super.Exec(ctx, "UPDATE talent.account SET closed_at = '2026-02-01T10:00:00Z' WHERE id = $1", gone.ID)
	b.must(err)
	_, err = b.db.Super.Exec(ctx, "UPDATE talent.account_private SET opening_date = '2026-04-03' WHERE account_id <> $1", gone.ID)
	b.must(err)
	if got := b.situation(b.Alice); got.Since != "2026-04-03" {
		t.Fatalf("since %s", got.Since)
	}
	// Everything opened today: since today.
	_, err = b.db.Super.Exec(ctx, "UPDATE talent.account_private SET opening_date = '2026-04-15' WHERE account_id <> $1", gone.ID)
	b.must(err)
	if got := b.situation(b.Alice); got.Since != "2026-04-15" {
		t.Fatalf("since %s", got.Since)
	}
}

func TestSituationOfSecuritiesEnteredAndTakenOut(t *testing.T) {
	b, h := investBook(t) // the clock says 2026-04-15: since 2026-03-15
	b.trade(b.Alice, deal(h, "2026-02-02", "buy", "10", "100.00", ""))
	reward := b.holding(b.Alice, b.Joint, "Sample Coin", "COIN", "CHF")
	b.trade(b.Alice, deal(reward, "2026-02-02", "buy", "1", "10.00", ""))
	b.trade(b.Alice, deal(reward, "2026-04-01", "reward", "1", "", ""))
	line := func() string {
		for _, l := range changed(b.situation(b.Alice)) {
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
		tr := b.trade(b.Alice, deal(h, "2026-04-02", kind, "5", total, ""))
		if got := line(); got != "CHF 10.00 0 1 0" {
			t.Fatalf("%s: %s (%v)", kind, got, tr.Kind)
		}
		b.takeBack(b.Alice)
	}
}

func TestSituationLeavesTheMoneyOfWhatItLeavesAside(t *testing.T) {
	b, h := investBook(t) // the clock says 2026-04-15: since 2026-03-15
	coin := b.holding(b.Alice, b.Joint, "Sample Coin", "COIN", "CHF")
	chf := func(want ...string) {
		t.Helper()
		var got []string
		for _, l := range changed(b.situation(b.Alice)) {
			if strings.HasPrefix(l, "CHF") {
				got = append(got, l)
			}
		}
		if !slices.Equal(got, want) {
			t.Fatalf("%v, want %v", got, want)
		}
	}
	// Bought since for 10 000, fee included, then one entry: neither the units nor their money.
	b.trade(b.Alice, deal(h, "2026-04-01", "buy", "10", "9995.00", "5.00"))
	b.trade(b.Alice, deal(h, "2026-04-02", "in", "1", "900.00", ""))
	chf("CHF 0.00 0 1 0")
	// Sold in part: that money goes too. The dividend stays, less its tax.
	b.trade(b.Alice, deal(h, "2026-04-03", "sell", "4", "4000.00", "1.00"))
	b.trade(b.Alice, deal(h, "2026-04-04", "dividend", "", "20.00", "7.00"))
	chf("CHF 13.00 0 1 0")
	// Held before without a price of that day, bought since for 10 000: the purchase is no loss.
	b.trade(b.Alice, deal(coin, "2026-03-01", "reward", "1", "", ""))
	b.trade(b.Alice, deal(coin, "2026-04-05", "buy", "1", "10000.00", ""))
	chf("CHF 13.00 0 1 1")
}

// An account is emptied before it is closed: the money is on the other side, and nothing is gained.
func TestSituationOfClosedAccounts(t *testing.T) {
	b, _ := investBook(t) // the clock says 2026-04-15: since 2026-03-15
	open := func(kind, opening, on string) uuid.UUID {
		t.Helper()
		in := cash("CHF", opening)
		in.Type, in.OpeningDate = kind, on
		a, err := b.CreateAccount(ctx, b.Alice, in)
		b.must(err)
		return a.ID
	}
	line := func() string {
		t.Helper()
		for _, l := range changed(b.situation(b.Alice)) {
			if strings.HasPrefix(l, "CHF") {
				return l
			}
		}
		return ""
	}
	empty := func(from uuid.UUID, a, on string) {
		t.Helper()
		in := chf(from, b.Joint, a)
		in.Date = ledger.Date(on)
		b.transfer(b.Alice, in)
		b.must(b.CloseAccount(ctx, b.Alice, from))
	}
	old := open("current", "10000.00", "2026-01-01")
	broker := open("invest", "0.00", "2026-01-01")
	h := b.holding(b.Alice, broker, "Sold Fund", "SOLD", "CHF")
	b.trade(b.Alice, deal(h, "2026-02-02", "in", "10", "100.00", ""))
	b.must(b.SetPrice(ctx, b.Alice, h.ID, "2026-02-02", "10"))
	empty(old, "10000.00", "2026-04-10")
	if got := line(); got != "CHF 0.00 0 0 0" {
		t.Fatalf("closed: %s", got)
	}
	// Sold out, emptied and closed: the sale at 12 gains 20.
	b.trade(b.Alice, deal(h, "2026-04-11", "sell", "10", "120.00", ""))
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
	b, _ := investBook(t)
	held := func(name, symbol string) ledger.Holding {
		h, err := b.CreateHolding(ctx, b.Alice, ledger.Holding{ID: uuid.NewV7(), Account: b.Joint, Name: name, Symbol: symbol, Nature: "crypto", Currency: "CHF"})
		b.must(err)
		return h
	}
	one, two, three := held("One", "ONE"), held("Two", "TWO"), held("Three", "THR")
	b.trade(b.Alice, deal(one, "2026-02-02", "buy", "10", "1000.00", ""))
	swap := func(from, to ledger.Holding, day, quantity, got string) {
		in := deal(from, day, "swap", quantity, "1000.00", "")
		in.To, in.ToQuantity = &to.ID, got
		b.trade(b.Alice, in)
	}
	swap(one, two, "2026-04-01", "10", "5")
	swap(two, three, "2026-04-02", "5", "2")
	b.trade(b.Alice, deal(three, "2026-04-03", "in", "1", "500.00", ""))
	for _, l := range changed(b.situation(b.Alice)) {
		if strings.HasPrefix(l, "CHF") && l != "CHF 0.00 0 3 0" {
			t.Fatal(l)
		}
	}
}

func TestPortfolioOfAll(t *testing.T) {
	b, h := investBook(t)
	b.trade(b.Alice, deal(h, "2026-02-02", "buy", "10", "100.00", ""))
	kind := "invest"
	_, err := b.UpdateAccount(ctx, b.Alice, b.Private, ledger.AccountPatch{Type: &kind})
	b.must(err)
	mine := b.holding(b.Alice, b.Private, "Private Fund", "PRV", "CHF")
	b.trade(b.Alice, deal(mine, "2026-02-02", "buy", "1", "10.00", ""))
	sold := b.holding(b.Alice, b.Joint, "Sold Fund", "OLD", "CHF")
	b.trade(b.Alice, deal(sold, "2026-02-02", "buy", "1", "10.00", ""))
	b.trade(b.Alice, deal(sold, "2026-02-03", "sell", "1", "10.00", ""))
	// An account left out of the total is in all the same.
	b.must(b.SetView(ctx, b.Alice, []ledger.View{{Account: b.Private, InTotal: new(false)}}))

	names := func(who store.Who, account *uuid.UUID) (s []string, left int) {
		out, err := b.Portfolio(ctx, who, account)
		b.must(err)
		for _, p := range out.Positions {
			s = append(s, p.Name+" "+p.Quantity)
			if account == nil && p.Account != b.Joint && p.Account != b.Private {
				t.Fatalf("account of %s", p.Name)
			}
		}
		return s, out.LeftOut
	}
	if got, left := names(b.Alice, nil); left != 0 || !slices.Equal(got, []string{"Private Fund 1", "Sample Fund 10"}) {
		t.Fatalf("all = %v %d", got, left)
	}
	if got, left := names(b.Alice, &b.Joint); left != 0 || !slices.Equal(got, []string{"Sample Fund 10", "Sold Fund 0"}) {
		t.Fatalf("one = %v %d", got, left)
	}
	if got, left := names(b.Bruno, nil); left != 0 || !slices.Equal(got, []string{"Sample Fund 10"}) {
		t.Fatalf("Bruno = %v %d", got, left)
	}
	b.must(b.SetAccess(ctx, b.Alice, b.Joint, b.Bruno.User, ledger.LevelBalance))
	if got, left := names(b.Bruno, nil); left != 1 || got != nil {
		t.Fatalf("balance level = %v %d", got, left)
	}
}
