package ledger

// Repeating operations (design/echeances-budgets.md). A series writes its near occurrences as ordinary
// planned operations; schedule_occurrence keeps which day of which series each one is.

import (
	"cmp"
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
	PayeeID      *uuid.UUID   `json:"payee_id,omitempty"`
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
	Stopped bool `json:"stopped"`
	// Ended: its rule has no day left.
	Ended bool   `json:"ended"`
	Later []Date `json:"later"`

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
	// Apart: still planned, and no longer what the series writes.
	Apart bool `json:"apart,omitempty"`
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
	// StepFrom is where the present step begins to count: the day of its change, or the day after the
	// last occurrence ahead that stayed of the step before. Absent while the step never changed.
	StepFrom *Date      `json:"step_from,omitempty"`
	Stopped  *time.Time `json:"stopped_at,omitempty"`
	Version  int        `json:"version"`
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
	To     *uuid.UUID `json:"to_account_id,omitempty"`
	Series *series    `json:"schedule"`
	Marks  []mark     `json:"marks,omitempty"`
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
		s.write_from::text, s.auto_from::text, s.step_from::text, s.stopped_at, s.version FROM schedule s
		WHERE s.space_id = `+curSpace+` AND ($1::uuid IS NULL OR s.id = $1)`+s.readableSeries("s")+` ORDER BY s.id`, optional(only))
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (se series, err error) {
		err = row.Scan(&se.ID, &se.Account, &se.To, &se.Author, &se.Template, &se.Rule.Every, &se.Rule.Unit, &se.Rule.Start,
			&se.Rule.Until, &se.Rule.Count, &se.Tolerance, &se.Auto, &se.Remind, &se.WriteFrom, &se.AutoFrom, &se.StepFrom, &se.Stopped,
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
		remind_days = $13, write_from = $14::text::date, auto_from = $15::text::date, stopped_at = $16, version = $17,
		step_from = nullif($18, '')::date
		WHERE space_id = ` + curSpace + ` AND id = $1 AND account_id = $2 AND to_account_id IS NOT DISTINCT FROM $3::uuid`
	if isNew {
		sql = `INSERT INTO schedule (space_id, id, account_id, to_account_id, author, template, every_n, unit, starts_on,
			ends_on, times, tolerance, auto_confirm, remind_days, write_from, auto_from, stopped_at, version, step_from)
			VALUES (` + curSpace + `, $1, $2, $3, $4, $5, $6, $7, $8::text::date, $9::text::date, nullif($10::integer, 0),
			$11::text::numeric, $12, $13, $14::text::date, $15::text::date, $16, $17, nullif($18, '')::date)`
	}
	var until *string
	if se.Rule.Until != nil {
		text := string(*se.Rule.Until)
		until = &text
	}
	tag, err := tx.Exec(ctx, sql, se.ID, se.Account, se.To, se.Author, se.Template, se.Rule.Every, se.Rule.Unit,
		string(se.Rule.Start), until, se.Rule.Count, se.Tolerance, se.Auto, se.Remind, string(se.WriteFrom),
		string(se.AutoFrom), se.Stopped, se.Version, se.StepFrom.text())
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

// recordSeries puts a change of the series se in the history of its account, which follows the rights
// on it. A second account is named on both sides of the change, for the policy that asks for it too.
func recordSeries(ctx context.Context, tx pgx.Tx, seq int64, se *series, action string, before, after seriesState,
	undoes int64) error {
	version := 0
	if after.Series != nil {
		version = after.Series.Version
	}
	before.To, after.To = se.To, se.To
	return record(ctx, tx, seq, Change{Object: "schedule", ID: se.ID, Account: se.Account, Action: action, Before: before,
		After: after, Version: version, Undoes: undoes})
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
		if err == nil && t.Fee != nil {
			out.Splits[1].Excluded, out.Splits[1].BudgetShift = t.FeeExcluded, t.FeeShift
		}
		return []*Operation{&out, &in}, err
	}
	if t.Received != nil || t.Fee != nil || t.FeeCategory != nil || t.ReceivedNote != "" || t.FeeExcluded || t.FeeShift != 0 {
		return nil, invalid("received")
	}
	o, err := OperationInput{ID: uuid.NewV7(), Account: se.Account, Amount: t.Amount, OperatedOn: &day, Payee: t.Payee,
		Note: t.Note, Splits: slices.Clone(t.Splits)}.draft()
	return []*Operation{&o}, err
}

