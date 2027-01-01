package plan

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/cockroachdb/apd/v3"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
)

// What comes back, found in payments already read: nothing here reads the database or the clock.

// near reports that a is within 25 % of b.
func near(a, b money.Money) bool {
	var gap, margin apd.Decimal
	if _, err := base.Exact.Sub(&gap, &a.Amount, &b.Amount); err != nil {
		return false
	}
	if _, err := base.Exact.Mul(&margin, &b.Amount, apd.New(25, -2)); err != nil {
		return false
	}
	return gap.Abs(&gap).Cmp(&margin) <= 0
}

// byAmount tells apart the payments, oldest first: each joins the chain whose last amount is the closest.
func byAmount(list []paid) (chains [][]paid, err error) {
	for _, p := range list {
		best := -1
		var closest apd.Decimal
		for i, c := range chains {
			// Two payments of one day are two things: the premiums of two people at one insurer.
			last := c[len(c)-1].amount
			if c[len(c)-1].on == p.on || !near(p.amount, last) {
				continue
			}
			var gap apd.Decimal
			if _, err := base.Exact.Sub(&gap, &p.amount.Amount, &last.Amount); err != nil {
				return nil, err
			}
			if gap.Abs(&gap); best < 0 || gap.Cmp(&closest) < 0 {
				best, closest = i, gap
			}
		}
		if best < 0 {
			chains = append(chains, []paid{p})
		} else {
			chains[best] = append(chains[best], p)
		}
	}
	return chains, nil
}

// findRegular decides which of the payments to one payee from one account, oldest first, come back.
// They are told apart by their amounts first.
func findRegular(list []paid, today terms.Date) (out []Regular, err error) {
	chains, err := byAmount(list)
	if err != nil {
		return nil, err
	}
	for _, chain := range chains {
		for _, r := range rhythms {
			// The end of the chain that keeps this step: what came before a pause does not count.
			from := len(chain) - 1
			for from > 0 {
				if d := daysApart(chain[from-1].on, chain[from].on); d < r.from || d > r.to {
					break
				}
				from--
			}
			run := chain[from:]
			if len(run) < r.fewest || amongOthers(list, run) {
				continue
			}
			last := run[len(run)-1]
			on, err := time.Parse(time.DateOnly, string(last.on))
			if err != nil {
				return nil, err
			}
			after := func(steps int) terms.Date {
				return terms.Date(Rule{Every: r.months, Unit: "month"}.nth(on, steps).Format(time.DateOnly))
			}
			// Two steps without a payment: it has stopped.
			if today > after(2) {
				continue
			}
			x := Regular{Operation: last.id, Every: r.months, Last: last.amount, LastOn: last.on, Next: after(1)}
			x.Missing = today > base.AddDays(x.Next, missingAfter)
			if before := run[len(run)-2].amount; last.amount.Amount.Cmp(&before.Amount) > 0 {
				x.Before = &before
			}
			if x.Yearly, err = times(last.amount, int64(12/r.months), 1); err != nil {
				return nil, err
			}
			out = append(out, x)
		}
	}
	return out, nil
}

// amongOthers reports that, while run lasted, the payee was also paid about the same outside it: a
// shop visited often, where a few visits are a month apart by chance. What is paid on the same days as run
// goes along with it.
func amongOthers(list, run []paid) bool {
	in := map[uuid.UUID]bool{}
	for _, p := range run {
		in[p.id] = true
	}
	return slices.ContainsFunc(list, func(p paid) bool {
		return !in[p.id] && p.on >= run[0].on && p.on <= run[len(run)-1].on &&
			!slices.ContainsFunc(run, func(q paid) bool { return q.on == p.on }) &&
			slices.ContainsFunc(run, func(q paid) bool { return near(p.amount, q.amount) })
	})
}

// times is m multiplied by num/den, rounded to its currency.
func times(m money.Money, num, den int64) (money.Money, error) {
	var x apd.Decimal
	if _, err := base.Exact.Mul(&x, &m.Amount, apd.New(num, 0)); err != nil {
		return money.Money{}, err
	}
	if _, err := base.Exact.Quo(&x, &x, apd.New(den, 0)); err != nil {
		return money.Money{}, err
	}
	return money.Round(x, m.Currency)
}

// proposed are the payments that come back to propose, by name: of the history by account and payee, what
// the person did not set aside, is in no schedule and that no series running writes.
func proposed(payments map[[2]uuid.UUID][]paid, names map[uuid.UUID]string, scheduled map[uuid.UUID]bool,
	ignored map[[2]uuid.UUID]bool, running []payment, day terms.Date) ([]Regular, error) {
	out := []Regular{}
	for key, all := range payments {
		if ignored[key] {
			continue
		}
		found, err := findRegular(all, day)
		if err != nil {
			return nil, err
		}
		for _, r := range found {
			r.Account, r.Payee, r.Name = key[0], key[1], names[key[1]]
			signed := r.Last.Neg()
			last := past{account: r.Account, payee: &r.Payee, amount: signed.Amount}
			if scheduled[r.Operation] || slices.ContainsFunc(running, last.is) {
				continue
			}
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b Regular) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), a.Account.Compare(b.Account),
			a.Last.Amount.Cmp(&b.Last.Amount), a.Operation.Compare(b.Operation))
	})
	return out, nil
}

// yearly is what a year of the regulars and of the expense series still running on day costs, by currency.
func yearly(regulars []Regular, list []Series, day terms.Date) ([]money.Money, error) {
	totals := map[string]money.Money{}
	for _, r := range regulars {
		if err := addMoney(totals, r.Yearly.Currency, r.Yearly); err != nil {
			return nil, err
		}
	}
	for _, se := range list {
		if se.To != nil || se.Stopped != nil || se.Template.Amount.Amount.Sign() >= 0 || se.Rule.ended(day) {
			continue
		}
		year, err := times(se.Template.Amount.Neg(), perYear[se.Rule.Unit], int64(se.Rule.Every))
		if err != nil {
			return nil, err
		}
		if err := addMoney(totals, year.Currency, year); err != nil {
			return nil, err
		}
	}
	out := []money.Money{}
	for _, currency := range slices.Sorted(maps.Keys(totals)) {
		out = append(out, totals[currency])
	}
	return out, nil
}
