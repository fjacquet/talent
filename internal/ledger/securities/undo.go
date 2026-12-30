package securities

import (
	"context"
	"encoding/json"
	"slices"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/jackc/pgx/v5"
)

// Undoing an action on movements: they and their operation go back together.

type tradeStep struct {
	id              uuid.UUID
	current, target *Trade
}

type tradeUndo struct {
	trades []tradeStep
	// Operations are those of the movements, as they will be taken back.
	Operations []entries.Reversal
	// openings are those that came with the movement: they go back with it.
	openings []accounts.MovedOpening
}

// IsTradeActionTx reports that the action seq wrote a movement. It looks only at what the caller wrote: there
// is nothing to check first.
func IsTradeActionTx(ctx context.Context, tx pgx.Tx, seq int64) (yes bool, err error) {
	err = tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM change_log WHERE space_id = "+base.CurSpace+
		" AND seq = $1 AND author = "+base.CurUser+" AND object = 'trade')", seq).Scan(&yes)
	return yes, err
}

// loggedObjects is what an action wrote of one kind of object, by id.
type loggedObjects struct {
	ids           []uuid.UUID
	before, after map[uuid.UUID][]byte
	versions      map[uuid.UUID]int
	accounts      []uuid.UUID
	// action and ref are those of the last line read.
	action string
	ref    uuid.UUID
}

func readLogged(ctx context.Context, tx pgx.Tx, seq int64, object string) (out loggedObjects, err error) {
	out = loggedObjects{before: map[uuid.UUID][]byte{}, after: map[uuid.UUID][]byte{}, versions: map[uuid.UUID]int{}}
	rows, err := tx.Query(ctx, `SELECT object_id, account_id, action, version, before::text, after::text, action_ref
		FROM change_log WHERE space_id = `+base.CurSpace+` AND seq = $1 AND author = `+base.CurUser+` AND object = $2
		ORDER BY object_id`, seq, object)
	if err != nil {
		return out, err
	}
	var id, account uuid.UUID
	var version int
	var b, a []byte
	_, err = pgx.ForEachRow(rows, []any{&id, &account, &out.action, &version, &b, &a, &out.ref}, func() error {
		if _, ok := out.versions[id]; !ok {
			out.ids = append(out.ids, id)
		}
		out.versions[id], out.accounts = version, append(out.accounts, account)
		if b != nil {
			out.before[id] = slices.Clone(b)
		}
		if a != nil {
			out.after[id] = slices.Clone(a)
		}
		return nil
	})
	return out, err
}

// shownTrade is the movement an action is about, as it left it, else as it found it, and what the
// preview says of it; the name of its holding is read apart.
func shownTrade(before, after []byte) (Trade, entries.UndoneTrade, error) {
	var shown Trade
	for _, raw := range [][]byte{before, after} {
		if raw != nil {
			if err := json.Unmarshal(raw, &shown); err != nil {
				return Trade{}, entries.UndoneTrade{}, err
			}
		}
	}
	short := entries.UndoneTrade{Kind: shown.Kind, Day: shown.Day, Quantity: shown.Quantity}
	if shown.Swap != nil {
		short.Kind = "swap"
	}
	return shown, short, nil
}

// stillLeft gives the version of an object as it stands, and whether it still says what the action left:
// there is it being there now, left the action having left it, at version.
func stillLeft(ctx context.Context, tx pgx.Tx, object string, id uuid.UUID, current, version int,
	there, left bool) (latest int, same bool, err error) {
	switch {
	case !left && !there:
		err = tx.QueryRow(ctx, "SELECT max(version) FROM change_log WHERE space_id = "+base.CurSpace+
			" AND object = $1 AND object_id = $2", object, id).Scan(&current)
	case !left || !there:
		return 0, false, err
	}
	if err != nil {
		return 0, false, err
	}
	same, err = entries.UnchangedSinceTx(ctx, tx, object, id, current, version)
	return current, same, err
}

