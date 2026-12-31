package entries

import (
	"context"
	jsonv2 "encoding/json/v2"
	"errors"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// Operation is what the API answers and what the history keeps: everything needed to bring it back.
type Operation struct {
	ID         uuid.UUID   `json:"id"`
	Account    uuid.UUID   `json:"account_id"`
	Amount     money.Money `json:"amount"`
	OperatedOn *terms.Date `json:"operated_on,omitempty"`
	BookedOn   *terms.Date `json:"booked_on,omitempty"`
	ValueOn    *terms.Date `json:"value_on,omitempty"`
	Payee      string      `json:"payee,omitempty"`
	PayeeID    *uuid.UUID  `json:"payee_id,omitempty"`
	// Logo is that of the payee, computed for who asks; the history does not keep it.
	Logo *uuid.UUID `json:"logo,omitempty"`
	Note string     `json:"note,omitempty"`
	// Project keeps the operation out of the budgets and the averages.
	Project  *uuid.UUID   `json:"project_id,omitempty"`
	Original *money.Money `json:"original,omitempty"`
	// PrintedRate is set by no service yet.
	PrintedRate string     `json:"printed_rate,omitempty"`
	State       string     `json:"state"`
	Status      string     `json:"status"`
	ClearedBy   *uuid.UUID `json:"cleared_by,omitempty"`
	ClearedAt   *time.Time `json:"cleared_at,omitempty"`
	StatementID *uuid.UUID `json:"statement_id,omitempty"`
	CreatedBy   uuid.UUID  `json:"created_by"`
	Version     int        `json:"version"`
	Splits      []Split    `json:"splits"`
	// Transfer is computed for who asks; the history does not keep it.
	Transfer *TransferRef `json:"transfer,omitempty"`
	// Trade is the movement of securities whose money this is; computed like Transfer.
	Trade *TradeRef `json:"trade,omitempty"`
	// Bank is given when one operation is asked for; the history does not keep it.
	Bank *BankText `json:"bank,omitempty"`
	// Schedule is computed for who asks; the history does not keep it.
	Schedule *ScheduleRef `json:"schedule,omitempty"`
	// MatchingAmount is what the lines of the category that a list is filtered on add up to.
	MatchingAmount *money.Money `json:"matching_amount,omitempty"`

	// Filed marks, in the history of its creation, an entry whose payee or category the person answered in an
	// import preview: no rule changes it afterwards.
	Filed bool `json:"filed,omitempty"`

	replayed bool
}

// Replayed reports that a creation was already done and nothing was written.
func (o Operation) Replayed() bool { return o.replayed }

// Split is one line, in the currency of the operation.
type Split struct {
	ID       uuid.UUID   `json:"id"`
	Kind     string      `json:"kind"`
	Category *uuid.UUID  `json:"category_id,omitempty"`
	Transfer *uuid.UUID  `json:"transfer_id,omitempty"`
	Amount   money.Money `json:"amount"`
	Refund   bool        `json:"refund"`
	Note     string      `json:"note,omitempty"`
	// Excluded keeps the line out of reports and budgets; BudgetShift counts it in the period before (-1)
	// or after (1). Balances hold it either way.
	Excluded    bool `json:"excluded,omitempty"`
	BudgetShift int  `json:"budget_shift,omitempty"`
}

// SplitInput is one line as a person gives it; Kind defaults to category.
type SplitInput struct {
	Kind     string      `json:"kind"`
	Category *uuid.UUID  `json:"category_id"`
	Amount   money.Money `json:"amount"`
	Refund   bool        `json:"refund"`
	Note     string      `json:"note"`
	// As in Split, of category lines only.
	Excluded    bool `json:"excluded"`
	BudgetShift int  `json:"budget_shift"`
}

// OperationInput creates an operation. Without splits it has one line without category.
type OperationInput struct {
	ID         uuid.UUID    `json:"id"`
	Account    uuid.UUID    `json:"account_id"`
	Amount     money.Money  `json:"amount"`
	OperatedOn *terms.Date  `json:"operated_on"`
	BookedOn   *terms.Date  `json:"booked_on"`
	ValueOn    *terms.Date  `json:"value_on"`
	Payee      string       `json:"payee"`
	Note       string       `json:"note"`
	Original   *money.Money `json:"original"`
	Project    *uuid.UUID   `json:"project_id"`
	Splits     []SplitInput `json:"splits"`
}

// MaxSplits keeps the position of a line in its column and one request from writing thousands.
const MaxSplits = 100

// CheckDates refuses a date that is not one.
func CheckDates(dates ...*terms.Date) error {
	for i, d := range dates {
		if d != nil {
			if err := accounts.CheckDate(string(*d), [...]string{"operated_on", "booked_on", "value_on"}[i]); err != nil {
				return err
			}
		}
	}
	return nil
}

// lines checks what a person gives and makes the lines of an operation. A patch may name the transfer
// line that is there; only the routes of transfers make one.
func lines(in []SplitInput, patch bool) ([]Split, error) {
	if len(in) == 0 || len(in) > MaxSplits {
		return nil, base.Invalid("splits")
	}
	out := make([]Split, len(in))
	for i, l := range in {
		if l.Kind == "" {
			l.Kind = "category"
		}
		if l.Kind != "category" && l.Kind != "adjustment" && !(patch && l.Kind == "transfer") ||
			l.Kind != "category" && l.Category != nil || l.Kind == "transfer" && l.Refund {
			return nil, base.Invalid("splits")
		}
		if l.Kind != "category" && (l.Excluded || l.BudgetShift != 0) || l.BudgetShift < -1 || l.BudgetShift > 1 {
			return nil, base.Invalid("splits")
		}
		if l.Amount.Currency == "" {
			return nil, base.Invalid("splits")
		}
		if err := accounts.CheckNote(l.Note); err != nil {
			return nil, err
		}
		out[i] = Split{ID: uuid.NewV7(), Kind: l.Kind, Category: l.Category, Amount: l.Amount, Refund: l.Refund, Note: l.Note,
			Excluded: l.Excluded, BudgetShift: l.BudgetShift}
	}
	return out, nil
}

// Unchanged reports that b says nothing that a does not, of what a patch may change.
func Unchanged(a, b *Operation) bool {
	return a.Account == b.Account && base.SameMoney(&a.Amount, &b.Amount) && Same(a.OperatedOn, b.OperatedOn) &&
		Same(a.BookedOn, b.BookedOn) && Same(a.ValueOn, b.ValueOn) && Same(a.PayeeID, b.PayeeID) && a.Note == b.Note &&
		base.SameMoney(a.Original, b.Original) && Same(a.Project, b.Project) && sameLines(a.Splits, b.Splits)
}

// sameLines compares what lines say, not which rows they are.
func sameLines(a, b []Split) bool {
	return slices.EqualFunc(a, b, func(x, y Split) bool {
		return x.Kind == y.Kind && Same(x.Category, y.Category) && Same(x.Transfer, y.Transfer) &&
			base.SameMoney(&x.Amount, &y.Amount) && x.Refund == y.Refund && x.Note == y.Note &&
			x.Excluded == y.Excluded && x.BudgetShift == y.BudgetShift
	})
}

// Same reports two values both absent, or both present and equal.
func Same[T comparable](a, b *T) bool { return a == b || a != nil && b != nil && *a == *b }

// Draft is the operation that in asks for, before the books are consulted.
func (in OperationInput) Draft() (o Operation, err error) {
	switch {
	case in.ID == uuid.Nil():
		return o, base.Invalid("id")
	case in.Amount.Currency == "":
		return o, base.Invalid("amount")
	case in.OperatedOn == nil && in.BookedOn == nil:
		return o, base.Invalid("operated_on")
	}
	if err := CheckDates(in.OperatedOn, in.BookedOn, in.ValueOn); err != nil {
		return o, err
	}
	if err := accounts.CheckNote(in.Note); err != nil {
		return o, err
	}
	o = Operation{ID: in.ID, Account: in.Account, Amount: in.Amount, OperatedOn: in.OperatedOn, BookedOn: in.BookedOn,
		ValueOn: in.ValueOn, Note: in.Note, Original: in.Original, Project: in.Project, Version: 1}
	if o.Payee, err = names.CleanPayee(in.Payee); err != nil {
		return o, err
	}
	if in.Splits == nil {
		in.Splits = []SplitInput{{Amount: in.Amount}}
	}
	o.Splits, err = lines(in.Splits, false)
	return o, err
}

// CheckCurrency refuses an amount of o that is not in currency.
func CheckCurrency(o *Operation, currency string) error {
	if o.Amount.Currency != currency || slices.ContainsFunc(o.Splits, func(l Split) bool { return l.Amount.Currency != currency }) {
		return &terms.ErrRule{Code: "currency_mismatch"}
	}
	return nil
}

// CreateOperation enters one operation. Sent again with the same content it answers the operation as
// it is now: the id comes from the caller, who may not know that the first send arrived.
func (s *Service) CreateOperation(ctx context.Context, who store.Who, in OperationInput) (out Operation, err error) {
	want, err := in.Draft()
	if err != nil {
		return out, err
	}
	err = s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		if err := s.db.Require(ctx, tx, want.Account, terms.LevelEdit); err != nil {
			return err
		}
		if done, err := s.ReplayTx(ctx, tx, want); done != nil || err != nil {
			if done != nil {
				out = *done
			}
			return err
		}
		currency, err := base.AccountCurrency(ctx, tx, want.Account)
		if err != nil {
			return err
		}
		o := want
		if err := CheckCurrency(&o, currency); err != nil {
			return err
		}
		if err := checkProject(ctx, tx, &o); err != nil {
			return err
		}
		latest, err := s.LatestTx(ctx, tx)
		if err != nil {
			return err
		}
		o.State, o.CreatedBy = "posted", who.User
		if o.Effective() > latest {
			o.State = "planned"
		}
		if o.PayeeID, o.Payee, err = names.ResolvePayeeTx(ctx, tx, o.Payee); err != nil {
			return err
		}
		if err := s.ApplyTx(ctx, tx, seq, "create", nil, &o, 0); err != nil {
			return err
		}
		if err := TeachTx(ctx, tx, &o); err != nil {
			return err
		}
		out = o
		return s.DecorateTx(ctx, tx, &out)
	})
	return out, err
}

