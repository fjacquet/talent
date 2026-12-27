package ledger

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
	Amount       money.Money  `json:"amount"`
	Received     *money.Money `json:"received,omitempty"`
	Fee          *money.Money `json:"fee,omitempty"`
	FeeCategory  *uuid.UUID   `json:"fee_category_id,omitempty"`
	Payee        string       `json:"payee,omitempty"`
	Note         string       `json:"note,omitempty"`
	ReceivedNote string       `json:"received_note,omitempty"`
	Splits       []SplitInput `json:"splits,omitempty"`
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
	Stopped bool   `json:"stopped"`
	Later   []Date `json:"later"`

	replayed bool
}

// Replayed reports that a creation was already done and nothing was written.
func (s Schedule) Replayed() bool { return s.replayed }

// ScheduleRef says which occurrence of which series an operation is. It is computed for who asks and
// never kept in the history.
type ScheduleRef struct {
	ID uuid.UUID `json:"id"`
	// Day is the day of the rule, which the operation may have left.
	Day    Date `json:"day"`
	Remind int  `json:"remind_days"`
}

// series is a row of schedule, as the history and the export keep it.
type series struct {
	ID        uuid.UUID  `json:"id"`
	Account   uuid.UUID  `json:"account_id"`
	To        *uuid.UUID `json:"to_account_id,omitempty"`
	Author    uuid.UUID  `json:"author"`
	Template  Template   `json:"template"`
	Rule      Rule       `json:"rule"`
	Tolerance string     `json:"tolerance"`
	Auto      bool       `json:"auto_confirm"`
	Remind    int        `json:"remind_days"`
	WriteFrom Date       `json:"write_from"`
	AutoFrom  Date       `json:"auto_from"`
	Stopped   *time.Time `json:"stopped_at,omitempty"`
	Version   int        `json:"version"`
}

func (se *series) accounts() []uuid.UUID {
	if se.To == nil {
		return []uuid.UUID{se.Account}
	}
	return []uuid.UUID{se.Account, *se.To}
}

// mark is one side of one day that a series wrote.
type mark struct {
	Day       Date      `json:"day"`
	Account   uuid.UUID `json:"account_id"`
	Operation uuid.UUID `json:"operation_id"`
}

// seriesState is one side of a change of a series in the history: the row, nil when there is none, and
// the marks that the change removed (before) or added (after).
type seriesState struct {
	Series *series `json:"schedule"`
	Marks  []mark  `json:"marks,omitempty"`
}

// day is today as a Date.
func (s *Service) day(ctx context.Context, tx pgx.Tx) (Date, error) {
	t, err := s.today(ctx, tx)
	return Date(t.Format(time.DateOnly)), err
}

func addDays(d Date, n int) Date {
	t, err := time.Parse(time.DateOnly, string(d))
	if err != nil {
		return d
	}
	return Date(t.AddDate(0, 0, n).Format(time.DateOnly))
}

func daysApart(a, b Date) int {
	x, _ := time.Parse(time.DateOnly, string(a))
	y, _ := time.Parse(time.DateOnly, string(b))
	return apart(int(x.Unix()/86400), int(y.Unix()/86400))
}

// readableSeries says again in SQL which series row-level security shows.
func (s *Service) readableSeries(alias string) string {
	if s.SkipAccessChecks {
		return ""
	}
	seen := "(SELECT account_id FROM account_access WHERE space_id = " + curSpace + " AND user_id = " + curUser + " AND level >= 2)"
	return " AND " + alias + ".account_id IN " + seen + " AND (" + alias + ".to_account_id IS NULL OR " +
		alias + ".to_account_id IN " + seen + ")"
}

func (s *Service) loadSeries(ctx context.Context, tx pgx.Tx, only uuid.UUID) ([]series, error) {
	rows, err := tx.Query(ctx, `SELECT s.id, s.account_id, s.to_account_id, s.author, s.template, s.every_n, s.unit,
		s.starts_on::text, s.ends_on::text, coalesce(s.times, 0), s.tolerance::text, s.auto_confirm, s.remind_days,
		s.write_from::text, s.auto_from::text, s.stopped_at, s.version FROM schedule s
		WHERE s.space_id = `+curSpace+` AND ($1::uuid IS NULL OR s.id = $1)`+s.readableSeries("s")+` ORDER BY s.id`, optional(only))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (se series, err error) {
		err = row.Scan(&se.ID, &se.Account, &se.To, &se.Author, &se.Template, &se.Rule.Every, &se.Rule.Unit, &se.Rule.Start,
			&se.Rule.Until, &se.Rule.Count, &se.Tolerance, &se.Auto, &se.Remind, &se.WriteFrom, &se.AutoFrom, &se.Stopped,
			&se.Version)
		return se, err
	})
}

