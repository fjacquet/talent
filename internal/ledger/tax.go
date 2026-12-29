package ledger

import (
	"cmp"
	"context"
	_ "embed"
	"encoding/csv"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// The tax file: the figures of one year that a family copies into its tax return, under the codes of
// the return of the canton of Vaud (tax_codes.csv). It is computed at each reading from what the person
// reads, converts nothing, limits nothing, and says first what it lacks: a figure that is not known is
// absent, never zero.

//go:embed tax_codes.csv
var taxCodeFile string

// TaxCode is one code of the return, with its title in each language.
type TaxCode struct {
	Code string `json:"code"`
	Key  string `json:"key"`
	FR   string `json:"fr"`
	EN   string `json:"en"`
	DE   string `json:"de"`
	IT   string `json:"it"`
}

// taxCodes are those of the file, in the order of the return.
var taxCodes = func() (out []TaxCode) {
	lines, err := csv.NewReader(strings.NewReader(taxCodeFile)).ReadAll()
	if err != nil {
		panic(err)
	}
	for _, l := range lines[1:] {
		out = append(out, TaxCode{l[0], l[1], l[2], l[3], l[4], l[5]})
	}
	return out
}()

// taxCode is the code of a key of the file.
func taxCode(key string) string {
	i := slices.IndexFunc(taxCodes, func(c TaxCode) bool { return c.Key == key })
	return taxCodes[i].Code
}

// taxChoices are what a category may say; "" takes what is proposed, "none" refuses it.
var taxChoices = []string{"", "interest", "health", "insurance", "donation", "training", "childcare", "none"}

// taxHeadings gives the heading that applies to each category that has one: its own choice, else that
// of its mother, else what the starting list proposes for it, else for its mother.
func taxHeadings(categories []Category, starting map[uuid.UUID]string) map[uuid.UUID]string {
	byID := map[uuid.UUID]Category{}
	for _, c := range categories {
		byID[c.ID] = c
	}
	out := map[uuid.UUID]string{}
	for _, c := range categories {
		var mother Category
		if c.Parent != nil {
			mother = byID[*c.Parent]
		}
		if h := cmp.Or(c.Tax, mother.Tax, starting[c.ID], starting[mother.ID]); h != "" && h != "none" {
			out[c.ID] = h
		}
	}
	return out
}

// proposedHeadings are those of the categories that still bear a name of the starting list.
func (s *Service) proposedHeadings(categories []Category) map[uuid.UUID]string {
	out := map[uuid.UUID]string{}
	for _, c := range categories {
		for _, x := range s.starting {
			if x.Tax != "" && x.called(c.Name) {
				out[c.ID] = x.Tax
			}
		}
	}
	return out
}

// TaxNamed is an account or a holding that the report lacks something about.
type TaxNamed struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
	// Account of a holding.
	Account *uuid.UUID `json:"account_id,omitempty"`
	// Day an account starts, or of the last price.
	Day Date `json:"day,omitempty"`
}

// TaxMissing is what the figures lack.
type TaxMissing struct {
	// Late accounts start in Talent after January 1st.
	Late          []TaxNamed `json:"late"`
	Uncategorized int        `json:"uncategorized"`
	Unpriced      []TaxNamed `json:"unpriced"`
	OldPrices     []TaxNamed `json:"old_prices"`
	// Splits announced and not entered: the value may be wrong.
	Splits      []TaxNamed `json:"splits"`
	BalanceOnly []TaxNamed `json:"balance_only"`
	// InterestUnknown: loans whose interest of the year the books do not say.
	InterestUnknown []TaxNamed `json:"interest_unknown"`
	// OutOfRange names the currencies with a figure that no amount can hold.
	OutOfRange []string `json:"out_of_range"`
}

// TaxAccount is one account at the end of the year.
type TaxAccount struct {
	// Code is absent for an account of the pension, which is not part of the wealth.
	Code string    `json:"code,omitempty"`
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
	// Number is the end of the number of the account, as the form asks for it.
	Number string `json:"number,omitempty"`
	// Balance is absent for an overdrawn account, which is among the debts.
	Balance  *money.Money `json:"balance,omitempty"`
	Interest *money.Money `json:"interest,omitempty"`
	// Values of the securities, for an account of the pension.
	Values []money.Money `json:"values,omitempty"`
	Closed bool          `json:"closed,omitempty"`
}