// ReplayTx answers for an id that is already used; nil and no error when it is free. It checks no level: the
// caller must have required edit on the account of want.
func (s *Service) ReplayTx(ctx context.Context, tx pgx.Tx, want Operation) (*Operation, error) {
	var used bool
	if err := tx.QueryRow(ctx, "SELECT operation_id_used($1)", want.ID).Scan(&used); err != nil {
		return nil, err
	}
	cur, err := s.OperationTx(ctx, tx, want.ID)
	if err != nil || !used && cur == nil {
		return nil, err
	}
	if cur == nil {
		if err := missing(ctx, tx, want.ID); errors.Is(err, terms.ErrGone) {
			return nil, err
		}
		return nil, base.Conflict("id_reused")
	}
	var first *Operation
	err = tx.QueryRow(ctx, `SELECT after FROM change_log WHERE space_id = `+base.CurSpace+`
		AND object = 'operation' AND object_id = $1 AND action = 'create'`, want.ID).Scan(&first)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, base.Conflict("id_reused")
	}
	if err != nil {
		return nil, err
	}
	if !sameCreation(first, &want) {
		return nil, base.Conflict("id_reused")
	}
	// The payee may have been sent under a name that has since been merged into another.
	if !strings.EqualFold(first.Payee, want.Payee) {
		var merged bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM payee WHERE space_id = "+base.CurSpace+
			" AND lower(name) = lower($1) AND merged_into = $2)", want.Payee, first.PayeeID).Scan(&merged); err != nil {
			return nil, err
		}
		if !merged {
			return nil, base.Conflict("id_reused")
		}
	}
	cur.replayed = true
	return cur, nil
}