// ownSeries is the series of id, for who may write every account of it.
func (s *Service) ownSeries(ctx context.Context, tx pgx.Tx, id uuid.UUID) (*series, error) {
	list, err := s.loadSeries(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, ErrNotFound
	}
	for _, account := range list[0].accounts() {
		if err := s.require(ctx, tx, account, LevelEdit); err != nil {
			return nil, err
		}
	}
	return &list[0], nil
}

func marksOf(ctx context.Context, tx pgx.Tx, id uuid.UUID) ([]mark, error) {
	rows, err := tx.Query(ctx, "SELECT day::text, account_id, operation_id FROM schedule_occurrence WHERE space_id = "+
		curSpace+" AND schedule_id = $1 ORDER BY day, account_id", id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[mark])
}

func addMarks(ctx context.Context, tx pgx.Tx, id uuid.UUID, marks []mark) error {
	for _, m := range marks {
		if _, err := tx.Exec(ctx, "INSERT INTO schedule_occurrence (space_id, schedule_id, day, account_id, operation_id) VALUES ("+
			curSpace+", $1, $2::text::date, $3, $4)", id, string(m.Day), m.Account, m.Operation); err != nil {
			return err
		}
	}
	return nil
}

func removeMarks(ctx context.Context, tx pgx.Tx, id uuid.UUID, marks []mark) error {
	for _, m := range marks {
		if _, err := tx.Exec(ctx, "DELETE FROM schedule_occurrence WHERE space_id = "+curSpace+
			" AND schedule_id = $1 AND day = $2::text::date AND account_id = $3", id, string(m.Day), m.Account); err != nil {
			return err
		}
	}
	return nil
}

// saveSeries writes the row, new or changed. The policies ask that its author be who writes.
func saveSeries(ctx context.Context, tx pgx.Tx, se *series, isNew bool) error {
	sql := `UPDATE schedule SET author = $4, template = $5, every_n = $6, unit = $7, starts_on = $8::text::date,
		ends_on = $9::text::date, times = nullif($10::integer, 0), tolerance = $11::text::numeric, auto_confirm = $12,
		remind_days = $13, write_from = $14::text::date, auto_from = $15::text::date, stopped_at = $16, version = $17
		WHERE space_id = ` + curSpace + ` AND id = $1 AND account_id = $2 AND to_account_id IS NOT DISTINCT FROM $3::uuid`
	if isNew {
		sql = `INSERT INTO schedule (space_id, id, account_id, to_account_id, author, template, every_n, unit, starts_on,
			ends_on, times, tolerance, auto_confirm, remind_days, write_from, auto_from, stopped_at, version)
			VALUES (` + curSpace + `, $1, $2, $3, $4, $5, $6, $7, $8::text::date, $9::text::date, nullif($10::integer, 0),
			$11::text::numeric, $12, $13, $14::text::date, $15::text::date, $16, $17)`
	}
	var until *string
	if se.Rule.Until != nil {
		text := string(*se.Rule.Until)
		until = &text
	}
	tag, err := tx.Exec(ctx, sql, se.ID, se.Account, se.To, se.Author, se.Template, se.Rule.Every, se.Rule.Unit,
		string(se.Rule.Start), until, se.Rule.Count, se.Tolerance, se.Auto, se.Remind, string(se.WriteFrom),
		string(se.AutoFrom), se.Stopped, se.Version)
	if err == nil && tag.RowsAffected() != 1 {
		return ErrNotFound
	}
	return err
}

// dropSeries removes a series with its marks. A row that row-level security leaves untouched is a
// refusal, not a success.
func dropSeries(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	tag, err := tx.Exec(ctx, "DELETE FROM schedule WHERE space_id = "+curSpace+" AND id = $1", id)
	if err == nil && tag.RowsAffected() != 1 {
		return ErrNotFound
	}
	return err
}

