package tax

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/claims"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/reconcile"
	"github.com/fjacquet/talent/internal/ledger/securities"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
)

// What the tax file computes from what was read: nothing here asks the database or the clock.

// read reports that the caller reads the account; skip is the setting SkipAccessChecks.
func (a taxAccountRow) read(skip bool) bool { return a.Private && (skip || a.Level >= terms.LevelRead) }

// taxYears are the years from that of the first account read to today, and the one asked for: 0 is the
// current year, and in January and February the one before. A year outside them is refused.
func taxYears(accounts []taxAccountRow, skip bool, today time.Time, year int) ([]int, int, error) {
	first := today.Year()
	for _, a := range accounts {
		if a.read(skip) {
			opened, err := time.Parse(time.DateOnly, a.Opened)
			if err != nil {
				return nil, 0, err
			}
			first = min(first, opened.Year())
		}
	}
	var years []int
	for y := first; y <= today.Year(); y++ {
		years = append(years, y)
	}
	if year == 0 {
		year = today.Year()
		if today.Month() <= time.February && year > first {
			year--
		}
	}
	if year < first || year > today.Year() {
		return years, 0, base.Invalid("year")
	}
	return years, year, nil
}

// plus is what both lack.
func (m TaxMissing) plus(more TaxMissing) TaxMissing {
	m.Late = append(slices.Clip(m.Late), more.Late...)
	m.Uncategorized += more.Uncategorized
	m.Untied += more.Untied
	m.Unpriced = append(slices.Clip(m.Unpriced), more.Unpriced...)
	m.OldPrices = append(slices.Clip(m.OldPrices), more.OldPrices...)
	m.Splits = append(slices.Clip(m.Splits), more.Splits...)
	m.BalanceOnly = append(slices.Clip(m.BalanceOnly), more.BalanceOnly...)
	m.InterestUnknown = append(slices.Clip(m.InterestUnknown), more.InterestUnknown...)
	m.OutOfRange = append(slices.Clip(m.OutOfRange), more.OutOfRange...)
	return m
}

// untied counts the transfers to tie that touch the year from start to upTo: those with a side in it, and the
// trades up to its end, whose money left twice and is still missing from the balance.
func untied(list []reconcile.Proposal, start, upTo terms.Date) (n int) {
	during := func(x reconcile.Shown) bool { return x.Date >= start && x.Date <= upTo }
	for _, p := range list {
		if p.Kind == "trade" && p.Left.Date <= upTo || during(p.Left) || slices.ContainsFunc(p.Right, during) {
			n++
		}
	}
	return n
}

// taxScope sorts the accounts for the year from start: ids are all that the caller reads, open those
// that were there during it, up to upTo. It says what they lack.
func taxScope(accounts []taxAccountRow, skip bool, start, upTo terms.Date) (ids []uuid.UUID, open []taxAccountRow, lacks TaxMissing) {
	ids, open = []uuid.UUID{}, []taxAccountRow{}
	for _, a := range accounts {
		there := a.Closed == "" || a.Closed >= string(start)
		switch {
		case a.Level == terms.LevelBalance && there:
			lacks.BalanceOnly = append(lacks.BalanceOnly, TaxNamed{ID: a.ID, Name: a.Name})
		case !a.read(skip):
		default:
			ids = append(ids, a.ID)
			if !there {
				continue
			}
			if a.Opened > string(start) {
				lacks.Late = append(lacks.Late, TaxNamed{ID: a.ID, Name: a.Name, Day: terms.Date(a.Opened)})
			}
			if a.Opened <= string(upTo) {
				open = append(open, a)
			}
		}
	}
	return ids, open, lacks
}

// closed reports that the account was closed by upTo.
func (a taxAccountRow) closed(upTo terms.Date) bool {
	return a.Closed != "" && a.Closed <= string(upTo)
}

