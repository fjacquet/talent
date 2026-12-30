package entries

import (
	"context"
	"errors"
	"slices"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/jackc/pgx/v5"
)

// How operations are read and written, by every action on them.

// missing is the answer for an operation that is not there to see: gone when the caller saw it go.
func missing(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	var deleted bool
	// A move that leaves the caller's sight is not a deletion.
	err := tx.QueryRow(ctx, `SELECT after IS NULL AND action <> 'moved' FROM change_log WHERE space_id = `+base.CurSpace+`
		AND object = 'operation' AND object_id = $1 ORDER BY seq DESC, after IS NULL LIMIT 1`, id).Scan(&deleted)
	switch {
	case errors.Is(err, pgx.ErrNoRows) || err == nil && !deleted:
		return terms.ErrNotFound
	case err != nil:
		return err
	}
	return terms.ErrGone
}

// IDsInOrder is the ids of $1, each once, with the place n where it comes first.
const IDsInOrder = `(SELECT id, min(n) AS n FROM unnest($1::uuid[]) WITH ORDINALITY u(id, n) GROUP BY id) i`

// OperationsTx reads those of ids that the caller sees, in the order of ids. It asks for no level: row-level
// security decides, under the transaction of the caller.
func (s *Service) OperationsTx(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) ([]Operation, error) {
	rows, err := tx.Query(ctx, `SELECT o.id, o.account_id, o.currency, o.amount::text, o.operated_on::text, o.booked_on::text,
		o.value_on::text, o.payee_id, coalesce(p.name, ''), coalesce(o.note, ''), o.original_amount::text, o.original_currency,
		coalesce(o.printed_rate::text, ''), o.state, o.cleared_by, o.cleared_at, o.statement_id, o.created_by, o.version, o.project_id
		FROM `+IDsInOrder+` JOIN operation o ON o.id = i.id LEFT JOIN payee p ON p.space_id = o.space_id AND p.id = o.payee_id
		WHERE o.space_id = `+base.CurSpace+` ORDER BY i.n`, ids)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (o Operation, err error) {
		var currency, amount string
		var original, originalCurrency *string
		err = row.Scan(&o.ID, &o.Account, &currency, &amount, &o.OperatedOn, &o.BookedOn, &o.ValueOn, &o.PayeeID, &o.Payee,
			&o.Note, &original, &originalCurrency, &o.PrintedRate, &o.State, &o.ClearedBy, &o.ClearedAt, &o.StatementID,
			&o.CreatedBy, &o.Version, &o.Project)
		if err != nil {
			return o, err
		}
		if o.ClearedAt != nil {
			*o.ClearedAt = o.ClearedAt.UTC()
		}
		if o.Amount, err = money.Parse(amount, currency); err != nil {
			return o, err
		}
		if original != nil {
			m, err := money.Parse(*original, *originalCurrency)
			if err != nil {
				return o, err
			}
			o.Original = &m
		}
		o.Status, o.Splits = o.Label(), []Split{}
		return o, nil
	})
	if err != nil || len(list) == 0 {
		return list, err
	}
	at := map[uuid.UUID]*Operation{}
	for i := range list {
		at[list[i].ID] = &list[i]
	}
	rows, err = tx.Query(ctx, `SELECT operation_id, id, kind, category_id, transfer_id, amount::text, currency, refund,
		coalesce(note, ''), excluded, budget_shift FROM split WHERE space_id = `+base.CurSpace+` AND operation_id = ANY($1) ORDER BY position, id`, ids)
	if err != nil {
		return nil, err
	}
	var id uuid.UUID
	var l Split
	var amount, currency string
	_, err = pgx.ForEachRow(rows, []any{&id, &l.ID, &l.Kind, &l.Category, &l.Transfer, &amount, &currency, &l.Refund, &l.Note, &l.Excluded, &l.BudgetShift},
		func() (err error) {
			if l.Amount, err = money.Parse(amount, currency); err != nil {
				return err
			}
			if o := at[id]; o != nil {
				o.Splits = append(o.Splits, l)
			}
			l = Split{}
			return nil
		})
	if err != nil {
		return nil, err
	}
	all := make([]*Operation, len(list))
	for i := range list {
		all[i] = &list[i]
	}
	return list, s.DecorateTx(ctx, tx, all...)
}

