package ledger

import (
	"cmp"
	"slices"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
)

// The days and the operations of a series: nothing here reads the database. Only drafts is not pure, for the
// new ids it gives.

func daysApart(a, b terms.Date) int {
	x, _ := time.Parse(time.DateOnly, string(a))
	y, _ := time.Parse(time.DateOnly, string(b))
	return base.Apart(int(x.Unix()/86400), int(y.Unix()/86400))
}

// drafts are the operations of an occurrence of day, checked as far as they can be without the books:
// one, or the two sides of a transfer.
func drafts(se *Series, day terms.Date) ([]*entries.Operation, error) {
	t := se.Template
	if se.To != nil {
		if t.Received == nil {
			return nil, base.Invalid("received")
		}
		if t.Payee != "" {
			return nil, base.Invalid("payee")
		}
		if t.Splits != nil {
			return nil, base.Invalid("splits")
		}
		out, in, err := entries.TransferInput{ID: uuid.NewV7(), OutID: uuid.NewV7(), InID: uuid.NewV7(), From: se.Account, To: *se.To,
			Sent: t.Amount, Received: *t.Received, Fee: t.Fee, FeeCategory: t.FeeCategory, Date: day, Note: t.Note,
			ReceivedNote: t.ReceivedNote}.Drafts()
		if err == nil && t.Fee != nil {
			out.Splits[1].Excluded, out.Splits[1].BudgetShift = t.FeeExcluded, t.FeeShift
		}
		return []*entries.Operation{&out, &in}, err
	}
	if t.Received != nil || t.Fee != nil || t.FeeCategory != nil || t.ReceivedNote != "" || t.FeeExcluded || t.FeeShift != 0 {
		return nil, base.Invalid("received")
	}
	o, err := entries.OperationInput{ID: uuid.NewV7(), Account: se.Account, Amount: t.Amount, OperatedOn: &day, Payee: t.Payee,
		Note: t.Note, Splits: slices.Clone(t.Splits)}.Draft()
	return []*entries.Operation{&o}, err
}

// namedBy are the categories and payees that the templates name by id.
func namedBy(list []Template) (categories, payees []uuid.UUID) {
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
	return categories, payees
}

// followed is t with the categories and the payee that those of its ids have become, as now and names say.
// A payee whose id leads nowhere loses it.
func followed(t Template, now map[uuid.UUID]*uuid.UUID, names map[uuid.UUID]string) Template {
	follow := func(c *uuid.UUID) *uuid.UUID {
		if c == nil {
			return nil
		}
		return now[*c]
	}
	x := t
	x.FeeCategory, x.Splits = follow(t.FeeCategory), slices.Clone(t.Splits)
	for i := range x.Splits {
		x.Splits[i].Category = follow(x.Splits[i].Category)
	}
	if t.PayeeID != nil {
		if to := now[*t.PayeeID]; to != nil {
			x.PayeeID, x.Payee = to, names[*t.PayeeID]
			return x
		}
		x.PayeeID = nil
	}
	return x
}

// withIDs is t with the ids that had held, where t says what had is called now.
func (t Template) withIDs(had, now Template) Template {
	t.Splits = slices.Clone(t.Splits)
	if t.FeeCategory != nil && entries.Same(t.FeeCategory, now.FeeCategory) {
		t.FeeCategory = had.FeeCategory
	}
	for i := range t.Splits {
		if i < len(had.Splits) && t.Splits[i].Category != nil && entries.Same(t.Splits[i].Category, now.Splits[i].Category) {
			t.Splits[i].Category = had.Splits[i].Category
		}
	}
	if t.Payee != "" && t.Payee == now.Payee {
		t.PayeeID = had.PayeeID
		if t.PayeeID == nil {
			t.PayeeID = now.PayeeID
		}
	}
	return t
}

// checkRepeat checks what needs no book of a series that repeats t by r.
func checkRepeat(t Template, r Rule, remind int) error {
	if slices.ContainsFunc(t.Splits, func(l entries.SplitInput) bool { return l.Kind == "adjustment" }) {
		return &terms.ErrRule{Code: "adjustment_repeated"}
	}
	switch {
	case r.Every < 1 || r.Every > 1000:
		return base.Invalid("every")
	case r.Unit != "day" && r.Unit != "week" && r.Unit != "month" && r.Unit != "year":
		return base.Invalid("unit")
	case r.Count < 0 || r.Count > 1000:
		return base.Invalid("count")
	case t.FeeShift < -1 || t.FeeShift > 1:
		return base.Invalid("fee_budget_shift")
	case remind < 0 || remind > 14:
		return base.Invalid("remind_days")
	}
	if err := accounts.CheckDate(string(r.Start), "start"); err != nil {
		return err
	}
	if r.Until != nil {
		if err := accounts.CheckDate(string(*r.Until), "until"); err != nil {
			return err
		}
		if *r.Until < r.Start {
			return base.Invalid("until")
		}
	}
	return nil
}

