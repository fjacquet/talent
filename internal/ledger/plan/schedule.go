package plan

// Repeating operations (design/echeances-budgets.md). A series writes its near occurrences as ordinary
// planned operations; schedule_occurrence keeps which day of which series each one is.

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/auth"
	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

const (
	// horizon is how many days ahead the occurrences are written.
	horizon = 45
	// backdate is how far before today a new series may start writing, so that what was due this
	// month is listed as late and nothing older is made up.
	backdate = 31
)

// Template is what each occurrence of a series is. Amount is signed; on a series of transfers it is
// what is sent, positive, and Received what arrives.
type Template struct {
	Amount      money.Money  `json:"amount"`
	Received    *money.Money `json:"received,omitempty"`
	Fee         *money.Money `json:"fee,omitempty"`
	FeeCategory *uuid.UUID   `json:"fee_category_id,omitempty"`
	// The budget marks of the fee line, as a split has them.
	FeeExcluded bool   `json:"fee_excluded,omitempty"`
	FeeShift    int    `json:"fee_budget_shift,omitempty"`
	Payee       string `json:"payee,omitempty"`
	// PayeeID is the server's: a rename or a merge keeps the series on the same payee. The name serves
	// without it.
	PayeeID      *uuid.UUID           `json:"payee_id,omitempty"`
	Note         string               `json:"note,omitempty"`
	ReceivedNote string               `json:"received_note,omitempty"`
	Splits       []entries.SplitInput `json:"splits,omitempty"`
}

// ScheduleInput creates a series, or says all of what one becomes. From takes the accounts, the
// template and the first day from an operation that exists.
type ScheduleInput struct {
	ID      uuid.UUID  `json:"id"`
	From    *uuid.UUID `json:"from_operation"`
	Account uuid.UUID  `json:"account_id"`
	To      *uuid.UUID `json:"to_account_id"`
	Template
	Rule
	Tolerance   *money.Money `json:"tolerance"`
	AutoConfirm bool         `json:"auto_confirm"`
	Remind      int          `json:"remind_days"`
}

// Schedule is a series as the API answers it. Later are the days that the rule gives beyond what is
// written, for the calendar alone.
type Schedule struct {
	ID      uuid.UUID  `json:"id"`
	Account uuid.UUID  `json:"account_id"`
	To      *uuid.UUID `json:"to_account_id,omitempty"`
	Template
	Rule
	Tolerance   money.Money `json:"tolerance"`
	AutoConfirm bool        `json:"auto_confirm"`
	Remind      int         `json:"remind_days"`
	Version     int         `json:"version"`
	// Stopped: its author may no longer write it, and somebody who may has to take it over.
	Stopped bool `json:"stopped"`
	// Ended: its rule has no day left.
	Ended bool         `json:"ended"`
	Later []terms.Date `json:"later"`

	replayed bool
}

// Replayed reports that a creation was already done and nothing was written.
func (s Schedule) Replayed() bool { return s.replayed }

// Series is a row of schedule, as the history and the export keep it.
type Series struct {
	ID        uuid.UUID  `json:"id"`
	Account   uuid.UUID  `json:"account_id"`
	To        *uuid.UUID `json:"to_account_id,omitempty"`
	Author    uuid.UUID  `json:"author"`
	Template  Template   `json:"template"`
	Rule      Rule       `json:"rule"`
	Tolerance string     `json:"tolerance"`
	Auto      bool       `json:"auto_confirm"`
	Remind    int        `json:"remind_days"`
	WriteFrom terms.Date `json:"write_from"`
	AutoFrom  terms.Date `json:"auto_from"`
	// StepFrom is where the present step begins to count: the day of its change, or the day after the
	// last occurrence ahead that stayed of the step before. Absent while the step never changed.
	StepFrom *terms.Date `json:"step_from,omitempty"`
	Stopped  *time.Time  `json:"stopped_at,omitempty"`
	Version  int         `json:"version"`
}

// Accounts are those the series writes on.
func (se *Series) Accounts() []uuid.UUID {
	if se.To == nil {
		return []uuid.UUID{se.Account}
	}
	return []uuid.UUID{se.Account, *se.To}
}

// Mark is one side of one day that a series wrote.
type Mark struct {
	Day       terms.Date `json:"day"`
	Account   uuid.UUID  `json:"account_id"`
	Operation uuid.UUID  `json:"operation_id"`
}

// seriesState is one side of a change of a series in the history: the row, nil when there is none, and
// the marks that the change removed (before) or added (after).
type seriesState struct {
	To     *uuid.UUID `json:"to_account_id,omitempty"`
	Series *Series    `json:"schedule"`
	Marks  []Mark     `json:"marks,omitempty"`
}

