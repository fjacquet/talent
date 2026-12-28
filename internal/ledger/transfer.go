package ledger

import (
	"context"
	"slices"
	"uuid"

	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// A transfer is two ordinary operations, one per account, each balanced on its own, whose transfer
// lines share an id. Nothing else holds them together: a table of transfers would show the private ones.

// TransferRef is how the caller sees the transfer of an operation. It is computed for who asks and
// never kept in the history: all but the id and the state comes from a side that they read.
type TransferRef struct {
	ID    uuid.UUID `json:"id"`
	State string    `json:"state"`
	// Counterpart is the account of the other side, "not_shared" when it is out of sight, or "awaited".
	Counterpart       string       `json:"counterpart"`
	CounterpartAmount *money.Money `json:"counterpart_amount,omitempty"`
	Rate              string       `json:"rate,omitempty"`
}

// Transfer answers the routes of transfers, with the sides that the caller reads.
type Transfer struct {
	ID         uuid.UUID   `json:"id"`
	State      string      `json:"state"`
	Rate       string      `json:"rate,omitempty"`
	Operations []Operation `json:"operations"`

	replayed bool
}

// Replayed reports that a creation was already done and nothing was written.
func (t Transfer) Replayed() bool { return t.replayed }

func transferOf(id uuid.UUID, ops ...Operation) Transfer {
	t := Transfer{ID: id, State: "awaiting", Operations: ops}
	for _, o := range ops {
		if r := o.Transfer; r != nil && r.ID == id {
			t.State, t.Rate = r.State, r.Rate
		}
	}
	return t
}

// transferLine is the line that ties o to a transfer; an operation has at most one.
func (o *Operation) transferLine() *Split {
	for i := range o.Splits {
		if o.Splits[i].Kind == "transfer" {
			return &o.Splits[i]
		}
	}
	return nil
}

// departs reports the side that the money leaves. By its transfer line: the fees of an arrival may
// outweigh it, and its amount is then negative too.
func departs(o *Operation) bool {
	if l := o.transferLine(); l != nil {
		return l.Amount.Amount.Sign() < 0
	}
	return o.Amount.Amount.Sign() < 0
}

// decorate sets the Transfer and the payee logo of each operation as the caller may see them now.
func (s *Service) decorate(ctx context.Context, tx pgx.Tx, ops ...*Operation) error {
	if err := s.decorateTrades(ctx, tx, ops); err != nil {
		return err
	}
	var ids []uuid.UUID
	for _, o := range ops {
		o.Transfer = nil
		if l := o.transferLine(); l != nil {
			ids = append(ids, *l.Transfer)
		}
	}
	if err := s.payeeLogos(ctx, tx, ops); err != nil {
		return err
	}
	if err := s.decorateSeries(ctx, tx, ops); err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	// Null to who reads no live side of it.
	rows, err := tx.Query(ctx, "SELECT t, coalesce(transfer_state(t), 'awaiting') FROM unnest($1::uuid[]) t", ids)
	if err != nil {
		return err
	}
	states := map[uuid.UUID]string{}
	var id, op, account uuid.UUID
	var state, amount, currency string
	if _, err := pgx.ForEachRow(rows, []any{&id, &state}, func() error {
		states[id] = state
		return nil
	}); err != nil {
		return err
	}
	type side struct {
		op, account uuid.UUID
		amount      money.Money
	}
	sides := map[uuid.UUID][]side{}
	rows, err = tx.Query(ctx, `SELECT s.transfer_id, s.operation_id, s.account_id, s.amount::text, s.currency
		FROM split s JOIN operation o ON (o.space_id, o.id) = (s.space_id, s.operation_id)
		WHERE s.space_id = `+curSpace+` AND s.transfer_id = ANY($1) AND o.state <> 'cancelled'`+s.readable("s"), ids)
	if err != nil {
		return err
	}
	if _, err := pgx.ForEachRow(rows, []any{&id, &op, &account, &amount, &currency}, func() error {
		m, err := money.Parse(amount, currency)
		sides[id] = append(sides[id], side{op, account, m})
		return err
	}); err != nil {
		return err
	}
	for _, o := range ops {
		l := o.transferLine()
		if l == nil {
			continue
		}
		r := &TransferRef{ID: *l.Transfer, State: states[*l.Transfer], Counterpart: "awaited"}
		both := sides[r.ID]
		for _, x := range both {
			if x.op != o.ID {
				r.Counterpart, r.CounterpartAmount = x.account.String(), &x.amount
			}
		}
		if r.CounterpartAmount == nil && r.State == "complete" {
			r.Counterpart = "not_shared"
		}
		if len(both) == 2 && both[0].amount.Currency != both[1].amount.Currency &&
			slices.ContainsFunc(both, func(x side) bool { return x.op == o.ID }) {
			out, in := both[0].amount, both[1].amount
			if out.Amount.Sign() > 0 {
				out, in = in, out
			}
			rate, err := money.Rate(out, in)
			if err != nil {
				return err
			}
			rate.Reduce(&rate)
			r.Rate = rate.Text('f')
		}
		o.Transfer = r
	}
	return nil
}

// TransferInput creates both sides. Sent includes the fee. Both amounts are positive and given,
// whatever the currencies: nothing is computed from a rate.
type TransferInput struct {
	ID          uuid.UUID    `json:"id"`
	OutID       uuid.UUID    `json:"out_id"`
	InID        uuid.UUID    `json:"in_id"`
	From        uuid.UUID    `json:"from"`
	To          uuid.UUID    `json:"to"`
	Sent        money.Money  `json:"sent"`
	Received    money.Money  `json:"received"`
	Fee         *money.Money `json:"fee"`
	FeeCategory *uuid.UUID   `json:"fee_category_id"`
	Date        Date         `json:"date"`
	Note        string       `json:"note"`
	// ReceivedNote is read by whoever reads the arrival; Note stays on the departure.
	ReceivedNote string `json:"received_note"`
}

// positive refuses an amount that is absent, zero or negative.
func positive(field string, m money.Money) error {
	if m.Currency == "" || m.Amount.Sign() <= 0 {
		return invalid(field)
	}
	return nil
}

// minus is a - b, in one currency.
func minus(a, b money.Money) (money.Money, error) {
	m, err := a.Add(b.Neg())
	if err != nil {
		return m, &ErrRule{Code: "amount_range"}
	}
	return m, nil
}

// drafts are the two operations that in asks for.
func (in TransferInput) drafts() (out, arrival Operation, err error) {
	switch {
	case in.ID == uuid.Nil():
		return out, arrival, invalid("id")
	case in.OutID == uuid.Nil():
		return out, arrival, invalid("out_id")
	case in.InID == uuid.Nil() || in.InID == in.OutID:
		return out, arrival, invalid("in_id")
	case in.From == in.To:
		return out, arrival, &ErrRule{Code: "transfer_accounts"}
	}
	if err = positive("sent", in.Sent); err != nil {
		return
	}
	if err = positive("received", in.Received); err != nil {
		return
	}
	moved := in.Sent
	if in.Fee != nil {
		if in.Fee.Currency != in.Sent.Currency {
			return out, arrival, &ErrRule{Code: "currency_mismatch"}
		}
		if err = positive("fee", *in.Fee); err != nil {
			return
		}
		if moved, err = minus(in.Sent, *in.Fee); err != nil {
			return
		}
		if moved.Amount.Sign() <= 0 {
			return out, arrival, invalid("fee")
		}
	} else if in.FeeCategory != nil {
		return out, arrival, invalid("fee_category_id")
	}
	if moved.Currency == in.Received.Currency && !sameMoney(&moved, &in.Received) {
		return out, arrival, &ErrRule{Code: "transfer_amounts"}
	}
	if err = checkDate(string(in.Date), "date"); err != nil {
		return
	}
	if err = checkNote(in.Note); err != nil {
		return
	}
	if err = checkNote(in.ReceivedNote); err != nil {
		return
	}
	side := func(id, account uuid.UUID, amount, transferred money.Money, note string) Operation {
		return Operation{ID: id, Account: account, Amount: amount, OperatedOn: &in.Date, Note: note, Version: 1,
			Splits: []Split{{ID: uuid.NewV7(), Kind: "transfer", Transfer: &in.ID, Amount: transferred}}}
	}
	out = side(in.OutID, in.From, in.Sent.Neg(), moved.Neg(), in.Note)
	if in.Fee != nil {
		out.Splits = append(out.Splits, Split{ID: uuid.NewV7(), Kind: "category", Category: in.FeeCategory, Amount: in.Fee.Neg()})
	}
	return out, side(in.InID, in.To, in.Received, in.Received, in.ReceivedNote), nil
}

// CreateTransfer enters both sides in one action. Sent again with the same content it answers the
// transfer as it is now.
func (s *Service) CreateTransfer(ctx context.Context, who store.Who, in TransferInput) (result Transfer, err error) {
	out, arrival, err := in.drafts()
	if err != nil {
		return result, err
	}
	err = s.write(ctx, who, func(tx pgx.Tx, seq int64) (err error) {
		result, err = s.enterTransfer(ctx, tx, seq, who, in.ID, &out, &arrival)
		return err
	})
	return result, err
}

// enterTransfer writes the two drafts of the transfer id under seq, with every rule of a creation.
func (s *Service) enterTransfer(ctx context.Context, tx pgx.Tx, seq int64, who store.Who, id uuid.UUID,
	out, arrival *Operation) (result Transfer, err error) {
	want := []*Operation{out, arrival}
	for _, o := range want {
		if err := s.require(ctx, tx, o.Account, LevelEdit); err != nil {
			return result, err
		}
	}
	var done []Operation
	for _, o := range want {
		d, err := s.replay(ctx, tx, *o)
		if err != nil {
			return result, err
		}
		if d != nil {
			done = append(done, *d)
		}
	}
	if len(done) > 0 {
		if len(done) != 2 {
			return result, conflict("id_reused")
		}
		result = transferOf(id, done...)
		result.replayed = true
		return result, nil
	}
	// A side out of sight may still carry this id: joining it must fail like any used id.
	var used bool
	if err := tx.QueryRow(ctx, "SELECT transfer_id_used($1)", id).Scan(&used); err != nil {
		return result, err
	}
	if used {
		return result, conflict("id_reused")
	}
	latest, err := s.latest(ctx, tx)
	if err != nil {
		return result, err
	}
	for _, o := range want {
		currency, err := accountCurrency(ctx, tx, o.Account)
		if err != nil {
			return result, err
		}
		if err := checkCurrency(o, currency); err != nil {
			return result, err
		}
		o.State, o.CreatedBy = "posted", who.User
		if o.effective() > latest {
			o.State = "planned"
		}
		if err := s.apply(ctx, tx, seq, "create", nil, o, 0); err != nil {
			return result, err
		}
	}
	if err := s.decorate(ctx, tx, want...); err != nil {
		return result, err
	}
	return transferOf(id, *out, *arrival), nil
}

// LinkTransfer makes one transfer of two operations that exist. Their lines lose their category.
func (s *Service) LinkTransfer(ctx context.Context, who store.Who, a, b uuid.UUID) (result Transfer, err error) {
	if a == b {
		return result, &ErrRule{Code: "transfer_accounts"}
	}
	err = s.write(ctx, who, func(tx pgx.Tx, seq int64) error {
		first, err := s.visible(ctx, tx, a, LevelEdit)
		if err != nil {
			return err
		}
		second, err := s.visible(ctx, tx, b, LevelEdit)
		if err != nil {
			return err
		}
		if !departs(first) {
			first, second = second, first
		}
		x, y := first.transferLine(), second.transferLine()
		switch {
		case x != nil && y != nil && *x.Transfer == *y.Transfer: // sent twice
			result = transferOf(*x.Transfer, *first, *second)
			return nil
		case x != nil || y != nil:
			return &ErrRule{Code: "transfer_linked"}
		case first.State == "cancelled" || second.State == "cancelled":
			return conflict("invalid_state")
		case first.State != second.State:
			return &ErrRule{Code: "transfer_states"}
		case len(first.Splits) != 1 || len(second.Splits) != 1 ||
			first.Splits[0].Kind != "category" || second.Splits[0].Kind != "category":
			return &ErrRule{Code: "transfer_lines"}
		case first.Account == second.Account:
			return &ErrRule{Code: "transfer_accounts"}
		case first.Amount.Amount.Sign() >= 0 || second.Amount.Amount.Sign() <= 0:
			return &ErrRule{Code: "transfer_signs"}
		}
		if opposite := second.Amount.Neg(); first.Amount.Currency == opposite.Currency && !sameMoney(&first.Amount, &opposite) {
			return &ErrRule{Code: "transfer_amounts"}
		}
		id := uuid.NewV7()
		var next []*Operation
		for _, cur := range []*Operation{first, second} {
			o := *cur
			o.Version++
			l := cur.Splits[0]
			l.Kind, l.Category, l.Transfer, l.Refund, l.Excluded, l.BudgetShift = "transfer", nil, &id, false, false, 0
			o.Splits = []Split{l}
			if err := s.apply(ctx, tx, seq, "link", cur, &o, 0); err != nil {
				return err
			}
			next = append(next, &o)
		}
		if err := s.decorate(ctx, tx, next...); err != nil {
			return err
		}
		result = transferOf(id, *next[0], *next[1])
		return nil
	})
	return result, err
}

// UnlinkTransfer gives the caller's side a transfer id of its own, so that both sides await another.
// The other side is not touched: who may edit one side needs no right on the other.
func (s *Service) UnlinkTransfer(ctx context.Context, who store.Who, id uuid.UUID, version int) (out Operation, err error) {
	err = s.write(ctx, who, func(tx pgx.Tx, seq int64) error {
		cur, err := s.editable(ctx, tx, id, version)
		if err != nil {
			return err
		}
		next := *cur
		next.Version++
		next.Splits = slices.Clone(cur.Splits)
		l := next.transferLine()
		if l == nil {
			return conflict("invalid_state")
		}
		fresh := uuid.NewV7()
		l.Transfer = &fresh
		if err := s.apply(ctx, tx, seq, "unlink", cur, &next, 0); err != nil {
			return err
		}
		out = next
		return s.decorate(ctx, tx, &out)
	})
	return out, err
}