// OperationTx is one of them, nil when the caller does not see it. It asks for no level: a caller that changes
// the operation must require edit on its account first.
func (s *Service) OperationTx(ctx context.Context, tx pgx.Tx, id uuid.UUID) (*Operation, error) {
	list, err := s.OperationsTx(ctx, tx, []uuid.UUID{id})
	if err != nil || len(list) == 0 {
		return nil, err
	}
	return &list[0], nil
}

// VisibleTx is OperationTx with the refusals of a route: it checks itself that the caller has the level min on
// the account.
func (s *Service) VisibleTx(ctx context.Context, tx pgx.Tx, id uuid.UUID, min int) (*Operation, error) {
	o, err := s.OperationTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if o == nil {
		return nil, missing(ctx, tx, id)
	}
	return o, s.db.Require(ctx, tx, o.Account, min)
}

// editable is the operation that a change of version version may act on.
func (s *Service) editable(ctx context.Context, tx pgx.Tx, id uuid.UUID, version int) (*Operation, error) {
	cur, err := s.VisibleTx(ctx, tx, id, terms.LevelEdit)
	if err != nil {
		return nil, err
	}
	if cur.Version != version {
		return nil, &terms.ErrConflict{Code: "version_conflict", Current: *cur}
	}
	return cur, nil
}

// ApplyTx writes an operation as ApplyOwnedTx does, and refuses to move the money of a movement. It does not
// check rights: the caller must have required edit on the account of old and of next, and pass the seq of its
// write.
func (s *Service) ApplyTx(ctx context.Context, tx pgx.Tx, seq int64, action string, old, next *Operation, undoes int64) error {
	if old != nil {
		if err := guardTrade(ctx, tx, action, old, next); err != nil {
			return err
		}
	}
	return s.ApplyOwnedTx(ctx, tx, seq, action, old, next, undoes)
}

// thereStill is the project $16, or none when it was deleted since: an undo then brings the rest back.
const thereStill = "(SELECT id FROM project WHERE space_id = " + base.CurSpace + " AND id = $16)"

// ApplyOwnedTx is the one way an operation and its history are written: nil old enters it, nil next removes
// it. next holds its new version. A row that row-level security leaves untouched is a refusal. Only the
// movements and their undo call it for the operation of a movement. It does not check rights: the caller must
// have required edit on the account of old and of next, and pass the seq of its write.
func (s *Service) ApplyOwnedTx(ctx context.Context, tx pgx.Tx, seq int64, action string, old, next *Operation, undoes int64) error {
	// The history keeps what the books hold, never what one person saw of a transfer or of a logo.
	if old != nil {
		o := *old
		o.Transfer, o.Logo, o.Schedule, o.Trade = nil, nil, nil, nil
		old = &o
	}
	if next != nil {
		next.Status = next.Label()
		o := *next
		o.Transfer, o.Logo, o.Schedule, o.Trade = nil, nil, nil, nil
		next = &o
	}
	one := func(sql string, args ...any) error {
		tag, err := tx.Exec(ctx, sql, args...)
		if err == nil && tag.RowsAffected() != 1 {
			return terms.ErrNotFound
		}
		return err
	}
	var values []any
	if next != nil {
		var original, originalCurrency *string
		if m := next.Original; m != nil {
			a := m.String()
			original, originalCurrency = &a, &m.Currency
		}
		values = []any{next.ID, next.Account, next.Amount.String(), next.OperatedOn.Text(), next.BookedOn.Text(),
			next.ValueOn.Text(), original, originalCurrency, next.PrintedRate, next.State, next.ClearedBy, next.ClearedAt,
			next.PayeeID, next.Note, next.Version, next.Project}
	}
	var err error
	switch {
	case next == nil:
		err = one("DELETE FROM operation WHERE space_id = "+base.CurSpace+" AND id = $1", old.ID)
	case old == nil:
		err = one(`INSERT INTO operation (space_id, id, account_id, amount, operated_on, booked_on, value_on,
			original_amount, original_currency, printed_rate, state, cleared_by, cleared_at, payee_id, note, version,
			project_id, currency, created_by) VALUES (`+base.CurSpace+`, $1, $2, $3::text::numeric, nullif($4, '')::date, nullif($5, '')::date,
			nullif($6, '')::date, $7::text::numeric, $8, nullif($9, '')::numeric, $10, $11, $12, $13, nullif($14, ''), $15,
			`+thereStill+`, $17, $18)`, append(values, next.Amount.Currency, next.CreatedBy)...)
	default:
		err = one(`UPDATE operation SET account_id = $2, amount = $3::text::numeric, operated_on = nullif($4, '')::date,
			booked_on = nullif($5, '')::date, value_on = nullif($6, '')::date, original_amount = $7::text::numeric,
			original_currency = $8, printed_rate = nullif($9, '')::numeric, state = $10, cleared_by = $11, cleared_at = $12,
			payee_id = $13, note = nullif($14, ''), version = $15,
			project_id = `+thereStill+` WHERE space_id = `+base.CurSpace+` AND id = $1`, values...)
	}
	if err != nil {
		return err
	}
	// Unchanged lines stay: a locked or closed operation accepts no rewrite of its frozen ones, and a
	// transfer line written again would ask for rights on both sides.
	if next != nil {
		var before []Split
		if old != nil {
			before = old.Splits
		}
		if err := writeLines(ctx, tx, next, before); err != nil {
			return err
		}
	}
	if old != nil && next != nil && old.Account != next.Account {
		if _, err := tx.Exec(ctx, "SELECT follow_claims($1)", next.ID); err != nil {
			return err
		}
	}

	c := base.Change{Object: "operation", Action: action, Undoes: undoes}
	switch {
	case next == nil:
		c.ID, c.Account, c.Before, c.Version = old.ID, old.Account, old, old.Version+1
	case old == nil:
		c.ID, c.Account, c.After, c.Version = next.ID, next.Account, next, next.Version
	case old.Account != next.Account:
		// Each side on its own account: who reads one learns nothing of the other.
		out := base.Change{Object: "operation", ID: old.ID, Account: old.Account, Action: "moved", Before: old,
			Version: next.Version, Undoes: undoes}
		if err := base.Record(ctx, tx, seq, out); err != nil {
			return err
		}
		c.ID, c.Account, c.Action, c.After, c.Version = next.ID, next.Account, "moved", next, next.Version
	default:
		c.ID, c.Account, c.Before, c.After, c.Version = next.ID, next.Account, old, next, next.Version
	}
	return base.Record(ctx, tx, seq, c)
}