// ReadableSeries says again in SQL which series row-level security shows.
// alias goes into the SQL as is, so it is never from input. The result begins with AND; it is empty when the
// checks of rights are off, in tests.
func (s *Service) ReadableSeries(alias string) string {
	if s.db.SkipAccessChecks() {
		return ""
	}
	seen := "(SELECT account_id FROM account_access WHERE space_id = " + base.CurSpace + " AND user_id = " + base.CurUser + " AND level >= 2)"
	return " AND " + alias + ".account_id IN " + seen + " AND (" + alias + ".to_account_id IS NULL OR " +
		alias + ".to_account_id IN " + seen + ")"
}

// LoadSeriesTx reads the series that the caller sees, or only the one asked for; it filters by what the caller
// sees itself.
func (s *Service) LoadSeriesTx(ctx context.Context, tx pgx.Tx, only uuid.UUID) ([]Series, error) {
	rows, err := tx.Query(ctx, `SELECT s.id, s.account_id, s.to_account_id, s.author, s.template, s.every_n, s.unit,
		s.starts_on::text, s.ends_on::text, coalesce(s.times, 0), s.tolerance::text, s.auto_confirm, s.remind_days,
		s.write_from::text, s.auto_from::text, s.step_from::text, s.stopped_at, s.version FROM schedule s
		WHERE s.space_id = `+base.CurSpace+` AND ($1::uuid IS NULL OR s.id = $1)`+s.ReadableSeries("s")+` ORDER BY s.id`, base.Optional(only))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (se Series, err error) {
		err = row.Scan(&se.ID, &se.Account, &se.To, &se.Author, &se.Template, &se.Rule.Every, &se.Rule.Unit, &se.Rule.Start,
			&se.Rule.Until, &se.Rule.Count, &se.Tolerance, &se.Auto, &se.Remind, &se.WriteFrom, &se.AutoFrom, &se.StepFrom, &se.Stopped,
			&se.Version)
		return se, err
	})
}

// ownSeries is the series of id, for who may write every account of it.
func (s *Service) ownSeries(ctx context.Context, tx pgx.Tx, id uuid.UUID) (*Series, error) {
	list, err := s.LoadSeriesTx(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, terms.ErrNotFound
	}
	for _, account := range list[0].Accounts() {
		if err := s.db.Require(ctx, tx, account, terms.LevelEdit); err != nil {
			return nil, err
		}
	}
	return &list[0], nil
}

// MarksOfTx are the days that a series has written. It does not check rights: the caller must have seen the
// series.
func MarksOfTx(ctx context.Context, tx pgx.Tx, id uuid.UUID) ([]Mark, error) {
	rows, err := tx.Query(ctx, "SELECT day::text, account_id, operation_id FROM schedule_occurrence WHERE space_id = "+
		base.CurSpace+" AND schedule_id = $1 ORDER BY day, account_id", id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Mark])
}

func addMarks(ctx context.Context, tx pgx.Tx, id uuid.UUID, marks []Mark) error {
	for _, m := range marks {
		if _, err := tx.Exec(ctx, "INSERT INTO schedule_occurrence (space_id, schedule_id, day, account_id, operation_id) VALUES ("+
			base.CurSpace+", $1, $2::text::date, $3, $4)", id, string(m.Day), m.Account, m.Operation); err != nil {
			return err
		}
	}
	return nil
}

func removeMarks(ctx context.Context, tx pgx.Tx, id uuid.UUID, marks []Mark) error {
	for _, m := range marks {
		if _, err := tx.Exec(ctx, "DELETE FROM schedule_occurrence WHERE space_id = "+base.CurSpace+
			" AND schedule_id = $1 AND day = $2::text::date AND account_id = $3", id, string(m.Day), m.Account); err != nil {
			return err
		}
	}
	return nil
}

// saveSeries writes the row, new or changed. The policies ask that its author be who writes.
func saveSeries(ctx context.Context, tx pgx.Tx, se *Series, isNew bool) error {
	sql := `UPDATE schedule SET author = $4, template = $5, every_n = $6, unit = $7, starts_on = $8::text::date,
		ends_on = $9::text::date, times = nullif($10::integer, 0), tolerance = $11::text::numeric, auto_confirm = $12,
		remind_days = $13, write_from = $14::text::date, auto_from = $15::text::date, stopped_at = $16, version = $17,
		step_from = nullif($18, '')::date
		WHERE space_id = ` + base.CurSpace + ` AND id = $1 AND account_id = $2 AND to_account_id IS NOT DISTINCT FROM $3::uuid`
	if isNew {
		sql = `INSERT INTO schedule (space_id, id, account_id, to_account_id, author, template, every_n, unit, starts_on,
			ends_on, times, tolerance, auto_confirm, remind_days, write_from, auto_from, stopped_at, version, step_from)
			VALUES (` + base.CurSpace + `, $1, $2, $3, $4, $5, $6, $7, $8::text::date, $9::text::date, nullif($10::integer, 0),
			$11::text::numeric, $12, $13, $14::text::date, $15::text::date, $16, $17, nullif($18, '')::date)`
	}
	var until *string
	if se.Rule.Until != nil {
		text := string(*se.Rule.Until)
		until = &text
	}
	tag, err := tx.Exec(ctx, sql, se.ID, se.Account, se.To, se.Author, se.Template, se.Rule.Every, se.Rule.Unit,
		string(se.Rule.Start), until, se.Rule.Count, se.Tolerance, se.Auto, se.Remind, string(se.WriteFrom),
		string(se.AutoFrom), se.Stopped, se.Version, se.StepFrom.Text())
	if err == nil && tag.RowsAffected() != 1 {
		return terms.ErrNotFound
	}
	return err
}