// closedAtZero is balances, with what the closed accounts have left, which have none read.
func closedAtZero(open []taxAccountRow, balances map[uuid.UUID]money.Money, upTo terms.Date) (map[uuid.UUID]money.Money, error) {
	out := maps.Clone(balances)
	for _, a := range open {
		if _, known := out[a.ID]; known || !a.closed(upTo) {
			continue
		}
		zero, err := money.Parse("0", a.Currency)
		if err != nil {
			return nil, err
		}
		out[a.ID] = zero
	}
	return out, nil
}

// taxLoan is what was read of a loan.
type taxLoan struct {
	due money.Money
	// interest paid during the year, nil when the books do not say it.
	interest *money.Money
	// moved, asked only of a loan with nothing due nor interest: it had an operation during the year.
	moved bool
}

// taxWealth is what the accounts and the holdings are worth at the end of the year.
type taxWealth struct {
	accounts, pension []TaxAccount
	debts             []TaxDebt
	totals            []TaxTotal
	lacks             TaxMissing
}

// wealthOf files each account among the accounts, the debts or the pension, and adds up each code,
// with the holdings. It comes last: what it cannot add up is named with the rest.
func wealthOf(open []taxAccountRow, marked map[uuid.UUID]bool, interest map[uuid.UUID]*money.Money,
	balances map[uuid.UUID]money.Money, values map[uuid.UUID][]money.Money, loans map[uuid.UUID]taxLoan,
	holdings []TaxHolding, upTo terms.Date) taxWealth {
	out := taxWealth{accounts: []TaxAccount{}, pension: []TaxAccount{}, debts: []TaxDebt{}, totals: []TaxTotal{}}
	sums := map[string]*taxSums{}
	for _, key := range []string{"securities", "cash", "other", "debts"} {
		sums[taxCode(key)] = &taxSums{}
	}
	debts := sums[taxCode("debts")]
	for _, a := range open {
		number := strings.ReplaceAll(a.IBAN, " ", "")
		line := TaxAccount{Code: taxCode("securities"), ID: a.ID, Name: a.Name, Number: number[max(0, len(number)-8):],
			Interest: interest[a.ID], Closed: a.closed(upTo)}
		switch a.Type {
		case "cash":
			line.Code = taxCode("cash")
		case "asset":
			line.Code = taxCode("other")
		}
		balance, known := balances[a.ID]
		switch {
		case marked[a.ID]:
			line.Code, line.Interest, line.Values = "", nil, values[a.ID]
			if known {
				line.Balance = &balance
			}
			out.pension = append(out.pension, line)
		case !known: // no amount holds it: said in OutOfRange
			sums[line.Code].spoil(a.Currency)
			debts.spoil(a.Currency)
		case a.Type == "loan":
			debt, listed, unknown := loanDebt(a, loans[a.ID])
			if unknown {
				out.lacks.InterestUnknown = append(out.lacks.InterestUnknown, TaxNamed{ID: a.ID, Name: a.Name})
			}
			if listed {
				out.debts = append(out.debts, debt)
				debts.add(debt.Due)
			}
		case balance.Amount.Sign() < 0:
			out.debts = append(out.debts, TaxDebt{ID: a.ID, Name: a.Name, Due: balance.Neg()})
			debts.add(balance.Neg())
			if line.Interest != nil {
				out.accounts = append(out.accounts, line)
			}
		default:
			line.Balance = &balance
			sums[line.Code].add(balance)
			out.accounts = append(out.accounts, line)
		}
	}
	for _, h := range holdings {
		if h.Value != nil {
			sums[h.Code].add(*h.Value)
		} else {
			// A total without one of its holdings would look complete.
			sums[h.Code].spoil(h.Dividends.Currency)
		}
	}
	for _, code := range securities.SortedKeys(sums) {
		list, over := sums[code].totals()
		out.lacks.OutOfRange = append(out.lacks.OutOfRange, over...)
		for _, m := range list {
			out.totals = append(out.totals, TaxTotal{code, m})
		}
	}
	return out
}

