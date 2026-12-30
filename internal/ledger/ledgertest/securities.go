package ledgertest

import (
	"errors"
	"slices"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/store"
)

func Ref[T any](v T) *T { return &v }

func InvalidField(t *testing.T, err error, field string) {
	t.Helper()
	var e *ledger.ErrRule
	if !errors.As(err, &e) || e.Field != field {
		t.Fatalf("err = %v", err)
	}
}

func (b Book) Invest(account uuid.UUID) uuid.UUID {
	b.T.Helper()
	_, err := b.UpdateAccount(ctx, b.Alice, account, ledger.AccountPatch{Type: Ref("invest")})
	b.Must(err)
	return account
}

// InvestBook is the family with the joint account turned into one of securities, which Bruno edits and
// Chloe reads, and one holding in it.
func InvestBook(t *testing.T) (Book, ledger.Holding) {
	b := New(t).At("2026-04-15T10:00:00Z")
	kind := "invest"
	_, err := b.UpdateAccount(ctx, b.Alice, b.Joint, ledger.AccountPatch{Type: &kind})
	b.Must(err)
	return b, b.Holding(b.Alice, b.Joint, "Sample Fund", "SMPL", "CHF")
}

func (b Book) Holding(who store.Who, account uuid.UUID, name, symbol, currency string) ledger.Holding {
	b.T.Helper()
	h, err := b.CreateHolding(ctx, who, ledger.Holding{ID: uuid.NewV7(), Account: account, Name: name, Symbol: symbol,
		Nature: "security", Currency: currency})
	b.Must(err)
	return h
}

// Deal is a movement in CHF; amount and fee "" are absent.
func Deal(h ledger.Holding, day, kind, quantity, total, fee string) ledger.TradeInput {
	in := ledger.TradeInput{ID: uuid.NewV7(), Holding: h.ID, Day: ledger.Date(day), Kind: kind, Quantity: quantity}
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

func (b Book) Trade(who store.Who, in ledger.TradeInput) ledger.Trade {
	b.T.Helper()
	out, err := b.CreateTrade(ctx, who, in)
	b.Must(err)
	return out.Trades[0]
}

func (b Book) TakeBack(who store.Who) ledger.UndoPreview {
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

func (b Book) TradeOf(id uuid.UUID) ledger.Trade {
	b.T.Helper()
	p, err := b.Portfolio(ctx, b.Alice, &b.Joint)
	b.Must(err)
	for _, x := range p.Positions {
		h, err := b.HoldingDetail(ctx, b.Alice, x.ID)
		b.Must(err)
		if i := slices.IndexFunc(h.Trades, func(t ledger.Trade) bool { return t.ID == id }); i >= 0 {
			return h.Trades[i]
		}
	}
	b.T.Fatal("no trade")
	return ledger.Trade{}
}

func (b Book) SituationOf(who store.Who) ledger.Situation {
	b.T.Helper()
	out, err := b.Situation(ctx, who)
	b.Must(err)
	return out
}
