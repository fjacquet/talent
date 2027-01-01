package tax

import (
	"context"
	_ "embed"
	"encoding/csv"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/loans"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/reports"
	"github.com/fjacquet/talent/internal/ledger/securities"
	"github.com/fjacquet/talent/internal/ledger/terms"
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

// TaxCodes are those of the file, in the order of the return.
var TaxCodes = func() (out []TaxCode) {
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
	i := slices.IndexFunc(TaxCodes, func(c TaxCode) bool { return c.Key == key })
	return TaxCodes[i].Code
}

// TaxNamed is an account or a holding that the report lacks something about.
type TaxNamed struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
	// Account of a holding.
	Account *uuid.UUID `json:"account_id,omitempty"`
	// Day an account starts, or of the last price.
	Day terms.Date `json:"day,omitempty"`
}

// TaxMissing is what the figures lack.
type TaxMissing struct {
	// Late accounts start in Talent after January 1st.
	Late          []TaxNamed `json:"late"`
	Uncategorized int        `json:"uncategorized"`
	// Untied transfers, as the caller may tie them: a payment into the 3a or the money of a trade may be among them.
	Untied    int        `json:"untied"`
	Unpriced  []TaxNamed `json:"unpriced"`
	OldPrices []TaxNamed `json:"old_prices"`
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
	Code        string     `json:"code"`
	ID          uuid.UUID  `json:"id"`
	Account     uuid.UUID  `json:"account_id"`
	AccountName string     `json:"account_name"`
	Name        string     `json:"name"`
	ISIN        string     `json:"isin,omitempty"`
	Quantity    string     `json:"quantity"`
	Price       string     `json:"price,omitempty"`
	PriceDay    terms.Date `json:"price_day,omitempty"`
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
	Day      terms.Date `json:"day"`
	Kind     string     `json:"kind"`
	Quantity string     `json:"quantity"`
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
	Day         terms.Date `json:"day"`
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
	rows, err := tx.Query(ctx, "SELECT id FROM account WHERE pension IS NOT NULL AND space_id = "+base.CurSpace)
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
			(SELECT name FROM account WHERE space_id = `+base.CurSpace+` AND id = $2), '')`, c.User, c.Accounts[0]).Scan(&line.Name); err != nil {
			return nil, err
		}
		out = append(out, line)
	}
	return out, nil
}

// taxExpected is what is still to be paid back of the expenses of these categories between from and to,
// one amount per currency. Of an expense split over several categories, no more than their part counts.
func (s *Service) taxExpected(ctx context.Context, tx pgx.Tx, from, to terms.Date, accounts, categories []uuid.UUID) (
	expected []money.Money, outOfRange []string, err error) {
	list, err := s.claims.ClaimsTx(ctx, tx, uuid.Nil())
	if err != nil {
		return nil, nil, err
	}
	spent := map[uuid.UUID]money.Money{}
	read, err := s.taxLines(ctx, tx, "o.id", "", accounts, categories, from, to,
		func(id uuid.UUID, m money.Money) { spent[id] = m.Neg() })
	if err != nil {
		return nil, nil, err
	}
	expected, over := expectedBack(list, spent)
	return expected, append(read, over...), nil
}

// taxSums adds up per currency; spoilt currencies get no total, being incomplete.
type taxSums struct {
	sums   map[string]*base.ApdSum
	spoilt map[string]bool
}

func (t *taxSums) add(m money.Money) {
	if t.sums == nil {
		t.sums = map[string]*base.ApdSum{}
	}
	if t.sums[m.Currency] == nil {
		t.sums[m.Currency] = &base.ApdSum{}
	}
	t.sums[m.Currency].Add(m)
}

func (t *taxSums) spoil(currency string) {
	if t.spoilt == nil {
		t.spoilt = map[string]bool{}
	}
	t.spoilt[currency] = true
}

// totals are in the order of the currencies; outOfRange are those that no amount holds.
func (t *taxSums) totals() (list []money.Money, outOfRange []string) {
	list = []money.Money{}
	for _, currency := range securities.SortedKeys(t.sums) {
		if m, ok := t.sums[currency].Money(currency); !ok {
			outOfRange = append(outOfRange, currency)
		} else if !t.spoilt[currency] {
			list = append(list, m)
		}
	}
	return list, outOfRange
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
		Codes: TaxCodes, Totals: []TaxTotal{}, Accounts: []TaxAccount{}, Holdings: []TaxHolding{}, Debts: []TaxDebt{}, Deductions: []TaxDeduction{}, Pension: []TaxAccount{}}
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		today, err := s.db.Today(ctx, tx)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, "SELECT a.id, a.name, a.type, a.currency, coalesce(p.opening_date::text, ''), coalesce("+
			reports.ClosedOn+"::text, ''), coalesce(p.iban, ''), x.level, p.account_id IS NOT NULL"+base.Counted+
			" LEFT JOIN account_private p ON p.space_id = a.space_id AND p.account_id = a.id WHERE a.space_id = "+base.CurSpace+
			" ORDER BY a.name, a.id")
		if err != nil {
			return err
		}
		accounts, err := pgx.CollectRows(rows, pgx.RowToStructByPos[taxAccountRow])
		if err != nil {
			return err
		}
		if out.Years, year, err = taxYears(accounts, s.db.SkipAccessChecks(), today, year); err != nil {
			return err
		}
		out.Year, out.Provisional = year, year == today.Year()
		start := terms.Date(strconv.Itoa(year) + "-01-01")
		day := terms.Date(strconv.Itoa(year) + "-12-31")
		upTo := day
		if out.Provisional {
			day = terms.Date(today.Format(time.DateOnly))
			if upTo, err = s.entries.LatestTx(ctx, tx); err != nil {
				return err
			}
		}
		out.Day = day

		marked, err := s.taxPension(ctx, tx)
		if err != nil {
			return err
		}
		ids, open, lacks := taxScope(accounts, s.db.SkipAccessChecks(), start, upTo)
		out.Missing = out.Missing.plus(lacks)

		categories, err := s.taxCategories(ctx, tx)
		if err != nil {
			return err
		}
		interest, over, err := s.taxInterest(ctx, tx, ids, categories["interest"], start, upTo)
		if err != nil {
			return err
		}
		out.Missing.OutOfRange = append(out.Missing.OutOfRange, over...)
		balances, over, err := s.taxBalances(ctx, tx, ids, day, upTo)
		if err != nil {
			return err
		}
		out.Missing.OutOfRange = append(out.Missing.OutOfRange, over...)
		holdings, values, lacks, err := s.taxHoldings(ctx, tx, open, marked, start, day, upTo)
		if err != nil {
			return err
		}
		out.Holdings, out.Missing = holdings, out.Missing.plus(lacks)

		if balances, err = closedAtZero(open, balances, upTo); err != nil {
			return err
		}
		loans, over, err := s.taxLoans(ctx, tx, open, marked, balances, start, upTo)
		if err != nil {
			return err
		}
		out.Missing.OutOfRange = append(out.Missing.OutOfRange, over...)
		if out.Deductions, over, err = s.taxDeductions(ctx, tx, ids, categories, start, upTo); err != nil {
			return err
		}
		out.Missing.OutOfRange = append(out.Missing.OutOfRange, over...)
		if out.Contributions, err = s.taxContributions(ctx, tx, year); err != nil {
			return err
		}
		if out.Missing.Uncategorized, err = taxUncategorized(ctx, tx, ids, start, upTo); err != nil {
			return err
		}
		proposals, err := s.reconcile.ProposalsTx(ctx, tx)
		if err != nil {
			return err
		}
		out.Missing.Untied = untied(proposals, start, upTo)
		wealth := wealthOf(open, marked, interest, balances, values, loans, out.Holdings, upTo)
		out.Accounts, out.Debts, out.Totals, out.Pension = wealth.accounts, wealth.debts, wealth.totals, wealth.pension
		out.Missing = out.Missing.plus(wealth.lacks)
		slices.Sort(out.Missing.OutOfRange)
		out.Missing.OutOfRange = slices.Compact(out.Missing.OutOfRange)
		return nil
	})
	return out, err
}

// taxUncategorized counts the operations of the accounts that have a line without category.
func taxUncategorized(ctx context.Context, tx pgx.Tx, accounts []uuid.UUID, start, upTo terms.Date) (n int, err error) {
	err = tx.QueryRow(ctx, `SELECT count(DISTINCT o.id) FROM operation o
		JOIN split s ON s.space_id = o.space_id AND s.operation_id = o.id AND s.kind = 'category' AND s.category_id IS NULL
		WHERE o.space_id = `+base.CurSpace+` AND o.account_id = ANY($1) AND o.state = 'posted'
		AND o.op_date BETWEEN $2::text::date AND $3::text::date`, accounts, string(start), string(upTo)).Scan(&n)
	return n, err
}

// taxCategories are the categories of each heading.
func (s *Service) taxCategories(ctx context.Context, tx pgx.Tx) (map[string][]uuid.UUID, error) {
	rows, err := tx.Query(ctx, names.SelectCategories)
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[names.Category])
	if err != nil {
		return nil, err
	}
	out := map[string][]uuid.UUID{}
	for id, heading := range names.TaxHeadings(list, s.names.ProposedHeadings(list)) {
		out[heading] = append(out[heading], id)
	}
	return out, nil
}

// taxParse reads a sum of the database; ok is false, without error, for one that no amount holds.
func taxParse(text, currency string) (m money.Money, ok bool, err error) {
	m, err = money.Parse(text, currency)
	if errors.Is(err, money.ErrAmount) {
		return m, false, nil
	}
	return m, err == nil, err
}

// taxLines is the sum of the posted lines of these categories, grouped by of, which is an id.
func (s *Service) taxLines(ctx context.Context, tx pgx.Tx, of, condition string, accounts, categories []uuid.UUID,
	start, upTo terms.Date, to func(uuid.UUID, money.Money)) (outOfRange []string, err error) {
	rows, err := tx.Query(ctx, `SELECT `+of+`, o.currency, sum(s.amount)::text FROM operation o
		JOIN split s ON s.space_id = o.space_id AND s.operation_id = o.id AND s.kind = 'category' AND s.category_id = ANY($2)
		WHERE o.space_id = `+base.CurSpace+` AND o.account_id = ANY($1) AND o.state = 'posted'
		AND o.op_date BETWEEN $3::text::date AND $4::text::date`+condition+` GROUP BY 1, 2`,
		accounts, categories, string(start), string(upTo))
	if err != nil {
		return nil, err
	}
	var id uuid.UUID
	var currency, sum string
	_, err = pgx.ForEachRow(rows, []any{&id, &currency, &sum}, func() error {
		m, ok, err := taxParse(sum, currency)
		if ok {
			to(id, m)
		} else if err == nil {
			outOfRange = append(outOfRange, currency)
		}
		return err
	})
	return outOfRange, err
}

// taxInterest is the interest each account received. A dividend is filed under the same categories
// and is of its holding: the money of a movement of securities is left out. A line kept out of the
// spending reports counts here: it was received all the same.
func (s *Service) taxInterest(ctx context.Context, tx pgx.Tx, accounts, categories []uuid.UUID,
	start, upTo terms.Date) (map[uuid.UUID]*money.Money, []string, error) {
	of := map[uuid.UUID]*money.Money{}
	over, err := s.taxLines(ctx, tx, "o.account_id",
		" AND NOT EXISTS (SELECT FROM trade t WHERE t.space_id = o.space_id AND t.operation_id = o.id)",
		accounts, categories, start, upTo, func(id uuid.UUID, m money.Money) { of[id] = &m })
	return of, over, err
}

// taxBalances are the balances at the end of day of the accounts that were open then.
func (s *Service) taxBalances(ctx context.Context, tx pgx.Tx, accounts []uuid.UUID, day, upTo terms.Date) (
	of map[uuid.UUID]money.Money, outOfRange []string, err error) {
	at, err := time.Parse(time.DateOnly, string(day))
	if err != nil {
		return nil, nil, err
	}
	rows, err := tx.Query(ctx, s.reports.BalancesOfTx(" WHERE a.space_id = "+base.CurSpace+" AND a.id = ANY($3)")+
		"SELECT id, currency, balance::text FROM o", []time.Time{at}, string(upTo), accounts)
	if err != nil {
		return nil, nil, err
	}
	of = map[uuid.UUID]money.Money{}
	var id uuid.UUID
	var currency, sum string
	_, err = pgx.ForEachRow(rows, []any{&id, &currency, &sum}, func() error {
		m, ok, err := taxParse(sum, currency)
		if ok {
			of[id] = m
		} else if err == nil {
			outOfRange = append(outOfRange, currency)
		}
		return err
	})
	return of, outOfRange, err
}

// taxHoldings reads the securities of the accounts among open: those held at the end of day, or that
// brought something in since start, and the values of those of the pension accounts.
func (s *Service) taxHoldings(ctx context.Context, tx pgx.Tx, open []taxAccountRow, marked map[uuid.UUID]bool,
	start, day, upTo terms.Date) ([]TaxHolding, map[uuid.UUID][]money.Money, TaxMissing, error) {
	names, ids := map[uuid.UUID]string{}, []uuid.UUID{}
	for _, a := range open {
		if a.Type == "invest" {
			names[a.ID], ids = a.Name, append(ids, a.ID)
		}
	}
	list, err := s.sec.HoldingsTx(ctx, tx, "h.account_id = ANY($1)", ids)
	if err != nil {
		return nil, nil, TaxMissing{}, err
	}
	trades, err := s.sec.TradesTx(ctx, tx, "t.account_id = ANY($1)", ids)
	if err != nil {
		return nil, nil, TaxMissing{}, err
	}
	prices, err := s.sec.StoredPricesTx(ctx, tx, "p.account_id = ANY($1)", ids)
	if err != nil {
		return nil, nil, TaxMissing{}, err
	}
	splits, err := s.sec.SplitFactsTx(ctx, tx, "p.account_id = ANY($1)", ids)
	if err != nil {
		return nil, nil, TaxMissing{}, err
	}
	return taxSecurities(list, trades, prices, splits, names, marked, start, day, upTo)
}

// taxLoans reads what the file says of each loan among open: those of the pension, and those whose
// balance no amount holds, are not debts of it.
func (s *Service) taxLoans(ctx context.Context, tx pgx.Tx, open []taxAccountRow, marked map[uuid.UUID]bool,
	balances map[uuid.UUID]money.Money, start, upTo terms.Date) (loans map[uuid.UUID]taxLoan, outOfRange []string, err error) {
	loans = map[uuid.UUID]taxLoan{}
	for _, a := range open {
		balance, known := balances[a.ID]
		if a.Type != "loan" || marked[a.ID] || !known {
			continue
		}
		loan, over, err := s.taxLoan(ctx, tx, a, balance, start, upTo)
		if err != nil {
			return nil, nil, err
		}
		loans[a.ID], outOfRange = loan, append(outOfRange, over...)
	}
	return loans, outOfRange, nil
}

// taxLoan reads a loan: what is due, and the interest of the year, which is what was spent on the loan
// account under the category of its interest.
func (s *Service) taxLoan(ctx context.Context, tx pgx.Tx, a taxAccountRow, balance money.Money,
	start, upTo terms.Date) (loan taxLoan, outOfRange []string, err error) {
	if loan.due, err = loans.DueOf(accounts.Account{Currency: a.Currency, Balance: &balance}); err != nil {
		return loan, nil, err
	}
	terms, err := s.loans.TermsTx(ctx, tx, a.ID, a.Currency)
	if err != nil {
		return loan, nil, err
	}
	// An insurance filed with the interest cannot be told from it.
	if t := terms; t != nil && t.InterestCategory != nil && (t.Insurance.IsZero() || !entries.Same(t.InterestCategory, t.InsuranceCategory)) {
		if outOfRange, err = s.taxLines(ctx, tx, "o.account_id", "", []uuid.UUID{a.ID}, []uuid.UUID{*t.InterestCategory}, start, upTo,
			func(_ uuid.UUID, m money.Money) {
				if paid := m.Neg(); !paid.IsZero() {
					loan.interest = &paid
				}
			}); err != nil {
			return loan, nil, err
		}
	}
	if loan.interest == nil && loan.due.IsZero() {
		err = tx.QueryRow(ctx, `SELECT EXISTS (SELECT FROM operation WHERE space_id = `+base.CurSpace+` AND account_id = $1
			AND state = 'posted' AND op_date BETWEEN $2::text::date AND $3::text::date)`, a.ID, string(start), string(upTo)).
			Scan(&loan.moved)
	}
	return loan, outOfRange, err
}

// taxDeductions adds up each heading per currency, in the order of the codes; what was paid back during
// the year counts against it.
func (s *Service) taxDeductions(ctx context.Context, tx pgx.Tx, accounts []uuid.UUID,
	categories map[string][]uuid.UUID, start, upTo terms.Date) (deductions []TaxDeduction, outOfRange []string, err error) {
	ids, headings := []uuid.UUID{}, []string{}
	for _, c := range TaxCodes {
		for _, id := range categories[c.Key] {
			ids, headings = append(ids, id), append(headings, c.Key)
		}
	}
	rows, err := tx.Query(ctx, `SELECT h.heading, o.currency, (-sum(s.amount))::text FROM operation o
		JOIN split s ON s.space_id = o.space_id AND s.operation_id = o.id AND s.kind = 'category'
		JOIN unnest($2::uuid[], $3::text[]) h(category, heading) ON h.category = s.category_id
		WHERE o.space_id = `+base.CurSpace+` AND o.account_id = ANY($1) AND o.state = 'posted'
		AND o.op_date BETWEEN $4::text::date AND $5::text::date GROUP BY 1, 2 ORDER BY 2`,
		accounts, ids, headings, string(start), string(upTo))
	if err != nil {
		return nil, nil, err
	}
	deductions = []TaxDeduction{}
	var heading, currency, sum string
	if _, err := pgx.ForEachRow(rows, []any{&heading, &currency, &sum}, func() error {
		m, ok, err := taxParse(sum, currency)
		if ok {
			deductions = append(deductions, TaxDeduction{Code: taxCode(heading), Heading: heading, Total: m})
		} else if err == nil {
			outOfRange = append(outOfRange, currency)
		}
		return err
	}); err != nil {
		return nil, nil, err
	}
	expected, over, err := s.taxExpected(ctx, tx, start, upTo, accounts, categories["health"])
	if err != nil {
		return nil, nil, err
	}
	if deductions, err = withExpected(deductions, expected); err != nil {
		return nil, nil, err
	}
	return deductions, append(outOfRange, over...), nil
}