// TaxHolding is one security at the end of the year, with what it brought in during it.
type TaxHolding struct {
	Code        string    `json:"code"`
	ID          uuid.UUID `json:"id"`
	Account     uuid.UUID `json:"account_id"`
	AccountName string    `json:"account_name"`
	Name        string    `json:"name"`
	ISIN        string    `json:"isin,omitempty"`
	Quantity    string    `json:"quantity"`
	Price       string    `json:"price,omitempty"`
	PriceDay    Date      `json:"price_day,omitempty"`
	// Value is absent without a price.
	Value     *money.Money `json:"value,omitempty"`
	Dividends money.Money  `json:"dividends"`
	Withheld  money.Money  `json:"withheld_tax"`
	// Rewards of a crypto received during the year.
	Rewards *money.Money `json:"rewards,omitempty"`
	// Moves are what was bought and sold during the year.
	Moves []TaxMove `json:"moves"`
}

// TaxMove is units that came in or went out.
type TaxMove struct {
	Day      Date   `json:"day"`
	Kind     string `json:"kind"`
	Quantity string `json:"quantity"`
}

// TaxTotal is what one code adds up to in one currency.
type TaxTotal struct {
	Code  string      `json:"code"`
	Total money.Money `json:"total"`
}

// TaxDebt is a loan, or an overdrawn account.
type TaxDebt struct {
	ID   uuid.UUID   `json:"id"`
	Name string      `json:"name"`
	Loan bool        `json:"loan"`
	Due  money.Money `json:"due"`
	// Interest paid during the year, for a loan; absent when the books do not say it.
	Interest *money.Money `json:"interest,omitempty"`
}

// TaxContribution is what one person paid into their pillar 3a during the year.
type TaxContribution struct {
	Name string      `json:"name"`
	Paid money.Money `json:"paid"`
}

// TaxDeduction is what a heading adds up to in one currency, net of what was paid back during the year.
type TaxDeduction struct {
	Code    string      `json:"code"`
	Heading string      `json:"heading"`
	Total   money.Money `json:"total"`
	// Expected is what is still to be paid back, for health.
	Expected *money.Money `json:"expected,omitempty"`
}

// TaxReport is the file of one year.
type TaxReport struct {
	Year int `json:"year"`
	// Provisional: the year is not over, and Day is today.
	Provisional bool       `json:"provisional"`
	Day         Date       `json:"day"`
	Years       []int      `json:"years"`
	Missing     TaxMissing `json:"missing"`

	// Codes are all of those the file knows, in the order of the return.
	Codes         []TaxCode         `json:"codes"`
	Accounts      []TaxAccount      `json:"accounts"`
	Holdings      []TaxHolding      `json:"holdings"`
	Debts         []TaxDebt         `json:"debts"`
	Contributions []TaxContribution `json:"contributions"`
	Deductions    []TaxDeduction    `json:"deductions"`
	// Totals are of the wealth and the debts. A code and currency with a figure left out has none.
	Totals []TaxTotal `json:"totals"`
	// Pension accounts are apart, never part of the wealth.
	Pension []TaxAccount `json:"pension"`
}

// taxPension are the accounts marked as pension.
func (s *Service) taxPension(ctx context.Context, tx pgx.Tx) (map[uuid.UUID]bool, error) {
	rows, err := tx.Query(ctx, "SELECT id FROM account WHERE pension IS NOT NULL AND space_id = "+curSpace)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]bool{}
	var id uuid.UUID
	_, err = pgx.ForEachRow(rows, []any{&id}, func() error { out[id] = true; return nil })
	return out, err
}