// templateFrom is what a series repeats of an operation, or of the two sides of a transfer, the departure
// first.
func templateFrom(ops []*entries.Operation) (Template, error) {
	out := ops[0]
	t := Template{Amount: out.Amount, Payee: out.Payee, PayeeID: out.PayeeID, Note: out.Note}
	for _, l := range out.Splits {
		switch l.Kind {
		case "adjustment":
			return Template{}, &terms.ErrRule{Code: "adjustment_repeated"}
		case "category":
			t.Splits = append(t.Splits, entries.SplitInput{Category: l.Category, Amount: l.Amount, Refund: l.Refund, Note: l.Note,
				Excluded: l.Excluded, BudgetShift: l.BudgetShift})
		}
	}
	if len(ops) == 2 {
		arrival := ops[1]
		// The fee is the category line of the departure; what arrives is the transfer line of the arrival.
		sent := Template{Amount: out.Amount.Neg(), Note: out.Note, ReceivedNote: arrival.Note}
		received := arrival.TransferLine().Amount
		sent.Received = &received
		if len(t.Splits) > 1 || len(arrival.Splits) != 1 {
			return Template{}, &terms.ErrRule{Code: "transfer_lines"}
		}
		if len(t.Splits) == 1 {
			fee := t.Splits[0].Amount.Neg()
			sent.Fee, sent.FeeCategory = &fee, t.Splits[0].Category
			sent.FeeExcluded, sent.FeeShift = t.Splits[0].Excluded, t.Splits[0].BudgetShift
		}
		return sent, nil
	}
	return t, nil
}

// covers is covered for the series: what was written before its step last changed was so under
// another one, and stands for its own day alone. marks are ordered by day, and those near day alone are
// looked at: a daily series has thousands.
func (se *Series) covers(marks []Mark, day terms.Date) bool {
	// As far as covered can reach: 23 days within a month, else half a step.
	reach := max(23, se.Rule.interval()/2)
	from := base.AddDays(day, -reach)
	if se.StepFrom != nil {
		if len(between(marks, day, day)) > 0 {
			return true
		}
		from = max(from, *se.StepFrom)
	}
	return covered(se.Rule, between(marks, from, base.AddDays(day, reach)), day)
}

