package ledger

import (
	"context"
	"errors"
	"slices"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/imports"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/plan"
	"github.com/fjacquet/talent/internal/ledger/securities"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// The history of the operations, and taking back one's own actions.

// Entry is one action on an operation, as far as the caller sees it: a move to or from an account
// they do not read has only one side.
type Entry struct {
	At     time.Time `json:"at"`
	Author string    `json:"author"`
	// Former: the author is no longer a member.
	Former bool               `json:"former,omitempty"`
	Action string             `json:"action"`
	Before *entries.Operation `json:"before,omitempty"`
	After  *entries.Operation `json:"after,omitempty"`
}

// History lists what happened to an operation, newest first.
func (s *Service) History(ctx context.Context, who store.Who, id uuid.UUID) (list []Entry, err error) {
	list = []Entry{}
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT c.seq, c.at, coalesce(u.name, ''), c.action, c.before, c.after,
			NOT EXISTS (SELECT FROM membership m WHERE m.space_id = c.space_id AND m.user_id = c.author)
			FROM change_log c LEFT JOIN app_user u ON u.id = c.author
			WHERE c.space_id = `+base.CurSpace+` AND c.object = 'operation' AND c.object_id = $1`+s.db.Readable("c")+`
			ORDER BY c.seq DESC`, id)
		if err != nil {
			return err
		}
		var seq, last int64
		var e Entry
		_, err = pgx.ForEachRow(rows, []any{&seq, &e.At, &e.Author, &e.Action, &e.Before, &e.After, &e.Former}, func() error {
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
		var ops []*entries.Operation
		for _, e := range list {
			for _, o := range []*entries.Operation{e.Before, e.After} {
				if o != nil {
					ops = append(ops, o)
				}
			}
		}
		if len(list) > 0 {
			return s.Entries.DecorateTx(ctx, tx, ops...)
		}
		_, err = s.Entries.VisibleTx(ctx, tx, id, terms.LevelRead)
		return err
	})
	return list, err
}

// UndoResult is what an undo left; an operation that it removed is not in it.
type UndoResult struct {
	ActionRef  uuid.UUID           `json:"action_ref"`
	Operations []entries.Operation `json:"operations"`
}

// plan finds the next action to undo, under the number seq. next is the number that write gave: the
// undo is tried under it and taken back, so that the preview and the undo refuse alike, what the checks
// of the database find on a side out of sight included.
//
// An action that nothing can bring back, or that the books would refuse, is passed over for an older
// one; "changed" stays next only when somebody could still make it possible again. last_undoable passes
// over the former. A refusal of the books is for now only, as whoever changed the other side can change
// it back: with nothing older to offer, that action is shown, as "changed".
func (s *Service) plan(ctx context.Context, tx pgx.Tx, next int64) (p entries.UndoPreview, seq int64, steps []entries.Reversal, err error) {
	var refused *entries.UndoPreview
	var refusedSeq int64
	var before *int64
	for {
		found, err := s.Plan.NextUndoableTx(ctx, tx, before)
		if err != nil {
			return p, 0, nil, err
		}
		if found == nil {
			break
		}
		p, steps, err = s.check(ctx, tx, *found)
		// What an undo cannot bring back to a holding that is gone never will be.
		if err == nil && p.Reason == "gone" {
			before = found
			continue
		}
		// A merge, or what the server has since confirmed or a statement cleared, that nobody can take
		// back any more.
		stuck := p.Merge != nil
		if err == nil && !stuck && !p.Possible && p.Reason == "changed" {
			if stuck, err = confirmedByServer(ctx, tx, *found); err != nil {
				return p, 0, nil, err
			}
			if !stuck {
				if stuck, err = entries.ClearedForGoodTx(ctx, tx, *found); err != nil {
					return p, 0, nil, err
				}
			}
			// Nor can a series come back with a category that is gone.
			for _, side := range []string{"before", "after"} {
				if p.Schedule != nil && !stuck {
					if stuck, err = plan.NamesGoneTx(ctx, tx, *found, side); err != nil {
						return p, 0, nil, err
					}
				}
			}
		}
		if err == nil && stuck && !p.Possible {
			if refused == nil {
				first := p
				refused, refusedSeq = &first, *found
			}
			before = found
			continue
		}
		if err != nil || !p.Possible {
			return p, *found, nil, err
		}
		// An import is not tried: what it would cost is the undo itself.
		if p.Import != nil || p.Merge != nil {
			return p, *found, steps, nil
		}
		trial, err := tx.Begin(ctx)
		if err != nil {
			return p, 0, nil, err
		}
		err = base.Translate(s.takeBack(ctx, trial, next, *found, steps))
		if rollback := trial.Rollback(ctx); rollback != nil {
			return p, 0, nil, rollback
		}
		var rule *terms.ErrRule
		switch {
		case err == nil:
			return p, *found, steps, nil
		case !errors.As(err, &rule) || rule.Field != "":
			return p, 0, nil, err
		}
		if refused == nil {
			p.Possible, p.Reason, p.Restores = false, "changed", nil
			first := p
			refused, refusedSeq = &first, *found
		}
		before = found
	}
	if refused != nil {
		return *refused, refusedSeq, nil, nil
	}
	return entries.UndoPreview{Reason: "nothing"}, 0, nil, nil
}

// confirmedByServer reports that the daily task has confirmed an operation of the action seq since:
// nothing takes that back, so the action can never be undone.
func confirmedByServer(ctx context.Context, tx pgx.Tx, seq int64) (yes bool, err error) {
	err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM change_log mine
		JOIN change_log later ON later.space_id = mine.space_id AND later.object = 'operation'
		  AND later.object_id = mine.object_id AND later.seq > mine.seq AND later.action = 'confirm'
		JOIN change_log run ON run.space_id = later.space_id AND run.seq = later.seq AND run.object = 'schedule'
		  AND run.action = 'run'
		WHERE mine.space_id = `+base.CurSpace+` AND mine.seq = $1 AND mine.object = 'operation')`, seq).Scan(&yes)
	return yes, err
}

