package securities

import (
	"context"

	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/jackc/pgx/v5"
)

// RepriceTx gives a bought position what the bank took for it, paid, its fee within: the movement, its operation
// cur and its bank line change together. Only who imported the line may. The caller must have required edit on
// the account.
func (s *Service) RepriceTx(ctx context.Context, tx pgx.Tx, seq int64, cur *entries.Operation, paid money.Money) error {
	list, err := s.TradesTx(ctx, tx, "t.operation_id = $1", cur.ID)
	if err != nil {
		return err
	}
	if len(list) != 1 || list[0].Kind != "buy" || list[0].Cancelled || cur.StatementID != nil {
		return base.Conflict("invalid_state")
	}
	was, next, op := list[0], list[0], *cur
	if next.Amount, err = entries.Minus(paid.Neg(), was.Fee); err != nil {
		return err
	}
	if next.Amount.Amount.Sign() <= 0 {
		return &terms.ErrRule{Code: "amount_range"}
	}
	next.Version++
	op.Version++
	op.Amount = paid
	if op.Splits, err = s.MoneyLinesTx(ctx, tx, DraftTrade{Rows: []Trade{next}, Paid: &paid, Account: op.Account}, cur.Splits); err != nil {
		return err
	}
	return entries.ReamountTx(ctx, tx, seq, 0, "link", cur.ID, paid, func() error {
		if err := s.updateTrade(ctx, tx, next); err != nil {
			return err
		}
		if err := RecordTradeTx(ctx, tx, seq, "link", &was, &next, 0); err != nil {
			return err
		}
		return s.entries.ApplyOwnedTx(ctx, tx, seq, "link", cur, &op, 0)
	})
}

// applyBack writes the operation of a movement as it was, with its bank line if the action seq replaced it.
func (s *Service) applyBack(ctx context.Context, tx pgx.Tx, next, seq int64, step entries.Reversal) error {
	apply := func() error { return s.entries.ApplyOwnedTx(ctx, tx, next, "undo", step.Current, step.Target, seq) }
	if step.Current == nil || step.Target == nil {
		return apply()
	}
	line, err := entries.ReamountedTx(ctx, tx, seq, step.Current.ID)
	if err != nil {
		return err
	}
	if line == nil {
		return apply()
	}
	return entries.ReamountTx(ctx, tx, next, seq, "undo", step.Current.ID, line.Amount, apply)
}
