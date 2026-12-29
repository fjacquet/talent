package ledger

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/cockroachdb/apd/v3"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// What is left to spend until the next income, from the money of the accounts (version 0.8). Computed at
// each reading from what the caller reads, never stored.

// LeewayIncome is an income that was planned: the one the figure runs to, or one not yet come.
type LeewayIncome struct {
	Amount    money.Money `json:"amount"`
	Name      string      `json:"name"`
	Date      Date        `json:"date"`
	Operation *uuid.UUID  `json:"operation_id,omitempty"`
}

// LeewayItem is one line of the calculation, with its sign: Kind is balance, planned, fees, minimum,
// set_aside or to_set_aside.
type LeewayItem struct {
	Kind      string      `json:"kind"`
	Amount    money.Money `json:"amount"`
	Name      string      `json:"name,omitempty"`
	Date      Date        `json:"date,omitempty"`
	Account   *uuid.UUID  `json:"account_id,omitempty"`
	Operation *uuid.UUID  `json:"operation_id,omitempty"`
	Goal      *uuid.UUID  `json:"goal_id,omitempty"`
}

// Unscheduled are the regular payments expected until then that no series holds: said, not taken off.
type Unscheduled struct {
	Count int         `json:"count"`
	About money.Money `json:"about"`
}

// Leeway is the figure of one currency. Left is exactly the sum of Items.
type Leeway struct {
	Currency string `json:"currency"`
	// Until is the day of Income, or without one the last day of the month.
	Until  Date          `json:"until"`
	Income *LeewayIncome `json:"income,omitempty"`
	// LateIncome was due today or before and is not confirmed: neither counted nor run to.
	LateIncome []LeewayIncome `json:"late_income"`
	Left       money.Money    `json:"left"`
	// PerDay is over Days, from today to the eve of the income, rounded down; absent when Left is short.
	PerDay      *money.Money `json:"per_day,omitempty"`
	Days        int          `json:"days"`
	Items       []LeewayItem `json:"items"`
	Unscheduled *Unscheduled `json:"unscheduled,omitempty"`
	// Stopped counts the stopped series with a day before Until: their payments are not in the figure.
	Stopped int `json:"stopped,omitempty"`
}

// LeewayReport has one figure per currency of the accounts counted.
type LeewayReport struct {
	Currencies []Leeway `json:"currencies"`
	OutOfRange []string `json:"out_of_range,omitempty"`
}

type leewayAccount struct {
	id      uuid.UUID
	name    string
	balance money.Money
	minimum *money.Money
}

// dueEntry is what is planned on one account: an operation, or a day that a series has still to write.
type dueEntry struct {
	account uuid.UUID
	// other is the account across a transfer, zero when the caller does not read it.
	other    uuid.UUID
	transfer bool
	// done: the other side has happened. pair names the transfer of a written operation.
	done   bool
	pair   uuid.UUID
	on     Date
	amount money.Money
	name   string
	// operation is nil for a day not written.
	operation *uuid.UUID
	// stopped names the stopped series of the entry, which counts for nothing.
	stopped uuid.UUID
}

// incomeWindow is over a month, so that a salary paid a few days late is still in each window.
const incomeWindow = 35

// usualIncomes gives per currency the largest income that these accounts receive month after month: the
// smaller of the largest of the last window and of the one before it, so that a bonus alone is none.
func (s *Service) usualIncomes(ctx context.Context, tx pgx.Tx, accounts []uuid.UUID, today time.Time) (map[string]money.Money, error) {
	day := day2date(today)
	rows, err := tx.Query(ctx, `SELECT o.currency, least(max(o.amount) FILTER (WHERE o.op_date > $2::text::date),
		max(o.amount) FILTER (WHERE o.op_date <= $2::text::date))::text
		FROM operation o WHERE o.space_id = `+curSpace+s.readable("o")+` AND o.account_id = ANY($1) AND o.state = 'posted'
		AND o.amount > 0 AND o.op_date > $3::text::date AND o.op_date <= $4::text::date`+noTransfer("o")+`
		GROUP BY o.currency HAVING count(DISTINCT o.op_date > $2::text::date) = 2`,
		accounts, string(addDays(day, -incomeWindow)), string(addDays(day, -2*incomeWindow)), string(day))
	if err != nil {
		return nil, err
	}
	out := map[string]money.Money{}
	var currency, amount string
	_, err = pgx.ForEachRow(rows, []any{&currency, &amount}, func() (err error) {
		out[currency], err = money.Parse(amount, currency)
		return err
	})
	return out, err
}

