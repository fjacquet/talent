package ledger

import (
	"context"
	"errors"
	"slices"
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
	At     time.Time `json:"at"`
	Author string    `json:"author"`
	// Former: the author is no longer a member.
	Former bool       `json:"former,omitempty"`
	Action string     `json:"action"`
	Before *Operation `json:"before,omitempty"`
	After  *Operation `json:"after,omitempty"`
}

// History lists what happened to an operation, newest first.
func (s *Service) History(ctx context.Context, who store.Who, id uuid.UUID) (list []Entry, err error) {
	list = []Entry{}
	err = s.read(ctx, who, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT c.seq, c.at, coalesce(u.name, ''), c.action, c.before, c.after,
			NOT EXISTS (SELECT FROM membership m WHERE m.space_id = c.space_id AND m.user_id = c.author)
			FROM change_log c LEFT JOIN app_user u ON u.id = c.author
			WHERE c.space_id = `+curSpace+` AND c.object = 'operation' AND c.object_id = $1`+s.readable("c")+`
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

// UndoPreview is the next action the caller can take back. Without ActionRef there is none. Reason says
// in general terms why it is not possible.
type UndoPreview struct {
	ActionRef uuid.UUID      `json:"action_ref,omitzero"`
	Action    string         `json:"action,omitempty"`
	Possible  bool           `json:"possible"`
	Reason    string         `json:"reason,omitempty"`
	Operation *UndoOperation `json:"operation,omitempty"`
	// Import is set when the action is an import: the undo takes back all of it, not only Operation.
	Import *UndoneImport `json:"import,omitempty"`
	// Schedule is set when the action is on a series, which goes back with what it wrote.
	Schedule *UndoneSchedule `json:"schedule,omitempty"`
	// Merge is set when the action is a merge.
	Merge *UndoneMerge `json:"merge,omitempty"`
	// Trade is set when the action is on a movement of securities.
	Trade *UndoneTrade `json:"trade,omitempty"`
	// Restores is what will be there after the undo, one per operation; an operation that will
	// disappear is not in it.
	Restores []Operation `json:"restores,omitempty"`
}

// UndoneImport is the import an undo would take back.
type UndoneImport struct {
	ID         uuid.UUID `json:"id"`
	FileName   string    `json:"file_name"`
	Operations int       `json:"operations"`
}

// UndoneSchedule is the series an undo acts on, in short. Action is "create", "update" or "delete".
type UndoneSchedule struct {
	ID     uuid.UUID   `json:"id"`
	Action string      `json:"action"`
	Payee  string      `json:"payee,omitempty"`
	Amount money.Money `json:"amount"`
}

// UndoResult is what an undo left; an operation that it removed is not in it.
type UndoResult struct {
	ActionRef  uuid.UUID   `json:"action_ref"`
	Operations []Operation `json:"operations"`
}

// reversal brings one operation from what it is to what it will be, nil when it will be gone.
type reversal struct {
	current, target *Operation
}

// plan finds the next action to undo, under the number seq. next is the number that write gave: the
// undo is tried under it and taken back, so that the preview and the undo refuse alike, what the checks
// of the database find on a side out of sight included.
//
// An action that nothing can bring back, or that the books would refuse, is passed over for an older
// one; "changed" stays next only when somebody could still make it possible again. last_undoable passes
// over the former. A refusal of the books is for now only, as whoever changed the other side can change
// it back: with nothing older to offer, that action is shown, as "changed".
func (s *Service) plan(ctx context.Context, tx pgx.Tx, next int64) (p UndoPreview, seq int64, steps []reversal, err error) {
	var refused *UndoPreview
	var refusedSeq int64
	var before *int64
	for {
		found, err := s.nextUndoable(ctx, tx, before)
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
				if stuck, err = clearedForGood(ctx, tx, *found); err != nil {
					return p, 0, nil, err
				}
			}
			// Nor can a series come back with a category that is gone.
			for _, side := range []string{"before", "after"} {
				if p.Schedule != nil && !stuck {
					if stuck, err = namesGone(ctx, tx, *found, side); err != nil {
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
		err = translate(s.takeBack(ctx, trial, next, *found, steps))
		if rollback := trial.Rollback(ctx); rollback != nil {
			return p, 0, nil, rollback
		}
		var rule *ErrRule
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
	return UndoPreview{Reason: "nothing"}, 0, nil, nil
}

// confirmedByServer reports that the daily task has confirmed an operation of the action seq since:
// nothing takes that back, so the action can never be undone.
func confirmedByServer(ctx context.Context, tx pgx.Tx, seq int64) (yes bool, err error) {
	err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM change_log mine
		JOIN change_log later ON later.space_id = mine.space_id AND later.object = 'operation'
		  AND later.object_id = mine.object_id AND later.seq > mine.seq AND later.action = 'confirm'
		JOIN change_log run ON run.space_id = later.space_id AND run.seq = later.seq AND run.object = 'schedule'
		  AND run.action = 'run'
		WHERE mine.space_id = `+curSpace+` AND mine.seq = $1 AND mine.object = 'operation')`, seq).Scan(&yes)
	return yes, err
}

// clearedForGood reports that a statement has cleared an operation of the action seq, or of a later
// one still standing, so that the action can never be undone. A statement marks without a new version:
// the mark shows between what one standing action left and what the next one found, or what is there
// now. No undo goes back across that gap, and unmarking by hand is undone to the mark again.
func clearedForGood(ctx context.Context, tx pgx.Tx, seq int64) (yes bool, err error) {
	err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM (
		  SELECT c.after, lead(c.seq) OVER w AS later, lead(c.before->>'cleared_by') OVER w AS found, o.cleared_by
		  FROM change_log c LEFT JOIN operation o ON o.space_id = c.space_id AND o.id = c.object_id
		  WHERE c.space_id = `+curSpace+` AND c.object = 'operation' AND c.seq >= $1 AND c.undoes IS NULL
		    AND c.object_id IN (SELECT object_id FROM change_log WHERE space_id = `+curSpace+`
		      AND seq = $1 AND author = `+curUser+` AND object = 'operation')
		    AND NOT EXISTS (SELECT FROM change_log u WHERE u.space_id = c.space_id AND u.undoes = c.seq AND u.author = c.author)
		  WINDOW w AS (PARTITION BY c.object_id ORDER BY c.seq, c.version, c.after IS NULL DESC)) x
		WHERE x.after IS NOT NULL AND x.after->>'cleared_by' IS NULL
		  AND CASE WHEN x.later IS NULL THEN x.cleared_by IS NOT NULL ELSE x.found IS NOT NULL END)`, seq).Scan(&yes)
	return yes, err
}

// takeBack writes the undo of the action seq under the number next, and runs at once the checks that
// otherwise wait for the commit.
func (s *Service) takeBack(ctx context.Context, tx pgx.Tx, next, seq int64, steps []reversal) error {
	if merge, err := mergeOf(ctx, tx, seq); err != nil {
		return err
	} else if merge != nil {
		return s.takeBackMerge(ctx, tx, next, seq, *merge)
	}
	// An import is taken back in sets: it also leaves bank lines, may have moved an opening, and may
	// have written movements.
	id, moved, err := importOf(ctx, tx, seq)
	if err != nil {
		return err
	}
	if id != nil {
		if err := patient(ctx, tx); err != nil {
			return err
		}
		return s.takeBackImport(ctx, tx, next, seq, *id, moved, steps)
	}
	if yes, err := isTradeAction(ctx, tx, seq); err != nil {
		return err
	} else if yes {
		return s.takeBackTrade(ctx, tx, next, seq)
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
		if err := unlinkAll(ctx, tx, ids); err != nil {
			return err
		}
	}
	for _, step := range steps {
		if err := s.apply(ctx, tx, next, "undo", step.current, step.target, seq); err != nil {
			return err
		}
	}
	if change, err := scheduleChangeOf(ctx, tx, seq); err != nil {
		return err
	} else if change != nil {
		if err := s.takeBackSeries(ctx, tx, next, seq, change); err != nil {
			return err
		}
	}
	for _, l := range links {
		i := slices.IndexFunc(steps, func(step reversal) bool { return step.target != nil && step.target.ID == l.Operation })
		if i < 0 {
			continue
		}
		if err := addLinks(ctx, tx, steps[i].target, l.Lines); err != nil {
			return err
		}
		if err := record(ctx, tx, next, Change{Object: "allocation", ID: uuid.NewV7(), Account: steps[i].target.Account,
			Action: "undo", Undoes: seq, After: l}); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, "SET CONSTRAINTS ALL IMMEDIATE")
	return err
}

// linkedBy are the links that the operations of the action seq had before it.
func linkedBy(ctx context.Context, tx pgx.Tx, seq int64) ([]opLinks, error) {
	rows, err := tx.Query(ctx, "SELECT before FROM change_log WHERE space_id = "+curSpace+
		" AND seq = $1 AND author = "+curUser+" AND object = 'allocation' AND before IS NOT NULL ORDER BY object_id", seq)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[opLinks])
}

// check reads the action seq and checks all of it: one failure blocks the whole.
func (s *Service) check(ctx context.Context, tx pgx.Tx, seq int64) (p UndoPreview, steps []reversal, err error) {
	if other, p, steps, err := s.checkWhole(ctx, tx, seq); other || err != nil {
		return p, steps, err
	}
	done, err := readAction(ctx, tx, seq)
	if err != nil {
		return p, nil, err
	}
	p.Action, p.ActionRef = done.action, done.ref
	change, err := scheduleChangeOf(ctx, tx, seq)
	if err != nil {
		return p, nil, err
	}
	if change != nil {
		p.Schedule = &UndoneSchedule{ID: change.id, Action: change.action, Payee: change.series().Template.Payee,
			Amount: change.series().Template.Amount}
		if len(done.ids) == 0 {
			p.Action = change.action
			if err := tx.QueryRow(ctx, "SELECT action_ref FROM change_log WHERE space_id = "+curSpace+
				" AND seq = $1 AND author = "+curUser+" AND object = 'schedule'", seq).Scan(&p.ActionRef); err != nil {
				return p, nil, err
			}
		}
	}

	block := func(reason string) (UndoPreview, []reversal, error) {
		p.Reason = reason
		return p, nil, nil
	}
	if len(done.ids) > 0 {
		o := done.after[done.ids[0]]
		if o == nil {
			o = done.before[done.ids[0]]
		}
		p.Operation = &UndoOperation{o.ID, o.Account, o.Amount, o.Payee, o.effective()}
	}
	accounts := done.accounts
	if change != nil {
		if reason, err := s.checkSeries(ctx, tx, seq, change); err != nil {
			return p, nil, err
		} else if reason != "" {
			return block(reason)
		}
		accounts = append(accounts, change.series().accounts()...)
	}
	// last_undoable answers only what the caller may still edit: this says it again.
	for _, account := range accounts {
		if err := s.require(ctx, tx, account, LevelEdit); err != nil {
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
		if step.current != nil {
			accounts = append(accounts, step.current.Account)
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
func (s *Service) checkWhole(ctx context.Context, tx pgx.Tx, seq int64) (other bool, p UndoPreview, steps []reversal, err error) {
	if merge, err := mergeOf(ctx, tx, seq); err != nil {
		return false, p, nil, err
	} else if merge != nil {
		p, err = checkMerge(ctx, tx, seq, *merge)
		if p.Merge != nil && p.Merge.Kind == "category" {
			p.Merge.FromNames, p.Merge.IntoNames = s.namesOf(p.Merge.From), s.namesOf(p.Merge.Into)
		}
		return true, p, nil, err
	}
	if id, _, err := importOf(ctx, tx, seq); err != nil {
		return false, p, nil, err
	} else if id != nil {
		p, steps, err = s.checkImport(ctx, tx, seq, *id)
		return true, p, steps, err
	}
	if yes, err := isTradeAction(ctx, tx, seq); err != nil {
		return false, p, nil, err
	} else if yes {
		p, u, err := s.checkTrade(ctx, tx, seq)
		return true, p, u.operations, err
	}
	return false, p, nil, nil
}

// actionDone is what an action replaced and what it left, per operation.
type actionDone struct {
	action        string
	ref           uuid.UUID
	ids, accounts []uuid.UUID
	before, after map[uuid.UUID]*Operation
	versions      map[uuid.UUID]int
}

// readAction reads from the history the caller's own action seq on operations.
func readAction(ctx context.Context, tx pgx.Tx, seq int64) (done actionDone, err error) {
	rows, err := tx.Query(ctx, `SELECT object_id, action, version, before, after, action_ref FROM change_log
		WHERE space_id = `+curSpace+` AND seq = $1 AND author = `+curUser+` AND object = 'operation'
		ORDER BY object_id`, seq)
	if err != nil {
		return done, err
	}
	done.before, done.after, done.versions = map[uuid.UUID]*Operation{}, map[uuid.UUID]*Operation{}, map[uuid.UUID]int{}
	var id uuid.UUID
	var version int
	var b, a *Operation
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
func (s *Service) checkSeries(ctx context.Context, tx pgx.Tx, seq int64, change *scheduleChange) (string, error) {
	stands, err := s.seriesStands(ctx, tx, seq, change)
	if err != nil {
		return "", err
	}
	if !stands {
		return "changed", nil
	}
	if gone, err := namesGone(ctx, tx, seq, "before"); err != nil {
		return "", err
	} else if gone {
		return "changed", nil
	}
	return "", nil
}

// checkCurrent checks one operation of the action against what it is now. It gives the step that starts
// from there and the version to go on from, or why the operation cannot be taken back.
func (s *Service) checkCurrent(ctx context.Context, tx pgx.Tx, id uuid.UUID, done actionDone) (step reversal, now int, reason string, err error) {
	if step.current, err = s.operation(ctx, tx, id); err != nil {
		return step, 0, "", err
	}
	switch {
	case done.after[id] == nil && step.current == nil:
		err = tx.QueryRow(ctx, `SELECT max(version) FROM change_log WHERE space_id = `+curSpace+`
			AND object = 'operation' AND object_id = $1`, id).Scan(&now)
	case done.after[id] != nil && step.current != nil:
		now = step.current.Version
	}
	if err != nil {
		return step, 0, "", err
	}
	if same, err := unchangedSince(ctx, tx, "operation", id, now, done.versions[id]); err != nil {
		return step, 0, "", err
	} else if !same {
		return step, 0, "changed", nil
	}
	if c := step.current; c != nil {
		if c.StatementID != nil {
			return step, 0, "locked", nil
		}
		if clearedSince(c, done.after[id]) {
			return step, 0, "changed", nil
		}
		// The rules of a change: another account of a side of a transfer, or another amount of one
		// whose transfer is complete now, needs edit on both. There was none before (old) when two
		// operations were linked by hand, which 0.8 took out: the history of a server may hold such actions.
		if was, line := done.before[id], c.transferLine(); was != nil && line != nil {
			old := was.transferLine()
			if was.Account != c.Account ||
				c.Transfer.State == "complete" && (old == nil || !sameMoney(&old.Amount, &line.Amount)) {
				both, err := s.editsBoth(ctx, tx, c)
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
func checkBooks(ctx context.Context, tx pgx.Tx, seq int64, done actionDone, accounts []uuid.UUID, steps []reversal) (string, error) {
	var closed bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM account WHERE space_id = "+curSpace+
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
			if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM bank_line WHERE space_id = "+curSpace+" AND id = $1)",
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
			WHERE a.space_id = `+curSpace+` AND a.id = $1 AND a.currency = $2
			AND ($3 = '' OR x.opening_date <= nullif($3, '')::date))`,
			was.Account, was.Amount.Currency, was.BookedOn.text()).Scan(&same)
		if err != nil {
			return "", err
		}
		if !same {
			return "account_changed", nil
		}
	}
	for i, id := range done.ids {
		if locked, err := bookingLocked(ctx, tx, steps[i].current, done.before[id]); err != nil {
			return "", err
		} else if locked {
			return "locked", nil
		}
	}
	return "", nil
}

// restoring completes the steps of done.ids with what each operation goes back to, and adds the removal
// of what a new series has written since. restores is what will be there.
func (s *Service) restoring(ctx context.Context, tx pgx.Tx, change *scheduleChange, done actionDone,
	latest map[uuid.UUID]int, steps []reversal) (all []reversal, restores []Operation, err error) {
	if change != nil && change.before.Series == nil {
		later, err := s.writtenSince(ctx, tx, change, done.ids)
		if err != nil {
			return nil, nil, err
		}
		for _, o := range later {
			steps = append(steps, reversal{current: o})
		}
	}
	for i, id := range done.ids {
		if was := done.before[id]; was != nil {
			o := *was
			o.Version, o.Status = latest[id]+1, o.label()
			steps[i].target = &o
			restores = append(restores, o)
		}
	}
	return steps, restores, nil
}

// clearedSince reports a mark that the action did not leave: a statement clears without a new
// version, and what it cleared is not taken back.
func clearedSince(current, left *Operation) bool {
	return current.ClearedBy != nil && (left == nil || left.ClearedBy == nil)
}

// unchangedSince reports that an object of version current still says what an action left as version
// left: changed and changed back counts as not changed.
func unchangedSince(ctx context.Context, tx pgx.Tx, object string, id uuid.UUID, current, left int) (bool, error) {
	if current == left {
		return true, nil
	}
	effective, err := effectiveVersion(ctx, tx, object, id, current)
	return err == nil && effective == left, err
}

// effectiveVersion follows the undos back: what an undo left is what the action it undid had found, so
// an operation that was changed and changed back counts as not changed. 0 when the history is out of sight.
func effectiveVersion(ctx context.Context, tx pgx.Tx, object string, id uuid.UUID, version int) (int, error) {
	rows, err := tx.Query(ctx, `SELECT seq, version, coalesce(undoes, 0), coalesce((before->>'version')::int, 0)
		FROM change_log WHERE space_id = `+curSpace+` AND object = $2 AND object_id = $1`, id, object)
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

// errDiscard rolls a preview back.
var errDiscard = errors.New("discard")

// NextUndo describes what Undo would take back. It writes nothing.
func (s *Service) NextUndo(ctx context.Context, who store.Who) (p UndoPreview, err error) {
	// For an import, without the lock of the space.
	if found, err := s.nextImport(ctx, who); err != nil || found != nil {
		if found == nil {
			return p, err
		}
		return *found, err
	}
	err = s.write(ctx, who, func(tx pgx.Tx, next int64) (err error) {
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
		return out, invalid("action_ref")
	}
	out = UndoResult{ActionRef: ref, Operations: []Operation{}}
	err = s.write(ctx, who, func(tx pgx.Tx, next int64) error {
		rows, err := tx.Query(ctx, `SELECT DISTINCT object_id FROM change_log WHERE space_id = `+curSpace+`
			AND author = `+curUser+` AND undoes = (SELECT seq FROM change_log WHERE space_id = `+curSpace+`
			AND action_ref = $1 AND author = `+curUser+` LIMIT 1)`, ref)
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
		p, seq, steps, err := s.plan(ctx, tx, next)
		switch {
		case err != nil:
			return err
		case p.ActionRef != ref:
			return conflict("undo_outdated")
		case !p.Possible:
			return conflict("undo_blocked")
		}
		if err := s.takeBack(ctx, tx, next, seq, steps); err != nil {
			return err
		}
		for _, step := range steps {
			if step.target != nil {
				out.Operations = append(out.Operations, *step.target)
			}
		}
		ops := make([]*Operation, len(out.Operations))
		for i := range out.Operations {
			ops[i] = &out.Operations[i]
		}
		return s.decorate(ctx, tx, ops...)
	})
	return out, err
}
