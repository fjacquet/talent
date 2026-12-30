package plan

// « Défaire » for a series: the change of the series is taken back with the operations it wrote.

import (
	"cmp"
	"context"
	json "encoding/json/v2"
	"errors"
	"slices"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/jackc/pgx/v5"
)

// ScheduleChange is what the action seq of the caller did to a series.
type ScheduleChange struct {
	// ID is the series that the action changed.
	ID uuid.UUID
	// Action is what was done to the series.
	Action string
	// Before is the series as it was.
	Before, after seriesState
}

// ScheduleChangeOfTx is what the action seq of the caller did to a series; nil when it did nothing. It reads
// only what the caller wrote: there is nothing to check first.
func ScheduleChangeOfTx(ctx context.Context, tx pgx.Tx, seq int64) (*ScheduleChange, error) {
	var c ScheduleChange
	err := tx.QueryRow(ctx, "SELECT object_id, action, before, after FROM change_log WHERE space_id = "+base.CurSpace+
		" AND seq = $1 AND author = "+base.CurUser+" AND object = 'schedule'", seq).Scan(&c.ID, &c.Action, &c.Before, &c.after)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &c, nil
}

// Series is the series of the change, as it is after it or as it was before.
func (c *ScheduleChange) Series() *Series {
	if c.after.Series != nil {
		return c.after.Series
	}
	return c.Before.Series
}

// NextUndoableTx is the number of the caller's next action to take back, older than before when given.
// last_undoable knows the operations and the merges; a change of a series that wrote no operation is found
// here, and what the daily task did in somebody's name is nobody's to take back. It passes over a change of a
// series on an account that the caller may not edit, and checks nothing else: the number it gives is no
// permission to undo.
func (s *Service) NextUndoableTx(ctx context.Context, tx pgx.Tx, before *int64) (*int64, error) {
	for {
		var found *int64
		if err := tx.QueryRow(ctx, `SELECT greatest(last_undoable($1), (SELECT max(c.seq) FROM change_log c
			WHERE c.space_id = `+base.CurSpace+` AND c.author = `+base.CurUser+` AND c.object = 'schedule' AND c.undoes IS NULL
			AND ($1::bigint IS NULL OR c.seq < $1) AND NOT EXISTS (SELECT FROM change_log u
				WHERE u.space_id = c.space_id AND u.undoes = c.seq AND u.author = c.author)))`, before).Scan(&found); err != nil || found == nil {
			return nil, err
		}
		change, err := ScheduleChangeOfTx(ctx, tx, *found)
		if err != nil || change == nil {
			return found, err
		}
		if change.Action != "run" {
			reach := true
			for _, account := range change.Series().Accounts() {
				ok, err := s.entries.CanEditTx(ctx, tx, account)
				if err != nil {
					return nil, err
				}
				reach = reach && ok
			}
			if reach {
				return found, nil
			}
		}
		before = found
	}
}

// SeriesStandsTx reports that the series still says what the change seq left, and that no other member has
// changed it since. Its number and the days it has got to may have moved, by a later change that was itself
// taken back. It checks no right: c must come from ScheduleChangeOfTx.
func (s *Service) SeriesStandsTx(ctx context.Context, tx pgx.Tx, seq int64, c *ScheduleChange) (bool, error) {
	// What they wrote may read the same, or differ only where a category has gone since.
	var others bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM change_log o WHERE o.space_id = `+base.CurSpace+`
		AND o.object = 'schedule' AND o.object_id = $1 AND o.seq > $2 AND o.author <> `+base.CurUser+`
		AND o.action <> 'run' AND o.undoes IS NULL AND NOT EXISTS (SELECT FROM change_log u
		  WHERE u.space_id = o.space_id AND u.undoes = o.seq))`, c.ID, seq).Scan(&others); err != nil || others {
		return false, err
	}
	list, err := s.LoadSeriesTx(ctx, tx, c.ID)
	if err != nil {
		return false, err
	}
	if c.after.Series == nil {
		return len(list) == 0, nil
	}
	if len(list) != 1 {
		return false, nil
	}
	// A category that is gone was replaced, by a deletion that rewrote the series: that is no change of
	// this one to stand in the way.
	was, now := *c.after.Series, list[0]
	followed, err := CurrentTx(ctx, tx, was.Template)
	if err != nil {
		return false, err
	}
	if was.Template.FeeCategory != nil && followed.FeeCategory == nil {
		now.Template.FeeCategory = was.Template.FeeCategory
	}
	now.Template.Splits = slices.Clone(now.Template.Splits)
	for i, l := range was.Template.Splits {
		if i < len(now.Template.Splits) && l.Category != nil && followed.Splits[i].Category == nil {
			now.Template.Splits[i].Category = l.Category
		}
	}
	says := func(se Series) (string, error) {
		se.Version, se.Author, se.Stopped, se.WriteFrom, se.AutoFrom, se.StepFrom = 0, uuid.Nil(), nil, "", "", nil
		b, err := json.Marshal(se, json.Deterministic(true))
		return string(b), err
	}
	is, err := says(now)
	if err != nil {
		return false, err
	}
	left, err := says(was)
	return is == left, err
}

// NamesGoneTx reports that the side "before" or "after" of the action seq on a series names a category that
// nothing is left of: of an operation the category itself, of a series what follows it. It checks no right:
// seq must be an action of the caller.
func NamesGoneTx(ctx context.Context, tx pgx.Tx, seq int64, side string) (yes bool, err error) {
	err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM change_log l
		CROSS JOIN LATERAL (SELECT CASE WHEN $2::text = 'before' THEN l.before ELSE l.after END AS data) x
		CROSS JOIN LATERAL jsonb_array_elements(coalesce(CASE l.object WHEN 'operation' THEN x.data -> 'splits'
		  ELSE x.data #> '{schedule,template,splits}' END, '[]')
		  -- The category of a fee is beside the lines of a series.
		  || jsonb_build_array(jsonb_build_object('category_id', x.data #>> '{schedule,template,fee_category_id}'))) line
		WHERE l.space_id = `+base.CurSpace+` AND l.seq = $1 AND l.object IN ('operation', 'schedule')
		  AND line ->> 'category_id' IS NOT NULL
		  AND CASE l.object WHEN 'operation' THEN NOT EXISTS (SELECT FROM category g
		      WHERE g.space_id = l.space_id AND g.id = (line ->> 'category_id')::uuid)
		    ELSE follow_category((line ->> 'category_id')::uuid) IS NULL END)`, seq, side).Scan(&yes)
	return yes, err
}