// dropSeries removes a series with its marks. A row that row-level security leaves untouched is a
// refusal, not a success.
func dropSeries(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	tag, err := tx.Exec(ctx, "DELETE FROM schedule WHERE space_id = "+base.CurSpace+" AND id = $1", id)
	if err == nil && tag.RowsAffected() != 1 {
		return terms.ErrNotFound
	}
	return err
}

// recordSeries puts a change of the series se in the history of its account, which follows the rights
// on it. A second account is named on both sides of the change, for the policy that asks for it too.
func recordSeries(ctx context.Context, tx pgx.Tx, seq int64, se *Series, action string, before, after seriesState,
	undoes int64) error {
	version := 0
	if after.Series != nil {
		version = after.Series.Version
	}
	before.To, after.To = se.To, se.To
	return base.Record(ctx, tx, seq, base.Change{Object: "schedule", ID: se.ID, Account: se.Account, Action: action, Before: before,
		After: after, Version: version, Undoes: undoes})
}

// CurrentTx is t as the books name things now: a category merged or replaced, a payee renamed or merged. It
// reads no account: there is no right to check.
func CurrentTx(ctx context.Context, tx pgx.Tx, t Template) (Template, error) {
	out, err := currentAll(ctx, tx, []Template{t})
	if err != nil {
		return t, err
	}
	return out[0], nil
}

// currentAll is current for many, the names asked in one query: one series after another costs too much.
func currentAll(ctx context.Context, tx pgx.Tx, list []Template) ([]Template, error) {
	categories, payees := namedBy(list)
	// A category becomes what follow_category says; a payee, under the caller's sight, the one it was
	// merged into.
	now, called := map[uuid.UUID]*uuid.UUID{}, map[uuid.UUID]string{}
	if len(categories)+len(payees) > 0 {
		rows, err := tx.Query(ctx, "SELECT c, follow_category(c), '' FROM unnest($1::uuid[]) c UNION ALL "+
			"SELECT p.id, t.id, t.name FROM payee p JOIN payee t ON t.space_id = p.space_id AND t.id = "+
			"coalesce(p.merged_into, p.id) WHERE p.space_id = "+base.CurSpace+" AND p.id = ANY($2)", categories, payees)
		if err != nil {
			return nil, err
		}
		var was uuid.UUID
		var is *uuid.UUID
		var name string
		if _, err := pgx.ForEachRow(rows, []any{&was, &is, &name}, func() error {
			now[was], called[was] = base.Clone(is), name
			return nil
		}); err != nil {
			return nil, err
		}
	}
	out := slices.Clone(list)
	for n, t := range list {
		x := &out[n]
		*x = followed(t, now, called)
		// Without its id, by its name; else it is still to be made.
		if x.PayeeID == nil && x.Payee != "" {
			var id uuid.UUID
			err := tx.QueryRow(ctx, names.PayeeByName("$1"), x.Payee).Scan(&id, &x.Payee)
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			if err != nil {
				return nil, err
			}
			x.PayeeID = &id
		}
	}
	return out, nil
}

// expected are those drafts as the books would hold them now. It writes nothing.
func expected(ctx context.Context, tx pgx.Tx, who uuid.UUID, se *Series, day terms.Date) ([]*entries.Operation, error) {
	now := *se
	var err error
	if now.Template, err = CurrentTx(ctx, tx, se.Template); err != nil {
		return nil, err
	}
	ops, err := drafts(&now, day)
	if err != nil {
		return nil, err
	}
	for _, o := range ops {
		o.State, o.CreatedBy, o.PayeeID = "planned", who, now.Template.PayeeID
	}
	return ops, nil
}

// wanted is expected with the payee made when there is none of that name yet.
func wanted(ctx context.Context, tx pgx.Tx, who uuid.UUID, se *Series, day terms.Date) ([]*entries.Operation, error) {
	ops, err := expected(ctx, tx, who, se, day)
	if err != nil {
		return nil, err
	}
	for _, o := range ops {
		if o.PayeeID == nil {
			if o.PayeeID, o.Payee, err = names.ResolvePayeeTx(ctx, tx, o.Payee); err != nil {
				return nil, err
			}
		}
	}
	return ops, nil
}

