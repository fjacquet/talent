package securities_test

import (
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/store"
)

func TestTradeInAnotherCurrencyAndDividend(t *testing.T) {
	b, _ := ledgertest.InvestBook(t)
	usd := b.Holding(b.Alice, b.Joint, "Sample Inc", "SINC", "USD")
	in := ledgertest.Deal(usd, "2026-02-02", "buy", "2", "100.00", "1.00")
	_, err := b.Securities.CreateTrade(ctx, b.Alice, in)
	ledgertest.Code(t, err, "invalid_request")
	paid := ledgertest.Amount("CHF", "93.40")
	in.Money = &paid
	buy := b.Trade(b.Alice, in)
	op := b.Get(b.Alice, *buy.Operation)
	if op.Amount.String() != "-93.40" || op.Original.String() != "-101.00" || op.Original.Currency != "USD" {
		t.Fatalf("operation = %+v", op)
	}
	category, err := b.Names.CreateCategory(ctx, b.Alice, names.CategoryInput{Name: "Revenus Financiers", Sense: "income"})
	b.Must(err)
	div := ledgertest.Deal(usd, "2026-02-09", "dividend", "", "3.00", "0.45")
	got := ledgertest.Amount("CHF", "2.30")
	div.Money = &got
	d := b.Trade(b.Alice, div)
	o := b.Get(b.Alice, *d.Operation)
	if o.Amount.String() != "2.30" || o.Splits[0].Kind != "category" || *o.Splits[0].Category != category.ID {
		t.Fatalf("dividend = %+v", o)
	}
	sum, err := b.Entries.Summary(ctx, b.Alice, "2026-01-01", "2026-12-31")
	b.Must(err)
	if len(sum.Currencies) != 1 || sum.Currencies[0].Received.String() != "2.30" || sum.Currencies[0].Spent.String() != "0.00" {
		t.Fatalf("summary = %+v", sum)
	}
}