// arrived is what the transfers of this month brought, less what they took back, to the accounts of goals
// other than the counted ones, per currency.
func (s *Service) arrived(ctx context.Context, tx pgx.Tx, goals []Goal, counted []uuid.UUID, today time.Time) (map[string]map[uuid.UUID]money.Money, error) {
	var ids []uuid.UUID
	for _, g := range goals {
		if !slices.Contains(counted, g.Account) {
			ids = append(ids, g.Account)
		}
	}
	rows, err := tx.Query(ctx, `SELECT o.account_id, o.currency, sum(o.amount)::text FROM operation o
		WHERE o.space_id = `+curSpace+s.readable("o")+` AND o.account_id = ANY($1) AND o.state = 'posted'
		AND o.op_date BETWEEN date_trunc('month', $2::date)::date AND $2::date
		AND EXISTS (SELECT FROM split x WHERE x.space_id = o.space_id AND x.operation_id = o.id AND x.kind = 'transfer')
		GROUP BY 1, 2 HAVING sum(o.amount) > 0`, ids, today)
	if err != nil {
		return nil, err
	}
	out := map[string]map[uuid.UUID]money.Money{}
	var id uuid.UUID
	var currency, amount string
	_, err = pgx.ForEachRow(rows, []any{&id, &currency, &amount}, func() error {
		m, err := money.Parse(amount, currency)
		if out[currency] == nil {
			out[currency] = map[uuid.UUID]money.Money{}
		}
		out[currency][id] = m
		return err
	})
	return out, err
}