// checkTradeStep checks that the movement id can go back to what it was; a reason says why not. With
// describe, it gives what the preview says of it, a reason or not.
func (s *Service) checkTradeStep(ctx context.Context, tx pgx.Tx, id uuid.UUID, done loggedObjects, describe bool) (
	step tradeStep, undone *entries.UndoneTrade, reason string, err error) {
	list, err := s.TradesTx(ctx, tx, "t.id = $1", id)
	if err != nil {
		return step, nil, "", err
	}
	step = tradeStep{id: id}
	current := 0
	if len(list) > 0 {
		step.current, current = &list[0], list[0].Version
	}
	shown, short, err := shownTrade(done.before[id], done.after[id])
	if err != nil {
		return step, nil, "", err
	}
	if describe {
		undone = &short
		held, err := s.HoldingsTx(ctx, tx, "h.id = $1", shown.Holding)
		if err != nil {
			return step, undone, "", err
		}
		if len(held) == 0 {
			return step, undone, "gone", nil
		}
		undone.Name = held[0].Name
	}
	latest, same, err := stillLeft(ctx, tx, "trade", id, current, done.versions[id], step.current != nil, done.after[id] != nil)
	if err != nil {
		return step, undone, "", err
	}
	if !same {
		return step, undone, "changed", nil
	}
	if raw := done.before[id]; raw != nil {
		t := &Trade{}
		if err := json.Unmarshal(raw, t); err != nil {
			return step, undone, "", err
		}
		t.Version = latest + 1
		if held, err := s.HoldingsTx(ctx, tx, "h.id = $1", t.Holding); err != nil {
			return step, undone, "", err
		} else if len(held) == 0 {
			return step, undone, "gone", nil
		}
		step.target = t
	}
	return step, undone, "", nil
}

// checkMoneyStep is checkTradeStep for the operation id of a movement.
func (s *Service) checkMoneyStep(ctx context.Context, tx pgx.Tx, id uuid.UUID, done loggedObjects) (
	step entries.Reversal, reason string, err error) {
	if step.Current, err = s.entries.OperationTx(ctx, tx, id); err != nil {
		return step, "", err
	}
	current := 0
	if step.Current != nil {
		current = step.Current.Version
		if step.Current.StatementID != nil {
			return step, "locked", nil
		}
	}
	latest, same, err := stillLeft(ctx, tx, "operation", id, current, done.versions[id], step.Current != nil, done.after[id] != nil)
	if err != nil {
		return step, "", err
	}
	if !same {
		return step, "changed", nil
	}
	if step.Current != nil {
		// stillLeft has refused an operation that is there although the action left none.
		left := &entries.Operation{}
		if err := json.Unmarshal(done.after[id], left); err != nil {
			return step, "", err
		}
		if entries.ClearedSince(step.Current, left) {
			return step, "changed", nil
		}
	}
	if raw := done.before[id]; raw != nil {
		o := &entries.Operation{}
		if err := json.Unmarshal(raw, o); err != nil {
			return step, "", err
		}
		o.Version, o.Status = latest+1, o.Label()
		step.Target = o
	}
	if locked, err := entries.BookingLockedTx(ctx, tx, step.Current, step.Target); err != nil {
		return step, "", err
	} else if locked {
		return step, "locked", nil
	}
	return step, "", nil
}