// loanDebt is what a loan adds to the debts. Repaid before the year, it has nothing to say and is not
// listed; repaid during it, its interest is unknown.
func loanDebt(a taxAccountRow, l taxLoan) (debt TaxDebt, listed, unknown bool) {
	if l.interest == nil && l.due.IsZero() && !l.moved {
		return TaxDebt{}, false, false
	}
	return TaxDebt{ID: a.ID, Name: a.Name, Loan: true, Due: l.due, Interest: l.interest}, true, l.interest == nil
}

// taxSecurities are the holdings of the file, and the values of those of the pension accounts, which
// are not among them. names are those of the accounts.
func taxSecurities(list []securities.Holding, trades []securities.Trade, prices map[uuid.UUID][]securities.Priced, splits map[uuid.UUID][]securities.SplitFact,
	names map[uuid.UUID]string, marked map[uuid.UUID]bool, start, day, upTo terms.Date) (
	holdings []TaxHolding, pension map[uuid.UUID][]money.Money, lacks TaxMissing, err error) {
	of := map[uuid.UUID][]securities.Trade{}
	for _, t := range trades {
		of[t.Holding] = append(of[t.Holding], t)
	}
	holdings = []TaxHolding{}
	values := map[uuid.UUID]*taxSums{}
	for _, h := range list {
		line, now, listed, missing, err := taxSecurity(h, of[h.ID], prices[h.ID], splits[h.ID], marked[h.Account], start, day, upTo)
		if err != nil {
			return nil, nil, TaxMissing{}, err
		}
		lacks = lacks.plus(missing)
		if !listed {
			continue
		}
		if marked[h.Account] {
			if now.Value != nil {
				if values[h.Account] == nil {
					values[h.Account] = &taxSums{}
				}
				values[h.Account].add(*now.Value)
			}
			continue
		}
		line.AccountName = names[h.Account]
		holdings = append(holdings, line)
	}
	pension = map[uuid.UUID][]money.Money{}
	for _, id := range slices.SortedFunc(maps.Keys(values), func(a, b uuid.UUID) int { return a.Compare(b) }) {
		total, over := values[id].totals()
		pension[id], lacks.OutOfRange = total, append(lacks.OutOfRange, over...)
	}
	return holdings, pension, lacks, nil
}

// taxSecurity is one holding over the year from start: its line, and its position at day. It is listed
// if it is held then, was moved or brought something in; what its price lacks is then said. Of one of
// the pension only the value is used: its rewards are not asked.
func taxSecurity(h securities.Holding, trades []securities.Trade, prices []securities.Priced, splits []securities.SplitFact, pension bool,
	start, day, upTo terms.Date) (line TaxHolding, now securities.HoldingDetail, listed bool, lacks TaxMissing, err error) {
	// A split entered on the other side of the end of a year belongs to that of its prices.
	trades = securities.AsSource(trades, splits)
	// position computes from every movement given to it: those after the day are kept from it.
	var during, before []securities.Trade
	for _, t := range trades {
		if t.Day <= upTo {
			during = append(during, t)
		}
		if t.Day < start {
			before = append(before, t)
		}
	}
	if now, err = securities.DetailOf(h, during, prices, splits, upTo, day); err != nil {
		return line, now, false, lacks, err
	}
	// Dividends add up from the first movement: those of the year are what they grew by.
	past, err := securities.DetailOf(h, before, prices, nil, start, start)
	if err != nil {
		return line, now, false, lacks, err
	}
	dividends, over1, ok1 := grown(h.Currency, now.Dividends, past.Dividends)
	withheld, over2, ok2 := grown(h.Currency, now.Withheld, past.Withheld)
	lacks.OutOfRange = append(over1, over2...)
	if !ok1 || !ok2 {
		return line, now, false, lacks, nil
	}
	held := now.Quantity != "0"
	// The form asks for what was sold during the year too, whether it brought anything or not.
	moved := slices.ContainsFunc(during, func(t securities.Trade) bool { return t.Day >= start && !t.Cancelled })
	if !held && !moved && dividends.IsZero() && withheld.IsZero() {
		return line, now, false, lacks, nil
	}
	if held {
		lacks = lacks.plus(priceLacks(h, now))
	}
	line = TaxHolding{Code: taxCode("securities"), ID: h.ID, Account: h.Account, Name: h.Name, ISIN: h.ISIN,
		Quantity: now.Quantity, Price: now.Price, PriceDay: now.PriceDay, Value: now.Value,
		Dividends: dividends, Withheld: withheld, Moves: taxMoves(during, start)}
	if h.Nature == "crypto" {
		line.Code = taxCode("cash")
	}
	if !pension {
		rewards, over, ok := grown(h.Currency, now.Rewards, past.Rewards)
		lacks.OutOfRange = append(lacks.OutOfRange, over...)
		if ok && !rewards.IsZero() {
			line.Rewards = &rewards
		}
	}
	return line, now, true, lacks, nil
}