// takeBack writes the undo of the action seq under the number next, and runs at once the checks that
// otherwise wait for the commit.
func (s *Service) takeBack(ctx context.Context, tx pgx.Tx, next, seq int64, steps []entries.Reversal) error {
	if merge, err := mergeOf(ctx, tx, seq); err != nil {
		return err
	} else if merge != nil {
		return s.takeBackMerge(ctx, tx, next, seq, *merge)
	}
	// An import is taken back in sets: it also leaves bank lines, may have moved an opening, and may
	// have written movements.
	id, moved, err := imports.ImportOfTx(ctx, tx, seq)
	if err != nil {
		return err
	}
	if id != nil {
		if err := imports.PatientTx(ctx, tx); err != nil {
			return err
		}
		return s.Imports.TakeBackImportTx(ctx, tx, next, seq, *id, moved, steps)
	}
	if yes, err := securities.IsTradeActionTx(ctx, tx, seq); err != nil {
		return err
	} else if yes {
		return s.Securities.TakeBackTradeTx(ctx, tx, next, seq)
	}
	// The links of the action leave, and those it found come back once the operations are as they were.
	links, err := linkedBy(ctx, tx, seq)
	if err != nil {
		return err
	}
	ids := make([]uuid.UUID, len(links))
	for i, l := range links {
		ids[i] = l.Operation
	}
	if len(ids) > 0 {
		if err := entries.UnlinkAllTx(ctx, tx, ids); err != nil {
			return err
		}
	}
	for _, step := range steps {
		if err := s.Entries.ApplyTx(ctx, tx, next, "undo", step.Current, step.Target, seq); err != nil {
			return err
		}
	}
	if change, err := plan.ScheduleChangeOfTx(ctx, tx, seq); err != nil {
		return err
	} else if change != nil {
		if err := s.Plan.TakeBackSeriesTx(ctx, tx, next, seq, change); err != nil {
			return err
		}
	}
	for _, l := range links {
		i := slices.IndexFunc(steps, func(step entries.Reversal) bool { return step.Target != nil && step.Target.ID == l.Operation })
		if i < 0 {
			continue
		}
		if err := entries.AddLinksTx(ctx, tx, steps[i].Target, l.Lines); err != nil {
			return err
		}
		if err := base.Record(ctx, tx, next, base.Change{Object: "allocation", ID: uuid.NewV7(), Account: steps[i].Target.Account,
			Action: "undo", Undoes: seq, After: l}); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, "SET CONSTRAINTS ALL IMMEDIATE")
	return err
}

// linkedBy are the links that the operations of the action seq had before it.
func linkedBy(ctx context.Context, tx pgx.Tx, seq int64) ([]entries.OpLinks, error) {
	rows, err := tx.Query(ctx, "SELECT before FROM change_log WHERE space_id = "+base.CurSpace+
		" AND seq = $1 AND author = "+base.CurUser+" AND object = 'allocation' AND before IS NOT NULL ORDER BY object_id", seq)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[entries.OpLinks])
}