func TestTaxWithheldFromADividend(t *testing.T) {
	b, h := ledgertest.InvestBook(t)
	income, err := b.Names.CreateCategory(ctx, b.Alice, names.CategoryInput{Name: "Revenus Financiers", Sense: "income"})
	b.Must(err)
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-02", "in", "3", "30.00", ""))
	lines := func(id uuid.UUID) (out []string) {
		for _, l := range b.Get(b.Alice, id).Splits {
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
	d := b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-09", "dividend", "", "10.00", "1.50"))
	if got := lines(*d.Operation); !slices.Equal(got, []string{"10.00 income", "-1.50 -"}) || b.Get(b.Alice, *d.Operation).Amount.String() != "8.50" {
		t.Fatalf("lines = %v", got)
	}
	sum, err := b.Entries.Summary(ctx, b.Alice, "2026-01-01", "2026-12-31")
	b.Must(err)
	if sum.Currencies[0].Received.String() != "10.00" || sum.Currencies[0].Spent.String() != "1.50" {
		t.Fatalf("summary = %+v", sum)
	}
	// The lines say what the movement says, and change with it, the net the same or not.
	m := ledgertest.Amount("CHF", "8.50")
	_, err = b.Entries.UpdateOperation(ctx, b.Alice, *d.Operation, 1, entries.OperationPatch{Splits: []entries.SplitInput{{Category: &income.ID, Amount: m}}})
	ledgertest.Code(t, err, "operation_of_trade")
	_, err = b.Securities.UpdateTrade(ctx, b.Alice, d.ID, 1, ledgertest.Deal(h, "2026-02-09", "dividend", "", "11.00", "2.50"))
	b.Must(err)
	if got := lines(*d.Operation); !slices.Equal(got, []string{"11.00 income", "-2.50 -"}) {
		t.Fatalf("lines = %v", got)
	}
	p, err := b.Securities.Portfolio(ctx, b.Alice, &b.Joint)
	b.Must(err)
	if x := p.Positions[0]; x.Dividends.String() != "11.00" || x.Withheld.String() != "2.50" {
		t.Fatalf("position = %s %s", x.Dividends, x.Withheld)
	}
	_, err = b.Securities.UpdateTrade(ctx, b.Alice, d.ID, 2, ledgertest.Deal(h, "2026-02-09", "dividend", "", "11.00", ""))
	b.Must(err)
	if got := lines(*d.Operation); !slices.Equal(got, []string{"11.00 income"}) {
		t.Fatalf("lines = %v", got)
	}
}

func TestPricesGoToTheHoldingsOneMayChange(t *testing.T) {
	b, h := ledgertest.InvestBook(t)
	kind := "invest"
	_, err := b.Accounts.UpdateAccount(ctx, b.Alice, b.Private, accounts.AccountPatch{Type: &kind})
	b.Must(err)
	hidden := b.Holding(b.Alice, b.Private, "Sample Fund", "SMPL", "CHF")
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-02", "buy", "10", "100.00", ""))
	// Bruno edits the joint account and knows nothing of the private one.
	b.Must(b.Securities.SetPrice(ctx, b.Bruno, h.ID, "2026-04-14", "12.5"))
	if n := b.RowCount("SELECT count(*) FROM talent.price WHERE holding_id = $1", hidden.ID); n != 0 {
		t.Fatal("priced out of sight")
	}
	b.Must(b.Securities.SetPrice(ctx, b.Alice, h.ID, "2026-04-14", "13"))
	if n := b.RowCount("SELECT count(*) FROM talent.price WHERE price = 13"); n != 2 {
		t.Fatalf("%d priced", n)
	}
	out, err := b.Securities.ImportPrices(ctx, b.Bruno, "symbol;day;price;currency\nSMPL;2026-04-13;12;CHF\nSMPL;2026-04-13;12;USD\nNONE;2026-04-13;1;CHF\nSMPL;2027-01-01;1;CHF\n")
	b.Must(err)
	if out.Prices != 1 || !slices.Equal(out.Unmatched, []int{3, 4}) || len(out.Rejected) != 1 || out.Rejected[0].Line != 5 {
		t.Fatalf("import = %+v", out)
	}
	for _, err := range []error{
		b.Securities.SetPrice(ctx, b.Bruno, hidden.ID, "2026-04-14", "1"),
		b.Securities.SetPrice(ctx, b.Bruno, uuid.NewV7(), "2026-04-14", "1"),
	} {
		if !errors.Is(err, terms.ErrNotFound) {
			t.Fatalf("refusal = %v", err)
		}
	}
	if err := b.Securities.SetPrice(ctx, b.Chloe, h.ID, "2026-04-14", "1"); !errors.Is(err, terms.ErrForbidden) {
		t.Fatalf("refusal = %v", err)
	}
}

func TestStatementsAndBankLinesWorkOnTheMoneyOfAMovement(t *testing.T) {
	b, h := ledgertest.InvestBook(t)
	buy := b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-02", "buy", "10", "100.00", ""))
	bankImport, line := uuid.NewV7(), uuid.NewV7()
	for _, sql := range []string{
		`INSERT INTO talent.import (space_id, id, author, state, format, file_name, file_hash, seq, done_at)
			VALUES ($1, $2, $3, 'done', 'csv', 'f', repeat('0', 64), 0, now()) RETURNING $4::uuid, $5::uuid`,
		`INSERT INTO talent.bank_line (space_id, id, account_id, import_id, currency, amount, operated_on, booked_on, text, fingerprint)
			VALUES ($1, $5, $4, $2, 'CHF', -100, '2026-02-04', '2026-02-05', 'line', 'row:1:' || $3::text)`,
	} {
		_, err := b.DB.Super.Exec(ctx, sql, b.Alice.Space, bankImport, b.Alice.User, b.Joint, line)
		b.Must(err)
	}
	_, err := b.Entries.Match(ctx, b.Alice, line, []entries.LineLink{{Operation: *buy.Operation, Version: 1, Amount: ledgertest.Amount("CHF", "-100.00")}})
	b.Must(err)
	// The day of the movement stays; that of the bank is the booking.
	op := b.Get(b.Alice, *buy.Operation)
	if *op.OperatedOn != "2026-02-02" || *op.BookedOn != "2026-02-05" || op.Status != "cleared" {
		t.Fatalf("linked = %+v", op)
	}
	ledgertest.Code(t, b.Securities.DeleteTrade(ctx, b.Alice, buy.ID, 1), "operation_linked")
	_, err = b.Securities.UpdateTrade(ctx, b.Alice, buy.ID, 1, ledgertest.Deal(h, "2026-02-02", "buy", "10", "90.00", ""))
	ledgertest.Code(t, err, "operation_linked")
	// Opened before the account was one of securities: it is still ticked and validated.
	v := b.OpenedBefore(b.Joint, entries.StatementInput{To: "2026-02-28", Closing: ledgertest.Amount("CHF", "400.00")})
	_, err = b.Entries.Tick(ctx, b.Alice, v.ID, []uuid.UUID{op.ID}, true)
	b.Must(err)
	_, err = b.Entries.CloseStatement(ctx, b.Alice, v.ID)
	b.Must(err)
	ledgertest.Code(t, b.Securities.DeleteTrade(ctx, b.Alice, buy.ID, 1), "operation_linked")
	_, err = b.Securities.TransitionTrade(ctx, b.Alice, buy.ID, 1, "cancel")
	ledgertest.Code(t, err, "operation_locked")
}

func TestPortfolioOfAll(t *testing.T) {
	b, h := ledgertest.InvestBook(t)
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-02", "buy", "10", "100.00", ""))
	kind := "invest"
	_, err := b.Accounts.UpdateAccount(ctx, b.Alice, b.Private, accounts.AccountPatch{Type: &kind})
	b.Must(err)
	mine := b.Holding(b.Alice, b.Private, "Private Fund", "PRV", "CHF")
	b.Trade(b.Alice, ledgertest.Deal(mine, "2026-02-02", "buy", "1", "10.00", ""))
	sold := b.Holding(b.Alice, b.Joint, "Sold Fund", "OLD", "CHF")
	b.Trade(b.Alice, ledgertest.Deal(sold, "2026-02-02", "buy", "1", "10.00", ""))
	b.Trade(b.Alice, ledgertest.Deal(sold, "2026-02-03", "sell", "1", "10.00", ""))
	// An account left out of the total is in all the same.
	b.Must(b.Accounts.SetView(ctx, b.Alice, []accounts.View{{Account: b.Private, InTotal: new(false)}}))

	names := func(who store.Who, account *uuid.UUID) (s []string, left int) {
		out, err := b.Securities.Portfolio(ctx, who, account)
		b.Must(err)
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
	b.Must(b.Accounts.SetAccess(ctx, b.Alice, b.Joint, b.Bruno.User, terms.LevelBalance))
	if got, left := names(b.Bruno, nil); left != 1 || got != nil {
		t.Fatalf("balance level = %v %d", got, left)
	}
}
