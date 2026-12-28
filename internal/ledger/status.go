package ledger

import (
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// The states of transitions.md, and the changes between them.

// Date is a civil day, "2026-03-31", without any time zone.
type Date string

// text is the day, or "" when there is none.
func (d *Date) text() string {
	if d == nil {
		return ""
	}
	return string(*d)
}

// effective is the day an operation counts on: of the operation, else of the booking.
func (o *Operation) effective() Date {
	if o.OperatedOn != nil {
		return *o.OperatedOn
	}
	if o.BookedOn != nil {
		return *o.BookedOn
	}
	return ""
}

// label is computed, never stored: the first case that holds.
func (o *Operation) label() string {
	switch {
	case o.State == "cancelled":
		return "cancelled"
	case o.State == "planned":
		return "planned"
	case o.StatementID != nil:
		return "locked"
	case o.ClearedBy != nil:
		return "cleared"
	}
	return "entered"
}

// latest is the last day a posted operation may have: tomorrow in the time zone of the space, one
// day of margin for a phone that is wrong or abroad.
func (s *Service) latest(ctx context.Context, tx pgx.Tx) (Date, error) {
	var zone string
	if err := tx.QueryRow(ctx, "SELECT timezone FROM space WHERE id = "+curSpace).Scan(&zone); err != nil {
		return "", err
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return "", err
	}
	return Date(s.now().In(loc).AddDate(0, 0, 1).Format(time.DateOnly)), nil
}

var actions = map[string]bool{"confirm": true, "clear": true, "unclear": true, "cancel": true, "restore": true}

// Transition applies confirm, clear, unclear, cancel or restore.
func (s *Service) Transition(ctx context.Context, who store.Who, id uuid.UUID, version int, action string) (Operation, error) {
	return s.transition(ctx, who, id, version, action, nil)
}

// Confirm is the transition confirm; amount, when given, is what was really paid.
func (s *Service) Confirm(ctx context.Context, who store.Who, id uuid.UUID, version int, amount *money.Money) (Operation, error) {
	return s.transition(ctx, who, id, version, "confirm", amount)
}

// reamount gives next the amount a of its single line.
func reamount(next *Operation, a money.Money) {
	next.Amount = a
	next.Splits = slices.Clone(next.Splits)
	next.Splits[0].Amount = a
}

func (s *Service) transition(ctx context.Context, who store.Who, id uuid.UUID, version int, action string, amount *money.Money) (out Operation, err error) {
	if !actions[action] {
		return out, ErrNotFound
	}
	err = s.write(ctx, who, func(tx pgx.Tx, seq int64) error {
		cur, err := s.editable(ctx, tx, id, version)
		if err != nil {
			return err
		}
		if cur.StatementID != nil {
			return conflict("operation_locked")
		}
		if action == "cancel" {
			if locked, err := bookingLocked(ctx, tx, nil, cur); err != nil {
				return err
			} else if locked {
				return conflict("operation_locked")
			}
		}
		latest, err := s.latest(ctx, tx)
		if err != nil {
			return err
		}
		next := *cur
		next.Version++
		switch {
		case action == "confirm" && cur.State == "planned":
			if cur.effective() > latest {
				return &ErrRule{Code: "date_in_future"}
			}
			next.State = "posted"
		case action == "clear" && cur.State == "posted" && cur.ClearedBy == nil:
			at := s.now().UTC().Truncate(time.Microsecond)
			next.ClearedBy, next.ClearedAt = &who.User, &at
		case action == "unclear" && cur.ClearedBy != nil:
			// What the bank says stands while its line is linked.
			var linked bool
			if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM allocation WHERE space_id = "+curSpace+
				" AND operation_id = $1)", id).Scan(&linked); err != nil {
				return err
			}
			if linked {
				return &ErrRule{Code: "operation_linked"}
			}
			next.ClearedBy, next.ClearedAt = nil, nil
		case action == "cancel" && cur.State != "cancelled" && cur.ClearedBy == nil:
			next.State = "cancelled"
		case action == "restore" && cur.State == "cancelled":
			if next.State, err = stateBeforeCancel(ctx, tx, id); err != nil {
				return err
			}
			if cur.effective() > latest {
				next.State = "planned"
			}
		default:
			return conflict("invalid_state")
		}
		// Both sides of a planned transfer happen together, for who may say so of both.
		var other *Operation
		if action == "confirm" {
			if other, err = s.partner(ctx, tx, cur); err != nil {
				return err
			}
		}
		var both Operation
		together := other != nil && other.State == "planned" && other.effective() <= latest
		if together {
			both = *other
			both.Version++
			both.State = "posted"
		}
		if amount != nil && !sameMoney(amount, &cur.Amount) {
			// A side that waits for its other half changes as any operation.
			alone := cur.transferLine() == nil || cur.Transfer.State != "complete"
			switch {
			case amount.Currency != cur.Amount.Currency:
				return &ErrRule{Code: "currency_mismatch"}
			// The other sign would turn a payment, or a whole transfer, round.
			case amount.Amount.Sign() != cur.Amount.Amount.Sign():
				return invalid("amount")
			case alone && len(cur.Splits) != 1:
				return &ErrRule{Code: "several_lines"}
			case alone:
				reamount(&next, *amount)
			// Both sides move the same money, or the change goes through the transfer.
			case !together || len(cur.Splits) != 1 || len(other.Splits) != 1 || other.Amount.Currency != amount.Currency:
				return conflict("transfer_other_side")
			default:
				reamount(&next, *amount)
				reamount(&both, amount.Neg())
			}
		}
		if err := s.apply(ctx, tx, seq, action, cur, &next, 0); err != nil {
			return err
		}
		if together {
			if err := s.apply(ctx, tx, seq, action, other, &both, 0); err != nil {
				return err
			}
		}
		out = next
		return s.decorate(ctx, tx, &out)
	})
	return out, otherSide(err)
}

// stateBeforeCancel reads from the history what the cancellation replaced. An operation that came in
// from out of the caller's sight may have been cancelled there: then, as when nothing tells, it was
// planned, so that nothing enters a balance without a confirmation.
func stateBeforeCancel(ctx context.Context, tx pgx.Tx, id uuid.UUID) (state string, err error) {
	err = tx.QueryRow(ctx, `SELECT coalesce((SELECT CASE WHEN c.after->>'state' = 'cancelled' AND c.before->>'state' <> 'cancelled'
		  THEN c.before->>'state' ELSE 'planned' END
		FROM change_log c WHERE c.space_id = `+curSpace+` AND c.object = 'operation' AND c.object_id = $1
		AND (c.after->>'state' = 'cancelled' AND c.before->>'state' <> 'cancelled'
		  -- A move whose other side is not there to read.
		  OR c.action = 'moved' AND c.before IS NULL AND NOT EXISTS (SELECT FROM change_log d
		    WHERE d.space_id = c.space_id AND d.seq = c.seq AND d.object_id = c.object_id AND d.before IS NOT NULL))
		ORDER BY c.seq DESC LIMIT 1), 'planned')`, id).Scan(&state)
	return state, err
}