// check reads the action seq and checks all of it: one failure blocks the whole.
func (s *Service) check(ctx context.Context, tx pgx.Tx, seq int64) (p entries.UndoPreview, steps []entries.Reversal, err error) {
	if other, p, steps, err := s.checkWhole(ctx, tx, seq); other || err != nil {
		return p, steps, err
	}
	done, err := readAction(ctx, tx, seq)
	if err != nil {
		return p, nil, err
	}
	p.Action, p.ActionRef = done.action, done.ref
	change, err := plan.ScheduleChangeOfTx(ctx, tx, seq)
	if err != nil {
		return p, nil, err
	}
	if change != nil {
		p.Schedule = &entries.UndoneSchedule{ID: change.ID, Action: change.Action, Payee: change.Series().Template.Payee,
			Amount: change.Series().Template.Amount}
		if len(done.ids) == 0 {
			p.Action = change.Action
			if err := tx.QueryRow(ctx, "SELECT action_ref FROM change_log WHERE space_id = "+base.CurSpace+
				" AND seq = $1 AND author = "+base.CurUser+" AND object = 'schedule'", seq).Scan(&p.ActionRef); err != nil {
				return p, nil, err
			}
		}
	}

	block := func(reason string) (entries.UndoPreview, []entries.Reversal, error) {
		p.Reason = reason
		return p, nil, nil
	}
	if len(done.ids) > 0 {
		o := done.after[done.ids[0]]
		if o == nil {
			o = done.before[done.ids[0]]
		}
		p.Operation = &entries.UndoOperation{ID: o.ID, Account: o.Account, Amount: o.Amount, Payee: o.Payee, Date: o.Effective()}
	}
	accounts := done.accounts
	if change != nil {
		if reason, err := s.checkSeries(ctx, tx, seq, change); err != nil {
			return p, nil, err
		} else if reason != "" {
			return block(reason)
		}
		accounts = append(accounts, change.Series().Accounts()...)
	}
	// last_undoable answers only what the caller may still edit: this says it again.
	for _, account := range accounts {
		if err := s.db.Require(ctx, tx, account, terms.LevelEdit); err != nil {
			return p, nil, err
		}
	}

	// latest is the version to go on from, for an operation that is gone.
	latest := map[uuid.UUID]int{}
	for _, id := range done.ids {
		step, now, reason, err := s.checkCurrent(ctx, tx, id, done)
		if err != nil {
			return p, nil, err
		}
		if reason != "" {
			return block(reason)
		}
		latest[id] = now
		if step.Current != nil {
			accounts = append(accounts, step.Current.Account)
		}
		steps = append(steps, step)
	}

	if reason, err := checkBooks(ctx, tx, seq, done, accounts, steps); err != nil {
		return p, nil, err
	} else if reason != "" {
		return block(reason)
	}
	p.Possible = true
	steps, p.Restores, err = s.restoring(ctx, tx, change, done, latest, steps)
	if err != nil {
		return p, nil, err
	}
	return p, steps, nil
}

// checkWhole checks a merge, an import or a movement of securities, which are not taken back operation
// by operation. other is false when the action seq is none of them.
func (s *Service) checkWhole(ctx context.Context, tx pgx.Tx, seq int64) (other bool, p entries.UndoPreview, steps []entries.Reversal, err error) {
	if merge, err := mergeOf(ctx, tx, seq); err != nil {
		return false, p, nil, err
	} else if merge != nil {
		p, err = checkMerge(ctx, tx, seq, *merge)
		if p.Merge != nil && p.Merge.Kind == "category" {
			p.Merge.FromNames, p.Merge.IntoNames = s.Names.NamesOf(p.Merge.From), s.Names.NamesOf(p.Merge.Into)
		}
		return true, p, nil, err
	}
	if id, _, err := imports.ImportOfTx(ctx, tx, seq); err != nil {
		return false, p, nil, err
	} else if id != nil {
		p, steps, err = s.Imports.CheckImportTx(ctx, tx, seq, *id)
		return true, p, steps, err
	}
	if yes, err := securities.IsTradeActionTx(ctx, tx, seq); err != nil {
		return false, p, nil, err
	} else if yes {
		p, u, err := s.Securities.CheckTradeTx(ctx, tx, seq)
		return true, p, u.Operations, err
	}
	return false, p, nil, nil
}

// actionDone is what an action replaced and what it left, per operation.
type actionDone struct {
	action        string
	ref           uuid.UUID
	ids, accounts []uuid.UUID
	before, after map[uuid.UUID]*entries.Operation
	versions      map[uuid.UUID]int
}