// writeDue writes the occurrences of se that are due within the horizon and not yet written.
func (s *Service) writeDue(ctx context.Context, tx pgx.Tx, seq int64, who uuid.UUID, se *Series, today terms.Date) (added []Mark, err error) {
	if se.Stopped != nil {
		return nil, nil
	}
	marks, err := MarksOfTx(ctx, tx, se.ID)
	if err != nil {
		return nil, err
	}
	for _, day := range se.unheld(marks, se.WriteFrom, base.AddDays(today, horizon)) {
		ops, err := wanted(ctx, tx, who, se, day)
		if err != nil {
			return nil, err
		}
		for _, o := range ops {
			currency, err := base.AccountCurrency(ctx, tx, o.Account)
			if err != nil {
				return nil, err
			}
			if err := entries.CheckCurrency(o, currency); err != nil {
				return nil, err
			}
			if err := s.entries.ApplyTx(ctx, tx, seq, "create", nil, o, 0); err != nil {
				return nil, err
			}
			added = append(added, Mark{day, o.Account, o.ID})
		}
	}
	return added, addMarks(ctx, tx, se.ID, added)
}

// occurrence is one day of a series with its operations as they are now, in the order of its marks;
// nil stands for one that is gone or out of sight.
type occurrence struct {
	day   terms.Date
	marks []Mark
	ops   []*entries.Operation
}

// planned reports that all of the day is still to come: a side that happened keeps the other.
func (o occurrence) planned() bool {
	return !slices.ContainsFunc(o.ops, func(x *entries.Operation) bool { return x == nil || x.State != "planned" })
}

func (s *Service) occurrences(ctx context.Context, tx pgx.Tx, marks []Mark) (days []occurrence, err error) {
	ids := make([]uuid.UUID, len(marks))
	for i, m := range marks {
		ids[i] = m.Operation
	}
	list, err := s.entries.OperationsTx(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	return byDay(marks, list), nil
}

// revise brings the occurrences still planned and not changed apart from what old wrote to what cur
// writes, and removes those to come that cur no longer has. It answers the marks it removed.
func (s *Service) revise(ctx context.Context, tx pgx.Tx, seq int64, action string, undoes int64, who uuid.UUID,
	old, cur *Series, today terms.Date) (removed []Mark, err error) {
	marks, err := MarksOfTx(ctx, tx, cur.ID)
	if err != nil {
		return nil, err
	}
	days, err := s.occurrences(ctx, tx, marks)
	if err != nil {
		return nil, err
	}
	for _, d := range days {
		if !d.planned() {
			continue
		}
		was, err := wanted(ctx, tx, who, old, d.day)
		if err != nil {
			return nil, err
		}
		if d.changedApart(was) {
			continue
		}
		if len(cur.Rule.Days(d.day, d.day)) == 0 {
			if d.day < today {
				continue
			}
			for _, op := range d.ops {
				if err := s.entries.ApplyTx(ctx, tx, seq, action, op, nil, undoes); err != nil {
					return nil, err
				}
			}
			removed = append(removed, d.marks...)
			continue
		}
		becomes, err := wanted(ctx, tx, who, cur, d.day)
		if err != nil {
			return nil, err
		}
		for _, op := range d.ops {
			next := rewritten(op, sideOn(becomes, op.Account))
			if entries.Unchanged(op, &next) {
				continue
			}
			if err := s.entries.ApplyTx(ctx, tx, seq, action, op, &next, undoes); err != nil {
				return nil, err
			}
		}
	}
	return removed, removeMarks(ctx, tx, cur.ID, removed)
}

// describe checks what a person says of a series and puts it into se. had is what the series, or the
// operation it starts from, held: what is said as it was served keeps the ids it has, so that a later
// undo of a merge or a rename still reaches it.
func (s *Service) describe(ctx context.Context, tx pgx.Tx, se *Series, in ScheduleInput, had *Template) error {
	se.Template, se.Rule, se.Auto, se.Remind = in.Template, in.Rule, in.AutoConfirm, in.Remind
	se.Template.PayeeID = nil
	if err := checkRepeat(se.Template, se.Rule, se.Remind); err != nil {
		return err
	}
	ops, err := drafts(se, se.Rule.Start)
	if err != nil {
		return err
	}
	// Refused now, not on the day the first one is written.
	var closed bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM account WHERE space_id = "+base.CurSpace+
		" AND id = ANY($1) AND closed_at IS NOT NULL)", se.Accounts()).Scan(&closed); err != nil {
		return err
	}
	if closed {
		return base.Conflict("account_closed")
	}
	for _, o := range ops {
		currency, err := base.AccountCurrency(ctx, tx, o.Account)
		if err != nil {
			return err
		}
		if err := entries.CheckCurrency(o, currency); err != nil {
			return err
		}
		sum := money.Money{Currency: currency}
		for _, l := range o.Splits {
			if l.Category != nil {
				var there bool
				if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM category WHERE space_id = "+base.CurSpace+" AND id = $1)",
					l.Category).Scan(&there); err != nil {
					return err
				}
				if !there {
					return base.Invalid("category_id")
				}
			}
			if sum, err = sum.Add(l.Amount); err != nil {
				return &terms.ErrRule{Code: "amount_range"}
			}
		}
		if !base.SameMoney(&sum, &o.Amount) {
			return &terms.ErrRule{Code: "operation_unbalanced"}
		}
	}
	se.Tolerance = "0"
	if t := in.Tolerance; t != nil {
		if t.Currency != ops[0].Amount.Currency || t.Amount.Sign() < 0 {
			return base.Invalid("tolerance")
		}
		se.Tolerance = t.String()
	}
	return keep(ctx, tx, se, had, ops[0].Payee)
}

