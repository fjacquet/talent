package ledger

import (
	"cmp"
	"maps"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/money"
)

// What the tax file computes from what was read: nothing here asks the database or the clock.

// read reports that the caller reads the account; skip is Service.SkipAccessChecks.
func (a taxAccountRow) read(skip bool) bool { return a.Private && (skip || a.Level >= LevelRead) }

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
		return years, 0, invalid("year")
	}
	return years, year, nil
}

// accounts sorts them for the year from start: ids are all that the caller reads, open those that were
// there during it, up to upTo. It says what they lack.
func (m *TaxMissing) accounts(accounts []taxAccountRow, skip bool, start, upTo Date) (ids []uuid.UUID, open []taxAccountRow) {
	ids, open = []uuid.UUID{}, []taxAccountRow{}
	for _, a := range accounts {
		there := a.Closed == "" || a.Closed >= string(start)
		switch {
		case a.Level == LevelBalance && there:
			m.BalanceOnly = append(m.BalanceOnly, TaxNamed{ID: a.ID, Name: a.Name})
		case !a.read(skip):
		default:
			ids = append(ids, a.ID)
			if !there {
				continue
			}
			if a.Opened > string(start) {
				m.Late = append(m.Late, TaxNamed{ID: a.ID, Name: a.Name, Day: Date(a.Opened)})
			}
			if a.Opened <= string(upTo) {
				open = append(open, a)
			}
		}
	}
	return ids, open
}

// closed reports that the account was closed by upTo.
func (a taxAccountRow) closed(upTo Date) bool { return a.Closed != "" && a.Closed <= string(upTo) }

// closedAtZero gives the balance they have left to the closed accounts, which have none read.
func closedAtZero(open []taxAccountRow, balances map[uuid.UUID]money.Money, upTo Date) error {
	for _, a := range open {
		if _, known := balances[a.ID]; known || !a.closed(upTo) {
			continue
		}
		zero, err := money.Parse("0", a.Currency)
		if err != nil {
			return err
		}
		balances[a.ID] = zero
	}
	return nil
}

// taxLoan is what was read of a loan.
type taxLoan struct {
	due money.Money
	// interest paid during the year, nil when the books do not say it.
	interest *money.Money
	// moved, asked only of a loan with nothing due nor interest: it had an operation during the year.
	moved bool
}

// addWealth files each account among the accounts, the debts or the pension, and adds up each code,
// with the holdings already there. It comes last: what it cannot add up is named with the rest.
func (out *TaxReport) addWealth(open []taxAccountRow, marked map[uuid.UUID]bool, interest map[uuid.UUID]*money.Money,
	balances map[uuid.UUID]money.Money, values map[uuid.UUID][]money.Money, loans map[uuid.UUID]taxLoan, upTo Date) {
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
			out.Pension = append(out.Pension, line)
		case !known: // no amount holds it: said in OutOfRange
			sums[line.Code].spoil(a.Currency)
			debts.spoil(a.Currency)
		case a.Type == "loan":
			out.addLoan(a, loans[a.ID], debts)
		case balance.Amount.Sign() < 0:
			out.Debts = append(out.Debts, TaxDebt{ID: a.ID, Name: a.Name, Due: balance.Neg()})
			debts.add(balance.Neg())
			if line.Interest != nil {
				out.Accounts = append(out.Accounts, line)
			}
		default:
			line.Balance = &balance
			sums[line.Code].add(balance)
			out.Accounts = append(out.Accounts, line)
		}
	}
	for _, h := range out.Holdings {
		if h.Value != nil {
			sums[h.Code].add(*h.Value)
		} else {
			// A total without one of its holdings would look complete.
			sums[h.Code].spoil(h.Dividends.Currency)
		}
	}
	for _, code := range sortedKeys(sums) {
		for _, m := range sums[code].totals(&out.Missing.OutOfRange) {
			out.Totals = append(out.Totals, TaxTotal{code, m})
		}
	}
	slices.Sort(out.Missing.OutOfRange)
	out.Missing.OutOfRange = slices.Compact(out.Missing.OutOfRange)
}

// addLoan adds a loan to the debts. Repaid before the year, it has nothing to say; repaid during it,
// its interest is missing.
func (out *TaxReport) addLoan(a taxAccountRow, l taxLoan, sums *taxSums) {
	if l.interest == nil {
		if l.due.IsZero() && !l.moved {
			return
		}
		out.Missing.InterestUnknown = append(out.Missing.InterestUnknown, TaxNamed{ID: a.ID, Name: a.Name})
	}
	out.Debts = append(out.Debts, TaxDebt{ID: a.ID, Name: a.Name, Loan: true, Due: l.due, Interest: l.interest})
	sums.add(l.due)
}

