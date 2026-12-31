package reconcile

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// MaxAccepted is how many transfers one action ties.
const MaxAccepted = 500

// Accepted is a pair to tie, as it was shown: the versions are those of the two sides.
type Accepted struct {
	Left     uuid.UUID `json:"left"`
	Right    uuid.UUID `json:"right"`
	Versions [2]int    `json:"versions"`
}

// Apply ties the pairs of list in one action, all or none. A side that changed since it was shown, or that no
// longer goes with the other, refuses the whole.
func (s *Service) Apply(ctx context.Context, who store.Who, list []Accepted) error {
	if len(list) == 0 || len(list) > MaxAccepted {
		return base.Invalid("pairs")
	}
	var ids []uuid.UUID
	for _, x := range list {
		ids = append(ids, x.Left, x.Right)
	}
	slices.SortFunc(ids, uuid.UUID.Compare)
	if len(slices.Compact(slices.Clone(ids))) != len(ids) {
		return base.Invalid("pairs")
	}
	err := s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		sides, err := sidesTx(ctx, tx, ids)
		if err != nil {
			return err
		}
		by := map[uuid.UUID]*found{}
		for _, f := range sides {
			by[f.ID] = f
		}
		trades, err := unpaidTx(ctx, tx, ids)
		if err != nil {
			return err
		}
		fees, err := feesTx(ctx, tx)
		if err != nil {
			return err
		}
		for _, x := range list {
			ops, err := s.shown(ctx, tx, x)
			if err != nil {
				return err
			}
			if i := slices.IndexFunc(trades, func(u *unpaid) bool { return u.ID == x.Left }); i >= 0 && by[x.Right] != nil {
				err = s.pay(ctx, tx, seq, who, trades[i], ops[0], by[x.Right])
			} else {
				err = s.tie(ctx, tx, seq, ops, by[x.Left], by[x.Right], fees)
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
	return base.OtherSide(err)
}

// feesTx is the category of fees: the first with its icon, nil without one.
func feesTx(ctx context.Context, tx pgx.Tx) (id *uuid.UUID, err error) {
	err = tx.QueryRow(ctx, "SELECT id FROM category WHERE space_id = "+base.CurSpace+" AND icon = 'receipt' AND sense <> 'income' ORDER BY id LIMIT 1").Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return id, err
}

// shown reads the two operations of x, as they were shown.
func (s *Service) shown(ctx context.Context, tx pgx.Tx, x Accepted) (ops [2]*entries.Operation, err error) {
	for i, id := range []uuid.UUID{x.Left, x.Right} {
		o, err := s.entries.VisibleTx(ctx, tx, id, terms.LevelEdit)
		if err != nil {
			return ops, err
		}
		if o.Version != x.Versions[i] {
			return ops, &terms.ErrConflict{Code: "version_conflict", Current: *o}
		}
		ops[i] = o
	}
	return ops, nil
}

// tie makes one transfer of the sides a and b, whose operations are ops.
func (s *Service) tie(ctx context.Context, tx pgx.Tx, seq int64, ops [2]*entries.Operation, a, b *found, fees *uuid.UUID) error {
	if a == nil || b == nil || a.closed || b.closed || entries.FitOf(a.Side, b.Side) == entries.NoFit {
		return base.Conflict("reconcile_changed")
	}
	if lockedAccount(a, b, entries.FitOf(a.Side, b.Side)) != nil {
		return base.Conflict("operation_locked")
	}
	fee := entries.Lost(a.Side, b.Side)
	fresh := uuid.NewV7()
	// A side that a statement holds keeps its transfer.
	id := cmp.Or(a.transfer, b.transfer, &fresh)
	if b.locked {
		id = b.transfer
	}
	for i, f := range []*found{a, b} {
		cur, next := ops[i], *ops[i]
		if line := cur.TransferLine(); line == nil {
			next = entries.AsTransfer(next, *id)
		} else {
			next.Splits = slices.Clone(cur.Splits)
			next.TransferLine().Transfer = id
		}
		if fee != nil && f.Moved.Amount.Sign() < 0 {
			line := next.TransferLine()
			left, err := line.Amount.Add(*fee)
			if err != nil {
				return err
			}
			line.Amount = left
			next.Splits = append(next.Splits, entries.Split{ID: uuid.NewV7(), Kind: "category", Category: fees, Amount: fee.Neg()})
		}
		if entries.Unchanged(cur, &next) {
			continue
		}
		next.Version++
		if err := s.entries.ApplyTx(ctx, tx, seq, "link", cur, &next, 0); err != nil {
			return err
		}
	}
	return nil
}