// keep gives se the ids that had held for what is said unchanged, and the payee its id. payee is the
// name as cleaned.
func keep(ctx context.Context, tx pgx.Tx, se *Series, had *Template, payee string) error {
	t := &se.Template
	t.Splits = slices.Clone(t.Splits)
	t.Payee = payee
	if had != nil {
		now, err := CurrentTx(ctx, tx, *had)
		if err != nil {
			return err
		}
		*t = t.withIDs(*had, now)
	}
	if payee != "" && t.PayeeID == nil {
		var err error
		t.PayeeID, t.Payee, err = names.ResolvePayeeTx(ctx, tx, payee)
		return err
	}
	return nil
}

// CreateSchedule makes a series and writes what is due of it, in one action. Sent again it answers
// the series as it is now.
// It is for who may edit every account of the series, and the operation it starts from; sent again it asks only
// to see the series.
func (s *Service) CreateSchedule(ctx context.Context, who store.Who, in ScheduleInput) (out Schedule, err error) {
	if in.ID == uuid.Nil() {
		return out, base.Invalid("id")
	}
	err = s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		have, err := s.LoadSeriesTx(ctx, tx, in.ID)
		if err != nil {
			return err
		}
		if len(have) > 0 {
			out, err = s.answer(ctx, tx, &have[0])
			out.replayed = true
			return err
		}
		today, err := s.db.Day(ctx, tx)
		if err != nil {
			return err
		}
		se := &Series{ID: in.ID, Account: in.Account, To: in.To, Author: who.User, AutoFrom: today, Version: 1}
		var source []Mark
		var had *Template
		if in.From != nil {
			if source, err = s.fromOperation(ctx, tx, se, &in); err != nil {
				return err
			}
			had = &in.Template
		}
		for _, account := range se.Accounts() {
			if err := s.db.Require(ctx, tx, account, terms.LevelEdit); err != nil {
				return err
			}
		}
		if err := s.describe(ctx, tx, se, in, had); err != nil {
			return err
		}
		se.WriteFrom = max(se.Rule.Start, base.AddDays(today, -backdate))
		if source != nil {
			// What came before the operation it starts from is in the books already, or never was.
			se.WriteFrom = max(base.AddDays(se.Rule.Start, 1), today)
		}
		if err := saveSeries(ctx, tx, se, true); err != nil {
			return err
		}
		if err := addMarks(ctx, tx, se.ID, source); err != nil {
			return err
		}
		added, err := s.writeDue(ctx, tx, seq, who.User, se, today)
		if err != nil {
			return err
		}
		if err := recordSeries(ctx, tx, seq, se, "create", seriesState{}, seriesState{Series: se, Marks: append(source, added...)}, 0); err != nil {
			return err
		}
		out, err = s.answer(ctx, tx, se)
		return err
	})
	return out, err
}

