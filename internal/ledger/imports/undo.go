package imports

import (
	"context"
	"errors"
	"slices"
	"strings"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// Taking a whole import back, in sets: thousands of operations one by one take too long, and so does
// a dry run of them.

// WrittenPrefix starts the keys under which a done import keeps every account it wrote on. The history
// of an account out of the author's reach is hidden from them, and a delete there removes nothing:
// only this list tells that something would stay.
const WrittenPrefix = "written:"

func recordWritten(ctx context.Context, tx pgx.Tx, id uuid.UUID, accounts []uuid.UUID) error {
	_, err := tx.Exec(ctx, `INSERT INTO import_account (space_id, import_id, key, account_id, currency)
		SELECT `+base.CurSpace+`, $1, '`+WrittenPrefix+`' || id, id, currency FROM account WHERE space_id = `+base.CurSpace+` AND id = ANY($2)`,
		id, accounts)
	return err
}

// writable reports that the caller may still edit every account the import wrote on.
func (s *Service) writable(ctx context.Context, tx pgx.Tx, id uuid.UUID) (bool, error) {
	editable, err := s.editableAccounts(ctx, tx)
	if err != nil {
		return false, err
	}
	rows, err := tx.Query(ctx, "SELECT account_id FROM import_account WHERE space_id = "+base.CurSpace+
		" AND import_id = $1 AND starts_with(key, $2)", id, WrittenPrefix)
	if err != nil {
		return false, err
	}
	accounts, err := pgx.CollectRows(rows, pgx.RowTo[*uuid.UUID])
	if err != nil {
		return false, err
	}
	return !slices.ContainsFunc(accounts, func(a *uuid.UUID) bool {
		if a == nil {
			return true
		}
		_, ok := editable[*a]
		return !ok
	}), nil
}

// CheckImportTx is check for an import, without reading its operations one by one and without writing: p holds
// what the preview says, steps what there is to take back. It looks itself at whether the caller may still
// edit what the import wrote on, and answers in p, with no error; seq and id must be those of one import of the
// caller, as ImportOfTx gives them. An undo that is not possible is no error: see p.Possible.
func (s *Service) CheckImportTx(ctx context.Context, tx pgx.Tx, seq int64, id uuid.UUID) (p entries.UndoPreview, steps []entries.Reversal, err error) {
	p.Import = &entries.UndoneImport{ID: id}
	if err := tx.QueryRow(ctx, "SELECT file_name FROM import WHERE space_id = "+base.CurSpace+" AND id = $1", id).
		Scan(&p.Import.FileName); err != nil {
		return p, nil, err
	}
	block := func(reason string) (entries.UndoPreview, []entries.Reversal, error) {
		p.Reason = reason
		return p, nil, nil
	}
	if ok, err := s.writable(ctx, tx, id); err != nil {
		return p, nil, err
	} else if !ok {
		return block("changed")
	}

	rows, err := tx.Query(ctx, `SELECT object_id, action, version, before, after, action_ref FROM change_log
		WHERE space_id = `+base.CurSpace+` AND seq = $1 AND author = `+base.CurUser+` AND object = 'operation'
		ORDER BY object_id`, seq)
	if err != nil {
		return p, nil, err
	}
	var ids []uuid.UUID
	before, after, versions := map[uuid.UUID]*entries.Operation{}, map[uuid.UUID]*entries.Operation{}, map[uuid.UUID]int{}
	var op uuid.UUID
	var version int
	var b, a *entries.Operation
	_, err = pgx.ForEachRow(rows, []any{&op, &p.Action, &version, &b, &a, &p.ActionRef}, func() error {
		ids, versions[op], before[op], after[op] = append(ids, op), version, b, a
		b, a = nil, nil
		return nil
	})
	if err != nil {
		return p, nil, err
	}
	p.Import.Operations = len(ids)
	if len(ids) > 0 {
		o := after[ids[0]]
		p.Operation = &entries.UndoOperation{ID: o.ID, Account: o.Account, Amount: o.Amount, Payee: o.Payee, Date: o.Effective()}
	}
	_, opened, err := ImportOfTx(ctx, tx, seq)
	if err != nil {
		return p, nil, err
	}
	if stands, err := s.accounts.OpeningStandsTx(ctx, tx, opened); err != nil {
		return p, nil, err
	} else if !stands {
		return block("account_changed")
	}

	current, err := s.entries.OperationsTx(ctx, tx, ids)
	if err != nil {
		return p, nil, err
	}
	if len(current) != len(ids) {
		return block("changed")
	}
	var accounts []uuid.UUID
	var restoredTo []*entries.Operation
	for i := range current {
		c := &current[i]
		if same, err := entries.UnchangedSinceTx(ctx, tx, "operation", c.ID, c.Version, versions[c.ID]); err != nil {
			return p, nil, err
		} else if !same {
			return block("changed")
		}
		if c.StatementID != nil {
			return block("locked")
		}
		if entries.ClearedSince(c, after[c.ID]) {
			return block("changed")
		}
		accounts = append(accounts, c.Account)
		step := entries.Reversal{Current: c}
		if was := before[c.ID]; was != nil {
			o := *was
			o.Version = c.Version + 1
			o.Status = o.Label()
			step.Target = &o
			restoredTo = append(restoredTo, &o)
		}
		steps = append(steps, step)
	}
	// A start moves back on an account that the import may have written nothing on.
	var starts []uuid.UUID
	var days []string
	for _, m := range opened {
		accounts, starts, days = append(accounts, m.Account), append(starts, m.Account), append(days, m.Before.Date)
	}
	var closed, moved bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM account WHERE space_id = `+base.CurSpace+`
		  AND id = ANY($1) AND closed_at IS NOT NULL),
		EXISTS (SELECT FROM jsonb_array_elements($2) o WHERE NOT EXISTS (
		  SELECT FROM account a JOIN account_private x ON (x.space_id, x.account_id) = (a.space_id, a.id)
		  WHERE a.space_id = `+base.CurSpace+` AND a.id = (o->>'account_id')::uuid AND a.currency = o->'amount'->>'currency'
		    AND (o->>'booked_on' IS NULL OR x.opening_date <= (o->>'booked_on')::date)))
		-- Nor past what was entered since: the operations of the import are gone or restored by then.
		OR EXISTS (SELECT FROM unnest($3::uuid[], $4::text[]) s(account, day) JOIN operation o
		  ON o.space_id = `+base.CurSpace+` AND o.account_id = s.account AND o.booked_on < s.day::date
		  WHERE o.id <> ALL(coalesce($5::uuid[], '{}')))
		-- Nor past the start of a validated statement (trigger check_opening).
		OR EXISTS (SELECT FROM unnest($3::uuid[], $4::text[]) s(account, day) JOIN statement st
		  ON st.space_id = `+base.CurSpace+` AND st.account_id = s.account AND st.state = 'done' AND st.from_on < s.day::date)`,
		accounts, orEmpty(restoredTo), starts, days, ids).Scan(&closed, &moved); err != nil {
		return p, nil, err
	}
	switch {
	case closed:
		return block("account_closed")
	// An opening that the import moved comes back after the operations do.
	case moved:
		return block("account_changed")
	}
	for _, step := range steps {
		if locked, err := entries.BookingLockedTx(ctx, tx, step.Current, step.Target); err != nil {
			return p, nil, err
		} else if locked {
			return block("locked")
		}
	}
	if _, moved, err := ImportOfTx(ctx, tx, seq); err != nil {
		return p, nil, err
	} else if ok, err := s.startStands(ctx, tx, seq, moved); err != nil {
		return p, nil, err
	} else if !ok {
		return block("changed")
	}
	if _, ok, err := s.checkImportedTrades(ctx, tx, seq); err != nil {
		return p, nil, err
	} else if !ok {
		return block("changed")
	}
	p.Possible = true
	return p, steps, nil
}

// orEmpty keeps a nil list from reaching the database as null.
func orEmpty(list []*entries.Operation) []*entries.Operation {
	if list == nil {
		return []*entries.Operation{}
	}
	return list
}

// TakeBackImportTx writes the undo of an import under the number next: its lines and links go, the operations
// it made are removed together, those it changed come back one by one. It checks no right: moved and steps
// must come from ImportOfTx and from a CheckImportTx that found the undo possible, in the same transaction as
// the check, under the number that write gave.
func (s *Service) TakeBackImportTx(ctx context.Context, tx pgx.Tx, next, seq int64, id uuid.UUID, moved []accounts.MovedOpening, steps []entries.Reversal) error {
	for _, sql := range []string{
		"DELETE FROM allocation WHERE space_id = " + base.CurSpace + " AND line_id IN (SELECT id FROM bank_line WHERE space_id = " +
			base.CurSpace + " AND import_id = $1)",
		"DELETE FROM bank_line WHERE space_id = " + base.CurSpace + " AND import_id = $1",
		"DELETE FROM history_entry WHERE space_id = " + base.CurSpace + " AND import_id = $1",
	} {
		if _, err := tx.Exec(ctx, sql, id); err != nil {
			return err
		}
	}
	var made []*entries.Operation
	var ids []uuid.UUID
	for _, step := range steps {
		if step.Target == nil {
			made, ids = append(made, step.Current), append(ids, step.Current.ID)
		} else if err := s.entries.ApplyTx(ctx, tx, next, "undo", step.Current, step.Target, seq); err != nil {
			return err
		}
	}
	if len(made) > 0 {
		tag, err := tx.Exec(ctx, "DELETE FROM operation WHERE space_id = "+base.CurSpace+" AND id = ANY($1)", ids)
		if err != nil {
			return err
		}
		if int(tag.RowsAffected()) != len(ids) {
			return terms.ErrNotFound
		}
		// What apply records for a deletion.
		if _, err := tx.Exec(ctx, `INSERT INTO change_log
			(space_id, seq, object, object_id, account_id, action, author, before, version, undoes)
			SELECT `+base.CurSpace+`, $2, 'operation', (o->>'id')::uuid, (o->>'account_id')::uuid, 'undo', `+base.CurUser+`, o,
			  (o->>'version')::int + 1, $3 FROM jsonb_array_elements($1) o`, made, next, seq); err != nil {
			return err
		}
	}
	if err := s.takeBackTrades(ctx, tx, next, seq); err != nil {
		return err
	}
	for _, m := range moved {
		if err := s.accounts.MoveOpeningTx(ctx, tx, next, m.Account, m.Before.Balance, m.Before.Date); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, "UPDATE import SET state = 'undone' WHERE space_id = "+base.CurSpace+" AND id = $1", id); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, "SET CONSTRAINTS ALL IMMEDIATE")
	return err
}

// PatientTx gives the statements of this transaction the time that thousands of rows need: their deferred
// checks run in one of them. It touches no data.
func PatientTx(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, "SET LOCAL statement_timeout = '30s'")
	return err
}

// NextImport is what « Défaire » would do when the next action is an import: read only, so that it
// holds nothing while it looks. Nil for any other action.
func (s *Service) NextImport(ctx context.Context, who store.Who) (out *entries.UndoPreview, err error) {
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		seq, err := s.plan.NextUndoableTx(ctx, tx, nil)
		if err != nil || seq == nil {
			return err
		}
		id, _, err := ImportOfTx(ctx, tx, *seq)
		if id == nil || err != nil {
			return err
		}
		p, _, err := s.CheckImportTx(ctx, tx, *seq, *id)
		if err == nil && !p.Possible && p.Reason == "changed" {
			// One that nothing brings back is passed over, which is for plan to do.
			if stuck, err := entries.ClearedForGoodTx(ctx, tx, *seq); err != nil || stuck {
				return err
			}
		}
		out = &p
		return err
	})
	return out, err
}

// UndoImport takes back a whole import of the caller: its lines, the operations it made, and what it
// changed in those it linked. An account it made stays. All of it, or nothing.
func (s *Service) UndoImport(ctx context.Context, who store.Who, id uuid.UUID) error {
	return s.db.Write(ctx, who, func(tx pgx.Tx, next int64) error {
		if err := PatientTx(ctx, tx); err != nil {
			return err
		}
		var seq int64
		err := tx.QueryRow(ctx, "SELECT seq FROM import WHERE space_id = "+base.CurSpace+" AND id = $1 AND author = "+base.CurUser+
			" AND state = 'done'", id).Scan(&seq)
		if errors.Is(err, pgx.ErrNoRows) {
			return terms.ErrNotFound
		}
		if err != nil {
			return err
		}
		// One answer that names nothing, whatever the account out of reach holds.
		if ok, err := s.writable(ctx, tx, id); err != nil {
			return err
		} else if !ok {
			return base.Conflict("undo_blocked")
		}
		p, steps, err := s.CheckImportTx(ctx, tx, seq, id)
		if err != nil {
			return err
		}
		if !p.Possible {
			return base.Conflict("undo_" + strings.ReplaceAll(p.Reason, "account_changed", "changed"))
		}
		_, moved, err := ImportOfTx(ctx, tx, seq)
		if err != nil {
			return err
		}
		err = base.Translate(s.TakeBackImportTx(ctx, tx, next, seq, id, moved, steps))
		var rule *terms.ErrRule
		if errors.As(err, &rule) {
			return base.Conflict("undo_changed")
		}
		return err
	})
}
