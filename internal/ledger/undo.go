package ledger

import (
	"context"
	"errors"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// The history of the operations, and taking back one's own actions.

// Entry is one action on an operation, as far as the caller sees it: a move to or from an account
// they do not read has only one side.
type Entry struct {
	At     time.Time  `json:"at"`
	Author string     `json:"author"`
	Action string     `json:"action"`
	Before *Operation `json:"before,omitempty"`
	After  *Operation `json:"after,omitempty"`
}

// History lists what happened to an operation, newest first.
func (s *Service) History(ctx context.Context, who store.Who, id uuid.UUID) (list []Entry, err error) {
	list = []Entry{}
	err = s.read(ctx, who, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT c.seq, c.at, coalesce(u.name, ''), c.action, c.before, c.after
			FROM change_log c LEFT JOIN app_user u ON u.id = c.author
			WHERE c.space_id = `+curSpace+` AND c.object = 'operation' AND c.object_id = $1`+s.readable("c")+`
			ORDER BY c.seq DESC`, id)
		if err != nil {
			return err
		}
		var seq, last int64
		var e Entry
		_, err = pgx.ForEachRow(rows, []any{&seq, &e.At, &e.Author, &e.Action, &e.Before, &e.After}, func() error {
			e.At = e.At.UTC()
			// Both sides of a move that the caller sees are one action.
			if n := len(list); n > 0 && seq == last {
				if e.Before != nil {
					list[n-1].Before = e.Before
				}
				if e.After != nil {
					list[n-1].After = e.After
				}
			} else {
				list = append(list, e)
			}
			last, e = seq, Entry{}
			return nil
		})
		if err != nil {
			return err
		}
		var ops []*Operation
		for _, e := range list {
			for _, o := range []*Operation{e.Before, e.After} {
				if o != nil {
					ops = append(ops, o)
				}
			}
		}
		if len(list) > 0 {
			return s.decorate(ctx, tx, ops...)
		}
		_, err = s.visible(ctx, tx, id, LevelRead)
		return err
	})
	return list, err
}

// UndoOperation is the operation an undo acts on, in short.
type UndoOperation struct {
	ID      uuid.UUID   `json:"id"`
	Account uuid.UUID   `json:"account_id"`
	Amount  money.Money `json:"amount"`
	Payee   string      `json:"payee,omitempty"`
	Date    Date        `json:"date"`
}

// UndoPreview is the next action the caller can take back. Without Seq there is none. Reason says in
// general terms why it is not possible.
type UndoPreview struct {
	Seq       int64          `json:"seq,omitempty"`
	Action    string         `json:"action,omitempty"`
	Possible  bool           `json:"possible"`
	Reason    string         `json:"reason,omitempty"`
	Operation *UndoOperation `json:"operation,omitempty"`
	// Restores is what will be there after the undo, one per operation; an operation that will
	// disappear is not in it.
	Restores []Operation `json:"restores,omitempty"`
}

// UndoResult is what an undo left; an operation that it removed is not in it.
type UndoResult struct {
	Seq        int64       `json:"seq"`
	Operations []Operation `json:"operations"`
}

// reversal brings one operation from what it is to what it will be, nil when it will be gone.
type reversal struct {
	current, target *Operation
}

// plan finds the next action to undo and checks all of it: one failure blocks the whole.
func (s *Service) plan(ctx context.Context, tx pgx.Tx) (p UndoPreview, steps []reversal, err error) {
	var next *int64
	if err := tx.QueryRow(ctx, "SELECT last_undoable()").Scan(&next); err != nil {
		return p, nil, err
	}
	if next == nil {
		return UndoPreview{Reason: "nothing"}, nil, nil
	}
	p.Seq = *next

	rows, err := tx.Query(ctx, `SELECT object_id, action, version, before, after FROM change_log
		WHERE space_id = `+curSpace+` AND seq = $1 AND author = `+curUser+` AND object = 'operation'
		ORDER BY object_id`, p.Seq)
	if err != nil {
		return p, nil, err
	}
	// What the action replaced and what it left, per operation.
	before, after, versions := map[uuid.UUID]*Operation{}, map[uuid.UUID]*Operation{}, map[uuid.UUID]int{}
	var ids, accounts []uuid.UUID
	var id uuid.UUID
	var version int
	var b, a *Operation
	_, err = pgx.ForEachRow(rows, []any{&id, &p.Action, &version, &b, &a}, func() error {
		if _, ok := versions[id]; !ok {
			ids = append(ids, id)
		}
		versions[id] = version
		if b != nil {
			before[id], accounts = b, append(accounts, b.Account)
		}
		if a != nil {
			after[id], accounts = a, append(accounts, a.Account)
		}
		b, a = nil, nil
		return nil
	})
	if err != nil {
		return p, nil, err
	}

	block := func(reason string) (UndoPreview, []reversal, error) {
		p.Reason = reason
		return p, nil, nil
	}
	o := after[ids[0]]
	if o == nil {
		o = before[ids[0]]
	}
	p.Operation = &UndoOperation{o.ID, o.Account, o.Amount, o.Payee, o.effective()}
	// last_undoable answers only what the caller may still edit: this says it again.
	for _, account := range accounts {
		if err := s.require(ctx, tx, account, LevelEdit); err != nil {
			return p, nil, err
		}
	}

	// latest is the version to go on from, for an operation that is gone.
	latest := map[uuid.UUID]int{}
	for _, id := range ids {
		var step reversal
		if step.current, err = s.operation(ctx, tx, id); err != nil {
			return p, nil, err
		}
		now := 0
		switch {
		case after[id] == nil && step.current == nil:
			err = tx.QueryRow(ctx, `SELECT max(version) FROM change_log WHERE space_id = `+curSpace+`
				AND object = 'operation' AND object_id = $1`, id).Scan(&now)
			latest[id] = now
		case after[id] != nil && step.current != nil:
			now = step.current.Version
			latest[id] = now
		}
		if err != nil {
			return p, nil, err
		}
		if now != 0 {
			if now, err = effectiveVersion(ctx, tx, id, now); err != nil {
				return p, nil, err
			}
		}
		if now != versions[id] {
			return block("changed")
		}
		if c := step.current; c != nil {
			if c.StatementID != nil {
				return block("locked")
			}
			accounts = append(accounts, c.Account)
			// The rules of a change: another account of a side of a transfer, or another amount of one
			// whose transfer is complete now, needs edit on both.
			if was, line := before[id], c.transferLine(); was != nil && line != nil {
				old := was.transferLine()
				if was.Account != c.Account ||
					c.Transfer.State == "complete" && (old == nil || !sameMoney(&old.Amount, &line.Amount)) {
					both, err := s.editsBoth(ctx, tx, c)
					if err != nil {
						return p, nil, err
					}
					if !both {
						return block("changed")
					}
				}
			}
		}
		steps = append(steps, step)
	}

	var closed bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM account WHERE space_id = "+curSpace+
		" AND id = ANY($1) AND closed_at IS NOT NULL)", accounts).Scan(&closed); err != nil {
		return p, nil, err
	}
	if closed {
		return block("account_closed")
	}
	for _, id := range ids {
		was := before[id]
		if was == nil {
			continue
		}
		var same bool
		err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM account a JOIN account_private x
			ON (x.space_id, x.account_id) = (a.space_id, a.id)
			WHERE a.space_id = `+curSpace+` AND a.id = $1 AND a.currency = $2
			AND ($3 = '' OR x.opening_date <= nullif($3, '')::date))`,
			was.Account, was.Amount.Currency, was.BookedOn.text()).Scan(&same)
		if err != nil {
			return p, nil, err
		}
		if !same {
			return block("account_changed")
		}
		for _, l := range was.Splits {
			if l.Category == nil {
				continue
			}
			if _, err := category(ctx, tx, *l.Category); errors.Is(err, ErrNotFound) {
				return block("category_missing")
			} else if err != nil {
				return p, nil, err
			}
		}
	}
	p.Possible = true
	for i, id := range ids {
		if was := before[id]; was != nil {
			o := *was
			o.Version, o.Status = latest[id]+1, o.label()
			steps[i].target = &o
			p.Restores = append(p.Restores, o)
		}
	}
	return p, steps, nil
}