// recordSeries puts a change of a series in the history of who made it, and of nobody else: its row
// may name an account that the readers of the other one must not learn of.
func recordSeries(ctx context.Context, tx pgx.Tx, seq int64, who uuid.UUID, id uuid.UUID, action string,
	before, after seriesState, undoes int64) error {
	version := 0
	if after.Series != nil {
		version = after.Series.Version
	}
	return record(ctx, tx, seq, Change{Object: "schedule", ID: id, Owner: who, Action: action, Before: before, After: after,
		Version: version, Undoes: undoes})
}

// categoriesThere are the categories of the space, to leave out one that a series names and is gone.
func categoriesThere(ctx context.Context, tx pgx.Tx) (map[uuid.UUID]bool, error) {
	rows, err := tx.Query(ctx, "SELECT id FROM category WHERE space_id = "+curSpace)
	if err != nil {
		return nil, err
	}
	there := map[uuid.UUID]bool{}
	var id uuid.UUID
	_, err = pgx.ForEachRow(rows, []any{&id}, func() error { there[id] = true; return nil })
	return there, err
}

// drafts are the operations of an occurrence of day, checked as far as they can be without the books:
// one, or the two sides of a transfer.
func drafts(se *series, day Date) ([]*Operation, error) {
	t := se.Template
	if se.To != nil {
		if t.Received == nil {
			return nil, invalid("received")
		}
		if t.Payee != "" {
			return nil, invalid("payee")
		}
		if t.Splits != nil {
			return nil, invalid("splits")
		}
		out, in, err := TransferInput{ID: uuid.NewV7(), OutID: uuid.NewV7(), InID: uuid.NewV7(), From: se.Account, To: *se.To,
			Sent: t.Amount, Received: *t.Received, Fee: t.Fee, FeeCategory: t.FeeCategory, Date: day, Note: t.Note,
			ReceivedNote: t.ReceivedNote}.drafts()
		return []*Operation{&out, &in}, err
	}
	if t.Received != nil || t.Fee != nil || t.FeeCategory != nil || t.ReceivedNote != "" {
		return nil, invalid("received")
	}
	o, err := OperationInput{ID: uuid.NewV7(), Account: se.Account, Amount: t.Amount, OperatedOn: &day, Payee: t.Payee,
		Note: t.Note, Splits: slices.Clone(t.Splits)}.draft()
	return []*Operation{&o}, err
}

// wanted are those drafts as the books will hold them now.
func (s *Service) wanted(ctx context.Context, tx pgx.Tx, who uuid.UUID, se *series, day Date, there map[uuid.UUID]bool) ([]*Operation, error) {
	ops, err := drafts(se, day)
	if err != nil {
		return nil, err
	}
	for _, o := range ops {
		o.State, o.CreatedBy = "planned", who
		for i := range o.Splits {
			if c := o.Splits[i].Category; c != nil && !there[*c] {
				o.Splits[i].Category = nil
			}
		}
		if o.PayeeID, o.Payee, err = resolvePayee(ctx, tx, o.Payee); err != nil {
			return nil, err
		}
	}
	return ops, nil
}

// covered reports that day needs nothing: the series wrote it, or an earlier rule wrote one so close
// to it that it is the same occurrence, which must not be there twice.
func covered(rule Rule, marks []mark, day Date) bool {
	return slices.ContainsFunc(marks, func(m mark) bool {
		return m.Day == day || daysApart(m.Day, day)*2 < rule.interval() && len(rule.Days(m.Day, m.Day)) == 0
	})
}

// writeDue writes the occurrences of se that are due within the horizon and not yet written.
func (s *Service) writeDue(ctx context.Context, tx pgx.Tx, seq int64, who uuid.UUID, se *series, today Date) (added []mark, err error) {
	if se.Stopped != nil {
		return nil, nil
	}
	marks, err := marksOf(ctx, tx, se.ID)
	if err != nil {
		return nil, err
	}
	there, err := categoriesThere(ctx, tx)
	if err != nil {
		return nil, err
	}
	for _, day := range se.Rule.Days(se.WriteFrom, addDays(today, horizon)) {
		if covered(se.Rule, marks, day) {
			continue
		}
		ops, err := s.wanted(ctx, tx, who, se, day, there)
		if err != nil {
			return nil, err
		}
		for _, o := range ops {
			currency, err := accountCurrency(ctx, tx, o.Account)
			if err != nil {
				return nil, err
			}
			if err := checkCurrency(o, currency); err != nil {
				return nil, err
			}
			if err := s.apply(ctx, tx, seq, "create", nil, o, 0); err != nil {
				return nil, err
			}
			added = append(added, mark{day, o.Account, o.ID})
		}
	}
	return added, addMarks(ctx, tx, se.ID, added)
}

