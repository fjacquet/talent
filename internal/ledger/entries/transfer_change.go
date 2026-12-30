package entries

import (
	"context"
	"errors"
	"slices"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// What acts on the two sides of a transfer at once.

// SidesTx gives the operations of a transfer that the caller reads, cancelled ones included; it filters by
// what the caller reads itself.
func (s *Service) SidesTx(ctx context.Context, tx pgx.Tx, transfer uuid.UUID) ([]Operation, error) {
	rows, err := tx.Query(ctx, `SELECT s.operation_id FROM split s WHERE s.space_id = `+base.CurSpace+
		` AND s.transfer_id = $1`+s.db.Readable("s")+` ORDER BY s.operation_id`, transfer)
	if err != nil {
		return nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, err
	}
	return s.OperationsTx(ctx, tx, ids)
}

// CanEditTx reports whether the caller may edit account; out of sight and read only answer alike. A false is
// no error: the caller must refuse on it.
func (s *Service) CanEditTx(ctx context.Context, tx pgx.Tx, account uuid.UUID) (bool, error) {
	err := s.db.Require(ctx, tx, account, terms.LevelEdit)
	if errors.Is(err, terms.ErrNotFound) || errors.Is(err, terms.ErrForbidden) {
		return false, nil
	}
	return err == nil, err
}

// EditsBothTx reports that the caller may edit another side of the transfer of o, cancelled or not; a false is
// no error: the caller must act on it. It answers no alike when that side is out of sight and when there is
// none. The caller must have seen o, which must have a transfer line.
func (s *Service) EditsBothTx(ctx context.Context, tx pgx.Tx, o *Operation) (bool, error) {
	list, err := s.SidesTx(ctx, tx, *o.TransferLine().Transfer)
	if err != nil {
		return false, err
	}
	for _, x := range list {
		if x.ID == o.ID {
			continue
		}
		if ok, err := s.CanEditTx(ctx, tx, x.Account); ok || err != nil {
			return ok, err
		}
	}
	return false, nil
}

// PartnerTx is the other live side of the transfer of o that the caller may change too; it answers nil, and
// no error, for a side that the caller may not change: when there is none, or when it is out of sight, out of
// reach, cleared, on a statement or on a closed account. The caller must have required edit on the account of
// o; it does not ask BookingLockedTx about the other side.
func (s *Service) PartnerTx(ctx context.Context, tx pgx.Tx, o *Operation) (*Operation, error) {
	l := o.TransferLine()
	if l == nil || o.State == "cancelled" {
		return nil, nil
	}
	list, err := s.SidesTx(ctx, tx, *l.Transfer)
	if err != nil {
		return nil, err
	}
	for _, x := range list {
		if x.ID == o.ID || x.State == "cancelled" || x.StatementID != nil || x.ClearedBy != nil {
			continue
		}
		if ok, err := s.CanEditTx(ctx, tx, x.Account); err != nil {
			return nil, err
		} else if !ok {
			continue
		}
		var closed bool
		if err := tx.QueryRow(ctx, "SELECT closed_at IS NOT NULL FROM account WHERE space_id = "+base.CurSpace+" AND id = $1",
			x.Account).Scan(&closed); err != nil || closed {
			return nil, err
		}
		return &x, nil
	}
	return nil, nil
}

// removal is what deleting cur removes: it, and its partner when the caller may delete both.
func (s *Service) removal(ctx context.Context, tx pgx.Tx, cur *Operation) ([]*Operation, error) {
	switch {
	case cur.StatementID != nil:
		return nil, base.Conflict("operation_locked")
	case cur.ClearedBy != nil:
		return nil, base.Conflict("invalid_state")
	}
	// Left out of a validated statement, it could not come back into its period.
	if locked, err := BookingLockedTx(ctx, tx, nil, cur); err != nil {
		return nil, err
	} else if locked {
		return nil, base.Conflict("operation_locked")
	}
	other, err := s.PartnerTx(ctx, tx, cur)
	if err != nil || other == nil {
		return []*Operation{cur}, err
	}
	if locked, err := BookingLockedTx(ctx, tx, nil, other); err != nil || locked {
		return []*Operation{cur}, err
	}
	// Partly linked to the bank, it stays too.
	if links, err := LinksOfTx(ctx, tx, other.ID); err != nil || len(links) > 0 {
		return []*Operation{cur}, err
	}
	return []*Operation{cur, other}, nil
}

func idsOf(ops []*Operation) []uuid.UUID {
	ids := make([]uuid.UUID, len(ops))
	for i, o := range ops {
		ids[i] = o.ID
	}
	return ids
}

// Deletion names what DeleteOperation would delete now, and writes nothing.
func (s *Service) Deletion(ctx context.Context, who store.Who, id uuid.UUID) (ids []uuid.UUID, err error) {
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		cur, err := s.VisibleTx(ctx, tx, id, terms.LevelEdit)
		if err != nil {
			return err
		}
		ops, err := s.removal(ctx, tx, cur)
		ids = idsOf(ops)
		return err
	})
	return ids, err
}

