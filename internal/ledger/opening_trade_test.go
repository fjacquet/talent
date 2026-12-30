package ledger_test

import (
	"bytes"
	"errors"
	"strings"
	"testing"

	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/export"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/securities"
	"github.com/fjacquet/talent/internal/ledger/terms"
)

// A movement dated before its account begins moves the opening with it: both are written, or neither.
func TestMovementThatMovesTheOpening(t *testing.T) {
	b, h := ledgertest.InvestBook(t) // the joint account, 500.00 on 1 January; the clock says 2026-04-15
	state := func() string {
		t.Helper()
		a := ledgertest.Find(t, b.AccountList(b.Alice), b.Joint)
		return a.OpeningDate + " " + a.OpeningBalance.String() + " " + a.Balance.String()
	}
	was := state()
	in := func(kind, total, figure string) securities.TradeInput {
		out := ledgertest.Deal(h, "2025-03-12", kind, "1", total, "")
		out.Opening = &accounts.OpeningChange{Date: "2025-03-12", Balance: ledgertest.Amount("CHF", figure),
			WasDate: "2026-01-01", WasBalance: ledgertest.Amount("CHF", "500.00")}
		return out
	}

	// A sale of what is not held is refused: the account stays.
	_, err := b.Securities.CreateTrade(ctx, b.Alice, in("sell", "200.00", "300.00"))
	ledgertest.Code(t, err, "oversold")
	if got := state(); got != was {
		t.Fatalf("after a refusal: %s", got)
	}
	// Who edits without holding changes no account.
	if _, err := b.Securities.CreateTrade(ctx, b.Bruno, in("buy", "200.00", "700.00")); !errors.Is(err, terms.ErrForbidden) {
		t.Fatalf("Bruno: %v", err)
	}
	// An opening that was changed meanwhile is not written over.
	stale := in("buy", "200.00", "700.00")
	stale.Opening.WasBalance = ledgertest.Amount("CHF", "450.00")
	_, err = b.Securities.CreateTrade(ctx, b.Alice, stale)
	ledgertest.Code(t, err, "version_conflict")
	if got := state(); got != was {
		t.Fatalf("after refusals: %s", got)
	}

	buy := in("buy", "200.00", "700.00")
	b.Trade(b.Alice, buy)
	if got := state(); got != "2025-03-12 700.00 500.00" {
		t.Fatalf("bought: %s", got)
	}
	// Sent again, nothing moves twice.
	again := b.Trade(b.Alice, buy)
	if got := state(); got != "2025-03-12 700.00 500.00" || again.ID != buy.ID {
		t.Fatalf("again: %s", got)
	}
	exported := b.Exported(b.Alice)
	if !strings.Contains(exported, `"2025-03-12"`) || !strings.Contains(exported, `"2026-01-01"`) {
		t.Fatal("the history does not say the move")
	}
	var file bytes.Buffer
	b.Must(b.Export.Export(ctx, b.Alice, "en", &file))
	_, err = export.ReadExport(bytes.NewReader(file.Bytes()), int64(file.Len()))
	b.Must(err)

	b.TakeBack(b.Alice)
	if got := state(); got != was || b.RowCount("SELECT count(*)::int FROM talent.trade") != 0 {
		t.Fatalf("undone: %s", got)
	}
}

// An opening that someone changed since keeps the movement too: « Défaire » takes back both or neither.
func TestUndoAfterTheOpeningChanged(t *testing.T) {
	b, h := ledgertest.InvestBook(t)
	in := ledgertest.Deal(h, "2025-03-12", "buy", "1", "200.00", "")
	in.Opening = &accounts.OpeningChange{Date: "2025-03-12", Balance: ledgertest.Amount("CHF", "700.00"), WasDate: "2026-01-01", WasBalance: ledgertest.Amount("CHF", "500.00")}
	b.Trade(b.Alice, in)
	other := ledgertest.Amount("CHF", "800.00")
	_, err := b.Accounts.UpdateAccount(ctx, b.Alice, b.Joint, accounts.AccountPatch{OpeningBalance: &other})
	b.Must(err)
	p, err := b.NextUndo(ctx, b.Alice)
	b.Must(err)
	if p.Possible || p.Reason != "account_changed" || p.Trade == nil {
		t.Fatalf("%+v", p)
	}
	_, err = b.Undo(ctx, b.Alice, p.ActionRef)
	ledgertest.Code(t, err, "undo_blocked")

	// An update takes no opening.
	trade := ledgertest.Deal(h, "2025-03-12", "buy", "1", "200.00", "")
	trade.Opening = in.Opening
	_, err = b.Securities.UpdateTrade(ctx, b.Alice, in.ID, 1, trade)
	ledgertest.Code(t, err, "invalid_request")
}