// readAction reads from the history the caller's own action seq on operations.
func readAction(ctx context.Context, tx pgx.Tx, seq int64) (done actionDone, err error) {
	rows, err := tx.Query(ctx, `SELECT object_id, action, version, before, after, action_ref FROM change_log
		WHERE space_id = `+base.CurSpace+` AND seq = $1 AND author = `+base.CurUser+` AND object = 'operation'
		ORDER BY object_id`, seq)
	if err != nil {
		return done, err
	}
	done.before, done.after, done.versions = map[uuid.UUID]*entries.Operation{}, map[uuid.UUID]*entries.Operation{}, map[uuid.UUID]int{}
	var id uuid.UUID
	var version int
	var b, a *entries.Operation
	_, err = pgx.ForEachRow(rows, []any{&id, &done.action, &version, &b, &a, &done.ref}, func() error {
		if _, ok := done.versions[id]; !ok {
			done.ids = append(done.ids, id)
		}
		done.versions[id] = version
		if b != nil {
			done.before[id], done.accounts = b, append(done.accounts, b.Account)
		}
		if a != nil {
			done.after[id], done.accounts = a, append(done.accounts, a.Account)
		}
		b, a = nil, nil
		return nil
	})
	return done, err
}

// checkSeries gives why the series cannot go back to what it was before the action seq, or "".
func (s *Service) checkSeries(ctx context.Context, tx pgx.Tx, seq int64, change *plan.ScheduleChange) (string, error) {
	stands, err := s.Plan.SeriesStandsTx(ctx, tx, seq, change)
	if err != nil {
		return "", err
	}
	if !stands {
		return "changed", nil
	}
	if gone, err := plan.NamesGoneTx(ctx, tx, seq, "before"); err != nil {
		return "", err
	} else if gone {
		return "changed", nil
	}
	return "", nil
}

// checkCurrent checks one operation of the action against what it is now. It gives the step that starts
// from there and the version to go on from, or why the operation cannot be taken back.
func (s *Service) checkCurrent(ctx context.Context, tx pgx.Tx, id uuid.UUID, done actionDone) (step entries.Reversal, now int, reason string, err error) {
	if step.Current, err = s.Entries.OperationTx(ctx, tx, id); err != nil {
		return step, 0, "", err
	}
	switch {
	case done.after[id] == nil && step.Current == nil:
		err = tx.QueryRow(ctx, `SELECT max(version) FROM change_log WHERE space_id = `+base.CurSpace+`
			AND object = 'operation' AND object_id = $1`, id).Scan(&now)
	case done.after[id] != nil && step.Current != nil:
		now = step.Current.Version
	}
	if err != nil {
		return step, 0, "", err
	}
	if same, err := entries.UnchangedSinceTx(ctx, tx, "operation", id, now, done.versions[id]); err != nil {
		return step, 0, "", err
	} else if !same {
		return step, 0, "changed", nil
	}
	if c := step.Current; c != nil {
		if c.StatementID != nil {
			return step, 0, "locked", nil
		}
		if entries.ClearedSince(c, done.after[id]) {
			return step, 0, "changed", nil
		}
		// The rules of a change: another account of a side of a transfer, or another amount of one
		// whose transfer is complete now, needs edit on both. There was none before (old) when two
		// operations were linked by hand, which 0.8 took out: the history of a server may hold such actions.
		if was, line := done.before[id], c.TransferLine(); was != nil && line != nil {
			old := was.TransferLine()
			if was.Account != c.Account ||
				c.Transfer.State == "complete" && (old == nil || !base.SameMoney(&old.Amount, &line.Amount)) {
				both, err := s.Entries.EditsBothTx(ctx, tx, c)
				if err != nil {
					return step, 0, "", err
				}
				if !both {
					return step, 0, "changed", nil
				}
			}
		}
	}
	return step, now, "", nil
}