// fromOperation takes the accounts, the template and the first day of se from the operation that in
// names, with its other side when it is a transfer, and answers their marks.
func (s *Service) fromOperation(ctx context.Context, tx pgx.Tx, se *Series, in *ScheduleInput) ([]Mark, error) {
	op, err := s.entries.VisibleTx(ctx, tx, *in.From, terms.LevelEdit)
	if err != nil {
		return nil, err
	}
	ops := []*entries.Operation{op}
	if line := op.TransferLine(); line != nil {
		sides, err := s.entries.SidesTx(ctx, tx, *line.Transfer)
		if err != nil {
			return nil, err
		}
		sides = slices.DeleteFunc(sides, func(x entries.Operation) bool { return x.State == "cancelled" })
		if len(sides) != 2 {
			return nil, base.Conflict("transfer_other_side")
		}
		ops = []*entries.Operation{&sides[0], &sides[1]}
		if !entries.Departs(ops[0]) {
			ops[0], ops[1] = ops[1], ops[0]
		}
		if err := s.db.Require(ctx, tx, ops[0].Account, terms.LevelEdit); err != nil {
			return nil, base.Conflict("transfer_other_side")
		}
		if err := s.db.Require(ctx, tx, ops[1].Account, terms.LevelEdit); err != nil {
			return nil, base.Conflict("transfer_other_side")
		}
	}
	if op.State == "cancelled" {
		return nil, base.Conflict("invalid_state")
	}
	var used bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM schedule_occurrence WHERE space_id = "+base.CurSpace+
		" AND operation_id = $1)", op.ID).Scan(&used); err != nil {
		return nil, err
	}
	if used {
		return nil, base.Conflict("already_repeated")
	}
	if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM trade WHERE space_id = "+base.CurSpace+" AND operation_id = $1)", op.ID).Scan(&used); err != nil {
		return nil, err
	}
	if used {
		return nil, base.Conflict("operation_of_trade")
	}
	out := ops[0]
	se.Account, se.To = out.Account, nil
	if in.Template, err = templateFrom(ops); err != nil {
		return nil, err
	}
	if len(ops) == 2 {
		se.To = &ops[1].Account
	}
	in.Start = op.Effective()
	marks := make([]Mark, len(ops))
	for i, o := range ops {
		marks[i] = Mark{in.Start, o.Account, o.ID}
	}
	return marks, nil
}

// answer is se as the API gives it.
func (s *Service) answer(ctx context.Context, tx pgx.Tx, se *Series) (out Schedule, err error) {
	today, err := s.db.Day(ctx, tx)
	if err != nil {
		return out, err
	}
	list, err := s.answers(ctx, tx, []Series{*se}, base.AddDays(today, horizon))
	if err != nil {
		return out, err
	}
	return list[0], nil
}

func (s *Service) answers(ctx context.Context, tx pgx.Tx, list []Series, until terms.Date) ([]Schedule, error) {
	today, err := s.db.Day(ctx, tx)
	if err != nil {
		return nil, err
	}
	templates := make([]Template, len(list))
	for i, se := range list {
		templates[i] = se.Template
	}
	if templates, err = currentAll(ctx, tx, templates); err != nil {
		return nil, err
	}
	out := make([]Schedule, len(list))
	for i, se := range list {
		// In the currency it was given in, which the account may have left.
		tolerance, err := money.Parse(se.Tolerance, se.Template.Amount.Currency)
		if err != nil {
			return nil, err
		}
		out[i] = Schedule{ID: se.ID, Account: se.Account, To: se.To, Ended: se.Rule.ended(today), Template: templates[i], Rule: se.Rule, Tolerance: tolerance,
			AutoConfirm: se.Auto, Remind: se.Remind, Version: se.Version, Stopped: se.Stopped != nil, Later: []terms.Date{}}
		if se.Stopped != nil {
			continue
		}
		marks, err := MarksOfTx(ctx, tx, se.ID)
		if err != nil {
			return nil, err
		}
		out[i].Later = append(out[i].Later, se.unheld(marks, base.AddDays(today, horizon+1), until)...)
	}
	return out, nil
}

// Schedules lists the series that who sees, with their days beyond the horizon up to until, two years
// ahead at most.
func (s *Service) Schedules(ctx context.Context, who store.Who, until terms.Date) (list []Schedule, err error) {
	if until != "" {
		if err := accounts.CheckDate(string(until), "until"); err != nil {
			return nil, err
		}
	}
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		today, err := s.db.Day(ctx, tx)
		if err != nil {
			return err
		}
		all, err := s.LoadSeriesTx(ctx, tx, uuid.Nil())
		if err != nil {
			return err
		}
		list, err = s.answers(ctx, tx, all, min(until, base.AddDays(today, 731)))
		return err
	})
	return list, err
}