// writeLines makes the lines of o what o says, from before, touching only those that differ.
func writeLines(ctx context.Context, tx pgx.Tx, o *Operation, before []Split) error {
	at := map[uuid.UUID]int{}
	for i, l := range before {
		at[l.ID] = i
	}
	kept := make([]uuid.UUID, len(o.Splits))
	for i, l := range o.Splits {
		kept[i] = l.ID
	}
	if slices.ContainsFunc(before, func(l Split) bool { return !slices.Contains(kept, l.ID) }) {
		if _, err := tx.Exec(ctx, "DELETE FROM split WHERE space_id = "+base.CurSpace+" AND operation_id = $1 AND id <> ALL($2)",
			o.ID, kept); err != nil {
			return err
		}
	}
	for i, l := range o.Splits {
		sql := `INSERT INTO split
			(space_id, id, operation_id, account_id, currency, amount, kind, category_id, transfer_id, refund, position, note,
			excluded, budget_shift) VALUES (` + base.CurSpace + `, $1, $2, $3, $4, $5::text::numeric, $6, $7, $8, $9, $10, nullif($11, ''), $12, $13)`
		args := []any{l.ID, o.ID, o.Account, l.Amount.Currency, l.Amount.String(), l.Kind, l.Category, l.Transfer, l.Refund, i, l.Note,
			l.Excluded, l.BudgetShift}
		if j, ok := at[l.ID]; ok {
			if i == j && sameLines([]Split{before[j]}, []Split{l}) {
				continue
			}
			sql = `UPDATE split SET amount = $2::text::numeric, kind = $3, category_id = $4, transfer_id = $5, refund = $6,
				position = $7, note = nullif($8, ''), excluded = $9, budget_shift = $10 WHERE space_id = ` + base.CurSpace + ` AND id = $1`
			args = []any{l.ID, l.Amount.String(), l.Kind, l.Category, l.Transfer, l.Refund, i, l.Note, l.Excluded, l.BudgetShift}
		}
		tag, err := tx.Exec(ctx, sql, args...)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return terms.ErrNotFound
		}
	}
	return nil
}