// between are the marks of the days from from to to, both included, of marks ordered by day.
func between(marks []Mark, from, to terms.Date) []Mark {
	i, _ := slices.BinarySearchFunc(marks, from, func(m Mark, d terms.Date) int { return cmp.Compare(m.Day, d) })
	n, _ := slices.BinarySearchFunc(marks[i:], to, func(m Mark, d terms.Date) int {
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
func covered(rule Rule, marks []Mark, day terms.Date) bool {
	return slices.ContainsFunc(marks, func(m Mark) bool {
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

// unheld are the days of the rule from from to to, none before what the series writes from, that marks do
// not hold.
func (se *Series) unheld(marks []Mark, from, to terms.Date) []terms.Date {
	return slices.DeleteFunc(se.Rule.Days(max(se.WriteFrom, from), to), func(d terms.Date) bool { return se.covers(marks, d) })
}

// pastDay is the day of cur, just before today, that stands for the next occurrence of old, written or
// beyond the horizon: half a step back at most, and the same occurrence as that one. None when marks hold
// that one (paid, or changed or removed by hand), hold the day or, of a single month, its month.
// It asks covered of every mark, not covers as writeDue does: a day already past is written back only when
// no payment of any step stands for it. Stricter, so writeDue still writes what is answered here.
func pastDay(old, cur Rule, marks []Mark, today terms.Date) (terms.Date, bool) {
	// Further than this it is not the same occurrence as a day already past.
	ahead := old.Days(today, base.AddDays(today, max(31, cur.interval()/2)))
	if len(ahead) == 0 || len(between(marks, ahead[0], ahead[0])) > 0 {
		return "", false
	}
	next := ahead[0]
	month := cur.Unit == "month" && cur.Every == 1
	for _, day := range cur.Days(base.AddDays(today, -cur.interval()/2), base.AddDays(today, -1)) {
		// Of a single month the calendar says which it is, or a few days across its end.
		same := daysApart(day, next)*2 < cur.interval()
		if month {
			same = day[:7] == next[:7] || daysApart(day, next) <= 7
		}
		paid := month && slices.ContainsFunc(marks, func(m Mark) bool { return m.Day[:7] == day[:7] })
		if same && !paid && !covered(cur, marks, day) {
			return day, true
		}
	}
	return "", false
}

// takenUp is cur, what old is said to become, as the series of author, with the days it writes and
// confirms from as of today.
func (cur Series) takenUp(old *Series, author uuid.UUID, today terms.Date) Series {
	cur.Author, cur.Version, cur.Stopped = author, old.Version+1, nil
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
	return cur
}

// stepFrom is where the step of rule begins to count after old: today, or the day after the last
// occurrence ahead that it does not take over.
func stepFrom(rule, old Rule, marks []Mark, today terms.Date) terms.Date {
	from := today
	for _, m := range marks {
		if m.Day >= today && !rule.takesOver(m.Day, old) {
			from = base.AddDays(m.Day, 1)
		}
	}
	return from
}

// endedBefore is se as author ends it before from, and its last day. An end before the start says that
// none is left.
func (se Series) endedBefore(from terms.Date, author uuid.UUID) (Series, terms.Date) {
	cur, until := se, base.AddDays(from, -1)
	if cur.Rule.Until == nil || until < *cur.Rule.Until {
		cur.Rule.Until = new(until)
	}
	cur.Author, cur.Version = author, se.Version+1
	if before := base.AddDays(cur.Rule.Start, -1); until < before {
		cur.Rule.Until = &before
	}
	return cur, until
}

// byDay groups marks, ordered by day, into the occurrences, each with its operations of list.
func byDay(marks []Mark, list []entries.Operation) (days []occurrence) {
	at := map[uuid.UUID]*entries.Operation{}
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
	return days
}

// asWritten reports that op still says what the series wrote: nobody changed it apart.
func asWritten(op, want *entries.Operation) bool {
	return op.Account == want.Account && base.SameMoney(&op.Amount, &want.Amount) && entries.Same(op.OperatedOn, want.OperatedOn) &&
		op.BookedOn == nil && op.ValueOn == nil && op.Note == want.Note && entries.Same(op.PayeeID, want.PayeeID) &&
		slices.EqualFunc(op.Splits, want.Splits, func(x, y entries.Split) bool {
			return x.Kind == y.Kind && entries.Same(x.Category, y.Category) && base.SameMoney(&x.Amount, &y.Amount) &&
				x.Refund == y.Refund && x.Note == y.Note &&
				x.Excluded == y.Excluded && x.BudgetShift == y.BudgetShift
		})
}

// sideOn is the operation of list on account; nil without one.
func sideOn(list []*entries.Operation, account uuid.UUID) *entries.Operation {
	i := slices.IndexFunc(list, func(o *entries.Operation) bool { return o.Account == account })
	if i < 0 {
		return nil
	}
	return list[i]
}

// changedApart reports that a side of the day no longer says what was, the series then, wrote.
func (o occurrence) changedApart(was []*entries.Operation) bool {
	for i, op := range o.ops {
		w := sideOn(was, o.marks[i].Account)
		if w == nil || !asWritten(op, w) {
			return true
		}
	}
	return false
}

// rewritten is the next version of op, saying what w does.
func rewritten(op, w *entries.Operation) entries.Operation {
	next := *op
	next.Version++
	next.Amount, next.Note, next.Payee, next.PayeeID = w.Amount, w.Note, w.Payee, w.PayeeID
	next.Splits = slices.Clone(w.Splits)
	// The transfer stays the one it is.
	if line := op.TransferLine(); line != nil {
		now := next.TransferLine()
		now.ID, now.Transfer = line.ID, line.Transfer
	}
	return next
}

// setApart reports that o, the occurrence of day, is no longer what its series writes, want. A series that
// writes nothing sets none apart.
func setApart(o *entries.Operation, want []*entries.Operation, day terms.Date) bool {
	w := sideOn(want, o.Account)
	if w == nil {
		return want != nil
	}
	on := *w
	on.OperatedOn = &day
	return !asWritten(o, &on)
}

// confirmsItself reports that op, of a series that confirms from from on, is to confirm by today. One given
// a day of the bank is a person's to confirm.
func confirmsItself(op *entries.Operation, from, today terms.Date) bool {
	return op != nil && op.State == "planned" && op.BookedOn == nil && op.Effective() <= today && op.Effective() >= from
}