// UpdateSchedule changes a series: its occurrences still planned follow, save those changed apart, and
// who does it becomes its author, which also takes up a stopped one.
// It is for who may edit every account of the series: ErrNotFound to who does not see it, ErrForbidden to who
// only reads it.
func (s *Service) UpdateSchedule(ctx context.Context, who store.Who, id uuid.UUID, version int, in ScheduleInput) (out Schedule, err error) {
	err = s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		old, err := s.ownSeries(ctx, tx, id)
		if err != nil {
			return err
		}
		if old.Version != version {
			return base.Conflict("version_conflict")
		}
		today, err := s.db.Day(ctx, tx)
		if err != nil {
			return err
		}
		cur := *old
		if err := s.describe(ctx, tx, &cur, in, &old.Template); err != nil {
			return err
		}
		cur = cur.takenUp(old, who.User, today)
		removed, err := s.revise(ctx, tx, seq, "update", 0, who.User, old, &cur, today)
		if err != nil {
			return err
		}
		// A new first day may put what was still to come in the past: it is written then, to be seen and
		// confirmed by a person. What was missed while stopped is not.
		if old.Stopped == nil && cur.Rule.Start != old.Rule.Start &&
			cur.Rule.Every == old.Rule.Every && cur.Rule.Unit == old.Rule.Unit {
			left, err := MarksOfTx(ctx, tx, id)
			if err != nil {
				return err
			}
			if day, ok := pastDay(old.Rule, cur.Rule, left, today); ok {
				cur.WriteFrom, cur.AutoFrom = day, today
			}
		}
		if cur.Rule.Every != old.Rule.Every || cur.Rule.Unit != old.Rule.Unit {
			// What is left was written under the old step, the occurrences ahead too, skipped or changed
			// apart: the new step counts from the day after the last of them that it does not take over.
			// shortcut: one date for all, so one taken over before another that is not is forgotten; mark
			// each occurrence with its step if that is ever met.
			left, err := MarksOfTx(ctx, tx, id)
			if err != nil {
				return err
			}
			cur.StepFrom = new(stepFrom(cur.Rule, old.Rule, left, today))
		}
		if err := saveSeries(ctx, tx, &cur, false); err != nil {
			return err
		}
		added, err := s.writeDue(ctx, tx, seq, who.User, &cur, today)
		if err != nil {
			return err
		}
		if err := recordSeries(ctx, tx, seq, old, "update", seriesState{Series: old, Marks: removed}, seriesState{Series: &cur, Marks: added}, 0); err != nil {
			return err
		}
		out, err = s.answer(ctx, tx, &cur)
		return err
	})
	return out, base.OtherSide(err)
}

// DeleteSchedule ends a series before the day from, today when absent: its planned occurrences of that
// day and after go, the confirmed ones stay. One of which nothing is left goes as a whole.
// It is for who may edit every account of the series: ErrNotFound to who does not see it, ErrForbidden to who
// only reads it.
func (s *Service) DeleteSchedule(ctx context.Context, who store.Who, id uuid.UUID, version int, from terms.Date) error {
	if from != "" {
		if err := accounts.CheckDate(string(from), "from"); err != nil {
			return err
		}
	}
	return base.OtherSide(s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		old, err := s.ownSeries(ctx, tx, id)
		if err != nil {
			return err
		}
		if old.Version != version {
			return base.Conflict("version_conflict")
		}
		if from == "" {
			if from, err = s.db.Day(ctx, tx); err != nil {
				return err
			}
		}
		marks, err := MarksOfTx(ctx, tx, id)
		if err != nil {
			return err
		}
		days, err := s.occurrences(ctx, tx, marks)
		if err != nil {
			return err
		}
		var removed []Mark
		for _, d := range days {
			if d.day < from || !d.planned() {
				continue
			}
			for _, op := range d.ops {
				if err := s.entries.ApplyTx(ctx, tx, seq, "delete", op, nil, 0); err != nil {
					return err
				}
			}
			removed = append(removed, d.marks...)
		}
		if err := removeMarks(ctx, tx, id, removed); err != nil {
			return err
		}
		cur, until := old.endedBefore(from, who.User)
		if until < cur.Rule.Start && len(removed) == len(marks) {
			if err := dropSeries(ctx, tx, id); err != nil {
				return err
			}
			return recordSeries(ctx, tx, seq, old, "delete", seriesState{Series: old, Marks: removed}, seriesState{}, 0)
		}
		if err := saveSeries(ctx, tx, &cur, false); err != nil {
			return err
		}
		return recordSeries(ctx, tx, seq, old, "delete", seriesState{Series: old, Marks: removed}, seriesState{Series: &cur}, 0)
	}))
}

// errNothingDue rolls back a run that had nothing to do, so that it moves no number of the space.
var errNothingDue = errors.New("nothing due")

