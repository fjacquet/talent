package reconcile

import (
	"context"
	"slices"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// MaxMoved is how many operations one move takes.
const MaxMoved = 1000

// Move makes each of the operations ids one side of a transfer with account, and writes the other side there: what
// was spent goes to it, what was received comes from it. One action, all or none.
func (s *Service) Move(ctx context.Context, who store.Who, ids []uuid.UUID, account uuid.UUID) error {
	ids = slices.Clone(ids)
	slices.SortFunc(ids, uuid.UUID.Compare)
	ids = slices.Compact(ids)
	if len(ids) == 0 || len(ids) > MaxMoved {
		return base.Invalid("operation_ids")
	}
	return s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		if err := s.db.Require(ctx, tx, account, terms.LevelEdit); err != nil {
			return err
		}
		currency, err := base.AccountCurrency(ctx, tx, account)
		if err != nil {
			return err
		}
		sides, err := sidesTx(ctx, tx, ids)
		if err != nil {
			return err
		}
		by := map[uuid.UUID]*found{}
		for _, f := range sides {
			by[f.ID] = f
		}
		for _, id := range ids {
			cur, err := s.entries.VisibleTx(ctx, tx, id, terms.LevelEdit)
			if err != nil {
				return err
			}
			// Only a plain operation of one line: a side that awaits another has one to be found.
			f := by[id]
			switch {
			case cur.StatementID != nil:
				return base.Conflict("operation_locked")
			case f == nil || f.transfer != nil || f.Account == account || f.Moved.Amount.IsZero():
				return &terms.ErrRule{Code: "transfer_invalid", Field: "operation_ids"}
			case f.Moved.Currency != currency:
				return &terms.ErrRule{Code: "currency_mismatch", Field: "account_id"}
			}
			transfer := uuid.NewV7()
			side := entries.AsTransfer(*cur, transfer)
			side.Version++
			if err := s.entries.ApplyTx(ctx, tx, seq, "link", cur, &side, 0); err != nil {
				return err
			}
			// No bank says the other side: it is not cleared.
			other := entries.Funding(*cur, transfer)
			other.Account, other.CreatedBy, other.ClearedBy, other.ClearedAt, other.PrintedRate = account, who.User, nil, nil, ""
			if err := s.entries.ApplyTx(ctx, tx, seq, "link", nil, &other, 0); err != nil {
				return err
			}
		}
		return nil
	})
}
