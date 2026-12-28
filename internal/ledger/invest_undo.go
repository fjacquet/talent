package ledger

import (
	"context"
	"encoding/json"
	"slices"
	"uuid"

	"github.com/jackc/pgx/v5"
)

// Undoing an action on movements: they and their operation go back together.

// UndoneTrade is the movement an undo acts on, in short.
type UndoneTrade struct {
	Name     string `json:"name"`
	Kind     string `json:"kind"`
	Day      Date   `json:"day"`
	Quantity string `json:"quantity"`
}

type tradeStep struct {
	id              uuid.UUID
	current, target *Trade
}

type tradeUndo struct {
	trades     []tradeStep
	operations []reversal
	// openings are those that came with the movement: they go back with it.
	openings []movedOpening
}

// isTradeAction reports that the action seq wrote a movement.
func isTradeAction(ctx context.Context, tx pgx.Tx, seq int64) (yes bool, err error) {
	err = tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM change_log WHERE space_id = "+curSpace+
		" AND seq = $1 AND author = "+curUser+" AND object = 'trade')", seq).Scan(&yes)
	return yes, err
}

// checkTrade reads an action on movements and checks all of it, as check does for operations.
func (s *Service) checkTrade(ctx context.Context, tx pgx.Tx, seq int64) (p UndoPreview, u tradeUndo, err error) {
	block := func(reason string) (UndoPreview, tradeUndo, error) {
		p.Possible, p.Reason, p.Restores = false, reason, nil
		return p, tradeUndo{}, nil
	}
	read := func(object string) (ids []uuid.UUID, before, after map[uuid.UUID][]byte, versions map[uuid.UUID]int, accounts []uuid.UUID, err error) {
		before, after, versions = map[uuid.UUID][]byte{}, map[uuid.UUID][]byte{}, map[uuid.UUID]int{}
		rows, err := tx.Query(ctx, `SELECT object_id, account_id, action, version, before::text, after::text, action_ref
			FROM change_log WHERE space_id = `+curSpace+` AND seq = $1 AND author = `+curUser+` AND object = $2
			ORDER BY object_id`, seq, object)
		if err != nil {
			return nil, nil, nil, nil, nil, err
		}
		var id, account uuid.UUID
		var action string
		var version int
		var b, a []byte
		_, err = pgx.ForEachRow(rows, []any{&id, &account, &action, &version, &b, &a, &p.ActionRef}, func() error {
			if _, ok := versions[id]; !ok {
				ids = append(ids, id)
			}
			versions[id], accounts = version, append(accounts, account)
			if b != nil {
				before[id] = slices.Clone(b)
			}
			if a != nil {
				after[id] = slices.Clone(a)
			}
			if object == "trade" {
				p.Action = action
			}
			return nil
		})
		return ids, before, after, versions, accounts, err
	}
	ids, before, after, versions, accounts, err := read("trade")
	if err != nil {
		return p, u, err
	}
	// last_undoable answers only what the caller may still edit: this says it again.
	for _, account := range accounts {
		if err := s.require(ctx, tx, account, LevelEdit); err != nil {
			return p, u, err
		}
	}
	// now is the version of an object as it stands, and whether it still says what the action left.
	now := func(object string, id uuid.UUID, current int, there, left bool) (latest int, same bool, err error) {
		switch {
		case !left && !there:
			err = tx.QueryRow(ctx, "SELECT max(version) FROM change_log WHERE space_id = "+curSpace+
				" AND object = $1 AND object_id = $2", object, id).Scan(&current)
		case !left || !there:
			return 0, false, err
		}
		if err != nil {
			return 0, false, err
		}
		same, err = unchangedSince(ctx, tx, object, id, current, versions[id])
		return current, same, err
	}
	for _, id := range ids {
		list, err := s.trades(ctx, tx, "t.id = $1", id)
		if err != nil {
			return p, u, err
		}
		step, shown := tradeStep{id: id}, &Trade{}
		current := 0
		if len(list) > 0 {
			step.current, current = &list[0], list[0].Version
		}
		for _, raw := range [][]byte{before[id], after[id]} {
			if raw != nil {
				if err := json.Unmarshal(raw, shown); err != nil {
					return p, u, err
				}
			}
		}
		if p.Trade == nil {
			p.Trade = &UndoneTrade{Kind: shown.Kind, Day: shown.Day, Quantity: shown.Quantity}
			if shown.Swap != nil {
				p.Trade.Kind = "swap"
			}
			held, err := s.holdings(ctx, tx, "h.id = $1", shown.Holding)
			if err != nil {
				return p, u, err
			}
			if len(held) == 0 {
				return block("gone")
			}
			p.Trade.Name = held[0].Name
		}
		latest, same, err := now("trade", id, current, step.current != nil, after[id] != nil)
		if err != nil {
			return p, u, err
		}
		if !same {
			return block("changed")
		}
		if raw := before[id]; raw != nil {
			t := &Trade{}
			if err := json.Unmarshal(raw, t); err != nil {
				return p, u, err
			}
			t.Version = latest + 1
			if held, err := s.holdings(ctx, tx, "h.id = $1", t.Holding); err != nil {
				return p, u, err
			} else if len(held) == 0 {
				return block("gone")
			}
			step.target = t
		}
		u.trades = append(u.trades, step)
	}

	ids, before, after, versions, more, err := read("operation")
	if err != nil {
		return p, u, err
	}
	accounts = append(accounts, more...)
	for _, id := range ids {
		var step reversal
		if step.current, err = s.operation(ctx, tx, id); err != nil {
			return p, u, err
		}
		current := 0
		if step.current != nil {
			current = step.current.Version
			if step.current.StatementID != nil {
				return block("locked")
			}
		}
		latest, same, err := now("operation", id, current, step.current != nil, after[id] != nil)
		if err != nil {
			return p, u, err
		}
		if !same {
			return block("changed")
		}
		if step.current != nil {
			// now has refused an operation that is there although the action left none.
			left := &Operation{}
			if err := json.Unmarshal(after[id], left); err != nil {
				return p, u, err
			}
			if clearedSince(step.current, left) {
				return block("changed")
			}
		}
		if raw := before[id]; raw != nil {
			o := &Operation{}
			if err := json.Unmarshal(raw, o); err != nil {
				return p, u, err
			}
			o.Version, o.Status = latest+1, o.label()
			step.target = o
			p.Restores = append(p.Restores, *o)
		}
		if locked, err := bookingLocked(ctx, tx, step.current, step.target); err != nil {
			return p, u, err
		} else if locked {
			return block("locked")
		}
		u.operations = append(u.operations, step)
	}
	var closed bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM account WHERE space_id = "+curSpace+
		" AND id = ANY($1) AND closed_at IS NOT NULL)", accounts).Scan(&closed); err != nil {
		return p, u, err
	}
	if closed {
		return block("account_closed")
	}
	if u.openings, err = openingsOf(ctx, tx, seq); err != nil {
		return p, u, err
	}
	if stands, err := s.openingStands(ctx, tx, u.openings); err != nil {
		return p, u, err
	} else if !stands {
		return block("account_changed")
	}
	p.Possible = true
	return p, u, nil
}