// checkBooks checks what the operations would come back to: accounts, bank lines and dates. It gives
// why they cannot, or "". steps are those of done.ids, in the same order.
func checkBooks(ctx context.Context, tx pgx.Tx, seq int64, done actionDone, accounts []uuid.UUID, steps []entries.Reversal) (string, error) {
	var closed bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM account WHERE space_id = "+base.CurSpace+
		" AND id = ANY($1) AND closed_at IS NOT NULL)", accounts).Scan(&closed); err != nil {
		return "", err
	}
	if closed {
		return "account_closed", nil
	}
	// A line that its import took back cannot be linked again.
	links, err := linkedBy(ctx, tx, seq)
	if err != nil {
		return "", err
	}
	for _, l := range links {
		for _, x := range l.Lines {
			var there bool
			if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM bank_line WHERE space_id = "+base.CurSpace+" AND id = $1)",
				x.Line).Scan(&there); err != nil {
				return "", err
			}
			if !there {
				return "changed", nil
			}
		}
	}
	for _, id := range done.ids {
		was := done.before[id]
		if was == nil {
			continue
		}
		var same bool
		err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM account a JOIN account_private x
			ON (x.space_id, x.account_id) = (a.space_id, a.id)
			WHERE a.space_id = `+base.CurSpace+` AND a.id = $1 AND a.currency = $2
			AND ($3 = '' OR x.opening_date <= nullif($3, '')::date))`,
			was.Account, was.Amount.Currency, was.BookedOn.Text()).Scan(&same)
		if err != nil {
			return "", err
		}
		if !same {
			return "account_changed", nil
		}
	}
	for i, id := range done.ids {
		if locked, err := entries.BookingLockedTx(ctx, tx, steps[i].Current, done.before[id]); err != nil {
			return "", err
		} else if locked {
			return "locked", nil
		}
	}
	return "", nil
}

// restoring completes the steps of done.ids with what each operation goes back to, and adds the removal
// of what a new series has written since. restores is what will be there.
func (s *Service) restoring(ctx context.Context, tx pgx.Tx, change *plan.ScheduleChange, done actionDone,
	latest map[uuid.UUID]int, steps []entries.Reversal) (all []entries.Reversal, restores []entries.Operation, err error) {
	if change != nil && change.Before.Series == nil {
		later, err := s.Plan.WrittenSinceTx(ctx, tx, change, done.ids)
		if err != nil {
			return nil, nil, err
		}
		for _, o := range later {
			steps = append(steps, entries.Reversal{Current: o})
		}
	}
	for i, id := range done.ids {
		if was := done.before[id]; was != nil {
			o := *was
			o.Version, o.Status = latest[id]+1, o.Label()
			steps[i].Target = &o
			restores = append(restores, o)
		}
	}
	return steps, restores, nil
}

// errDiscard rolls a preview back.
var errDiscard = errors.New("discard")

// NextUndo describes what Undo would take back. It writes nothing.
func (s *Service) NextUndo(ctx context.Context, who store.Who) (p entries.UndoPreview, err error) {
	// For an import, without the lock of the space.
	if found, err := s.Imports.NextImport(ctx, who); err != nil || found != nil {
		if found == nil {
			return p, err
		}
		return *found, err
	}
	err = s.db.Write(ctx, who, func(tx pgx.Tx, next int64) (err error) {
		if p, _, _, err = s.plan(ctx, tx, next); err != nil {
			return err
		}
		return errDiscard
	})
	if errors.Is(err, errDiscard) {
		err = nil
	}
	return p, err
}

// Undo takes back the caller's action ref, which must be the next one: nobody undoes something other
// than what they saw. Sent again, it answers as done and writes nothing.
func (s *Service) Undo(ctx context.Context, who store.Who, ref uuid.UUID) (out UndoResult, err error) {
	if ref == uuid.Nil() {
		return out, base.Invalid("action_ref")
	}
	out = UndoResult{ActionRef: ref, Operations: []entries.Operation{}}
	err = s.db.Write(ctx, who, func(tx pgx.Tx, next int64) error {
		rows, err := tx.Query(ctx, `SELECT DISTINCT object_id FROM change_log WHERE space_id = `+base.CurSpace+`
			AND author = `+base.CurUser+` AND undoes = (SELECT seq FROM change_log WHERE space_id = `+base.CurSpace+`
			AND action_ref = $1 AND author = `+base.CurUser+` LIMIT 1)`, ref)
		if err != nil {
			return err
		}
		done, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return err
		}
		if len(done) > 0 {
			out.Operations, err = s.Entries.OperationsTx(ctx, tx, done)
			return err
		}
		p, seq, steps, err := s.plan(ctx, tx, next)
		switch {
		case err != nil:
			return err
		case p.ActionRef != ref:
			return base.Conflict("undo_outdated")
		case !p.Possible:
			return base.Conflict("undo_blocked")
		}
		if err := s.takeBack(ctx, tx, next, seq, steps); err != nil {
			return err
		}
		for _, step := range steps {
			if step.Target != nil {
				out.Operations = append(out.Operations, *step.Target)
			}
		}
		ops := make([]*entries.Operation, len(out.Operations))
		for i := range out.Operations {
			ops[i] = &out.Operations[i]
		}
		return s.Entries.DecorateTx(ctx, tx, ops...)
	})
	return out, err
}
