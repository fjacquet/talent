package ledger

import (
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/cockroachdb/apd/v3"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// Provisions: goals that come back, for a bill to see coming. Their gestures write the goal alone, no
// money moves. A write takes the sequence number of the space first, so two devices go one after the
// other, and the version makes the second one a conflict.

// maxEvery is the longest step of a provision: ten years.
const maxEvery = 120

// Payment says that a provision was paid. Retarget: what was paid is what to expect next time.
type Payment struct {
	Version  int         `json:"version"`
	Amount   money.Money `json:"amount"`
	Retarget bool        `json:"retarget"`
}

// nextDue is the date every months after due, on the day of anchor when the month is long enough.
func nextDue(anchor, due time.Time, every int) time.Time {
	return base.AddMonths(anchor, MonthNumber(due)-MonthNumber(anchor)+every)
}

// provision is the goal of id with where it stands, at the version that the caller saw.
func (s *Service) provision(ctx context.Context, tx pgx.Tx, id uuid.UUID, version int) (Goal, error) {
	if err := s.hasGoal(ctx, tx, id); err != nil {
		return Goal{}, err
	}
	book, err := s.GoalsTx(ctx, tx)
	if err != nil {
		return Goal{}, err
	}
	return provisionIn(book.Goals, id, version)
}

// provisionIn is the provision of id among goals, at the version that the caller saw.
func provisionIn(goals []Goal, id uuid.UUID, version int) (Goal, error) {
	i := slices.IndexFunc(goals, func(g Goal) bool { return g.ID == id })
	switch {
	case i < 0:
		return Goal{}, terms.ErrNotFound
	case goals[i].Version != version:
		return Goal{}, base.Conflict("version_conflict")
	case goals[i].Every == 0:
		return Goal{}, &terms.ErrRule{Code: "not_a_provision"}
	}
	return goals[i], nil
}

// keepPrevious is what an undo puts back, as the row is before the write that names it.
const keepPrevious = `previous = jsonb_build_object('due', due, 'target', target::text, 'set_aside', set_aside::text, 'set_on', set_on,
	'raised', raised::text, 'raised_on', raised_on),
	version = version + 1`

// SetAsideMonth adds the month's effort to what a provision has set aside, once a month.
func (s *Service) SetAsideMonth(ctx context.Context, who store.Who, id uuid.UUID, version int) error {
	return s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		g, err := s.provision(ctx, tx, id, version)
		if err != nil {
			return err
		}
		if g.SetThisMonth {
			return &terms.ErrRule{Code: "already_set_aside"}
		}
		// Reached, or an account that changed currency.
		if g.Monthly == nil {
			return &terms.ErrRule{Code: "nothing_to_set_aside"}
		}
		today, err := s.db.Day(ctx, tx)
		if err != nil {
			return err
		}
		if err := base.One(ctx, tx, `UPDATE goal SET `+keepPrevious+`, set_aside = coalesce(set_aside, 0) + $2::text::numeric, set_on = $3::text::date,
			raised = `+raisedBefore("$3")+` + $2::text::numeric, raised_on = $3::text::date
			WHERE space_id = `+base.CurSpace+` AND id = $1`, id, g.Monthly.String(), string(today)); err != nil {
			return err
		}
		return RecordOwnTx(ctx, tx, seq, who, "goal", id, "update", map[string]any{"set_aside_added": g.Monthly})
	})
}

// paidWith is what stays set aside once amount is paid, never below zero, and the date of the next bill.
func (g Goal) paidWith(amount money.Money) (left apd.Decimal, next time.Time, err error) {
	if g.SetAside != nil {
		if _, err := base.Sum.Sub(&left, &g.SetAside.Amount, &amount.Amount); err != nil {
			return left, next, err
		}
	}
	if left.Sign() < 0 {
		left = apd.Decimal{}
	}
	due, err := dayOfDate(*g.Due, "due_on")
	if err != nil {
		return left, next, err
	}
	anchor := due
	if g.Anchor != nil {
		if anchor, err = dayOfDate(*g.Anchor, "due_on"); err != nil {
			return left, next, err
		}
	}
	return left, nextDue(anchor, due, g.Every), nil
}

// PayProvision takes what was paid from what is set aside, never below zero, and moves the date on by
// one step: a bill several steps late is paid once for each.
func (s *Service) PayProvision(ctx context.Context, who store.Who, id uuid.UUID, in Payment) error {
	if in.Amount.Amount.Sign() <= 0 {
		return base.Invalid("amount")
	}
	return s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		g, err := s.provision(ctx, tx, id, in.Version)
		if err != nil {
			return err
		}
		if err := base.CheckAmount(in.Amount, g.Target.Currency); err != nil {
			return err
		}
		left, due, err := g.paidWith(in.Amount)
		if err != nil {
			return err
		}
		if err := base.One(ctx, tx, `UPDATE goal SET `+keepPrevious+`, set_aside = $2::text::numeric, due = $3::text::date,
			target = CASE WHEN $4 THEN $5::text::numeric ELSE target END WHERE space_id = `+base.CurSpace+` AND id = $1`,
			id, left.Text('f'), string(Day2date(due)), in.Retarget, in.Amount.String()); err != nil {
			return err
		}
		return RecordOwnTx(ctx, tx, seq, who, "goal", id, "update", map[string]any{"paid": in.Amount})
	})
}

// UndoProvision puts back what the last gesture changed, unless something else wrote the goal since.
func (s *Service) UndoProvision(ctx context.Context, who store.Who, id uuid.UUID, version int) error {
	return s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		if err := s.hasGoal(ctx, tx, id); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `UPDATE goal SET due = (previous ->> 'due')::date, target = (previous ->> 'target')::numeric,
			set_aside = (previous ->> 'set_aside')::numeric, set_on = (previous ->> 'set_on')::date,
			raised = (previous ->> 'raised')::numeric, raised_on = (previous ->> 'raised_on')::date, previous = NULL,
			version = version + 1 WHERE space_id = `+base.CurSpace+` AND id = $1 AND version = $2 AND previous IS NOT NULL`, id, version)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return base.Conflict("version_conflict")
		}
		return RecordOwnTx(ctx, tx, seq, who, "goal", id, "update", map[string]any{"undone": true})
	})
}