// occurrence is one day of a series with its operations as they are now, in the order of its marks;
// nil stands for one that is gone or out of sight.
type occurrence struct {
	day   Date
	marks []mark
	ops   []*Operation
}

// planned reports that all of the day is still to come: a side that happened keeps the other.
func (o occurrence) planned() bool {
	return !slices.ContainsFunc(o.ops, func(x *Operation) bool { return x == nil || x.State != "planned" })
}

func (s *Service) occurrences(ctx context.Context, tx pgx.Tx, marks []mark) (days []occurrence, err error) {
	ids := make([]uuid.UUID, len(marks))
	for i, m := range marks {
		ids[i] = m.Operation
	}
	list, err := s.operations(ctx, tx, ids)
	if err != nil {
		return nil, err
	}
	at := map[uuid.UUID]*Operation{}
	for i := range list {
		at[list[i].ID] = &list[i]
	}
	// marks come ordered by day.
	for _, m := range marks {
		if n := len(days); n == 0 || days[n-1].day != m.Day {
			days = append(days, occurrence{day: m.Day})
		}
		d := &days[len(days)-1]
		d.marks, d.ops = append(d.marks, m), append(d.ops, at[m.Operation])
	}
	return days, nil
}

// asWritten reports that op still says what the series wrote: nobody changed it apart.
func asWritten(op, want *Operation) bool {
	return op.Account == want.Account && sameMoney(&op.Amount, &want.Amount) && same(op.OperatedOn, want.OperatedOn) &&
		op.BookedOn == nil && op.ValueOn == nil && op.Note == want.Note && same(op.PayeeID, want.PayeeID) &&
		slices.EqualFunc(op.Splits, want.Splits, func(x, y Split) bool {
			return x.Kind == y.Kind && same(x.Category, y.Category) && sameMoney(&x.Amount, &y.Amount) &&
				x.Refund == y.Refund && x.Note == y.Note
		})
}

// revise brings the occurrences still planned and not changed apart from what old wrote to what cur
// writes, and removes those to come that cur no longer has. It answers the marks it removed.
func (s *Service) revise(ctx context.Context, tx pgx.Tx, seq int64, action string, undoes int64, who uuid.UUID,
	old, cur *series, today Date) (removed []mark, err error) {
	marks, err := marksOf(ctx, tx, cur.ID)
	if err != nil {
		return nil, err
	}
	days, err := s.occurrences(ctx, tx, marks)
	if err != nil {
		return nil, err
	}
	there, err := categoriesThere(ctx, tx)
	if err != nil {
		return nil, err
	}
	for _, d := range days {
		if !d.planned() {
			continue
		}
		was, err := s.wanted(ctx, tx, who, old, d.day, there)
		if err != nil {
			return nil, err
		}
		side := func(list []*Operation, account uuid.UUID) *Operation {
			i := slices.IndexFunc(list, func(o *Operation) bool { return o.Account == account })
			if i < 0 {
				return nil
			}
			return list[i]
		}
		changed := false
		for i, op := range d.ops {
			w := side(was, d.marks[i].Account)
			changed = changed || w == nil || !asWritten(op, w)
		}
		if changed {
			continue
		}
		if len(cur.Rule.Days(d.day, d.day)) == 0 {
			if d.day < today {
				continue
			}
			for _, op := range d.ops {
				if err := s.apply(ctx, tx, seq, action, op, nil, undoes); err != nil {
					return nil, err
				}
			}
			removed = append(removed, d.marks...)
			continue
		}
		becomes, err := s.wanted(ctx, tx, who, cur, d.day, there)
		if err != nil {
			return nil, err
		}
		for _, op := range d.ops {
			w := side(becomes, op.Account)
			next := *op
			next.Version++
			next.Amount, next.Note, next.Payee, next.PayeeID = w.Amount, w.Note, w.Payee, w.PayeeID
			next.Splits = slices.Clone(w.Splits)
			// The transfer stays the one it is.
			if line := op.transferLine(); line != nil {
				now := next.transferLine()
				now.ID, now.Transfer = line.ID, line.Transfer
			}
			if unchanged(op, &next) {
				continue
			}
			if err := s.apply(ctx, tx, seq, action, op, &next, undoes); err != nil {
				return nil, err
			}
		}
	}
	return removed, removeMarks(ctx, tx, cur.ID, removed)
}