// CheckTradeTx reads an action on movements and checks all of it, as check does for operations; a caller that
// may not edit the accounts of the movements gets an error. An undo that is not possible is no error: see
// p.Possible.
func (s *Service) CheckTradeTx(ctx context.Context, tx pgx.Tx, seq int64) (p entries.UndoPreview, u tradeUndo, err error) {
	block := func(reason string) (entries.UndoPreview, tradeUndo, error) {
		p.Possible, p.Reason, p.Restores = false, reason, nil
		return p, tradeUndo{}, nil
	}
	moves, err := readLogged(ctx, tx, seq, "trade")
	p.Action, p.ActionRef = moves.action, moves.ref
	if err != nil {
		return p, u, err
	}
	// last_undoable answers only what the caller may still edit: this says it again.
	for _, account := range moves.accounts {
		if err := s.db.Require(ctx, tx, account, terms.LevelEdit); err != nil {
			return p, u, err
		}
	}
	for _, id := range moves.ids {
		step, undone, reason, err := s.checkTradeStep(ctx, tx, id, moves, p.Trade == nil)
		if undone != nil {
			p.Trade = undone
		}
		if err != nil {
			return p, u, err
		}
		if reason != "" {
			return block(reason)
		}
		u.trades = append(u.trades, step)
	}

	ops, err := readLogged(ctx, tx, seq, "operation")
	if len(ops.ids) > 0 {
		p.ActionRef = ops.ref
	}
	if err != nil {
		return p, u, err
	}
	for _, id := range ops.ids {
		step, reason, err := s.checkMoneyStep(ctx, tx, id, ops)
		if err != nil {
			return p, u, err
		}
		if reason != "" {
			return block(reason)
		}
		if step.Target != nil {
			p.Restores = append(p.Restores, *step.Target)
		}
		u.Operations = append(u.Operations, step)
	}
	var closed bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM account WHERE space_id = "+base.CurSpace+
		" AND id = ANY($1) AND closed_at IS NOT NULL)", slices.Concat(moves.accounts, ops.accounts)).Scan(&closed); err != nil {
		return p, u, err
	}
	if closed {
		return block("account_closed")
	}
	if u.openings, err = accounts.OpeningsOfTx(ctx, tx, seq); err != nil {
		return p, u, err
	}
	if stands, err := s.accounts.OpeningStandsTx(ctx, tx, u.openings); err != nil {
		return p, u, err
	} else if !stands {
		return block("account_changed")
	}
	p.Possible = true
	return p, u, nil
}

// TakeBackTradeTx writes the undo of the action seq under the number next. It requires edit on the accounts of
// the movements itself, through CheckTradeTx, but ignores its verdict: the caller must have run CheckTradeTx
// and found the undo possible, else nothing is written and no error is returned.
func (s *Service) TakeBackTradeTx(ctx context.Context, tx pgx.Tx, next, seq int64) error {
	_, u, err := s.CheckTradeTx(ctx, tx, seq)
	if err != nil {
		return err
	}
	var holdings []uuid.UUID
	for _, step := range u.trades {
		var err error
		switch {
		case step.target == nil:
			holdings = append(holdings, step.current.Holding)
			err = DeleteTradeTx(ctx, tx, step.id)
		case step.current == nil:
			holdings = append(holdings, step.target.Holding)
			err = s.InsertTradeTx(ctx, tx, *step.target)
		default:
			holdings = append(holdings, step.target.Holding)
			err = s.updateTrade(ctx, tx, *step.target)
		}
		if err != nil {
			return err
		}
		if err := RecordTradeTx(ctx, tx, next, "undo", step.current, step.target, seq); err != nil {
			return err
		}
	}
	for _, step := range u.Operations {
		if err := s.entries.ApplyOwnedTx(ctx, tx, next, "undo", step.Current, step.Target, seq); err != nil {
			return err
		}
	}
	for _, m := range u.openings {
		// A movement entered since may need the earlier day.
		if err := accounts.PositionsAllowTx(ctx, tx, m.Account, accounts.AccountPatch{OpeningDate: &m.Before.Date}); err != nil {
			return err
		}
		if err := s.accounts.MoveOpeningTx(ctx, tx, next, m.Account, m.Before.Balance, m.Before.Date); err != nil {
			return err
		}
	}
	if err := s.CheckHeldTx(ctx, tx, holdings...); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "SET CONSTRAINTS ALL IMMEDIATE")
	return err
}