// takeBackTrade writes the undo of the action seq under the number next.
func (s *Service) takeBackTrade(ctx context.Context, tx pgx.Tx, next, seq int64) error {
	_, u, err := s.checkTrade(ctx, tx, seq)
	if err != nil {
		return err
	}
	var holdings []uuid.UUID
	for _, step := range u.trades {
		var err error
		switch {
		case step.target == nil:
			holdings = append(holdings, step.current.Holding)
			err = deleteTrade(ctx, tx, step.id)
		case step.current == nil:
			holdings = append(holdings, step.target.Holding)
			err = s.insertTrade(ctx, tx, *step.target)
		default:
			holdings = append(holdings, step.target.Holding)
			err = s.updateTrade(ctx, tx, *step.target)
		}
		if err != nil {
			return err
		}
		if err := recordTrade(ctx, tx, next, "undo", step.current, step.target, seq); err != nil {
			return err
		}
	}
	for _, step := range u.operations {
		if err := s.applyOwned(ctx, tx, next, "undo", step.current, step.target, seq); err != nil {
			return err
		}
	}
	for _, m := range u.openings {
		// A movement entered since may need the earlier day.
		if err := positionsAllow(ctx, tx, m.account, AccountPatch{OpeningDate: &m.before.Date}); err != nil {
			return err
		}
		if err := s.moveOpening(ctx, tx, next, m.account, m.before.Balance, m.before.Date); err != nil {
			return err
		}
	}
	if err := s.checkHeld(ctx, tx, holdings...); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "SET CONSTRAINTS ALL IMMEDIATE")
	return err
}