// describe checks what a person says of a series and puts it into se.
func (s *Service) describe(ctx context.Context, tx pgx.Tx, se *series, in ScheduleInput) error {
	se.Template, se.Rule, se.Auto, se.Remind = in.Template, in.Rule, in.AutoConfirm, in.Remind
	r := se.Rule
	switch {
	case r.Every < 1 || r.Every > 1000:
		return invalid("every")
	case r.Unit != "day" && r.Unit != "week" && r.Unit != "month" && r.Unit != "year":
		return invalid("unit")
	case r.Count < 0 || r.Count > 1000:
		return invalid("count")
	case se.Remind < 0 || se.Remind > 14:
		return invalid("remind_days")
	}
	if err := checkDate(string(r.Start), "start"); err != nil {
		return err
	}
	if r.Until != nil {
		if err := checkDate(string(*r.Until), "until"); err != nil {
			return err
		}
		if *r.Until < r.Start {
			return invalid("until")
		}
	}
	ops, err := drafts(se, r.Start)
	if err != nil {
		return err
	}
	there, err := categoriesThere(ctx, tx)
	if err != nil {
		return err
	}
	// Refused now, not on the day the first one is written.
	for _, o := range ops {
		currency, err := accountCurrency(ctx, tx, o.Account)
		if err != nil {
			return err
		}
		if err := checkCurrency(o, currency); err != nil {
			return err
		}
		sum := money.Money{Currency: currency}
		for _, l := range o.Splits {
			if l.Category != nil && !there[*l.Category] {
				return invalid("category_id")
			}
			if sum, err = sum.Add(l.Amount); err != nil {
				return &ErrRule{Code: "amount_range"}
			}
		}
		if !sameMoney(&sum, &o.Amount) {
			return &ErrRule{Code: "operation_unbalanced"}
		}
	}
	se.Tolerance = "0"
	if t := in.Tolerance; t != nil {
		if t.Currency != ops[0].Amount.Currency || t.Amount.Sign() < 0 {
			return invalid("tolerance")
		}
		se.Tolerance = t.String()
	}
	return nil
}