// taxContributions is what was paid into the pillar 3a in year, under the name of the person, or of
// the account when the caller cannot tell whose it is.
func (s *Service) taxContributions(ctx context.Context, tx pgx.Tx, year int) ([]TaxContribution, error) {
	list, err := s.contributions(ctx, tx, year)
	if err != nil {
		return nil, err
	}
	out := []TaxContribution{}
	for _, c := range list {
		line := TaxContribution{Paid: c.Paid}
		if err := tx.QueryRow(ctx, `SELECT coalesce((SELECT name FROM app_user WHERE id = $1),
			(SELECT name FROM account WHERE space_id = `+curSpace+` AND id = $2), '')`, c.User, c.Accounts[0]).Scan(&line.Name); err != nil {
			return nil, err
		}
		out = append(out, line)
	}
	return out, nil
}

// taxExpected is what is still to be paid back of the expenses of these categories between from and to,
// one amount per currency. Of an expense split over several categories, no more than their part counts.
func (s *Service) taxExpected(ctx context.Context, tx pgx.Tx, out *TaxReport, from, to Date, accounts, categories []uuid.UUID) ([]money.Money, error) {
	list, err := s.claims(ctx, tx, uuid.Nil())
	if err != nil {
		return nil, err
	}
	spent := map[uuid.UUID]money.Money{}
	if err := s.taxLines(ctx, tx, out, "o.id", "", accounts, categories, from, to,
		func(id uuid.UUID, m money.Money) { spent[id] = m.Neg() }); err != nil {
		return nil, err
	}
	var sums taxSums
	for _, c := range list {
		if part, ok := spent[c.Operation]; ok && c.open() && part.Amount.Sign() > 0 {
			sums.add(less(c.Left, part))
		}
	}
	return sums.totals(&out.Missing.OutOfRange), nil
}

// taxSums adds up per currency; spoilt currencies get no total, being incomplete.
type taxSums struct {
	sums   map[string]*apdSum
	spoilt map[string]bool
}

func (t *taxSums) add(m money.Money) {
	if t.sums == nil {
		t.sums = map[string]*apdSum{}
	}
	if t.sums[m.Currency] == nil {
		t.sums[m.Currency] = &apdSum{}
	}
	t.sums[m.Currency].add(m)
}

func (t *taxSums) spoil(currency string) {
	if t.spoilt == nil {
		t.spoilt = map[string]bool{}
	}
	t.spoilt[currency] = true
}

// totals are in the order of the currencies; one that no amount holds is added to out.
func (t *taxSums) totals(out *[]string) []money.Money {
	list := []money.Money{}
	for _, currency := range sortedKeys(t.sums) {
		if m, ok := t.sums[currency].money(currency); !ok {
			*out = append(*out, currency)
		} else if !t.spoilt[currency] {
			list = append(list, m)
		}
	}
	return list
}

type taxAccountRow struct {
	ID                                         uuid.UUID
	Name, Type, Currency, Opened, Closed, IBAN string
	Level                                      int
	Private                                    bool
}