// grown is what a running total of a holding went from then to at; the currency of one that no amount
// holds is given.
func grown(currency string, at, then *money.Money) (m money.Money, outOfRange []string, ok bool) {
	if at == nil || then == nil {
		return money.Money{}, []string{currency}, false
	}
	m, err := at.Add(then.Neg())
	return m, nil, err == nil
}

// priceLacks says what the price of a holding that is held lacks.
func priceLacks(h securities.Holding, now securities.HoldingDetail) (lacks TaxMissing) {
	named := TaxNamed{ID: h.ID, Name: h.Name, Account: &h.Account, Day: now.PriceDay}
	if now.Value == nil {
		lacks.Unpriced = []TaxNamed{named}
	}
	if now.Old {
		lacks.OldPrices = []TaxNamed{named}
	}
	if now.Announced != nil {
		lacks.Splits = []TaxNamed{named}
	}
	return lacks
}

// taxMoves are what came in or went out since start.
func taxMoves(trades []securities.Trade, start terms.Date) []TaxMove {
	out := []TaxMove{}
	for _, t := range trades {
		if t.Day >= start && !t.Cancelled && slices.Contains([]string{"buy", "sell", "in", "out"}, t.Kind) {
			out = append(out, TaxMove{t.Day, t.Kind, t.Quantity})
		}
	}
	return out
}

// expectedBack is what the open claims still expect of the expenses in spent, one amount per currency.
// Of an expense split over several categories, no more than their part counts.
func expectedBack(list []claims.Claim, spent map[uuid.UUID]money.Money) (expected []money.Money, outOfRange []string) {
	var sums taxSums
	for _, c := range list {
		if part, ok := spent[c.Operation]; ok && c.Open() && part.Amount.Sign() > 0 {
			sums.add(claims.Smaller(c.Left, part))
		}
	}
	return sums.totals()
}

// withExpected is the deductions, with what is still to be paid back beside that of health of its
// currency, in the order of the codes.
func withExpected(deductions []TaxDeduction, expected []money.Money) ([]TaxDeduction, error) {
	out := slices.Clone(deductions)
	for _, m := range expected {
		i := slices.IndexFunc(out, func(d TaxDeduction) bool { return d.Heading == "health" && d.Total.Currency == m.Currency })
		if i < 0 {
			zero, err := money.Parse("0", m.Currency)
			if err != nil {
				return nil, err
			}
			i = len(out)
			out = append(out, TaxDeduction{Code: taxCode("health"), Heading: "health", Total: zero})
		}
		out[i].Expected = &m
	}
	// The codes are numbers of three digits: their text sorts like them.
	slices.SortStableFunc(out, func(a, b TaxDeduction) int { return cmp.Compare(a.Code, b.Code) })
	return out, nil
}