// CreateSchedule makes a series and writes what is due of it, in one action. Sent again it answers
// the series as it is now.
func (s *Service) CreateSchedule(ctx context.Context, who store.Who, in ScheduleInput) (out Schedule, err error) {
	if in.ID == uuid.Nil() {
		return out, invalid("id")
	}
	err = s.write(ctx, who, func(tx pgx.Tx, seq int64) error {
		have, err := s.loadSeries(ctx, tx, in.ID)
		if err != nil {
			return err
		}
		if len(have) > 0 {
			out, err = s.answer(ctx, tx, &have[0])
			out.replayed = true
			return err
		}
		today, err := s.day(ctx, tx)
		if err != nil {
			return err
		}
		se := &series{ID: in.ID, Account: in.Account, To: in.To, Author: who.User, AutoFrom: today, Version: 1}
		var source []mark
		if in.From != nil {
			if source, err = s.fromOperation(ctx, tx, se, &in); err != nil {
				return err
			}
		}
		for _, account := range se.accounts() {
			if err := s.require(ctx, tx, account, LevelEdit); err != nil {
				return err
			}
		}
		if err := s.describe(ctx, tx, se, in); err != nil {
			return err
		}
		se.WriteFrom = max(se.Rule.Start, addDays(today, -backdate))
		if source != nil {
			// What came before the operation it starts from is in the books already, or never was.
			se.WriteFrom = max(addDays(se.Rule.Start, 1), today)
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
		if err := recordSeries(ctx, tx, seq, who.User, se.ID, "create", seriesState{}, seriesState{se, append(source, added...)}, 0); err != nil {
			return err
		}
		out, err = s.answer(ctx, tx, se)
		return err
	})
	return out, err
}

// fromOperation takes the accounts, the template and the first day of se from the operation that in
// names, with its other side when it is a transfer, and answers their marks.
func (s *Service) fromOperation(ctx context.Context, tx pgx.Tx, se *series, in *ScheduleInput) ([]mark, error) {
	op, err := s.visible(ctx, tx, *in.From, LevelEdit)
	if err != nil {
		return nil, err
	}
	ops := []*Operation{op}
	if line := op.transferLine(); line != nil {
		sides, err := s.sides(ctx, tx, *line.Transfer)
		if err != nil {
			return nil, err
		}
		sides = slices.DeleteFunc(sides, func(x Operation) bool { return x.State == "cancelled" })
		if len(sides) != 2 {
			return nil, conflict("transfer_other_side")
		}
		ops = []*Operation{&sides[0], &sides[1]}
		if !departs(ops[0]) {
			ops[0], ops[1] = ops[1], ops[0]
		}
		if err := s.require(ctx, tx, ops[0].Account, LevelEdit); err != nil {
			return nil, conflict("transfer_other_side")
		}
		if err := s.require(ctx, tx, ops[1].Account, LevelEdit); err != nil {
			return nil, conflict("transfer_other_side")
		}
	}
	if op.State == "cancelled" {
		return nil, conflict("invalid_state")
	}
	var used bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM schedule_occurrence WHERE space_id = "+curSpace+
		" AND operation_id = $1)", op.ID).Scan(&used); err != nil {
		return nil, err
	}
	if used {
		return nil, conflict("already_repeated")
	}
	out := ops[0]
	se.Account, se.To = out.Account, nil
	in.Template = Template{Amount: out.Amount, Payee: out.Payee, Note: out.Note}
	for _, l := range out.Splits {
		switch l.Kind {
		case "adjustment":
			return nil, &ErrRule{Code: "adjustment_repeated"}
		case "category":
			in.Splits = append(in.Splits, SplitInput{Category: l.Category, Amount: l.Amount, Refund: l.Refund, Note: l.Note})
		}
	}
	if len(ops) == 2 {
		arrival := ops[1]
		se.To = &arrival.Account
		// The fee is the category line of the departure; what arrives is the transfer line of the arrival.
		t := Template{Amount: out.Amount.Neg(), Note: out.Note, ReceivedNote: arrival.Note}
		received := arrival.transferLine().Amount
		t.Received = &received
		if len(in.Splits) > 1 || len(arrival.Splits) != 1 {
			return nil, &ErrRule{Code: "transfer_lines"}
		}
		if len(in.Splits) == 1 {
			fee := in.Splits[0].Amount.Neg()
			t.Fee, t.FeeCategory = &fee, in.Splits[0].Category
		}
		in.Template = t
	}
	in.Start = op.effective()
	marks := make([]mark, len(ops))
	for i, o := range ops {
		marks[i] = mark{in.Start, o.Account, o.ID}
	}
	return marks, nil
}

// answer is se as the API gives it.
func (s *Service) answer(ctx context.Context, tx pgx.Tx, se *series) (out Schedule, err error) {
	today, err := s.day(ctx, tx)
	if err != nil {
		return out, err
	}
	list, err := s.answers(ctx, tx, []series{*se}, addDays(today, horizon))
	if err != nil {
		return out, err
	}
	return list[0], nil
}

func (s *Service) answers(ctx context.Context, tx pgx.Tx, list []series, until Date) ([]Schedule, error) {
	today, err := s.day(ctx, tx)
	if err != nil {
		return nil, err
	}
	out := make([]Schedule, len(list))
	for i, se := range list {
		currency, err := accountCurrency(ctx, tx, se.Account)
		if err != nil {
			return nil, err
		}
		tolerance, err := money.Parse(se.Tolerance, currency)
		if err != nil {
			return nil, err
		}
		out[i] = Schedule{ID: se.ID, Account: se.Account, To: se.To, Template: se.Template, Rule: se.Rule, Tolerance: tolerance,
			AutoConfirm: se.Auto, Remind: se.Remind, Version: se.Version, Stopped: se.Stopped != nil, Later: []Date{}}
		if se.Stopped != nil {
			continue
		}
		marks, err := marksOf(ctx, tx, se.ID)
		if err != nil {
			return nil, err
		}
		for _, d := range se.Rule.Days(max(se.WriteFrom, addDays(today, horizon+1)), until) {
			if !covered(se.Rule, marks, d) {
				out[i].Later = append(out[i].Later, d)
			}
		}
	}
	return out, nil
}