// Tax computes the file of year; 0 is the current year, and in January and February the one before.
// A year before the first of the accounts the caller reads, or after today, is refused.
func (s *Service) Tax(ctx context.Context, who store.Who, year int) (out TaxReport, err error) {
	out = TaxReport{Missing: TaxMissing{Late: []TaxNamed{}, Unpriced: []TaxNamed{}, OldPrices: []TaxNamed{}, Splits: []TaxNamed{},
		BalanceOnly: []TaxNamed{}, InterestUnknown: []TaxNamed{}, OutOfRange: []string{}},
		Codes: taxCodes, Totals: []TaxTotal{}, Accounts: []TaxAccount{}, Holdings: []TaxHolding{}, Debts: []TaxDebt{}, Deductions: []TaxDeduction{}, Pension: []TaxAccount{}}
	err = s.read(ctx, who, func(tx pgx.Tx) error {
		today, err := s.today(ctx, tx)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, "SELECT a.id, a.name, a.type, a.currency, coalesce(p.opening_date::text, ''), coalesce("+
			closedOn+"::text, ''), coalesce(p.iban, ''), x.level, p.account_id IS NOT NULL"+counted+
			" LEFT JOIN account_private p ON p.space_id = a.space_id AND p.account_id = a.id WHERE a.space_id = "+curSpace+
			" ORDER BY a.name, a.id")
		if err != nil {
			return err
		}
		accounts, err := pgx.CollectRows(rows, pgx.RowToStructByPos[taxAccountRow])
		if err != nil {
			return err
		}
		reads := func(a taxAccountRow) bool { return a.Private && (s.SkipAccessChecks || a.Level >= LevelRead) }

		first := today.Year()
		for _, a := range accounts {
			if reads(a) {
				opened, err := time.Parse(time.DateOnly, a.Opened)
				if err != nil {
					return err
				}
				first = min(first, opened.Year())
			}
		}
		for y := first; y <= today.Year(); y++ {
			out.Years = append(out.Years, y)
		}
		if year == 0 {
			year = today.Year()
			if today.Month() <= time.February && year > first {
				year--
			}
		}
		if year < first || year > today.Year() {
			return invalid("year")
		}
		out.Year, out.Provisional = year, year == today.Year()
		start := Date(strconv.Itoa(year) + "-01-01")
		day := Date(strconv.Itoa(year) + "-12-31")
		upTo := day
		if out.Provisional {
			day = Date(today.Format(time.DateOnly))
			if upTo, err = s.latest(ctx, tx); err != nil {
				return err
			}
		}
		out.Day = day

		marked, err := s.taxPension(ctx, tx)
		if err != nil {
			return err
		}
		// ids are all that the caller reads; open those that were there during the year.
		ids, open := []uuid.UUID{}, []taxAccountRow{}
		for _, a := range accounts {
			there := a.Closed == "" || a.Closed >= string(start)
			switch {
			case a.Level == LevelBalance && there:
				out.Missing.BalanceOnly = append(out.Missing.BalanceOnly, TaxNamed{ID: a.ID, Name: a.Name})
			case !reads(a):
			default:
				ids = append(ids, a.ID)
				if !there {
					continue
				}
				if a.Opened > string(start) {
					out.Missing.Late = append(out.Missing.Late, TaxNamed{ID: a.ID, Name: a.Name, Day: Date(a.Opened)})
				}
				if a.Opened <= string(upTo) {
					open = append(open, a)
				}
			}
		}

		categories, err := s.taxCategories(ctx, tx)
		if err != nil {
			return err
		}
		interest, err := s.taxInterest(ctx, tx, &out, ids, categories["interest"], start, upTo)
		if err != nil {
			return err
		}
		balances, err := s.taxBalances(ctx, tx, &out, ids, day, upTo)
		if err != nil {
			return err
		}
		values, err := s.taxHoldings(ctx, tx, &out, open, marked, start, day, upTo)
		if err != nil {
			return err
		}

		// What each code adds up to.
		sums := map[string]*taxSums{}
		for _, key := range []string{"securities", "cash", "other", "debts"} {
			sums[taxCode(key)] = &taxSums{}
		}
		debts := sums[taxCode("debts")]
		for _, a := range open {
			closed := a.Closed != "" && a.Closed <= string(upTo)
			number := strings.ReplaceAll(a.IBAN, " ", "")
			line := TaxAccount{Code: taxCode("securities"), ID: a.ID, Name: a.Name, Number: number[max(0, len(number)-8):],
				Interest: interest[a.ID], Closed: closed}
			switch a.Type {
			case "cash":
				line.Code = taxCode("cash")
			case "asset":
				line.Code = taxCode("other")
			}
			balance, known := balances[a.ID]
			if !known && closed {
				// A closed account has no balance left.
				if balance, err = money.Parse("0", a.Currency); err != nil {
					return err
				}
				known = true
			}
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
				if err := s.taxLoan(ctx, tx, &out, a, balance, start, upTo, debts); err != nil {
					return err
				}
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

		if err := s.taxDeductions(ctx, tx, &out, ids, categories, start, upTo); err != nil {
			return err
		}
		if out.Contributions, err = s.taxContributions(ctx, tx, year); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `SELECT count(DISTINCT o.id) FROM operation o
			JOIN split s ON s.space_id = o.space_id AND s.operation_id = o.id AND s.kind = 'category' AND s.category_id IS NULL
			WHERE o.space_id = `+curSpace+` AND o.account_id = ANY($1) AND o.state = 'posted'
			AND o.op_date BETWEEN $2::text::date AND $3::text::date`, ids, string(start), string(upTo)).
			Scan(&out.Missing.Uncategorized); err != nil {
			return err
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
		return nil
	})
	return out, err
}

