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

// LeewayItem is one line of the calculation, with its sign: Kind is balance, planned, minimum, set_aside
// or to_set_aside.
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
	on       Date
	amount   money.Money
	name     string
	// operation is nil for a day not written.
	operation *uuid.UUID
	// stopped names the stopped series of the entry, which counts for nothing.
	stopped uuid.UUID
}

// regularDue is a regular payment that no series holds, expected on a day.
type regularDue struct {
	account uuid.UUID
	amount  money.Money
	on      Date
}

// unscheduled are the regular payments expected from today to until that are not in the series.
// shortcut: none until the regular payments of this version are merged in.
func (s *Service) unscheduled(ctx context.Context, tx pgx.Tx, today time.Time, until Date) ([]regularDue, error) {
	return nil, nil
}

// sameName is how a bill and a provision are recognised, as the proposals of provisions do.
func sameName(name string) string { return strings.ToLower(strings.TrimSpace(name)) }

// least is the smaller of two amounts of one currency.
func least(a, b money.Money) money.Money {
	if a.Amount.Cmp(&b.Amount) < 0 {
		return a
	}
	return b
}

// leeway computes the figure of one currency. accounts are those counted, entries what is planned in
// that currency on any account, goals those of the caller.
func leeway(currency string, today time.Time, accounts []leewayAccount, entries []dueEntry, goals []Goal) (out Leeway, err error) {
	day := day2date(today)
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
	add := func(i LeewayItem) error {
		if i.Amount.IsZero() && i.Kind != "balance" {
			return nil
		}
		out.Items = append(out.Items, i)
		out.Left, err = out.Left.Add(i.Amount)
		return err
	}
	slices.SortStableFunc(entries, func(a, b dueEntry) int { return cmp.Compare(a.on, b.on) })

	// The income run to: the first of the next two months worth at least half the largest.
	var incomes []dueEntry
	var largest apd.Decimal
	for _, e := range entries {
		if counted[e.account] && e.stopped == uuid.Nil() && !e.transfer && e.amount.Amount.Sign() > 0 &&
			e.on > day && e.on <= day2date(addMonths(today, 2)) {
			incomes = append(incomes, e)
			if e.amount.Amount.Cmp(&largest) > 0 {
				largest.Set(&e.amount.Amount)
			}
		}
	}
	for _, e := range incomes {
		var twice apd.Decimal
		if _, err := exact.Add(&twice, &e.amount.Amount, &e.amount.Amount); err != nil {
			return out, err
		}
		if twice.Cmp(&largest) >= 0 {
			out.Income, out.Until = &LeewayIncome{e.amount, e.name, e.on, e.operation}, e.on
			break
		}
	}
	before := func(d Date) bool { return d < out.Until || out.Income == nil && d == out.Until }

	for _, a := range accounts {
		if err := add(LeewayItem{Kind: "balance", Amount: a.balance, Name: a.name, Account: &a.id}); err != nil {
			return out, err
		}
	}
	// What is planned to reach an account of a goal this month counts towards its effort, unless it only // moves between two accounts counted: that money stays here and is still to be put aside.
	covering := map[uuid.UUID]money.Money{}
	bills := map[string]money.Money{}
	stopped := map[uuid.UUID]bool{}
	for _, e := range entries {
		if e.stopped != uuid.Nil() {
			if counted[e.account] && before(e.on) {
				stopped[e.stopped] = true
			}
			continue
		}
		in := e.amount.Amount.Sign() > 0
		if e.transfer && in && !(counted[e.account] && counted[e.other]) && e.on <= monthEnd {
			if had, ok := covering[e.account]; ok {
				if covering[e.account], err = had.Add(e.amount); err != nil {
					return out, err
				}
			} else {
				covering[e.account] = e.amount
			}
		}
		switch {
		case !counted[e.account] || e.transfer && counted[e.other]:
		case in && e.transfer:
		case in && e.on <= day:
			out.LateIncome = append(out.LateIncome, LeewayIncome{e.amount, e.name, e.on, e.operation})
		case before(e.on):
			if err := add(LeewayItem{Kind: "planned", Amount: e.amount, Name: e.name, Date: e.on, Account: &e.account,
				Operation: e.operation}); err != nil {
				return out, err
			}
			if key := sameName(e.name); !in && !e.transfer && key != "" {
				had, ok := bills[key]
				if !ok {
					had = zero
				}
				if bills[key], err = had.Add(e.amount.Neg()); err != nil {
					return out, err
				}
			}
		}
	}
	out.Stopped = len(stopped)
	for _, a := range accounts {
		// A minimum below zero allows an overdraft: it adds nothing to spend.
		if a.minimum != nil && a.minimum.Amount.Sign() > 0 {
			if err := add(LeewayItem{Kind: "minimum", Amount: a.minimum.Neg(), Name: a.name, Account: &a.id}); err != nil {
				return out, err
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
			if had, ok := covering[g.Account]; ok {
				used := least(had, asked)
				if asked, err = asked.Add(used.Neg()); err != nil {
					return out, err
				}
				if covering[g.Account], err = had.Add(used.Neg()); err != nil {
					return out, err
				}
			}
		}
		// A planned bill of the name of a provision: the larger of the two is taken off, not both.
		if bill, ok := bills[sameName(g.Name)]; ok && g.Every > 0 {
			for _, part := range []*money.Money{&asked, &set} {
				used := least(bill, *part)
				if *part, err = part.Add(used.Neg()); err != nil {
					return out, err
				}
				if bill, err = bill.Add(used.Neg()); err != nil {
					return out, err
				}
			}
			bills[sameName(g.Name)] = bill
		}
		aside = append(aside, LeewayItem{Kind: "set_aside", Amount: set.Neg(), Name: g.Name, Account: &g.Account, Goal: &g.ID})
		ask = append(ask, LeewayItem{Kind: "to_set_aside", Amount: asked.Neg(), Name: g.Name, Account: &g.Account, Goal: &g.ID})
	}
	for _, i := range append(aside, ask...) {
		if err := add(i); err != nil {
			return out, err
		}
	}

	last, err := time.Parse(time.DateOnly, string(out.Until))
	if err != nil {
		return out, err
	}
	out.Days = int(last.Sub(today) / (24 * time.Hour))
	if out.Income == nil {
		out.Days++
	}
	if out.Left.Amount.Sign() >= 0 {
		down := apd.BaseContext.WithPrecision(38)
		down.Rounding = apd.RoundDown
		var each apd.Decimal
		if _, err := down.Quo(&each, &out.Left.Amount, apd.New(int64(out.Days), 0)); err != nil {
			return out, err
		}
		if _, err := down.Quantize(&each, &each, zero.Amount.Exponent); err != nil {
			return out, err
		}
		out.PerDay = asMoney(&each, currency)
	}
	return out, nil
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
		for _, currency := range slices.Sorted(maps.Keys(accounts)) {
			// A balance left out would make the others say too much or too little.
			if slices.Contains(out.OutOfRange, currency) {
				continue
			}
			figure, err := leeway(currency, today, accounts[currency], entries[currency], book.Goals)
			if errors.Is(err, money.ErrAmount) {
				out.OutOfRange = append(out.OutOfRange, currency)
				continue
			}
			if err != nil {
				return err
			}
			missing, err := s.unscheduled(ctx, tx, today, figure.Until)
			if err != nil {
				return err
			}
			for _, m := range missing {
				if m.amount.Currency != currency || !slices.ContainsFunc(accounts[currency], func(a leewayAccount) bool { return a.id == m.account }) {
					continue
				}
				if figure.Unscheduled == nil {
					figure.Unscheduled = &Unscheduled{About: money.Money{Currency: currency}}
				}
				figure.Unscheduled.Count++
				if figure.Unscheduled.About, err = figure.Unscheduled.About.Add(m.amount); err != nil {
					return err
				}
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
		coalesce(p.name, o.note, ''), t.transfer_id IS NOT NULL, far.account_id
		FROM operation o
		LEFT JOIN payee y ON y.space_id = o.space_id AND y.id = o.payee_id
		LEFT JOIN payee p ON p.space_id = y.space_id AND p.id = coalesce(y.merged_into, y.id)
		LEFT JOIN LATERAL (SELECT transfer_id FROM split WHERE space_id = o.space_id AND operation_id = o.id
		  AND kind = 'transfer' LIMIT 1) t ON true
		LEFT JOIN LATERAL (SELECT x.account_id FROM split l JOIN operation x ON x.space_id = l.space_id AND x.id = l.operation_id
		  WHERE l.space_id = o.space_id AND l.transfer_id = t.transfer_id AND l.operation_id <> o.id
		  AND x.state <> 'cancelled'`+s.readable("x")+` LIMIT 1) far ON true
		WHERE o.space_id = `+curSpace+s.readable("o")+` AND o.state = 'planned' AND o.op_date <= $1::text::date
		ORDER BY o.op_date, o.id`, string(until))
	if err != nil {
		return nil, err
	}
	var id, account uuid.UUID
	var far *uuid.UUID
	var on Date
	var amount, name string
	var transfer bool
	if _, err := pgx.ForEachRow(rows, []any{&id, &account, &on, &amount, &name, &transfer, &far}, func() error {
		currency, open := currencyOf[account]
		if !open {
			return nil
		}
		m, err := money.Parse(amount, currency)
		if err != nil {
			return err
		}
		e := dueEntry{account: account, transfer: transfer, on: on, amount: m, name: name, operation: new(id)}
		if far != nil {
			e.other = *far
		}
		out[currency] = append(out[currency], e)
		return nil
	}); err != nil {
		return nil, err
	}

	list, err := s.loadSeries(ctx, tx, uuid.Nil())
	if err != nil {
		return nil, err
	}
	var payees []uuid.UUID
	for _, se := range list {
		if se.Template.PayeeID != nil {
			payees = append(payees, *se.Template.PayeeID)
		}
	}
	names := map[uuid.UUID]string{}
	rows, err = tx.Query(ctx, `SELECT y.id, p.name FROM payee y JOIN payee p ON p.space_id = y.space_id
		AND p.id = coalesce(y.merged_into, y.id) WHERE y.space_id = `+curSpace+` AND y.id = ANY($1)`, payees)
	if err != nil {
		return nil, err
	}
	var payee uuid.UUID
	if _, err := pgx.ForEachRow(rows, []any{&payee, &name}, func() error {
		names[payee] = name
		return nil
	}); err != nil {
		return nil, err
	}
	for i := range list {
		se := &list[i]
		marks, err := marksOf(ctx, tx, se.ID)
		if err != nil {
			return nil, err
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
			return nil, err
		}
	}
	return out, nil
}