// RunSchedule brings one series up to date as who, its author: it writes what has entered the horizon
// and confirms what confirms itself. Run twice, at once or after an interruption, it does nothing more:
// the space is locked and each day is marked in the transaction that writes it.
// To who does not see the series it is no error: nothing is written. Who only reads it gets ErrForbidden, author
// or not. For who may edit it, a series that is stopped or of another author writes nothing, without error.
func (s *Service) RunSchedule(ctx context.Context, who store.Who, id uuid.UUID) (written, confirmed int, err error) {
	err = s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		se, err := s.ownSeries(ctx, tx, id)
		// Deleted since the task listed it.
		if errors.Is(err, terms.ErrNotFound) {
			return errNothingDue
		}
		if err != nil {
			return err
		}
		if se.Author != who.User || se.Stopped != nil {
			return errNothingDue
		}
		today, err := s.db.Day(ctx, tx)
		if err != nil {
			return err
		}
		added, err := s.writeDue(ctx, tx, seq, who.User, se, today)
		if err != nil {
			return err
		}
		written = len(added)
		if se.Auto {
			if confirmed, err = s.confirmDue(ctx, tx, seq, se, added, today); err != nil {
				return err
			}
		}
		if written+confirmed == 0 {
			return errNothingDue
		}
		// It marks the action as the server's: « Défaire » passes over it.
		return recordSeries(ctx, tx, seq, se, "run", seriesState{}, seriesState{Marks: added}, 0)
	})
	if errors.Is(err, errNothingDue) {
		err = nil
	}
	if err != nil {
		return 0, 0, err
	}
	return written, confirmed, nil
}

// confirmDue confirms what of se confirms itself by today, save the marks of added.
func (s *Service) confirmDue(ctx context.Context, tx pgx.Tx, seq int64, se *Series, added []Mark, today terms.Date) (confirmed int, err error) {
	marks, err := MarksOfTx(ctx, tx, se.ID)
	if err != nil {
		return confirmed, err
	}
	// Those written just now wait for the next run: one action writes an operation once.
	marks = slices.DeleteFunc(marks, func(m Mark) bool { return m.Day < se.AutoFrom || slices.Contains(added, m) })
	days, err := s.occurrences(ctx, tx, marks)
	if err != nil {
		return confirmed, err
	}
	for _, d := range days {
		for _, op := range d.ops {
			if !confirmsItself(op, se.AutoFrom, today) {
				continue
			}
			// Moved to where the author may no longer write: a person confirms it, the series goes on.
			if ok, err := s.entries.CanEditTx(ctx, tx, op.Account); err != nil {
				return confirmed, err
			} else if !ok {
				continue
			}
			next := *op
			next.Version, next.State = next.Version+1, "posted"
			if err := s.entries.ApplyTx(ctx, tx, seq, "confirm", op, &next, 0); err != nil {
				return confirmed, err
			}
			confirmed++
		}
	}
	return confirmed, nil
}

// RunSchedules goes through every series that signer lists, each in its own transaction: one that
// fails stays as it was and does not stop the others.
func (s *Service) RunSchedules(ctx context.Context, signer *auth.Service) (written, confirmed int, err error) {
	list, err := signer.Series(ctx)
	if err != nil {
		return 0, 0, err
	}
	var failed []error
	for _, x := range list {
		w, c, err := s.RunSchedule(ctx, x.Who, x.ID)
		written, confirmed = written+w, confirmed+c
		// The id alone: nothing of the books goes to the log.
		if err != nil {
			failed = append(failed, fmt.Errorf("series %s: %w", x.ID, err))
		}
	}
	return written, confirmed, errors.Join(failed...)
}

// DecorateSeriesTx sets which occurrence each operation is, for who sees the series; it filters by that right
// itself.
func (s *Service) DecorateSeriesTx(ctx context.Context, tx pgx.Tx, ops []*entries.Operation) error {
	ids := make([]uuid.UUID, len(ops))
	for i, o := range ops {
		o.Schedule, ids[i] = nil, o.ID
	}
	rows, err := tx.Query(ctx, `SELECT m.operation_id, s.id, m.day::text, s.remind_days FROM schedule_occurrence m
		JOIN schedule s ON s.space_id = m.space_id AND s.id = m.schedule_id
		WHERE m.space_id = `+base.CurSpace+` AND m.operation_id = ANY($1)`+s.ReadableSeries("s"), ids)
	if err != nil {
		return err
	}
	refs := map[uuid.UUID]entries.ScheduleRef{}
	var op uuid.UUID
	var r entries.ScheduleRef
	if _, err := pgx.ForEachRow(rows, []any{&op, &r.ID, &r.Day, &r.Remind}, func() error {
		refs[op] = r
		return nil
	}); err != nil {
		return err
	}
	// What each series writes, asked once however many of its occurrences are listed.
	writes := map[uuid.UUID][]*entries.Operation{}
	for _, o := range ops {
		r, ok := refs[o.ID]
		if !ok {
			continue
		}
		if o.State == "planned" {
			want, ok := writes[r.ID]
			if !ok {
				list, err := s.LoadSeriesTx(ctx, tx, r.ID)
				if err != nil {
					return err
				}
				if len(list) == 1 {
					if want, err = expected(ctx, tx, list[0].Author, &list[0], r.Day); err != nil {
						return err
					}
				}
				writes[r.ID] = want
			}
			r.Apart = setApart(o, want, r.Day)
		}
		o.Schedule = &r
	}
	return nil
}