// taxCategories are the categories of each heading.
func (s *Service) taxCategories(ctx context.Context, tx pgx.Tx) (map[string][]uuid.UUID, error) {
	rows, err := tx.Query(ctx, selectCategories)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Category])
	if err != nil {
		return nil, err
	}
	out := map[string][]uuid.UUID{}
	for id, heading := range taxHeadings(list, s.proposedHeadings(list)) {
		out[heading] = append(out[heading], id)
	}
	return out, nil
}

// taxParse reads a sum of the database; one that no amount holds is said in the report.
func taxParse(out *TaxReport, text, currency string) (money.Money, bool, error) {
	m, err := money.Parse(text, currency)
	if errors.Is(err, money.ErrAmount) {
		out.Missing.OutOfRange = append(out.Missing.OutOfRange, currency)
		return m, false, nil
	}
	return m, err == nil, err
}

// taxLines is the sum of the posted lines of these categories, grouped by of, which is an id.
func (s *Service) taxLines(ctx context.Context, tx pgx.Tx, out *TaxReport, of, condition string, accounts, categories []uuid.UUID,
	start, upTo Date, to func(uuid.UUID, money.Money)) error {
	rows, err := tx.Query(ctx, `SELECT `+of+`, o.currency, sum(s.amount)::text FROM operation o
		JOIN split s ON s.space_id = o.space_id AND s.operation_id = o.id AND s.kind = 'category' AND s.category_id = ANY($2)
		WHERE o.space_id = `+curSpace+` AND o.account_id = ANY($1) AND o.state = 'posted'
		AND o.op_date BETWEEN $3::text::date AND $4::text::date`+condition+` GROUP BY 1, 2`,
		accounts, categories, string(start), string(upTo))
	if err != nil {
		return err
	}
	var id uuid.UUID
	var currency, sum string
	_, err = pgx.ForEachRow(rows, []any{&id, &currency, &sum}, func() error {
		m, ok, err := taxParse(out, sum, currency)
		if ok {
			to(id, m)
		}
		return err
	})
	return err
}

// taxInterest is the interest each account received. A dividend is filed under the same categories
// and is of its holding: the money of a movement of securities is left out. A line kept out of the
// spending reports counts here: it was received all the same.
func (s *Service) taxInterest(ctx context.Context, tx pgx.Tx, out *TaxReport, accounts, categories []uuid.UUID,
	start, upTo Date) (map[uuid.UUID]*money.Money, error) {
	of := map[uuid.UUID]*money.Money{}
	err := s.taxLines(ctx, tx, out, "o.account_id",
		" AND NOT EXISTS (SELECT FROM trade t WHERE t.space_id = o.space_id AND t.operation_id = o.id)",
		accounts, categories, start, upTo, func(id uuid.UUID, m money.Money) { of[id] = &m })
	return of, err
}

// taxBalances are the balances at the end of day of the accounts that were open then.
func (s *Service) taxBalances(ctx context.Context, tx pgx.Tx, out *TaxReport, accounts []uuid.UUID, day, upTo Date) (map[uuid.UUID]money.Money, error) {
	at, err := time.Parse(time.DateOnly, string(day))
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, s.balancesOf(" WHERE a.space_id = "+curSpace+" AND a.id = ANY($3)")+
		"SELECT id, currency, balance::text FROM o", []time.Time{at}, string(upTo), accounts)
	if err != nil {
		return nil, err
	}
	of := map[uuid.UUID]money.Money{}
	var id uuid.UUID
	var currency, sum string
	_, err = pgx.ForEachRow(rows, []any{&id, &currency, &sum}, func() error {
		m, ok, err := taxParse(out, sum, currency)
		if ok {
			of[id] = m
		}
		return err
	})
	return of, err
}