// WrittenSinceTx are the occurrences still planned of a series that the change c made and that are not in ids,
// its own operations: the daily task wrote them later, and they go with the series. It checks no right: c must
// come from ScheduleChangeOfTx.
func (s *Service) WrittenSinceTx(ctx context.Context, tx pgx.Tx, c *ScheduleChange, ids []uuid.UUID) (ops []*entries.Operation, err error) {
	marks, err := MarksOfTx(ctx, tx, c.ID)
	if err != nil {
		return nil, err
	}
	// The operation that a series was made from stays.
	marks = slices.DeleteFunc(marks, func(m Mark) bool {
		return slices.Contains(ids, m.Operation) || slices.ContainsFunc(c.after.Marks, func(x Mark) bool { return x.Operation == m.Operation })
	})
	days, err := s.occurrences(ctx, tx, marks)
	if err != nil {
		return nil, err
	}
	for _, d := range days {
		if d.planned() {
			ops = append(ops, d.ops...)
		}
	}
	return ops, nil
}

// TakeBackSeriesTx puts the series back as it was before c, under the number next, once its operations are
// back. Occurrences written since the change follow the series. It checks neither rights nor that the series
// still stands: the caller must have had true from SeriesStandsTx and have required edit on the accounts of
// the series.
func (s *Service) TakeBackSeriesTx(ctx context.Context, tx pgx.Tx, next, seq int64, c *ScheduleChange) error {
	var who uuid.UUID
	of := c.Series()
	if err := tx.QueryRow(ctx, "SELECT "+base.CurUser).Scan(&who); err != nil {
		return err
	}
	was, is := c.Before.Series, c.after.Series
	var restored *Series
	switch {
	case was == nil:
		if err := dropSeries(ctx, tx, c.ID); err != nil {
			return err
		}
	default:
		x := *was
		x.Author = who
		today, err := s.db.Day(ctx, tx)
		if err != nil {
			return err
		}
		// What comes back never makes up the months since it was ended.
		if is == nil || is.Rule.ended(today) {
			x.WriteFrom = max(x.WriteFrom, today)
		}
		if is != nil {
			list, err := s.LoadSeriesTx(ctx, tx, c.ID)
			if err != nil || len(list) != 1 {
				return cmp.Or(err, terms.ErrNotFound)
			}
			x.Version, x.Stopped = list[0].Version+1, list[0].Stopped
			if err := removeMarks(ctx, tx, c.ID, c.after.Marks); err != nil {
				return err
			}
		}
		if err := saveSeries(ctx, tx, &x, is == nil); err != nil {
			return err
		}
		if err := addMarks(ctx, tx, c.ID, c.Before.Marks); err != nil {
			return err
		}
		if is != nil {
			removed, err := s.revise(ctx, tx, next, "undo", seq, who, is, &x, today)
			if err != nil {
				return err
			}
			c.after.Marks = append(c.after.Marks, removed...)
		}
		restored = &x
	}
	return recordSeries(ctx, tx, next, of, "undo", seriesState{Series: is, Marks: c.after.Marks}, seriesState{Series: restored, Marks: c.Before.Marks}, seq)
}