// DeleteOperation removes an operation, and the other side of its transfer when the caller may; the
// history stays. It answers what it deleted and says nothing of what else there may be.
func (s *Service) DeleteOperation(ctx context.Context, who store.Who, id uuid.UUID, version int) (ids []uuid.UUID, err error) {
	err = s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		cur, err := s.editable(ctx, tx, id, version)
		if err != nil {
			return err
		}
		ops, err := s.removal(ctx, tx, cur)
		if err != nil {
			return err
		}
		for _, o := range ops {
			if err := s.ApplyTx(ctx, tx, seq, "delete", o, nil, 0); err != nil {
				return err
			}
		}
		ids = idsOf(ops)
		return nil
	})
	return ids, err
}

// TransferPatch changes both sides. Sent includes the fee. A fee replaces the category lines of the
// departure, null removes them; those of the arrival stay.
type TransferPatch struct {
	Sent        *money.Money          `json:"sent"`
	Received    *money.Money          `json:"received"`
	Fee         Nullable[money.Money] `json:"fee"`
	FeeCategory Nullable[uuid.UUID]   `json:"fee_category_id"`
	Date        *terms.Date           `json:"date"`
	Note        *string               `json:"note"`
	// ReceivedNote is the note of the arrival; Note is that of the departure.
	ReceivedNote *string `json:"received_note"`
}

func (p TransferPatch) check() error {
	for _, amount := range []struct {
		field string
		m     *money.Money
	}{{"sent", p.Sent}, {"received", p.Received}, {"fee", p.Fee.Value}} {
		if amount.m != nil {
			if err := RequirePositive(amount.field, *amount.m); err != nil {
				return err
			}
		}
	}
	if p.FeeCategory.Present && p.Fee.Value == nil {
		return base.Invalid("fee_category_id")
	}
	if p.Date != nil {
		if err := accounts.CheckDate(string(*p.Date), "date"); err != nil {
			return err
		}
	}
	for _, note := range []*string{p.Note, p.ReceivedNote} {
		if note != nil {
			if err := accounts.CheckNote(*note); err != nil {
				return err
			}
		}
	}
	return nil
}