// addSecurities adds the holdings to the file, and gives the values of those of the pension accounts,
// which are not among them. names are those of the accounts.
func (out *TaxReport) addSecurities(list []Holding, trades []Trade, prices map[uuid.UUID][]priced,
	splits map[uuid.UUID][]splitFact, names map[uuid.UUID]string, marked map[uuid.UUID]bool,
	start, day, upTo Date) (map[uuid.UUID][]money.Money, error) {
	of := map[uuid.UUID][]Trade{}
	for _, t := range trades {
		of[t.Holding] = append(of[t.Holding], t)
	}
	values := map[uuid.UUID]*taxSums{}
	for _, h := range list {
		line, now, listed, err := out.security(h, of[h.ID], prices[h.ID], splits[h.ID], marked[h.Account], start, day, upTo)
		if err != nil {
			return nil, err
		}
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
		out.Holdings = append(out.Holdings, line)
	}
	totals := map[uuid.UUID][]money.Money{}
	for _, id := range slices.SortedFunc(maps.Keys(values), func(a, b uuid.UUID) int { return a.Compare(b) }) {
		totals[id] = values[id].totals(&out.Missing.OutOfRange)
	}
	return totals, nil
}

// security is one holding over the year from start: its line, and its position at day. It is listed if
// it is held then, was moved or brought something in; what its price lacks is then said. Of one of the
// pension only the value is used: its rewards are not asked.
func (out *TaxReport) security(h Holding, trades []Trade, prices []priced, splits []splitFact, pension bool,
	start, day, upTo Date) (line TaxHolding, now HoldingDetail, listed bool, err error) {
	// position computes from every movement given to it: those after the day are kept from it.
	var during, before []Trade
	for _, t := range trades {
		if t.Day <= upTo {
			during = append(during, t)
		}
		if t.Day < start {
			before = append(before, t)
		}
	}
	if now, err = position(h, during, prices, splits, upTo, day); err != nil {
		return line, now, false, err
	}
	// Dividends add up from the first movement: those of the year are what they grew by.
	past, err := position(h, before, prices, nil, start, start)
	if err != nil {
		return line, now, false, err
	}
	dividends, ok1 := out.grown(h.Currency, now.Dividends, past.Dividends)
	withheld, ok2 := out.grown(h.Currency, now.Withheld, past.Withheld)
	if !ok1 || !ok2 {
		return line, now, false, nil
	}
	held := now.Quantity != "0"
	// The form asks for what was sold during the year too, whether it brought anything or not.
	moved := slices.ContainsFunc(during, func(t Trade) bool { return t.Day >= start && !t.Cancelled })
	if !held && !moved && dividends.IsZero() && withheld.IsZero() {
		return line, now, false, nil
	}
	if held {
		out.Missing.holding(h, now)
	}
	line = TaxHolding{Code: taxCode("securities"), ID: h.ID, Account: h.Account, Name: h.Name, ISIN: h.ISIN,
		Quantity: now.Quantity, Price: now.Price, PriceDay: now.PriceDay, Value: now.Value,
		Dividends: dividends, Withheld: withheld, Moves: taxMoves(during, start)}
	if h.Nature == "crypto" {
		line.Code = taxCode("cash")
	}
	if !pension {
		if rewards, ok := out.grown(h.Currency, now.Rewards, past.Rewards); ok && !rewards.IsZero() {
			line.Rewards = &rewards
		}
	}
	return line, now, true, nil
}

// grown is what a running total of a holding went from then to at; one that no amount holds is said.
func (out *TaxReport) grown(currency string, at, then *money.Money) (money.Money, bool) {
	if at == nil || then == nil {
		out.Missing.OutOfRange = append(out.Missing.OutOfRange, currency)
		return money.Money{}, false
	}
	m, err := at.Add(then.Neg())
	return m, err == nil
}

// holding says what the price of a holding that is held lacks.
func (m *TaxMissing) holding(h Holding, now HoldingDetail) {
	named := TaxNamed{ID: h.ID, Name: h.Name, Account: &h.Account, Day: now.PriceDay}
	if now.Value == nil {
		m.Unpriced = append(m.Unpriced, named)
	}
	if now.Old {
		m.OldPrices = append(m.OldPrices, named)
	}
	if now.Announced != nil {
		m.Splits = append(m.Splits, named)
	}
}

// taxMoves are what came in or went out since start.
func taxMoves(trades []Trade, start Date) []TaxMove {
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
func expectedBack(claims []Claim, spent map[uuid.UUID]money.Money, outOfRange *[]string) []money.Money {
	var sums taxSums
	for _, c := range claims {
		if part, ok := spent[c.Operation]; ok && c.open() && part.Amount.Sign() > 0 {
			sums.add(less(c.Left, part))
		}
	}
	return sums.totals(outOfRange)
}

// addExpected puts what is still to be paid back beside the deduction of health of its currency, and
// the deductions in the order of the codes.
func (out *TaxReport) addExpected(expected []money.Money) error {
	for _, m := range expected {
		i := slices.IndexFunc(out.Deductions, func(d TaxDeduction) bool { return d.Heading == "health" && d.Total.Currency == m.Currency })
		if i < 0 {
			zero, err := money.Parse("0", m.Currency)
			if err != nil {
				return err
			}
			i = len(out.Deductions)
			out.Deductions = append(out.Deductions, TaxDeduction{Code: taxCode("health"), Heading: "health", Total: zero})
		}
		out.Deductions[i].Expected = &m
	}
	// The codes are numbers of three digits: their text sorts like them.
	slices.SortStableFunc(out.Deductions, func(a, b TaxDeduction) int { return cmp.Compare(a.Code, b.Code) })
	return nil
}