// unscheduled adds up what these regular payments, which no series holds, still take from the accounts
// before the end of the figure; nil when nothing. One that is missing may have stopped: it is left out.
func (l Leeway) unscheduled(regular []Regular, accounts []leewayAccount) (*Unscheduled, error) {
	var out *Unscheduled
	for _, r := range regular {
		if r.Missing || r.Last.Currency != l.Currency ||
			!slices.ContainsFunc(accounts, func(a leewayAccount) bool { return a.id == r.Account }) {
			continue
		}
		next, err := time.Parse(time.DateOnly, string(r.Next))
		if err != nil {
			return nil, err
		}
		for k, on := 0, r.Next; l.before(on); on = day2date(Rule{Every: r.Every, Unit: "month"}.nth(next, k)) {
			if out == nil {
				out = &Unscheduled{About: money.Money{Currency: l.Currency}}
			}
			if k == 0 {
				out.Count++
			}
			k++
			if out.About, err = out.About.Add(r.Last); err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}

// before reports that what is due on d comes before the income, or by the end of the month without one.
func (l Leeway) before(d Date) bool { return d < l.Until || l.Income == nil && d == l.Until }

// sameName is how a bill and a provision are recognised, as the proposals of provisions do.
func sameName(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

// least is the smaller of two amounts of one currency.
func least(a, b money.Money) money.Money {
	if a.Amount.Cmp(&b.Amount) < 0 {
		return a
	}
	return b
}

// addMoney adds x to what m holds under k.
func addMoney[K comparable](m map[K]money.Money, k K, x money.Money) (err error) {
	if had, ok := m[k]; ok {
		x, err = had.Add(x)
	}
	m[k] = x
	return err
}

// with appends the items to the figure and to Left; an item of nothing is not said, unless it is a balance.
func (l Leeway) with(items ...LeewayItem) (_ Leeway, err error) {
	for _, i := range items {
		if i.Amount.IsZero() && i.Kind != "balance" {
			continue
		}
		l.Items = append(l.Items, i)
		if l.Left, err = l.Left.Add(i.Amount); err != nil {
			return l, err
		}
	}
	return l, nil
}

// incomeRunTo gives the income that the figure runs to, among entries sorted by day: the first of the next
// two months worth at least half the usual one, or without a past half the largest. A refund planned alone
// is no salary, and a bonus to come hides none. nil when none is planned.
func incomeRunTo(today time.Time, counted map[uuid.UUID]bool, entries []dueEntry, usual money.Money) (*LeewayIncome, error) {
	day := day2date(today)
	var incomes []dueEntry
	largest := *new(apd.Decimal).Set(&usual.Amount)
	for _, e := range entries {
		if counted[e.account] && e.stopped == uuid.Nil() && !e.transfer && e.amount.Amount.Sign() > 0 &&
			e.on > day && e.on <= day2date(addMonths(today, 2)) {
			incomes = append(incomes, e)
			if usual.IsZero() && e.amount.Amount.Cmp(&largest) > 0 {
				largest.Set(&e.amount.Amount)
			}
		}
	}
	for _, e := range incomes {
		var twice apd.Decimal
		if _, err := exact.Add(&twice, &e.amount.Amount, &e.amount.Amount); err != nil {
			return nil, err
		}
		if twice.Cmp(&largest) >= 0 {
			return &LeewayIncome{e.amount, e.name, e.on, e.operation}, nil
		}
	}
	return nil, nil
}

// leewayPlan is what the entries planned in one currency mean for the figure.
type leewayPlan struct {
	// items are the planned lines, by day.
	items []LeewayItem
	late  []LeewayIncome
	// covering is what is to reach each account this month, bills the planned expenses by name.
	covering map[uuid.UUID]money.Money
	bills    map[string]money.Money
	stopped  int
	fees     money.Money
}

// planned sorts out the entries, given by day: what is taken off before the income, what comes late, what
// covers a goal and the fees of the transfers between two accounts counted. zero is of their currency.
func (l Leeway) planned(today time.Time, counted map[uuid.UUID]bool, entries []dueEntry, zero money.Money) (out leewayPlan, err error) {
	day := day2date(today)
	monthEnd := day2date(time.Date(today.Year(), today.Month()+1, 0, 0, 0, 0, 0, time.UTC))
	out = leewayPlan{late: []LeewayIncome{}, covering: map[uuid.UUID]money.Money{}, bills: map[string]money.Money{}}
	stopped := map[uuid.UUID]bool{}
	for _, e := range entries {
		if e.stopped != uuid.Nil() {
			if counted[e.account] && l.before(e.on) {
				stopped[e.stopped] = true
			}
			continue
		}
		in := e.amount.Amount.Sign() > 0
		// What is planned to reach an account of a goal this month counts towards its effort, unless it only
		// moves between two accounts counted: that money stays here and is still to be put aside.
		if e.transfer && in && !(counted[e.account] && counted[e.other]) && e.on <= monthEnd {
			if err := addMoney(out.covering, e.account, e.amount); err != nil {
				return out, err
			}
		}
		switch {
		case !counted[e.account]:
		case e.transfer && counted[e.other] && e.done:
			// One side is in a balance already: the other is owed to it, whenever it was planned.
			out.items = append(out.items, LeewayItem{Kind: "planned", Amount: e.amount, Name: e.name, Date: e.on,
				Account: &e.account, Operation: e.operation})
		case e.transfer && (in || counted[e.other]):
		case in && e.on <= day:
			out.late = append(out.late, LeewayIncome{e.amount, e.name, e.on, e.operation})
		case l.before(e.on):
			out.items = append(out.items, LeewayItem{Kind: "planned", Amount: e.amount, Name: e.name, Date: e.on,
				Account: &e.account, Operation: e.operation})
			if key := sameName(e.name); !in && !e.transfer && key != "" {
				if err := addMoney(out.bills, key, e.amount.Neg()); err != nil {
					return out, err
				}
			}
		}
	}
	out.stopped = len(stopped)
	out.fees, err = l.transferFees(counted, entries, zero)
	return out, err
}

// transferFees adds up what the planned transfers between two accounts counted take from them, their fees,
// once they are sent before the income.
func (l Leeway) transferFees(counted map[uuid.UUID]bool, entries []dueEntry, zero money.Money) (fees money.Money, err error) {
	nets, sent := map[uuid.UUID]money.Money{}, map[uuid.UUID]bool{}
	for _, e := range entries {
		if e.stopped != uuid.Nil() || !e.transfer || e.done || e.pair == uuid.Nil() || !counted[e.account] || !counted[e.other] {
			continue
		}
		if err := addMoney(nets, e.pair, e.amount); err != nil {
			return zero, err
		}
		sent[e.pair] = sent[e.pair] || e.amount.Amount.Sign() <= 0 && l.before(e.on)
	}
	fees = zero
	for pair, net := range nets {
		if sent[pair] {
			if fees, err = fees.Add(net); err != nil {
				return zero, err
			}
		}
	}
	return fees, nil
}

// goalItems gives the lines of the goals of one currency, what they keep and then what they still ask.
// covering, bills and arrived are what may cover a goal: each is used up once across the goals.
func goalItems(currency string, goals []Goal, counted map[uuid.UUID]bool, covering map[uuid.UUID]money.Money,
	bills map[string]money.Money, arrived map[uuid.UUID]money.Money, zero money.Money) (_ []LeewayItem, err error) {
	covering, bills, arrived = maps.Clone(covering), maps.Clone(bills), maps.Clone(arrived)
	// A transfer that has arrived covers the effort of the goals with an amount of their own, until the
	// person raises it. What is already raised took its share of it.
	for _, g := range goals {
		if had, ok := arrived[g.Account]; ok && g.SetThisMonth && g.Monthly != nil && g.Target.Currency == currency {
			if arrived[g.Account], err = had.Add(least(had, *g.Monthly).Neg()); err != nil {
				return nil, err
			}
		}
	}
	var aside, ask []LeewayItem
	for _, g := range goals {
		if g.Target.Currency != currency {
			continue
		}
		set, asked := zero, zero
		if g.SetAside != nil && counted[g.Account] {
			set = *g.SetAside
		}
		if g.AskedThisMonth != nil {
			asked = *g.AskedThisMonth
			covers := []map[uuid.UUID]money.Money{covering}
			// A goal that is its whole account has counted what arrived in its effort.
			if g.SetAside != nil || g.Every > 0 {
				covers = append(covers, arrived)
			}
			for _, cover := range covers {
				had, ok := cover[g.Account]
				if !ok {
					continue
				}
				used := least(had, asked)
				if asked, err = asked.Add(used.Neg()); err != nil {
					return nil, err
				}
				if cover[g.Account], err = had.Add(used.Neg()); err != nil {
					return nil, err
				}
			}
		}
		// A planned bill of the name of a provision: the larger of the two is taken off, not both.
		if bill, ok := bills[sameName(g.Name)]; ok && g.Every > 0 {
			for _, part := range []*money.Money{&asked, &set} {
				used := least(bill, *part)
				if *part, err = part.Add(used.Neg()); err != nil {
					return nil, err
				}
				if bill, err = bill.Add(used.Neg()); err != nil {
					return nil, err
				}
			}
			bills[sameName(g.Name)] = bill
		}
		aside = append(aside, LeewayItem{Kind: "set_aside", Amount: set.Neg(), Name: g.Name, Account: &g.Account, Goal: &g.ID})
		ask = append(ask, LeewayItem{Kind: "to_set_aside", Amount: asked.Neg(), Name: g.Name, Account: &g.Account, Goal: &g.ID})
	}
	return append(aside, ask...), nil
}

// perDay gives the days from today to the eve of the income, or to the end of the month included without
// one, and what left makes for each, rounded down; no amount when left is short.
func perDay(today time.Time, until Date, income bool, left, zero money.Money) (days int, each *money.Money, err error) {
	last, err := time.Parse(time.DateOnly, string(until))
	if err != nil {
		return 0, nil, err
	}
	days = int(last.Sub(today) / (24 * time.Hour))
	if !income {
		days++
	}
	if left.Amount.Sign() >= 0 {
		down := apd.BaseContext.WithPrecision(38)
		down.Rounding = apd.RoundDown
		var quo apd.Decimal
		if _, err := down.Quo(&quo, &left.Amount, apd.New(int64(days), 0)); err != nil {
			return 0, nil, err
		}
		if _, err := down.Quantize(&quo, &quo, zero.Amount.Exponent); err != nil {
			return 0, nil, err
		}
		each = asMoney(&quo, left.Currency)
	}
	return days, each, nil
}

// leeway computes the figure of one currency. accounts are those counted, entries what is planned in
// that currency on any account, goals those of the caller, usual the income they are used to, if known,
// and arrived what transfers brought this month to the accounts of goals that are not counted.
func leeway(currency string, today time.Time, accounts []leewayAccount, entries []dueEntry, goals []Goal, usual money.Money,
	arrived map[uuid.UUID]money.Money) (out Leeway, err error) {
	monthEnd := day2date(time.Date(today.Year(), today.Month()+1, 0, 0, 0, 0, 0, time.UTC))
	zero, err := money.Parse("0", currency)
	if err != nil {
		return out, err
	}
	out = Leeway{Currency: currency, Until: monthEnd, LateIncome: []LeewayIncome{}, Items: []LeewayItem{}, Left: zero}
	counted := map[uuid.UUID]bool{}
	for _, a := range accounts {
		counted[a.id] = true
	}
	entries = slices.Clone(entries)
	slices.SortStableFunc(entries, func(a, b dueEntry) int { return cmp.Compare(a.on, b.on) })

	if out.Income, err = incomeRunTo(today, counted, entries, usual); err != nil {
		return out, err
	}
	if out.Income != nil {
		out.Until = out.Income.Date
	}
	for _, a := range accounts {
		if out, err = out.with(LeewayItem{Kind: "balance", Amount: a.balance, Name: a.name, Account: &a.id}); err != nil {
			return out, err
		}
	}
	plan, err := out.planned(today, counted, entries, zero)
	if err != nil {
		return out, err
	}
	out.LateIncome, out.Stopped = plan.late, plan.stopped
	if out, err = out.with(append(plan.items, LeewayItem{Kind: "fees", Amount: plan.fees})...); err != nil {
		return out, err
	}
	for _, a := range accounts {
		// A minimum below zero allows an overdraft: it adds nothing to spend.
		if a.minimum != nil && a.minimum.Amount.Sign() > 0 {
			if out, err = out.with(LeewayItem{Kind: "minimum", Amount: a.minimum.Neg(), Name: a.name, Account: &a.id}); err != nil {
				return out, err
			}
		}
	}
	items, err := goalItems(currency, goals, counted, plan.covering, plan.bills, arrived, zero)
	if err != nil {
		return out, err
	}
	if out, err = out.with(items...); err != nil {
		return out, err
	}
	out.Days, out.PerDay, err = perDay(today, out.Until, out.Income != nil, out.Left, zero)
	return out, err
}

// Leeway gives what is left until the next income on the current, card and cash accounts that the caller
// reads and counts in their total.
func (s *Service) Leeway(ctx context.Context, who store.Who) (out LeewayReport, err error) {
	out.Currencies = []Leeway{}
	err = s.read(ctx, who, func(tx pgx.Tx) error {
		today, err := s.today(ctx, tx)
		if err != nil {
			return err
		}
		flows, err := s.flows(ctx, tx)
		if err != nil {
			return err
		}
		accounts := map[string][]leewayAccount{}
		currencyOf := map[uuid.UUID]string{}
		for _, f := range flows {
			currencyOf[f.id] = f.currency
			if !f.inTotal || f.kind != "current" && f.kind != "card" && f.kind != "cash" {
				continue
			}
			balance, err := money.Parse(f.today.Text('f'), f.currency)
			if errors.Is(err, money.ErrAmount) {
				out.OutOfRange = append(out.OutOfRange, f.currency)
				continue
			}
			if err != nil {
				return err
			}
			accounts[f.currency] = append(accounts[f.currency], leewayAccount{f.id, f.name, balance, f.minimum})
		}
		entries, err := s.dueEntries(ctx, tx, currencyOf, today)
		if err != nil {
			return err
		}
		book, err := s.goals(ctx, tx)
		if err != nil {
			return err
		}
		var ids []uuid.UUID
		for _, list := range accounts {
			for _, a := range list {
				ids = append(ids, a.id)
			}
		}
		usual, err := s.usualIncomes(ctx, tx, ids, today)
		if err != nil {
			return err
		}
		arrived, err := s.arrived(ctx, tx, book.Goals, ids, today)
		if err != nil {
			return err
		}
		regular, err := s.regulars(ctx, tx, today)
		if err != nil {
			return err
		}
		for _, currency := range slices.Sorted(maps.Keys(accounts)) {
			// A balance left out would make the others say too much or too little.
			if slices.Contains(out.OutOfRange, currency) {
				continue
			}
			figure, err := leeway(currency, today, accounts[currency], entries[currency], book.Goals, usual[currency], arrived[currency])
			if errors.Is(err, money.ErrAmount) {
				out.OutOfRange = append(out.OutOfRange, currency)
				continue
			}
			if err != nil {
				return err
			}
			if figure.Unscheduled, err = figure.unscheduled(regular, accounts[currency]); err != nil {
				return err
			}
			out.Currencies = append(out.Currencies, figure)
		}
		return nil
	})
	return out, err
}

// dueEntries reads what is planned over the next two months on the open accounts the caller reads, per
// currency: the planned operations, late ones too, and the days that the series have still to write.
func (s *Service) dueEntries(ctx context.Context, tx pgx.Tx, currencyOf map[uuid.UUID]string, today time.Time) (map[string][]dueEntry, error) {
	day, until := day2date(today), day2date(addMonths(today, 2))
	out := map[string][]dueEntry{}
	rows, err := tx.Query(ctx, `SELECT o.id, o.account_id, o.op_date::text, o.amount::text,
		coalesce(p.name, o.note, ''), t.transfer_id, far.account_id, coalesce(far.state = 'posted', false)
		FROM operation o
		LEFT JOIN payee y ON y.space_id = o.space_id AND y.id = o.payee_id
		LEFT JOIN payee p ON p.space_id = y.space_id AND p.id = coalesce(y.merged_into, y.id)
		LEFT JOIN LATERAL (SELECT transfer_id FROM split WHERE space_id = o.space_id AND operation_id = o.id
		  AND kind = 'transfer' LIMIT 1) t ON true
		LEFT JOIN LATERAL (SELECT x.account_id, x.state FROM split l JOIN operation x ON x.space_id = l.space_id AND x.id = l.operation_id
		  WHERE l.space_id = o.space_id AND l.transfer_id = t.transfer_id AND l.operation_id <> o.id
		  AND x.state <> 'cancelled'`+s.readable("x")+` LIMIT 1) far ON true
		WHERE o.space_id = `+curSpace+s.readable("o")+` AND o.state = 'planned' AND o.op_date <= $1::text::date
		ORDER BY o.op_date, o.id`, string(until))
	if err != nil {
		return nil, err
	}
	var id, account uuid.UUID
	var far, pair *uuid.UUID
	var on Date
	var amount, name string
	var done bool
	if _, err := pgx.ForEachRow(rows, []any{&id, &account, &on, &amount, &name, &pair, &far, &done}, func() error {
		currency, open := currencyOf[account]
		if !open {
			return nil
		}
		m, err := money.Parse(amount, currency)
		if err != nil {
			return err
		}
		e := dueEntry{account: account, transfer: pair != nil, done: done, on: on, amount: m, name: name, operation: new(id)}
		if pair != nil {
			e.pair = *pair
		}
		if far != nil {
			e.other = *far
		}
		out[currency] = append(out[currency], e)
		return nil
	}); err != nil {
		return nil, err
	}

	if err := s.unwrittenEntries(ctx, tx, currencyOf, day, until, out); err != nil {
		return nil, err
	}
	return out, nil
}

// unwrittenEntries adds to out, per currency, the days that the series have still to write.
func (s *Service) unwrittenEntries(ctx context.Context, tx pgx.Tx, currencyOf map[uuid.UUID]string, day, until Date,
	out map[string][]dueEntry) error {
	list, err := s.loadSeries(ctx, tx, uuid.Nil())
	if err != nil {
		return err
	}
	var payees []uuid.UUID
	for _, se := range list {
		if se.Template.PayeeID != nil {
			payees = append(payees, *se.Template.PayeeID)
		}
	}
	names := map[uuid.UUID]string{}
	rows, err := tx.Query(ctx, `SELECT y.id, p.name FROM payee y JOIN payee p ON p.space_id = y.space_id
		AND p.id = coalesce(y.merged_into, y.id) WHERE y.space_id = `+curSpace+` AND y.id = ANY($1)`, payees)
	if err != nil {
		return err
	}
	var payee uuid.UUID
	var name string
	if _, err := pgx.ForEachRow(rows, []any{&payee, &name}, func() error {
		names[payee] = name
		return nil
	}); err != nil {
		return err
	}
	for i := range list {
		se := &list[i]
		marks, err := marksOf(ctx, tx, se.ID)
		if err != nil {
			return err
		}
		name := se.Template.Payee
		if se.Template.PayeeID != nil && names[*se.Template.PayeeID] != "" {
			name = names[*se.Template.PayeeID]
		}
		err = se.unwritten(marks, day, until, func(d Date, o *Operation) {
			currency := currencyOf[o.Account]
			if currency != o.Amount.Currency {
				return
			}
			e := dueEntry{account: o.Account, on: d, amount: o.Amount, name: cmp.Or(name, se.Template.Note)}
			if se.To != nil {
				e.transfer, e.other = true, *se.To
				if o.Account == *se.To {
					e.other = se.Account
				}
			}
			if se.Stopped != nil {
				e.stopped = se.ID
			}
			out[currency] = append(out[currency], e)
		})
		if err != nil {
			return err
		}
	}
	return nil
}