// sameCreation reports that want asks for what was first entered, the payee aside: it kept the spelling
// of the one that was reused.
func sameCreation(first, want *Operation) bool {
	return first.Account == want.Account && base.SameMoney(&first.Amount, &want.Amount) && Same(first.OperatedOn, want.OperatedOn) &&
		Same(first.BookedOn, want.BookedOn) && Same(first.ValueOn, want.ValueOn) && first.Note == want.Note &&
		base.SameMoney(first.Original, want.Original) && Same(first.Project, want.Project) && sameLines(first.Splits, want.Splits)
}

// GetOperation answers one operation to who reads its account.
func (s *Service) GetOperation(ctx context.Context, who store.Who, id uuid.UUID) (out Operation, err error) {
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		o, err := s.VisibleTx(ctx, tx, id, terms.LevelRead)
		if err != nil {
			return err
		}
		out = *o
		out.Bank, err = bankText(ctx, tx, out)
		return err
	})
	return out, err
}

// Nullable is a member of a patch that may be absent, or null to remove the value.
type Nullable[T any] struct {
	Present bool
	Value   *T
}

// Set is the Nullable that gives the value v, or removes it when v is nil.
func Set[T any](v *T) Nullable[T] { return Nullable[T]{true, v} }

// OperationPatch changes what it names. Splits replaces all the lines.
type OperationPatch struct {
	Account    *uuid.UUID            `json:"account_id"`
	Amount     *money.Money          `json:"amount"`
	OperatedOn Nullable[terms.Date]  `json:"operated_on"`
	BookedOn   Nullable[terms.Date]  `json:"booked_on"`
	ValueOn    Nullable[terms.Date]  `json:"value_on"`
	Payee      *string               `json:"payee"`
	Note       *string               `json:"note"`
	Original   Nullable[money.Money] `json:"original"`
	Project    Nullable[uuid.UUID]   `json:"project_id"`
	Splits     []SplitInput          `json:"splits"`
}