// effectiveVersion follows the undos back: what an undo left is what the action it undid had found, so
// an operation that was changed and changed back counts as not changed. 0 when the history is out of sight.
func effectiveVersion(ctx context.Context, tx pgx.Tx, id uuid.UUID, version int) (int, error) {
	rows, err := tx.Query(ctx, `SELECT seq, version, coalesce(undoes, 0), coalesce((before->>'version')::int, 0)
		FROM change_log WHERE space_id = `+curSpace+` AND object = 'operation' AND object_id = $1`, id)
	if err != nil {
		return 0, err
	}
	undid, found := map[int]int64{}, map[int64]int{}
	var seq, undoes int64
	var v, was int
	_, err = pgx.ForEachRow(rows, []any{&seq, &v, &undoes, &was}, func() error {
		undid[v] = undoes
		if was > 0 {
			found[seq] = was
		}
		return nil
	})
	// Each step goes to an older version.
	for err == nil && undid[version] != 0 {
		was, ok := found[undid[version]]
		if !ok || was >= version {
			return 0, nil
		}
		version = was
	}
	return version, err
}

// NextUndo describes what Undo would take back.
func (s *Service) NextUndo(ctx context.Context, who store.Who) (p UndoPreview, err error) {
	err = s.read(ctx, who, func(tx pgx.Tx) (err error) {
		p, _, err = s.plan(ctx, tx)
		return err
	})
	return p, err
}

// Undo takes back the caller's action seq, which must be the next one: nobody undoes something other
// than what they saw. Sent again, it answers as done and writes nothing.
func (s *Service) Undo(ctx context.Context, who store.Who, seq int64) (out UndoResult, err error) {
	if seq <= 0 {
		return out, invalid("seq")
	}
	out = UndoResult{Seq: seq, Operations: []Operation{}}
	err = s.write(ctx, who, func(tx pgx.Tx, next int64) error {
		rows, err := tx.Query(ctx, `SELECT DISTINCT object_id FROM change_log WHERE space_id = `+curSpace+`
			AND undoes = $1 AND author = `+curUser, seq)
		if err != nil {
			return err
		}
		done, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return err
		}
		if len(done) > 0 {
			out.Operations, err = s.operations(ctx, tx, done)
			return err
		}
		p, steps, err := s.plan(ctx, tx)
		switch {
		case err != nil:
			return err
		case p.Seq != seq:
			return conflict("undo_outdated")
		case !p.Possible:
			return conflict("undo_blocked")
		}
		for _, step := range steps {
			if err := s.apply(ctx, tx, next, "undo", step.current, step.target, seq); err != nil {
				return err
			}
			if step.target != nil {
				out.Operations = append(out.Operations, *step.target)
			}
		}
		for i := range out.Operations {
			if err := s.decorate(ctx, tx, &out.Operations[i]); err != nil {
				return err
			}
		}
		return nil
	})
	// What the checks did not foresee and the books refuse is a block like any other.
	var rule *ErrRule
	if errors.As(err, &rule) && rule.Field == "" {
		err = conflict("undo_blocked")
	}
	return out, err
}