// Schedules lists the series that who sees, with their days beyond the horizon up to until, two years
// ahead at most.
func (s *Service) Schedules(ctx context.Context, who store.Who, until Date) (list []Schedule, err error) {
	if until != "" {
		if err := checkDate(string(until), "until"); err != nil {
			return nil, err
		}
	}
	err = s.read(ctx, who, func(tx pgx.Tx) error {
		today, err := s.day(ctx, tx)
		if err != nil {
			return err
		}
		all, err := s.loadSeries(ctx, tx, uuid.Nil())
		if err != nil {
			return err
		}
		list, err = s.answers(ctx, tx, all, min(until, addDays(today, 731)))
		return err
	})
	return list, err
}

// UpdateSchedule changes a series: its occurrences still planned follow, save those changed apart, and
// who does it becomes its author, which also takes up a stopped one.
func (s *Service) UpdateSchedule(ctx context.Context, who store.Who, id uuid.UUID, version int, in ScheduleInput) (out Schedule, err error) {
	err = s.write(ctx, who, func(tx pgx.Tx, seq int64) error {
		old, err := s.ownSeries(ctx, tx, id)
		if err != nil {
			return err
		}
		if old.Version != version {
			return conflict("version_conflict")
		}
		today, err := s.day(ctx, tx)
		if err != nil {
			return err
		}
		cur := *old
		if err := s.describe(ctx, tx, &cur, in); err != nil {
			return err
		}
		cur.Author, cur.Version, cur.Stopped = who.User, old.Version+1, nil
		// What was missed while it was stopped is not made up.
		if old.Stopped != nil {
			cur.WriteFrom, cur.AutoFrom = max(cur.WriteFrom, today), today
		}
		if cur.Auto && !old.Auto {
			cur.AutoFrom = today
		}
		if cur.Rule.Every != old.Rule.Every || cur.Rule.Unit != old.Rule.Unit || cur.Rule.Start != old.Rule.Start {
			cur.WriteFrom = max(cur.Rule.Start, today)
		}
		if err := saveSeries(ctx, tx, &cur, false); err != nil {
			return err
		}
		removed, err := s.revise(ctx, tx, seq, "update", 0, who.User, old, &cur, today)
		if err != nil {
			return err
		}
		added, err := s.writeDue(ctx, tx, seq, who.User, &cur, today)
		if err != nil {
			return err
		}
		if err := recordSeries(ctx, tx, seq, who.User, id, "update", seriesState{old, removed}, seriesState{&cur, added}, 0); err != nil {
			return err
		}
		out, err = s.answer(ctx, tx, &cur)
		return err
	})
	return out, otherSide(err)
}

// DeleteSchedule ends a series before the day from, today when absent: its planned occurrences of that
// day and after go, the confirmed ones stay. One of which nothing is left goes as a whole.
func (s *Service) DeleteSchedule(ctx context.Context, who store.Who, id uuid.UUID, version int, from Date) error {
	if from != "" {
		if err := checkDate(string(from), "from"); err != nil {
			return err
		}
	}
	return otherSide(s.write(ctx, who, func(tx pgx.Tx, seq int64) error {
		old, err := s.ownSeries(ctx, tx, id)
		if err != nil {
			return err
		}
		if old.Version != version {
			return conflict("version_conflict")
		}
		if from == "" {
			if from, err = s.day(ctx, tx); err != nil {
				return err
			}
		}
		marks, err := marksOf(ctx, tx, id)
		if err != nil {
			return err
		}
		days, err := s.occurrences(ctx, tx, marks)
		if err != nil {
			return err
		}
		var removed []mark
		for _, d := range days {
			if d.day < from || !d.planned() {
				continue
			}
			for _, op := range d.ops {
				if err := s.apply(ctx, tx, seq, "delete", op, nil, 0); err != nil {
					return err
				}
			}
			removed = append(removed, d.marks...)
		}
		if err := removeMarks(ctx, tx, id, removed); err != nil {
			return err
		}
		cur := *old
		until := addDays(from, -1)
		if cur.Rule.Until == nil || until < *cur.Rule.Until {
			cur.Rule.Until = &until
		}
		cur.Author, cur.Version = who.User, old.Version+1
		if until < cur.Rule.Start && len(removed) == len(marks) {
			if err := dropSeries(ctx, tx, id); err != nil {
				return err
			}
			return recordSeries(ctx, tx, seq, who.User, id, "delete", seriesState{old, removed}, seriesState{}, 0)
		}
		// An end before the start says that none is left.
		if until < addDays(cur.Rule.Start, -1) {
			before := addDays(cur.Rule.Start, -1)
			cur.Rule.Until = &before
		}
		if err := saveSeries(ctx, tx, &cur, false); err != nil {
			return err
		}
		return recordSeries(ctx, tx, seq, who.User, id, "delete", seriesState{old, removed}, seriesState{Series: &cur}, 0)
	}))
}