// UnmarshalJSON is also called for null, which tells it from an absent member.
func (n *Nullable[T]) UnmarshalJSON(b []byte) error {
	n.Present = true
	return jsonv2.Unmarshal(b, &n.Value, jsonv2.RejectUnknownMembers(true))
}

// MarshalJSON writes what UnmarshalJSON reads; a member that is absent is left out by omitzero.
func (n Nullable[T]) MarshalJSON() ([]byte, error) { return jsonv2.Marshal(n.Value) }

func (n Nullable[T]) or(old *T) *T {
	if n.Present {
		return n.Value
	}
	return old
}

// keepTransfer makes the transfer line of the patch the one that is there.
func keepTransfer(split []Split, line *Split) error {
	seen := false
	for i := range split {
		if split[i].Kind != "transfer" {
			continue
		}
		if line == nil || seen {
			return base.Invalid("splits")
		}
		seen = true
		split[i].ID, split[i].Transfer = line.ID, line.Transfer
	}
	return nil
}

// patched is cur with the dates, account, amount and lines that p names; split is p.Splits as lines.
// What needs the books is left to the caller.
func patched(cur *Operation, p OperationPatch, split []Split) (Operation, error) {
	next := *cur
	next.Version++
	next.OperatedOn, next.BookedOn, next.ValueOn = p.OperatedOn.or(cur.OperatedOn), p.BookedOn.or(cur.BookedOn), p.ValueOn.or(cur.ValueOn)
	next.Original = p.Original.or(cur.Original)
	if next.Effective() == "" {
		return next, base.Invalid("operated_on")
	}
	if p.Account != nil {
		next.Account = *p.Account
	}
	if p.Amount != nil {
		next.Amount = *p.Amount
	}
	line := cur.TransferLine()
	if split != nil {
		given := slices.Clone(split)
		if err := keepTransfer(given, line); err != nil {
			return next, err
		}
		if !sameLines(given, cur.Splits) {
			next.Splits = given
		}
	} else if p.Amount != nil && len(cur.Splits) == 1 {
		next.Splits = slices.Clone(cur.Splits)
		next.Splits[0].Amount = next.Amount
	}
	// Another amount of the transfer goes through both sides. A cancelled side may come back into
	// its transfer, so its amount stays too; an awaiting one may stop being a transfer.
	if line != nil {
		now := next.TransferLine()
		if (now == nil && cur.Transfer.State == "complete") || (now != nil && !base.SameMoney(&now.Amount, &line.Amount) &&
			(cur.Transfer.State == "complete" || cur.State == "cancelled")) {
			return next, base.Conflict("transfer_other_side")
		}
	}
	return next, nil
}

