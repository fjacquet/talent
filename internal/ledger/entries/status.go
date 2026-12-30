package entries

import (
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// The states of transitions.md, and the changes between them.

// Effective is the day an operation counts on: of the operation, else of the booking.
func (o *Operation) Effective() terms.Date {
	if o.OperatedOn != nil {
		return *o.OperatedOn
	}
	if o.BookedOn != nil {
		return *o.BookedOn
	}
	return ""
}

// Label is computed, never stored: the first case that holds.
func (o *Operation) Label() string {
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

// LatestTx is the last day a posted operation may have: tomorrow in the time zone of the space, one day of
// margin for a phone that is wrong or abroad. It reads no account: there is no right to check.
func (s *Service) LatestTx(ctx context.Context, tx pgx.Tx) (terms.Date, error) {
	today, err := s.db.Today(ctx, tx)
	if err != nil {
		return "", err
	}
	return terms.Date(today.AddDate(0, 0, 1).Format(time.DateOnly)), nil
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

// Reamount gives next the amount a of its single line.
func Reamount(next *Operation, a money.Money) {
	next.Amount = a
	next.Splits = slices.Clone(next.Splits)
	next.Splits[0].Amount = a
}

func (s *Service) transition(ctx context.Context, who store.Who, id uuid.UUID, version int, action string, amount *money.Money) (out Operation, err error) {
	if !actions[action] {
		return out, terms.ErrNotFound
	}
	err = s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		cur, err := s.editable(ctx, tx, id, version)
		if err != nil {
			return err
		}
		if cur.StatementID != nil {
			return base.Conflict("operation_locked")
		}
		if action == "cancel" {
			if locked, err := BookingLockedTx(ctx, tx, nil, cur); err != nil {
				return err
			} else if locked {
				return base.Conflict("operation_locked")
			}
		}
		latest, err := s.LatestTx(ctx, tx)
		if err != nil {
			return err
		}
		var linked bool
		if action == "unclear" && cur.ClearedBy != nil {
			if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM allocation WHERE space_id = "+base.CurSpace+
				" AND operation_id = $1)", id).Scan(&linked); err != nil {
				return err
			}
		}
		var before string
		if action == "restore" && cur.State == "cancelled" {
			if before, err = stateBeforeCancel(ctx, tx, id); err != nil {
				return err
			}
		}
		next, err := stepped(cur, action, latest, who.User, s.db.Now().UTC().Truncate(time.Microsecond), linked, before)
		if err != nil {
			return err
		}
		// Both sides of a planned transfer happen together, for who may say so of both.
		var other *Operation
		if action == "confirm" {
			if other, err = s.PartnerTx(ctx, tx, cur); err != nil {
				return err
			}
		}
		var both Operation
		together := other != nil && other.State == "planned" && other.Effective() <= latest
		if together {
			both = *other
			both.Version++
			both.State = "posted"
		}
		if amount != nil && !base.SameMoney(amount, &cur.Amount) {
			if next, both, err = reamountSides(cur, other, next, both, together, *amount); err != nil {
				return err
			}
		}
		if err := s.ApplyTx(ctx, tx, seq, action, cur, &next, 0); err != nil {
			return err
		}
		if together {
			if err := s.ApplyTx(ctx, tx, seq, action, other, &both, 0); err != nil {
				return err
			}
		}
		out = next
		return s.DecorateTx(ctx, tx, &out)
	})
	return out, base.OtherSide(err)
}

// stepped is what action makes of cur, its amount aside. linked says that bank lines are on it, before
// is the state that its cancellation replaced: each is read for the one action that asks it.
func stepped(cur *Operation, action string, latest terms.Date, by uuid.UUID, at time.Time, linked bool, before string) (Operation, error) {
	next := *cur
	next.Version++
	switch {
	case action == "confirm" && cur.State == "planned":
		if cur.Effective() > latest {
			return next, &terms.ErrRule{Code: "date_in_future"}
		}
		next.State = "posted"
	case action == "clear" && cur.State == "posted" && cur.ClearedBy == nil:
		next.ClearedBy, next.ClearedAt = &by, &at
	case action == "unclear" && cur.ClearedBy != nil:
		// What the bank says stands while its line is linked.
		if linked {
			return next, &terms.ErrRule{Code: "operation_linked"}
		}
		next.ClearedBy, next.ClearedAt = nil, nil
	case action == "cancel" && cur.State != "cancelled" && cur.ClearedBy == nil:
		next.State = "cancelled"
	case action == "restore" && cur.State == "cancelled":
		next.State = before
		if cur.Effective() > latest {
			next.State = "planned"
		}
	default:
		return next, base.Conflict("invalid_state")
	}
	return next, nil
}

// reamountSides is next with the amount that was really paid, and both too when the two sides of a
// transfer happen together; other is then the side that both was made of.
func reamountSides(cur, other *Operation, next, both Operation, together bool, amount money.Money) (Operation, Operation, error) {
	// A side that waits for its other half changes as any operation.
	alone := cur.TransferLine() == nil || cur.Transfer.State != "complete"
	switch {
	case amount.Currency != cur.Amount.Currency:
		return next, both, &terms.ErrRule{Code: "currency_mismatch"}
	// The other sign would turn a payment, or a whole transfer, round.
	case amount.Amount.Sign() != cur.Amount.Amount.Sign():
		return next, both, base.Invalid("amount")
	case alone && len(cur.Splits) != 1:
		return next, both, &terms.ErrRule{Code: "several_lines"}
	case alone:
		Reamount(&next, amount)
	// Both sides move the same money, or the change goes through the transfer.
	case !together || len(cur.Splits) != 1 || len(other.Splits) != 1 || other.Amount.Currency != amount.Currency:
		return next, both, base.Conflict("transfer_other_side")
	default:
		Reamount(&next, amount)
		Reamount(&both, amount.Neg())
	}
	return next, both, nil
}

// stateBeforeCancel reads from the history what the cancellation replaced. An operation that came in
// from out of the caller's sight may have been cancelled there: then, as when nothing tells, it was
// planned, so that nothing enters a balance without a confirmation.
func stateBeforeCancel(ctx context.Context, tx pgx.Tx, id uuid.UUID) (state string, err error) {
	err = tx.QueryRow(ctx, `SELECT coalesce((SELECT CASE WHEN c.after->>'state' = 'cancelled' AND c.before->>'state' <> 'cancelled'
		  THEN c.before->>'state' ELSE 'planned' END
		FROM change_log c WHERE c.space_id = `+base.CurSpace+` AND c.object = 'operation' AND c.object_id = $1
		AND (c.after->>'state' = 'cancelled' AND c.before->>'state' <> 'cancelled'
		  -- A move whose other side is not there to read.
		  OR c.action = 'moved' AND c.before IS NULL AND NOT EXISTS (SELECT FROM change_log d
		    WHERE d.space_id = c.space_id AND d.seq = c.seq AND d.object_id = c.object_id AND d.before IS NOT NULL))
		ORDER BY c.seq DESC LIMIT 1), 'planned')`, id).Scan(&state)
	return state, err
}