// taxHoldings fills the securities held at the end of day, or that brought something in since start,
// and gives the values of those of the pension accounts, which are not among the holdings.
func (s *Service) taxHoldings(ctx context.Context, tx pgx.Tx, out *TaxReport, open []taxAccountRow, marked map[uuid.UUID]bool,
	start, day, upTo Date) (map[uuid.UUID][]money.Money, error) {
	names, ids := map[uuid.UUID]string{}, []uuid.UUID{}
	for _, a := range open {
		if a.Type == "invest" {
			names[a.ID], ids = a.Name, append(ids, a.ID)
		}
	}
	list, err := s.holdings(ctx, tx, "h.account_id = ANY($1)", ids)
	if err != nil {
		return nil, err
	}
	trades, err := s.trades(ctx, tx, "t.account_id = ANY($1)", ids)
	if err != nil {
		return nil, err
	}
	// position computes from every movement given to it: those after the day are kept from it.
	during, before := map[uuid.UUID][]Trade{}, map[uuid.UUID][]Trade{}
	for _, t := range trades {
		if t.Day <= upTo {
			during[t.Holding] = append(during[t.Holding], t)
		}
		if t.Day < start {
			before[t.Holding] = append(before[t.Holding], t)
		}
	}
	prices, err := s.storedPrices(ctx, tx, "p.account_id = ANY($1)", ids)
	if err != nil {
		return nil, err
	}
	splits, err := s.splitFacts(ctx, tx, "p.account_id = ANY($1)", ids)
	if err != nil {
		return nil, err
	}
	values := map[uuid.UUID]*taxSums{}
	for _, h := range list {
		now, err := position(h, during[h.ID], prices[h.ID], splits[h.ID], upTo, day)
		if err != nil {
			return nil, err
		}
		// Dividends add up from the first movement: those of the year are what they grew by.
		past, err := position(h, before[h.ID], prices[h.ID], nil, start, start)
		if err != nil {
			return nil, err
		}
		year := func(at, then *money.Money) (money.Money, bool) {
			if at == nil || then == nil {
				out.Missing.OutOfRange = append(out.Missing.OutOfRange, h.Currency)
				return money.Money{}, false
			}
			m, err := at.Add(then.Neg())
			return m, err == nil
		}
		dividends, ok1 := year(now.Dividends, past.Dividends)
		withheld, ok2 := year(now.Withheld, past.Withheld)
		if !ok1 || !ok2 {
			continue
		}
		held := now.Quantity != "0"
		// The form asks for what was sold during the year too, whether it brought anything or not.
		moved := slices.ContainsFunc(during[h.ID], func(t Trade) bool { return t.Day >= start && !t.Cancelled })
		if !held && !moved && dividends.IsZero() && withheld.IsZero() {
			continue
		}
		named := TaxNamed{ID: h.ID, Name: h.Name, Account: &h.Account, Day: now.PriceDay}
		if held && now.Value == nil {
			out.Missing.Unpriced = append(out.Missing.Unpriced, named)
		}
		if held && now.Old {
			out.Missing.OldPrices = append(out.Missing.OldPrices, named)
		}
		if held && now.Announced != nil {
			out.Missing.Splits = append(out.Missing.Splits, named)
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
		line := TaxHolding{Code: taxCode("securities"), ID: h.ID, Account: h.Account, AccountName: names[h.Account], Name: h.Name,
			ISIN: h.ISIN, Quantity: now.Quantity, Price: now.Price, PriceDay: now.PriceDay, Value: now.Value,
			Dividends: dividends, Withheld: withheld, Moves: []TaxMove{}}
		if h.Nature == "crypto" {
			line.Code = taxCode("cash")
		}
		if rewards, ok := year(now.Rewards, past.Rewards); ok && !rewards.IsZero() {
			line.Rewards = &rewards
		}
		for _, t := range during[h.ID] {
			if t.Day >= start && !t.Cancelled && slices.Contains([]string{"buy", "sell", "in", "out"}, t.Kind) {
				line.Moves = append(line.Moves, TaxMove{t.Day, t.Kind, t.Quantity})
			}
		}
		out.Holdings = append(out.Holdings, line)
	}
	of := map[uuid.UUID][]money.Money{}
	for _, id := range slices.SortedFunc(maps.Keys(values), func(a, b uuid.UUID) int { return a.Compare(b) }) {
		of[id] = values[id].totals(&out.Missing.OutOfRange)
	}
	return of, nil
}

// taxLoan adds a loan: what is due, and the interest of the year, which is what was spent on the loan
// account under the category of its interest.
func (s *Service) taxLoan(ctx context.Context, tx pgx.Tx, out *TaxReport, a taxAccountRow, balance money.Money, start, upTo Date,
	sums *taxSums) error {
	due, err := dueOf(Account{Currency: a.Currency, Balance: &balance})
	if err != nil {
		return err
	}
	terms, err := s.loanTerms(ctx, tx, a.ID, a.Currency)
	if err != nil {
		return err
	}
	var interest *money.Money
	// An insurance filed with the interest cannot be told from it.
	if t := terms; t != nil && t.InterestCategory != nil && (t.Insurance.IsZero() || !same(t.InterestCategory, t.InsuranceCategory)) {
		if err := s.taxLines(ctx, tx, out, "o.account_id", "", []uuid.UUID{a.ID}, []uuid.UUID{*t.InterestCategory}, start, upTo,
			func(_ uuid.UUID, m money.Money) {
				if paid := m.Neg(); !paid.IsZero() {
					interest = &paid
				}
			}); err != nil {
			return err
		}
	}
	if interest == nil {
		if due.IsZero() {
			// Repaid before the year, it has nothing to say; repaid during it, its interest is missing.
			var moved bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM operation WHERE space_id = `+curSpace+` AND account_id = $1
				AND state = 'posted' AND op_date BETWEEN $2::text::date AND $3::text::date)`, a.ID, string(start), string(upTo)).
				Scan(&moved); err != nil || !moved {
				return err
			}
		}
		out.Missing.InterestUnknown = append(out.Missing.InterestUnknown, TaxNamed{ID: a.ID, Name: a.Name})
	}
	out.Debts = append(out.Debts, TaxDebt{ID: a.ID, Name: a.Name, Loan: true, Due: due, Interest: interest})
	sums.add(due)
	return nil
}

// taxDeductions adds up each heading per currency, in the order of the codes; what was paid back during
// the year counts against it.
func (s *Service) taxDeductions(ctx context.Context, tx pgx.Tx, out *TaxReport, accounts []uuid.UUID,
	categories map[string][]uuid.UUID, start, upTo Date) error {
	ids, headings := []uuid.UUID{}, []string{}
	for _, c := range taxCodes {
		for _, id := range categories[c.Key] {
			ids, headings = append(ids, id), append(headings, c.Key)
		}
	}
	rows, err := tx.Query(ctx, `SELECT h.heading, o.currency, (-sum(s.amount))::text FROM operation o
		JOIN split s ON s.space_id = o.space_id AND s.operation_id = o.id AND s.kind = 'category'
		JOIN unnest($2::uuid[], $3::text[]) h(category, heading) ON h.category = s.category_id
		WHERE o.space_id = `+curSpace+` AND o.account_id = ANY($1) AND o.state = 'posted'
		AND o.op_date BETWEEN $4::text::date AND $5::text::date GROUP BY 1, 2 ORDER BY 2`,
		accounts, ids, headings, string(start), string(upTo))
	if err != nil {
		return err
	}
	var heading, currency, sum string
	if _, err := pgx.ForEachRow(rows, []any{&heading, &currency, &sum}, func() error {
		m, ok, err := taxParse(out, sum, currency)
		if ok {
			out.Deductions = append(out.Deductions, TaxDeduction{Code: taxCode(heading), Heading: heading, Total: m})
		}
		return err
	}); err != nil {
		return err
	}
	expected, err := s.taxExpected(ctx, tx, out, start, upTo, accounts, categories["health"])
	if err != nil {
		return err
	}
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