// current is t as the books name things now: a category merged or replaced, a payee renamed or merged.
func current(ctx context.Context, tx pgx.Tx, t Template) (Template, error) {
	out, err := currentAll(ctx, tx, []Template{t})
	if err != nil {
		return t, err
	}
	return out[0], nil
}

// currentAll is current for many, the names asked in one query: one series after another costs too much.
func currentAll(ctx context.Context, tx pgx.Tx, list []Template) ([]Template, error) {
	var categories, payees []uuid.UUID
	want := func(c *uuid.UUID) {
		if c != nil {
			categories = append(categories, *c)
		}
	}
	for _, t := range list {
		want(t.FeeCategory)
		for _, l := range t.Splits {
			want(l.Category)
		}
		if t.PayeeID != nil {
			payees = append(payees, *t.PayeeID)
		}
	}
	// A category becomes what follow_category says; a payee, under the caller's sight, the one it was
	// merged into.
	now, names := map[uuid.UUID]*uuid.UUID{}, map[uuid.UUID]string{}
	if len(categories)+len(payees) > 0 {
		rows, err := tx.Query(ctx, "SELECT c, follow_category(c), '' FROM unnest($1::uuid[]) c UNION ALL "+
			"SELECT p.id, t.id, t.name FROM payee p JOIN payee t ON t.space_id = p.space_id AND t.id = "+
			"coalesce(p.merged_into, p.id) WHERE p.space_id = "+curSpace+" AND p.id = ANY($2)", categories, payees)
		if err != nil {
			return nil, err
		}
		var was uuid.UUID
		var is *uuid.UUID
		var name string
		if _, err := pgx.ForEachRow(rows, []any{&was, &is, &name}, func() error {
			now[was], names[was] = clone(is), name
			return nil
		}); err != nil {
			return nil, err
		}
	}
	follow := func(c *uuid.UUID) *uuid.UUID {
		if c == nil {
			return nil
		}
		return now[*c]
	}
	out := slices.Clone(list)
	for n, t := range list {
		x := &out[n]
		x.FeeCategory, x.Splits = follow(t.FeeCategory), slices.Clone(t.Splits)
		for i := range x.Splits {
			x.Splits[i].Category = follow(x.Splits[i].Category)
		}
		// By its id; else by its name; else it is still to be made.
		if t.PayeeID != nil {
			if to := now[*t.PayeeID]; to != nil {
				x.PayeeID, x.Payee = to, names[*t.PayeeID]
				continue
			}
			x.PayeeID = nil
		}
		if x.Payee != "" {
			var id uuid.UUID
			err := tx.QueryRow(ctx, payeeByName("$1"), x.Payee).Scan(&id, &x.Payee)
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
func expected(ctx context.Context, tx pgx.Tx, who uuid.UUID, se *series, day Date) ([]*Operation, error) {
	now := *se
	var err error
	if now.Template, err = current(ctx, tx, se.Template); err != nil {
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
func wanted(ctx context.Context, tx pgx.Tx, who uuid.UUID, se *series, day Date) ([]*Operation, error) {
	ops, err := expected(ctx, tx, who, se, day)
	if err != nil {
		return nil, err
	}
	for _, o := range ops {
		if o.PayeeID == nil {
			if o.PayeeID, o.Payee, err = resolvePayee(ctx, tx, o.Payee); err != nil {
				return nil, err
			}
		}
	}
	return ops, nil
}

// covers is covered for the series: what was written before its step last changed was so under
// another one, and stands for its own day alone. marks are ordered by day, and those near day alone are
// looked at: a daily series has thousands.
func (se *series) covers(marks []mark, day Date) bool {
	// As far as covered can reach: 23 days within a month, else half a step.
	reach := max(23, se.Rule.interval()/2)
	from := addDays(day, -reach)
	if se.StepFrom != nil {
		if len(between(marks, day, day)) > 0 {
			return true
		}
		from = max(from, *se.StepFrom)
	}
	return covered(se.Rule, between(marks, from, addDays(day, reach)), day)
}

// between are the marks of the days from from to to, both included, of marks ordered by day.
func between(marks []mark, from, to Date) []mark {
	i, _ := slices.BinarySearchFunc(marks, from, func(m mark, d Date) int { return cmp.Compare(m.Day, d) })
	n, _ := slices.BinarySearchFunc(marks[i:], to, func(m mark, d Date) int {
		if m.Day <= d {
			return -1
		}
		return 1
	})
	return marks[i : i+n]
}

// covered reports that day needs nothing: the series wrote it, or an earlier rule wrote the same
// occurrence under another day, which must not be there twice. Such a day is one less than half a step
// away; at half a step or more it is written. Of a single month the calendar says it: less than 24 days
// apart within one month, or a few days into the next one.
func covered(rule Rule, marks []mark, day Date) bool {
	return slices.ContainsFunc(marks, func(m mark) bool {
		if m.Day == day {
			return true
		}
		var same bool
		if rule.Unit == "month" && rule.Every == 1 {
			// Not the whole of the same month: paid on the 1st and moved to the 31st, the 31st is the next one.
			same = m.Day[:7] == day[:7] && daysApart(m.Day, day) < 24 || daysApart(m.Day, day) <= 7
		} else {
			same = daysApart(m.Day, day)*2 < rule.interval()
		}
		return same && len(rule.Days(m.Day, m.Day)) == 0
	})
}

// pastDay is the day of cur, just before today, that stands for the next occurrence of old, written or
// beyond the horizon: half a step back at most, and the same occurrence as that one. None when marks hold
// that one (paid, or changed or removed by hand), hold the day or, of a single month, its month.
// It asks covered of every mark, not covers as writeDue does: a day already past is written back only when
// no payment of any step stands for it. Stricter, so writeDue still writes what is answered here.
func pastDay(old, cur Rule, marks []mark, today Date) (Date, bool) {
	// Further than this it is not the same occurrence as a day already past.
	ahead := old.Days(today, addDays(today, max(31, cur.interval()/2)))
	if len(ahead) == 0 || len(between(marks, ahead[0], ahead[0])) > 0 {
		return "", false
	}
	next := ahead[0]
	month := cur.Unit == "month" && cur.Every == 1
	for _, day := range cur.Days(addDays(today, -cur.interval()/2), addDays(today, -1)) {
		// Of a single month the calendar says which it is, or a few days across its end.
		same := daysApart(day, next)*2 < cur.interval()
		if month {
			same = day[:7] == next[:7] || daysApart(day, next) <= 7
		}
		paid := month && slices.ContainsFunc(marks, func(m mark) bool { return m.Day[:7] == day[:7] })
		if same && !paid && !covered(cur, marks, day) {
			return day, true
		}
	}
	return "", false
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
	for _, day := range se.Rule.Days(se.WriteFrom, addDays(today, horizon)) {
		if se.covers(marks, day) {
			continue
		}
		ops, err := wanted(ctx, tx, who, se, day)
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
				x.Refund == y.Refund && x.Note == y.Note &&
				x.Excluded == y.Excluded && x.BudgetShift == y.BudgetShift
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
	for _, d := range days {
		if !d.planned() {
			continue
		}
		was, err := wanted(ctx, tx, who, old, d.day)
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
		becomes, err := wanted(ctx, tx, who, cur, d.day)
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

// describe checks what a person says of a series and puts it into se. had is what the series, or the
// operation it starts from, held: what is said as it was served keeps the ids it has, so that a later
// undo of a merge or a rename still reaches it.
func (s *Service) describe(ctx context.Context, tx pgx.Tx, se *series, in ScheduleInput, had *Template) error {
	se.Template, se.Rule, se.Auto, se.Remind = in.Template, in.Rule, in.AutoConfirm, in.Remind
	se.Template.PayeeID = nil
	if slices.ContainsFunc(in.Splits, func(l SplitInput) bool { return l.Kind == "adjustment" }) {
		return &ErrRule{Code: "adjustment_repeated"}
	}
	r := se.Rule
	switch {
	case r.Every < 1 || r.Every > 1000:
		return invalid("every")
	case r.Unit != "day" && r.Unit != "week" && r.Unit != "month" && r.Unit != "year":
		return invalid("unit")
	case r.Count < 0 || r.Count > 1000:
		return invalid("count")
	case se.Template.FeeShift < -1 || se.Template.FeeShift > 1:
		return invalid("fee_budget_shift")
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
	// Refused now, not on the day the first one is written.
	var closed bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM account WHERE space_id = "+curSpace+
		" AND id = ANY($1) AND closed_at IS NOT NULL)", se.accounts()).Scan(&closed); err != nil {
		return err
	}
	if closed {
		return conflict("account_closed")
	}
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
			if l.Category != nil {
				var there bool
				if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM category WHERE space_id = "+curSpace+" AND id = $1)",
					l.Category).Scan(&there); err != nil {
					return err
				}
				if !there {
					return invalid("category_id")
				}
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
	return keep(ctx, tx, se, had, ops[0].Payee)
}

// keep gives se the ids that had held for what is said unchanged, and the payee its id. payee is the
// name as cleaned.
func keep(ctx context.Context, tx pgx.Tx, se *series, had *Template, payee string) error {
	t := &se.Template
	t.Splits = slices.Clone(t.Splits)
	t.Payee = payee
	if had != nil {
		now, err := current(ctx, tx, *had)
		if err != nil {
			return err
		}
		if t.FeeCategory != nil && same(t.FeeCategory, now.FeeCategory) {
			t.FeeCategory = had.FeeCategory
		}
		for i := range t.Splits {
			if i < len(had.Splits) && t.Splits[i].Category != nil && same(t.Splits[i].Category, now.Splits[i].Category) {
				t.Splits[i].Category = had.Splits[i].Category
			}
		}
		if payee != "" && payee == now.Payee {
			t.PayeeID = had.PayeeID
			if t.PayeeID == nil {
				t.PayeeID = now.PayeeID
			}
		}
	}
	if payee != "" && t.PayeeID == nil {
		var err error
		t.PayeeID, t.Payee, err = resolvePayee(ctx, tx, payee)
		return err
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
		var had *Template
		if in.From != nil {
			if source, err = s.fromOperation(ctx, tx, se, &in); err != nil {
				return err
			}
			had = &in.Template
		}
		for _, account := range se.accounts() {
			if err := s.require(ctx, tx, account, LevelEdit); err != nil {
				return err
			}
		}
		if err := s.describe(ctx, tx, se, in, had); err != nil {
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
	if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM trade WHERE space_id = "+curSpace+" AND operation_id = $1)", op.ID).Scan(&used); err != nil {
		return nil, err
	}
	if used {
		return nil, conflict("operation_of_trade")
	}
	out := ops[0]
	se.Account, se.To = out.Account, nil
	in.Template = Template{Amount: out.Amount, Payee: out.Payee, PayeeID: out.PayeeID, Note: out.Note}
	for _, l := range out.Splits {
		switch l.Kind {
		case "adjustment":
			return nil, &ErrRule{Code: "adjustment_repeated"}
		case "category":
			in.Splits = append(in.Splits, SplitInput{Category: l.Category, Amount: l.Amount, Refund: l.Refund, Note: l.Note,
				Excluded: l.Excluded, BudgetShift: l.BudgetShift})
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
			t.FeeExcluded, t.FeeShift = in.Splits[0].Excluded, in.Splits[0].BudgetShift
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
			AutoConfirm: se.Auto, Remind: se.Remind, Version: se.Version, Stopped: se.Stopped != nil, Later: []Date{}}
		if se.Stopped != nil {
			continue
		}
		marks, err := marksOf(ctx, tx, se.ID)
		if err != nil {
			return nil, err
		}
		for _, d := range se.Rule.Days(max(se.WriteFrom, addDays(today, horizon+1)), until) {
			if !se.covers(marks, d) {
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
		if err := s.describe(ctx, tx, &cur, in, &old.Template); err != nil {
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
		// Nor the months since it ended.
		if old.Rule.ended(today) {
			cur.WriteFrom = max(cur.WriteFrom, today)
		}
		if cur.Rule.Every != old.Rule.Every || cur.Rule.Unit != old.Rule.Unit || cur.Rule.Start != old.Rule.Start {
			cur.WriteFrom = max(cur.Rule.Start, today)
		}
		removed, err := s.revise(ctx, tx, seq, "update", 0, who.User, old, &cur, today)
		if err != nil {
			return err
		}
		// A new first day may put what was still to come in the past: it is written then, to be seen and
		// confirmed by a person. What was missed while stopped is not.
		if old.Stopped == nil && cur.Rule.Start != old.Rule.Start &&
			cur.Rule.Every == old.Rule.Every && cur.Rule.Unit == old.Rule.Unit {
			left, err := marksOf(ctx, tx, id)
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
			left, err := marksOf(ctx, tx, id)
			if err != nil {
				return err
			}
			from := today
			for _, m := range left {
				if m.Day >= today && !cur.Rule.takesOver(m.Day, old.Rule) {
					from = addDays(m.Day, 1)
				}
			}
			cur.StepFrom = &from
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
			return recordSeries(ctx, tx, seq, old, "delete", seriesState{Series: old, Marks: removed}, seriesState{}, 0)
		}
		// An end before the start says that none is left.
		if until < addDays(cur.Rule.Start, -1) {
			before := addDays(cur.Rule.Start, -1)
			cur.Rule.Until = &before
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
func (s *Service) RunSchedule(ctx context.Context, who store.Who, id uuid.UUID) (written, confirmed int, err error) {
	err = s.write(ctx, who, func(tx pgx.Tx, seq int64) error {
		se, err := s.ownSeries(ctx, tx, id)
		// Deleted since the task listed it.
		if errors.Is(err, ErrNotFound) {
			return errNothingDue
		}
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
			// Those written just now wait for the next run: one action writes an operation once.
			marks = slices.DeleteFunc(marks, func(m mark) bool { return m.Day < se.AutoFrom || slices.Contains(added, m) })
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
					// Moved to where the author may no longer write: a person confirms it, the series goes on.
					err := s.require(ctx, tx, op.Account, LevelEdit)
					if errors.Is(err, ErrNotFound) || errors.Is(err, ErrForbidden) {
						continue
					}
					if err != nil {
						return err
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
	// What each series writes, asked once however many of its occurrences are listed.
	writes := map[uuid.UUID][]*Operation{}
	for _, o := range ops {
		r, ok := refs[o.ID]
		if !ok {
			continue
		}
		if o.State == "planned" {
			want, ok := writes[r.ID]
			if !ok {
				list, err := s.loadSeries(ctx, tx, r.ID)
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
			if i := slices.IndexFunc(want, func(w *Operation) bool { return w.Account == o.Account }); i >= 0 {
				w := *want[i]
				w.OperatedOn = &r.Day
				r.Apart = !asWritten(o, &w)
			} else {
				r.Apart = want != nil
			}
		}
		o.Schedule = &r
	}
	return nil
}