// errNothingDue rolls back a run that had nothing to do, so that it moves no number of the space.
var errNothingDue = errors.New("nothing due")

// RunSchedule brings one series up to date as who, its author: it writes what has entered the horizon
// and confirms what confirms itself. Run twice, at once or after an interruption, it does nothing more:
// the space is locked and each day is marked in the transaction that writes it.
func (s *Service) RunSchedule(ctx context.Context, who store.Who, id uuid.UUID) (written, confirmed int, err error) {
	err = s.write(ctx, who, func(tx pgx.Tx, seq int64) error {
		se, err := s.ownSeries(ctx, tx, id)
		if err != nil {
			return err
		}
		if se.Author != who.User || se.Stopped != nil {
			return errNothingDue
		}
		today, err := s.day(ctx, tx)
		if err != nil {
			return err
		}
		added, err := s.writeDue(ctx, tx, seq, who.User, se, today)
		if err != nil {
			return err
		}
		written = len(added)
		if se.Auto {
			marks, err := marksOf(ctx, tx, id)
			if err != nil {
				return err
			}
			marks = slices.DeleteFunc(marks, func(m mark) bool { return m.Day < se.AutoFrom })
			days, err := s.occurrences(ctx, tx, marks)
			if err != nil {
				return err
			}
			for _, d := range days {
				for _, op := range d.ops {
					// One given a day of the bank is a person's to confirm.
					if op == nil || op.State != "planned" || op.BookedOn != nil || op.effective() > today || op.effective() < se.AutoFrom {
						continue
					}
					next := *op
					next.Version, next.State = next.Version+1, "posted"
					if err := s.apply(ctx, tx, seq, "confirm", op, &next, 0); err != nil {
						return err
					}
					confirmed++
				}
			}
		}
		if written+confirmed == 0 {
			return errNothingDue
		}
		// It marks the action as the server's: « Défaire » passes over it.
		return recordSeries(ctx, tx, seq, who.User, id, "run", seriesState{}, seriesState{Marks: added}, 0)
	})
	if errors.Is(err, errNothingDue) {
		err = nil
	}
	if err != nil {
		return 0, 0, err
	}
	return written, confirmed, nil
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

// decorateSeries sets which occurrence each operation is, for who sees the series.
func (s *Service) decorateSeries(ctx context.Context, tx pgx.Tx, ops []*Operation) error {
	ids := make([]uuid.UUID, len(ops))
	for i, o := range ops {
		o.Schedule, ids[i] = nil, o.ID
	}
	rows, err := tx.Query(ctx, `SELECT m.operation_id, s.id, m.day::text, s.remind_days FROM schedule_occurrence m
		JOIN schedule s ON s.space_id = m.space_id AND s.id = m.schedule_id
		WHERE m.space_id = `+curSpace+` AND m.operation_id = ANY($1)`+s.readableSeries("s"), ids)
	if err != nil {
		return err
	}
	refs := map[uuid.UUID]ScheduleRef{}
	var op uuid.UUID
	var r ScheduleRef
	if _, err := pgx.ForEachRow(rows, []any{&op, &r.ID, &r.Day, &r.Remind}, func() error {
		refs[op] = r
		return nil
	}); err != nil {
		return err
	}
	for _, o := range ops {
		if r, ok := refs[o.ID]; ok {
			o.Schedule = &r
		}
	}
	return nil
}
