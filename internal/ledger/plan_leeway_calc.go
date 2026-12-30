package ledger

import (
	"cmp"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/cockroachdb/apd/v3"
	"github.com/fjacquet/talent/internal/ledger/budgets"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
)

// The figure of what is left to spend, from what was read: nothing here reads the database or the clock.

// leewayAccounts gives, of the accounts read, those the figure counts, by currency, and the currency of
// each account read. A currency with a balance that no amount can hold is named.
func leewayAccounts(flows []*flow) (accounts map[string][]leewayAccount, currencyOf map[uuid.UUID]string, outOfRange []string, err error) {
	accounts = map[string][]leewayAccount{}
	currencyOf = map[uuid.UUID]string{}
	for _, f := range flows {
		currencyOf[f.id] = f.currency
		if !f.inTotal || f.kind != "current" && f.kind != "card" && f.kind != "cash" {
			continue
		}
		balance, err := money.Parse(f.today.Text('f'), f.currency)
		if errors.Is(err, money.ErrAmount) {
			outOfRange = append(outOfRange, f.currency)
			continue
		}
		if err != nil {
			return nil, nil, nil, err
		}
		accounts[f.currency] = append(accounts[f.currency], leewayAccount{f.id, f.name, balance, f.minimum})
	}
	return accounts, currencyOf, outOfRange, nil
}

// leewayReport gives the figure of each currency of the accounts, save those in outOfRange.
func leewayReport(today time.Time, accounts map[string][]leewayAccount, entries map[string][]dueEntry, goals []budgets.Goal,
	usual map[string]money.Money, arrived map[string]map[uuid.UUID]money.Money, regular []Regular,
	outOfRange []string) (out LeewayReport, err error) {
	out = LeewayReport{Currencies: []Leeway{}, OutOfRange: slices.Clone(outOfRange)}
	for _, currency := range slices.Sorted(maps.Keys(accounts)) {
		// A balance left out would make the others say too much or too little.
		if slices.Contains(out.OutOfRange, currency) {
			continue
		}
		figure, err := leeway(currency, today, accounts[currency], entries[currency], goals, usual[currency], arrived[currency])
		if errors.Is(err, money.ErrAmount) {
			out.OutOfRange = append(out.OutOfRange, currency)
			continue
		}
		if err != nil {
			return out, err
		}
		if figure.Unscheduled, err = figure.unscheduled(regular, accounts[currency]); err != nil {
			return out, err
		}
		out.Currencies = append(out.Currencies, figure)
	}
	return out, nil
}

// due are the entries of the days that se has still to write, those of an account in its currency. names are
// the payees as the books name them now.
func (se *Series) due(marks []Mark, names map[uuid.UUID]string, currencyOf map[uuid.UUID]string, day, until terms.Date) (out []dueEntry, err error) {
	name := se.Template.Payee
	if se.Template.PayeeID != nil && names[*se.Template.PayeeID] != "" {
		name = names[*se.Template.PayeeID]
	}
	coming, err := se.unwritten(marks, day, until)
	if err != nil {
		return nil, err
	}
	for _, w := range coming {
		if currencyOf[w.account] != w.amount.Currency {
			continue
		}
		e := dueEntry{account: w.account, on: w.on, amount: w.amount, name: cmp.Or(name, se.Template.Note)}
		if se.To != nil {
			e.transfer, e.other = true, *se.To
			if w.account == *se.To {
				e.other = se.Account
			}
		}
		if se.Stopped != nil {
			e.stopped = se.ID
		}
		out = append(out, e)
	}
	return out, nil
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
		for k, on := 0, r.Next; l.before(on); on = budgets.DateOf(Rule{Every: r.Every, Unit: "month"}.nth(next, k)) {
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
func (l Leeway) before(d terms.Date) bool { return d < l.Until || l.Income == nil && d == l.Until }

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
	day := budgets.DateOf(today)
	var incomes []dueEntry
	largest := *new(apd.Decimal).Set(&usual.Amount)
	for _, e := range entries {
		if counted[e.account] && e.stopped == uuid.Nil() && !e.transfer && e.amount.Amount.Sign() > 0 &&
			e.on > day && e.on <= budgets.DateOf(base.AddMonths(today, 2)) {
			incomes = append(incomes, e)
			if usual.IsZero() && e.amount.Amount.Cmp(&largest) > 0 {
				largest.Set(&e.amount.Amount)
			}
		}
	}
	for _, e := range incomes {
		var twice apd.Decimal
		if _, err := base.Exact.Add(&twice, &e.amount.Amount, &e.amount.Amount); err != nil {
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
	day := budgets.DateOf(today)
	monthEnd := budgets.DateOf(time.Date(today.Year(), today.Month()+1, 0, 0, 0, 0, 0, time.UTC))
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
func goalItems(currency string, goals []budgets.Goal, counted map[uuid.UUID]bool, covering map[uuid.UUID]money.Money,
	bills map[string]money.Money, arrived map[uuid.UUID]money.Money, zero money.Money) (_ []LeewayItem, err error) {
	covering, bills, arrived = maps.Clone(covering), maps.Clone(bills), maps.Clone(arrived)
	// A transfer that has arrived covers the effort of the goals with an amount of their own, until the
	// person raises it. What was raised this month took its share of it.
	for _, g := range goals {
		if had, ok := arrived[g.Account]; ok && g.Raised != nil && g.Target.Currency == currency {
			if arrived[g.Account], err = had.Add(least(had, *g.Raised).Neg()); err != nil {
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
func perDay(today time.Time, until terms.Date, income bool, left, zero money.Money) (days int, each *money.Money, err error) {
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
		each = budgets.AsMoney(&quo, left.Currency)
	}
	return days, each, nil
}

// leeway computes the figure of one currency. accounts are those counted, entries what is planned in
// that currency on any account, goals those of the caller, usual the income they are used to, if known,
// and arrived what transfers brought this month to the accounts of goals that are not counted.
func leeway(currency string, today time.Time, accounts []leewayAccount, entries []dueEntry, goals []budgets.Goal, usual money.Money,
	arrived map[uuid.UUID]money.Money) (out Leeway, err error) {
	monthEnd := budgets.DateOf(time.Date(today.Year(), today.Month()+1, 0, 0, 0, 0, 0, time.UTC))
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