// UpdateOperation changes an operation of version version. Who may change what follows its state:
// the database refuses on a locked one anything but the payee, the note and the categories.
func (s *Service) UpdateOperation(ctx context.Context, who store.Who, id uuid.UUID, version int, p OperationPatch) (out Operation, err error) {
	if err := CheckDates(p.OperatedOn.Value, p.BookedOn.Value, p.ValueOn.Value); err != nil {
		return out, err
	}
	var split []Split
	if p.Splits != nil {
		if split, err = lines(p.Splits, true); err != nil {
			return out, err
		}
	}
	if p.Note != nil {
		if err := accounts.CheckNote(*p.Note); err != nil {
			return out, err
		}
	}
	var payee string
	if p.Payee != nil {
		if payee, err = names.CleanPayee(*p.Payee); err != nil {
			return out, err
		}
	}
	err = s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		cur, err := s.editable(ctx, tx, id, version)
		if err != nil {
			return err
		}
		next, err := patched(cur, p, split)
		if err != nil {
			return err
		}
		line := cur.TransferLine()
		// Another account is another end for the transfer, now or once a cancelled side comes back.
		if line != nil && next.Account != cur.Account {
			if both, err := s.EditsBothTx(ctx, tx, cur); err != nil {
				return err
			} else if !both {
				return base.Conflict("transfer_other_side")
			}
		}
		// An amount never changes currency: another one is deleted and entered again.
		currency := cur.Amount.Currency
		if next.Account != cur.Account {
			if err := s.db.Require(ctx, tx, next.Account, terms.LevelEdit); err != nil {
				return err
			}
			to, err := base.AccountCurrency(ctx, tx, next.Account)
			if err != nil {
				return err
			}
			if to != currency {
				return &terms.ErrRule{Code: "currency_mismatch"}
			}
		}
		if err := CheckCurrency(&next, currency); err != nil {
			return err
		}
		if next.State == "posted" && next.Effective() != cur.Effective() {
			latest, err := s.LatestTx(ctx, tx)
			if err != nil {
				return err
			}
			if next.Effective() > latest {
				return &terms.ErrRule{Code: "date_in_future"}
			}
		}
		if p.Note != nil {
			next.Note = *p.Note
		}
		if p.Project.Present {
			next.Project = p.Project.Value
			if err := checkProject(ctx, tx, &next); err != nil {
				return err
			}
		}
		if p.Payee != nil && !strings.EqualFold(payee, cur.Payee) {
			if next.PayeeID, next.Payee, err = names.ResolvePayeeTx(ctx, tx, payee); err != nil {
				return err
			}
		}
		// A patch that changes nothing writes nothing: it would block the undo of who wrote last.
		if Unchanged(cur, &next) {
			out = *cur
			return nil
		}
		if err := s.ApplyTx(ctx, tx, seq, "update", cur, &next, 0); err != nil {
			return err
		}
		if recategorised(cur, &next) {
			if err := TeachTx(ctx, tx, &next); err != nil {
				return err
			}
		}
		out = next
		return s.DecorateTx(ctx, tx, &out)
	})
	return out, base.OtherSide(err)
}