// amounts puts what p gives into the lines of the two sides, and their sum into the sides.
func (p TransferPatch) amounts(out, in *Operation) error {
	for _, c := range []struct {
		m        *money.Money
		currency string
	}{{p.Sent, out.Amount.Currency}, {p.Fee.Value, out.Amount.Currency}, {p.Received, in.Amount.Currency}} {
		if c.m != nil && c.m.Currency != c.currency {
			return &terms.ErrRule{Code: "currency_mismatch"}
		}
	}
	// sent includes the fees: a change of the fee alone keeps it, and in one currency what arrives follows.
	sent, followed := p.Sent, p.Sent == nil && p.Fee.Present
	if followed {
		kept := out.Amount.Neg()
		sent = &kept
	}
	out.Splits, in.Splits = slices.Clone(out.Splits), slices.Clone(in.Splits)
	if p.Fee.Present {
		// A new fee line keeps what the one it replaces said of reports and budgets.
		var marked Split
		if i := slices.IndexFunc(out.Splits, func(l Split) bool { return l.Kind == "category" }); i >= 0 {
			marked = out.Splits[i]
		}
		out.Splits = []Split{*out.TransferLine()}
		if fee := p.Fee.Value; fee != nil {
			out.Splits = append(out.Splits, Split{ID: uuid.NewV7(), Kind: "category", Category: p.FeeCategory.Value, Amount: fee.Neg(),
				Excluded: marked.Excluded, BudgetShift: marked.BudgetShift})
		}
	}
	// others is what a side holds beside its transfer line.
	others := func(o *Operation) (sum money.Money, err error) {
		sum = money.Money{Currency: o.Amount.Currency}
		for _, l := range o.Splits {
			if l.Kind != "transfer" {
				if sum, err = sum.Add(l.Amount); err != nil {
					return sum, &terms.ErrRule{Code: "amount_range"}
				}
			}
		}
		return sum, nil
	}
	leaving, arriving := out.TransferLine(), in.TransferLine()
	fees, err := others(out)
	if err != nil {
		return err
	}
	if sent != nil {
		// sent = moved + fees, and the fee lines are negative.
		moved, err := sent.Add(fees)
		if err != nil {
			return &terms.ErrRule{Code: "amount_range"}
		}
		if moved.Amount.Sign() <= 0 {
			return base.Invalid("sent")
		}
		leaving.Amount = moved.Neg()
	}
	switch {
	case p.Received != nil:
		arriving.Amount = *p.Received
	case followed && leaving.Amount.Currency == arriving.Amount.Currency:
		arriving.Amount = leaving.Amount.Neg()
	}
	if back := leaving.Amount.Neg(); back.Currency == arriving.Amount.Currency && !base.SameMoney(&back, &arriving.Amount) {
		return &terms.ErrRule{Code: "transfer_amounts"}
	}
	if out.Amount, err = Minus(leaving.Amount, fees.Neg()); err != nil {
		return err
	}
	rest, err := others(in)
	if err != nil {
		return err
	}
	in.Amount, err = Minus(arriving.Amount, rest.Neg())
	return err
}

// UpdateTransfer changes both sides in one action, on the versions of the departure and of the
// arrival that the caller saw. It needs both, and is refused as a whole.
func (s *Service) UpdateTransfer(ctx context.Context, who store.Who, id uuid.UUID, versions [2]int, p TransferPatch) (result Transfer, err error) {
	if err := p.check(); err != nil {
		return result, err
	}
	err = s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		list, err := s.SidesTx(ctx, tx, id)
		if err != nil {
			return err
		}
		if len(list) == 0 {
			return terms.ErrNotFound
		}
		var live []*Operation
		var reach bool
		for i := range list {
			if ok, err := s.CanEditTx(ctx, tx, list[i].Account); err != nil {
				return err
			} else if !ok {
				continue
			}
			reach = true
			if list[i].State != "cancelled" {
				live = append(live, &list[i])
			}
		}
		if !reach {
			return terms.ErrForbidden
		}
		// Awaiting, hidden or read only: the same answer.
		if len(live) != 2 {
			return base.Conflict("transfer_other_side")
		}
		if !Departs(live[0]) {
			live[0], live[1] = live[1], live[0]
		}
		// Checked or locked, a side still takes a note.
		if p.Sent != nil || p.Received != nil || p.Fee.Present || p.Date != nil {
			for _, o := range live {
				if o.StatementID != nil || o.ClearedBy != nil {
					return base.Conflict("transfer_side_locked")
				}
			}
		}
		for i, o := range live {
			if o.Version != versions[i] {
				return &terms.ErrConflict{Code: "version_conflict", Current: *o}
			}
		}
		out, in := *live[0], *live[1]
		if err := p.amounts(&out, &in); err != nil {
			return err
		}
		latest, err := s.LatestTx(ctx, tx)
		if err != nil {
			return err
		}
		for i, next := range []*Operation{&out, &in} {
			next.Version++
			if p.Date != nil {
				next.OperatedOn = p.Date
				if next.State == "posted" && next.Effective() > latest && next.Effective() != live[i].Effective() {
					return &terms.ErrRule{Code: "date_in_future"}
				}
			}
			if note := []*string{p.Note, p.ReceivedNote}[i]; note != nil {
				next.Note = *note
			}
			// A side that nothing changes keeps its version.
			if Unchanged(live[i], next) {
				next.Version--
				continue
			}
			if err := s.ApplyTx(ctx, tx, seq, "update", live[i], next, 0); err != nil {
				return err
			}
		}
		if err := s.DecorateTx(ctx, tx, &out, &in); err != nil {
			return err
		}
		result = transferOf(id, out, in)
		return nil
	})
	return result, err
}
