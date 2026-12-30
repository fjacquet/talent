package ledgertest

import (
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/cockroachdb/apd/v3"
	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/reports"
	"github.com/fjacquet/talent/internal/ledger/securities"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/store"
)

func InvalidField(t *testing.T, err error, field string) {
	t.Helper()
	var e *terms.ErrRule
	if !errors.As(err, &e) || e.Field != field {
		t.Fatalf("err = %v", err)
	}
}

func (b Book) Invest(account uuid.UUID) uuid.UUID {
	b.T.Helper()
	_, err := b.Accounts.UpdateAccount(ctx, b.Alice, account, accounts.AccountPatch{Type: Ptr("invest")})
	b.Must(err)
	return account
}

// InvestBook is the family with the joint account turned into one of securities, which Bruno edits and
// Chloe reads, and one holding in it.
func InvestBook(t *testing.T) (Book, securities.Holding) {
	b := New(t).At("2026-04-15T10:00:00Z")
	kind := "invest"
	_, err := b.Accounts.UpdateAccount(ctx, b.Alice, b.Joint, accounts.AccountPatch{Type: &kind})
	b.Must(err)
	return b, b.Holding(b.Alice, b.Joint, "Sample Fund", "SMPL", "CHF")
}

func (b Book) Holding(who store.Who, account uuid.UUID, name, symbol, currency string) securities.Holding {
	b.T.Helper()
	h, err := b.Securities.CreateHolding(ctx, who, securities.Holding{ID: uuid.NewV7(), Account: account, Name: name, Symbol: symbol,
		Nature: "security", Currency: currency})
	b.Must(err)
	return h
}

// Deal is a movement in CHF; amount and fee "" are absent.
func Deal(h securities.Holding, day, kind, quantity, total, fee string) securities.TradeInput {
	in := securities.TradeInput{ID: uuid.NewV7(), Holding: h.ID, Day: terms.Date(day), Kind: kind, Quantity: quantity}
	if total != "" {
		m := Amount(h.Currency, total)
		in.Amount = &m
	}
	if fee != "" {
		m := Amount(h.Currency, fee)
		in.Fee = &m
	}
	return in
}

func (b Book) Trade(who store.Who, in securities.TradeInput) securities.Trade {
	b.T.Helper()
	out, err := b.Securities.CreateTrade(ctx, who, in)
	b.Must(err)
	return out.Trades[0]
}

func (b Book) TakeBack(who store.Who) entries.UndoPreview {
	b.T.Helper()
	p, err := b.NextUndo(ctx, who)
	b.Must(err)
	if !p.Possible {
		b.T.Fatalf("undo not possible: %+v", p)
	}
	_, err = b.Undo(ctx, who, p.ActionRef)
	b.Must(err)
	return p
}

func (b Book) RowCount(sql string, args ...any) (n int) {
	b.T.Helper()
	b.Must(b.DB.Super.QueryRow(ctx, sql, args...).Scan(&n))
	return n
}

func (b Book) TradeOf(id uuid.UUID) securities.Trade {
	b.T.Helper()
	p, err := b.Securities.Portfolio(ctx, b.Alice, &b.Joint)
	b.Must(err)
	for _, x := range p.Positions {
		h, err := b.Securities.HoldingDetail(ctx, b.Alice, x.ID)
		b.Must(err)
		if i := slices.IndexFunc(h.Trades, func(t securities.Trade) bool { return t.ID == id }); i >= 0 {
			return h.Trades[i]
		}
	}
	b.T.Fatal("no trade")
	return securities.Trade{}
}

func (b Book) SituationOf(who store.Who) reports.Situation {
	b.T.Helper()
	out, err := b.Reports.Situation(ctx, who)
	b.Must(err)
	return out
}

// Position is the position of a holding in an account, as who sees it.
func (b Book) Position(who store.Who, account, holding uuid.UUID) securities.Position {
	b.T.Helper()
	p, err := b.Securities.Portfolio(ctx, who, &account)
	b.Must(err)
	i := slices.IndexFunc(p.Positions, func(x securities.Position) bool { return x.ID == holding })
	if i < 0 {
		b.T.Fatal("no position")
	}
	return p.Positions[i]
}

// LastWorth is the last point of the net worth of Alice in each currency.
func (b Book) LastWorth() map[string]*apd.Decimal {
	b.T.Helper()
	worth, err := b.Reports.NetWorth(ctx, b.Alice, reports.NetWorthQuery{From: "2026-04-01", Step: "month"})
	b.Must(err)
	out := map[string]*apd.Decimal{}
	for _, c := range worth.Currencies {
		if last := c.Points[len(c.Points)-1].Balance; last != nil {
			out[c.Currency] = &last.Amount
		}
	}
	return out
}
