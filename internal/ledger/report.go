package ledger

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"strconv"
	"time"
	"uuid"

	"github.com/cockroachdb/apd/v3"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// The reports: what was spent and received, by what, and what the accounts were worth over time.

// spentSide says on which side a category line s is, c being its category (grand-livre.md). A category
// of one sense keeps its lines on its side; for "both" and no category the sign decides, and refund
// reverses it.
const spentSide = "CASE c.sense WHEN 'expense' THEN true WHEN 'income' THEN false ELSE (s.amount < 0) <> s.refund END"

// SpendingQuery selects the posted lines of a report and says how to group them.
type SpendingQuery struct {
	From, To Date
	// By is "category", "payee" or "account".
	By string
	// Category takes its subcategories with it.
	Account, Category *uuid.UUID
	// Among keeps the lines of these accounts only; empty, all.
	Among []uuid.UUID
}

// ReportRow is one category, payee or account; without an id, what has none.
type ReportRow struct {
	ID    *uuid.UUID  `json:"id"`
	Name  string      `json:"name"`
	Total money.Money `json:"total"`
	// Count is of the operations with a line in the row.
	Count int `json:"count"`
	// Children of a category whose subcategories have lines; Direct is the one of its own lines.
	Children []ReportRow `json:"children,omitempty"`
	Direct   bool        `json:"direct,omitempty"`
	// Alias says that ID is that of an alias, and Children the payees it takes.
	Alias bool `json:"alias,omitempty"`
}

// Section is what was spent, or received: the rows by size and their sum.
type Section struct {
	Total money.Money `json:"total"`
	Rows  []ReportRow `json:"rows"`
}

// CurrencyReport holds the two sections of one currency.
type CurrencyReport struct {
	Currency string  `json:"currency"`
	Spent    Section `json:"spent"`
	Received Section `json:"received"`
}

// SpendingReport is per currency; one with a figure that no amount can hold is only named.
type SpendingReport struct {
	Currencies []CurrencyReport `json:"currencies"`
	OutOfRange []string         `json:"out_of_range,omitempty"`
}

// Spending reports the posted category lines of the accounts the caller reads. Its totals are those of
// Summary for the same dates.
func (s *Service) Spending(ctx context.Context, who store.Who, q SpendingQuery) (out SpendingReport, err error) {
	var top, sub, table string
	switch q.By {
	case "category":
		top, sub, table = "coalesce(c.parent_id, c.id)", "c.id", "category"
	case "payee":
		top, table = "o.payee_id", "payee"
	case "account":
		top, table = "o.account_id", "account"
	default:
		return out, invalid("by")
	}
	w, err := s.selection(q.From, q.To)
	if err != nil {
		return out, err
	}
	if q.Account != nil {
		w.add("o.account_id = ?", *q.Account)
	}
	if len(q.Among) > 0 {
		w.add("o.account_id = ANY(?)", q.Among)
	}
	if q.Category != nil {
		w.add("(c.id = ? OR c.parent_id = ?)", *q.Category)
	}
	// With two levels, the database adds up each parent too: an operation split between two of its
	// children counts once.
	columns, groups := top+" AS top, NULL::uuid AS sub", "currency, spent, top"
	whole := "1"
	if sub != "" {
		columns, groups = top+" AS top, "+sub+" AS sub", "GROUPING SETS ((currency, spent, top), (currency, spent, top, sub))"
		whole = "grouping(sub)"
	}

	out.Currencies = []CurrencyReport{}
	err = s.read(ctx, who, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `WITH l AS (SELECT o.currency, x.spent, `+columns+`, o.id, s.amount
			FROM operation o
			JOIN split s ON s.space_id = o.space_id AND s.operation_id = o.id AND s.kind = 'category' AND NOT s.excluded
			LEFT JOIN category c ON c.space_id = s.space_id AND c.id = s.category_id
			CROSS JOIN LATERAL (SELECT `+spentSide+` AS spent) x
			WHERE o.state = 'posted' AND `+w.sql.String()+`),
			g AS (SELECT currency, spent, top, `+map[bool]string{true: "NULL::uuid", false: "sub"}[sub == ""]+` AS sub, `+whole+` = 1 AS whole,
			  count(DISTINCT id) AS n, CASE WHEN spent THEN -sum(amount) ELSE sum(amount) END AS total
			  FROM l GROUP BY `+groups+`)
			SELECT g.currency, g.spent, g.top, g.sub, g.whole, coalesce(t.name, ''), g.n, g.total::text
			FROM g LEFT JOIN `+table+` t ON t.space_id = `+curSpace+` AND t.id = CASE WHEN g.whole THEN g.top ELSE g.sub END`, w.args...)
		if err != nil {
			return err
		}
		var read []spendingRow
		var row spendingRow
		if _, err := pgx.ForEachRow(rows, []any{&row.currency, &row.spent, &row.top, &row.sub, &row.whole, &row.name, &row.n, &row.total}, func() error {
			kept := row
			kept.top, kept.sub = clone(row.top), clone(row.sub)
			read = append(read, kept)
			return nil
		}); err != nil {
			return err
		}
		parents, children, bad, err := grouped(read)
		if err != nil {
			return err
		}
		if q.By == "payee" {
			list, err := loadAliases(ctx, tx)
			if err != nil {
				return err
			}
			parents, children = underAliases(parents, byStart(list), bad)
		}
		out.Currencies, out.OutOfRange = spendingSections(parents, children, bad)
		return nil
	})
	return out, err
}

// spendingKey is one row of a section: its currency, its side and the category, payee or account.
type spendingKey struct {
	currency string
	spent    bool
	top      uuid.UUID
}

// spendingRow is a sum as the database gives it: of a whole category, payee or account, or of one
// subcategory of it.
type spendingRow struct {
	currency, name, total string
	spent, whole          bool
	top, sub              *uuid.UUID
	n                     int
}

// grouped files the rows with the parents or their children; a sum that no amount can hold names its
// currency in bad.
func grouped(rows []spendingRow) (parents map[spendingKey]ReportRow, children map[spendingKey][]ReportRow, bad map[string]bool, err error) {
	parents, children, bad = map[spendingKey]ReportRow{}, map[spendingKey][]ReportRow{}, map[string]bool{}
	for _, r := range rows {
		m, err := money.Parse(r.total, r.currency)
		if errors.Is(err, money.ErrAmount) {
			bad[r.currency] = true
			continue
		}
		if err != nil {
			return nil, nil, nil, err
		}
		k := spendingKey{currency: r.currency, spent: r.spent}
		if r.top != nil {
			k.top = *r.top
		}
		if r.whole {
			parents[k] = ReportRow{ID: r.top, Name: r.name, Total: m, Count: r.n}
		} else if r.sub != nil {
			children[k] = append(children[k], ReportRow{ID: r.sub, Name: r.name, Total: m, Count: r.n, Direct: *r.sub == k.top})
		}
	}
	return parents, children, bad, nil
}

// spendingSections puts the rows in the two sections of each currency, and names apart the currencies of
// bad and those whose total no amount can hold.
func spendingSections(parents map[spendingKey]ReportRow, children map[spendingKey][]ReportRow, bad map[string]bool) ([]CurrencyReport, []string) {
	currencies := []CurrencyReport{}
	sections := map[string]*[2][]ReportRow{}
	for k, row := range parents {
		// A parent with lines of its own alone needs no breakdown.
		if c := children[k]; len(c) > 1 || len(c) == 1 && !c[0].Direct {
			slices.SortFunc(c, bySize)
			row.Children = c
		}
		if sections[k.currency] == nil {
			sections[k.currency] = &[2][]ReportRow{{}, {}}
		}
		side := 1
		if k.spent {
			side = 0
		}
		sections[k.currency][side] = append(sections[k.currency][side], row)
	}
	for _, currency := range slices.Sorted(maps.Keys(sections)) {
		report := CurrencyReport{Currency: currency}
		for side, section := range []*Section{&report.Spent, &report.Received} {
			section.Rows = sections[currency][side]
			slices.SortFunc(section.Rows, bySize)
			var total apdSum
			for _, row := range section.Rows {
				total.add(row.Total)
			}
			var fits bool
			if section.Total, fits = total.money(currency); !fits {
				bad[currency] = true
			}
		}
		if !bad[currency] {
			currencies = append(currencies, report)
		}
	}
	return currencies, slices.Sorted(maps.Keys(bad))
}

// clone keeps an id that the next row would overwrite.
func clone(id *uuid.UUID) *uuid.UUID {
	if id == nil {
		return nil
	}
	c := *id
	return &c
}

// bySize puts the largest first, then by name.
func bySize(a, b ReportRow) int {
	return cmp.Or(b.Total.Amount.Cmp(&a.Total.Amount), cmp.Compare(a.Name, b.Name),
		cmp.Compare(strconv.FormatBool(a.Direct), strconv.FormatBool(b.Direct)))
}

// NetWorthPoint is the balance at the end of a day.
type NetWorthPoint struct {
	Date Date `json:"date"`
	// Balance is absent when nothing of the currency is known: positions without any price, and no money.
	Balance *money.Money `json:"balance,omitempty"`
	// Securities is the part of Balance made of positions: absent when none is valued on that day.
	Securities *money.Money `json:"securities,omitempty"`
	// Unpriced names the holdings that the figure lacks on that day.
	Unpriced []string `json:"unpriced,omitempty"`
}

// NetWorthLine is the history of one currency.
type NetWorthLine struct {
	Currency string          `json:"currency"`
	Points   []NetWorthPoint `json:"points"`
}

// NetWorthReport says in LeftOut how many of the accounts the caller sees have no history for them.
type NetWorthReport struct {
	Currencies []NetWorthLine `json:"currencies"`
	OutOfRange []string       `json:"out_of_range,omitempty"`
	LeftOut    int            `json:"left_out"`
}

// today is the day it is in the time zone of the space.
func (s *Service) today(ctx context.Context, tx pgx.Tx) (time.Time, error) {
	var zone string
	if err := tx.QueryRow(ctx, "SELECT timezone FROM space WHERE id = "+curSpace).Scan(&zone); err != nil {
		if errors.Is(err, pgx.ErrNoRows) { // not a member
			err = ErrNotFound
		}
		return time.Time{}, err
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return time.Time{}, err
	}
	y, m, d := s.now().In(loc).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC), nil
}

var stepMonths = map[string]int{"month": 1, "quarter": 3, "year": 12}

// stepDays are the short steps, counted back from the last day, and how many of them reach a month or a
// year back when nobody says from when.
var stepDays = map[string]struct{ days, back int }{"day": {1, 30}, "week": {7, 52}}

// maxShort keeps a daily history from being asked over a century.
const maxShort = 400

// backTo are the days from to back to from, days apart, oldest first.
func backTo(from, to time.Time, days int) (out []time.Time) {
	for d := to; !d.Before(from); d = d.AddDate(0, 0, -days) {
		out = append(out, d)
	}
	slices.Reverse(out)
	return out
}

// finest is the shortest step whose points from first to last fit in maxShort, quarters at worst.
func finest(first, last time.Time) string {
	switch {
	case last.Sub(first) < maxShort*24*time.Hour:
		return "day"
	case last.Sub(first) < maxShort*7*24*time.Hour:
		return "week"
	case len(ends(first, last, 1)) <= maxShort:
		return "month"
	}
	return "quarter"
}

// ends are the last days of the steps from the one that holds from, the last being to itself.
func ends(from, to time.Time, months int) (days []time.Time) {
	first := time.Date(from.Year(), from.Month()-time.Month((int(from.Month())-1)%months), 1, 0, 0, 0, 0, time.UTC)
	for {
		first = first.AddDate(0, months, 0)
		end := first.AddDate(0, 0, -1)
		if !end.Before(to) {
			return append(days, to)
		}
		days = append(days, end)
	}
}

// NetWorthQuery asks the history from From to To by Step: of the accounts counted in the total, or of
// Account alone. With Securities it is the value of the positions alone, of every account of securities,
// in the total or not; Account does not go with it.
type NetWorthQuery struct {
	From, To   Date
	Step       string
	Account    *uuid.UUID
	Securities bool
}

// The day an account was closed, in the space's time zone.
const closedOn = "(a.closed_at AT TIME ZONE (SELECT timezone FROM space WHERE id = " + curSpace + "))::date"

// counted are the accounts the caller sees, with their level x and their view v of each.
const counted = ` FROM account a
	JOIN account_access x ON x.space_id = a.space_id AND x.account_id = a.id AND x.user_id = ` + curUser + `
	LEFT JOIN account_view v ON v.space_id = a.space_id AND v.account_id = a.id AND v.user_id = ` + curUser

// scope keeps the accounts of a line of the net worth: the one asked for, whose id is then the
// parameter n, else those in the total.
func scope(n int) string {
	id := "$" + strconv.Itoa(n) + "::uuid"
	return " WHERE a.space_id = " + curSpace + " AND CASE WHEN " + id + " IS NULL THEN " + inTotal + " ELSE a.id = " + id + " END"
}

// scope is that of the lines asked for, q.Account being the parameter n: with Securities, null there, it is
// every account of securities.
func (q NetWorthQuery) scope(n int) string {
	if q.Securities {
		return " WHERE a.space_id = " + curSpace + " AND a.type = 'invest' AND $" + strconv.Itoa(n) + "::uuid IS NULL"
	}
	return scope(n)
}

// atRead keeps those of counted that the caller reads.
func (s *Service) atRead() string {
	if s.SkipAccessChecks {
		return ""
	}
	return " AND x.level >= 2"
}

// leftOut counts the accounts of the line seen at the balance level only, and open after day.
func leftOut(ctx context.Context, tx pgx.Tx, day time.Time, q NetWorthQuery) (n int, err error) {
	err = tx.QueryRow(ctx, "SELECT count(*)"+counted+q.scope(2)+" AND x.level = 1 AND (a.closed_at IS NULL OR "+
		closedOn+" > $1::date)", day, q.Account).Scan(&n)
	return n, err
}

// balances begins a query of the money of the accounts of the line, $3 naming one of them, at the end of
// each of the days $1, the last taking what is dated up to $2. It selects from o: one row per account
// and day k on which the account was open. Each operation is added once, to the first step that ends on
// or after its day. The days go as dates: text would be parsed again for each operation.
// account_private answers only to who reads the account.
func (s *Service) balances() string { return s.balancesOf(scope(3)) }

// balancesOf is balances over the accounts that the condition keeps, with its parameter $3.
func (s *Service) balancesOf(condition string) string {
	return `WITH a AS (SELECT a.id, a.currency, p.opening_balance, p.opening_date, ` + closedOn + ` AS closed_on` +
		counted + ` JOIN account_private p ON p.space_id = a.space_id AND p.account_id = a.id` + condition + s.atRead() + `),
	m AS MATERIALIZED (SELECT o.account_id,
	  least(width_bucket(o.op_date - 1, $1::date[]) + 1, cardinality($1::date[])) AS k, sum(o.amount) AS amount
	  FROM operation o WHERE o.space_id = ` + curSpace + s.readable("o") + ` AND o.state = 'posted'
	  AND o.op_date <= $2::date GROUP BY 1, 2),
	b AS (SELECT a.id, a.currency, a.opening_balance, a.opening_date, a.closed_on, d.day, d.k,
	  a.opening_balance + coalesce(sum(m.amount) OVER (PARTITION BY a.id ORDER BY d.k), 0) AS balance
	  FROM a CROSS JOIN unnest($1::date[]) WITH ORDINALITY d(day, k)
	  LEFT JOIN m ON m.account_id = a.id AND m.k = d.k),
	o AS (SELECT * FROM b WHERE opening_date <= CASE WHEN k = cardinality($1::date[]) THEN $2::date ELSE day END
	  AND (closed_on IS NULL OR closed_on > day))
	`
}

// securities reads the accounts of securities of the line that the caller reads, with their opening day
// and their closing day, "" when open, and what their positions are computed from.
func (s *Service) securities(ctx context.Context, tx pgx.Tx, q NetWorthQuery) (map[uuid.UUID][2]string, map[uuid.UUID][]*held, error) {
	rows, err := tx.Query(ctx, "SELECT a.id, p.opening_date::text, coalesce("+closedOn+"::text, '')"+counted+
		" JOIN account_private p ON p.space_id = a.space_id AND p.account_id = a.id"+q.scope(1)+s.atRead()+" AND a.type = 'invest'", q.Account)
	if err != nil {
		return nil, nil, err
	}
	open := map[uuid.UUID][2]string{}
	var id uuid.UUID
	var opened, closed string
	if _, err := pgx.ForEachRow(rows, []any{&id, &opened, &closed}, func() error {
		open[id] = [2]string{opened, closed}
		return nil
	}); err != nil {
		return nil, nil, err
	}
	of, err := s.facts(ctx, tx, slices.Collect(maps.Keys(open)))
	return open, of, err
}

// NetWorth gives, per currency, the balance at the end of each step of the accounts the caller reads
// and counts in the total, a closed one while it was open. The last point is To, at most today; To
// absent is today, and the last point then takes what is dated up to latest, as balances do. From absent the twelve steps that end there, a month of days or a year of weeks.
// The step "auto" is the finest that fits, From absent then being the first day any counted account was open.
// With an account it is that one alone, in the total or not, and ErrNotFound to who does not read it;
// closed, its steps end the day before its closing, and a From after that day finds nothing.
func (s *Service) NetWorth(ctx context.Context, who store.Who, q NetWorthQuery) (out NetWorthReport, err error) {
	if err := q.check(); err != nil {
		return out, err
	}
	out.Currencies = []NetWorthLine{}
	err = s.read(ctx, who, func(tx pgx.Tx) error {
		days, toNow, err := s.netWorthDays(ctx, tx, q)
		if err != nil || len(days) == 0 {
			return err
		}
		if out.LeftOut, err = leftOut(ctx, tx, days[0], q); err != nil {
			return err
		}
		// Balances and the values of positions count what is dated up to tomorrow: with no day asked for,
		// the last step, still dated today, does too.
		upTo := days[len(days)-1].Format(time.DateOnly)
		if toNow {
			day, err := s.latest(ctx, tx)
			if err != nil {
				return err
			}
			upTo = string(day)
		}
		var cash []cashSum
		if !q.Securities {
			if cash, err = s.cashSums(ctx, tx, days, upTo, q.Account); err != nil {
				return err
			}
		}
		texts := make([]string, len(days))
		for i, d := range days {
			texts[i] = d.Format(time.DateOnly)
		}
		// The positions of the same accounts, over the days each was open.
		open, of, err := s.securities(ctx, tx, q)
		if err != nil {
			return err
		}
		out.Currencies, out.OutOfRange = netWorthLines(netPointsOf(cash, valuations(of, open, texts, upTo), q.Securities), texts)
		return nil
	})
	return out, err
}

// check refuses an unknown step and a day that is not one, before anything is read.
func (q NetWorthQuery) check() error {
	from, to, step := q.From, q.To, q.Step
	if _, ok := stepDays[step]; !ok && stepMonths[step] == 0 && step != "auto" {
		return invalid("step")
	}
	if q.Securities && q.Account != nil {
		return invalid("securities")
	}
	for _, d := range []struct {
		day   Date
		field string
	}{{from, "from"}, {to, "to"}} {
		if d.day != "" {
			if err := checkDate(string(d.day), d.field); err != nil {
				return err
			}
		}
	}
	return nil
}

// netWorthDays gives the days that end the steps, none when From is after the last day of a closed
// account, and whether the last one also takes what is dated up to latest.
func (s *Service) netWorthDays(ctx context.Context, tx pgx.Tx, q NetWorthQuery) ([]time.Time, bool, error) {
	asked, last, cut, err := s.lastDay(ctx, tx, q.To, q.Account)
	if err != nil {
		return nil, false, err
	}
	first, err := s.firstDay(ctx, tx, q, asked, last)
	if err != nil || first.After(last) {
		return nil, false, err
	}
	days, err := stepsBetween(q.Step, first, last)
	return days, q.To == "" && !cut, err
}

// lastDay gives the day asked for, to or today at most, and the last day of the history: for a closed
// account the day before its closing, cut then saying that it is the earlier one.
func (s *Service) lastDay(ctx context.Context, tx pgx.Tx, to Date, account *uuid.UUID) (asked, last time.Time, cut bool, err error) {
	if last, err = s.today(ctx, tx); err != nil {
		return
	}
	if to != "" {
		if day, _ := time.Parse(time.DateOnly, string(to)); day.Before(last) {
			last = day
		}
	}
	asked = last
	if account != nil {
		// The opening day answers only to who reads the account, with the Go check or without it.
		var closed string
		err := tx.QueryRow(ctx, "SELECT coalesce("+closedOn+"::text, '')"+counted+
			" JOIN account_private p ON p.space_id = a.space_id AND p.account_id = a.id"+scope(1)+s.atRead(), account).Scan(&closed)
		if errors.Is(err, pgx.ErrNoRows) {
			return asked, last, false, ErrNotFound
		}
		if err != nil {
			return asked, last, false, err
		}
		if closed != "" {
			day, err := time.Parse(time.DateOnly, closed)
			if err != nil {
				return asked, last, false, err
			}
			if day = day.AddDate(0, 0, -1); day.Before(last) {
				last, cut = day, true
			}
		}
	}
	return asked, last, cut, nil
}

// firstDay gives From, which may not be after the day asked for; else, with the step "auto", the first
// day any account of the line was open; else zero.
func (s *Service) firstDay(ctx context.Context, tx pgx.Tx, q NetWorthQuery, asked, last time.Time) (first time.Time, err error) {
	if q.From != "" {
		first, _ = time.Parse(time.DateOnly, string(q.From))
		if first.After(asked) {
			return first, invalid("from")
		}
	} else if q.Step == "auto" {
		err := tx.QueryRow(ctx, "SELECT coalesce(min(p.opening_date), $1::date)"+counted+
			" JOIN account_private p ON p.space_id = a.space_id AND p.account_id = a.id"+q.scope(2)+s.atRead(), last, q.Account).Scan(&first)
		if err != nil {
			return first, err
		}
		if first.After(last) {
			first = last
		}
	}
	return first, nil
}

// stepsBetween gives the days that end the steps up to last; a zero first asks the usual length.
func stepsBetween(step string, first, last time.Time) ([]time.Time, error) {
	if step == "auto" {
		step = finest(first, last)
	}
	months, long := stepMonths[step]
	short := stepDays[step]
	if first.IsZero() {
		first = time.Date(last.Year(), last.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -11*months, 0)
		if !long {
			first = last.AddDate(0, 0, -short.days*short.back)
		}
	}
	var days []time.Time
	if long {
		days = ends(first, last, months)
	} else if last.Sub(first) >= time.Duration(maxShort*short.days)*24*time.Hour {
		return nil, invalid("from")
	} else {
		days = backTo(first, last, short.days)
	}
	return days, nil
}

// netPoint is the money and the values of one currency on one day.
type netPoint struct {
	sum      apdSum
	known    bool
	unpriced []string
	// securities is the part of sum made of positions, and valued says that there is one to tell.
	securities apdSum
	valued     bool
}

// netPoints are per currency and day.
type netPoints map[string]map[string]*netPoint

// at gives the point of the currency on the day, made if it is not there yet.
func (points netPoints) at(currency, day string) *netPoint {
	if points[currency] == nil {
		points[currency] = map[string]*netPoint{}
	}
	p := points[currency][day]
	if p == nil {
		p = &netPoint{}
		points[currency][day] = p
	}
	return p
}

// cashSum is the money of the accounts of the line in one currency at the end of one day.
type cashSum struct {
	currency, day string
	sum           *apd.Decimal
}

// cashSums reads the money of the accounts of the line at the end of each of the days.
func (s *Service) cashSums(ctx context.Context, tx pgx.Tx, days []time.Time, upTo string, account *uuid.UUID) ([]cashSum, error) {
	rows, err := tx.Query(ctx, s.balances()+"SELECT currency, day::text, sum(balance)::text FROM o GROUP BY currency, day ORDER BY currency, day",
		days, upTo, account)
	if err != nil {
		return nil, err
	}
	var out []cashSum
	var currency, day, sum string
	_, err = pgx.ForEachRow(rows, []any{&currency, &day, &sum}, func() error {
		d, _, err := exact.NewFromString(sum)
		if err != nil {
			return err
		}
		out = append(out, cashSum{currency, day, d})
		return nil
	})
	return out, err
}

// valuation is what a holding was worth at the end of a day; without a value it has no price, and
// currency is that of the holding.
type valuation struct {
	currency, day, name string
	value               *money.Money
}

// valuations gives what the holdings were worth on each day of texts on which their account, opened and
// closed as open says, was there; the last day takes what is dated up to upTo.
func valuations(of map[uuid.UUID][]*held, open map[uuid.UUID][2]string, texts []string, upTo string) (out []valuation) {
	// The day that each step takes things up to.
	until := slices.Clone(texts)
	until[len(until)-1] = upTo
	for account, holdings := range of {
		for _, h := range holdings {
			values, known := h.worth(until)
			for i, day := range texts {
				if !known[i] || until[i] < open[account][0] || open[account][1] != "" && open[account][1] <= day {
					continue
				}
				// A value is in the currency of its price, which may not be that of the holding.
				v := valuation{currency: h.currency, day: day, name: h.name, value: values[i]}
				if v.value != nil {
					v.currency = v.value.Currency
				}
				out = append(out, v)
			}
		}
	}
	return out
}

// netPointsOf makes the points of the money and the values. With securities alone there is no money,
// and the points have no part to tell.
func netPointsOf(cash []cashSum, held []valuation, securities bool) netPoints {
	points := netPoints{}
	for _, c := range cash {
		x := points.at(c.currency, c.day)
		x.known = true
		x.sum.sum.Set(c.sum)
	}
	for _, v := range held {
		p := points.at(v.currency, v.day)
		if v.value == nil {
			p.unpriced = append(p.unpriced, v.name)
			continue
		}
		p.sum.add(*v.value)
		p.known = true
		p.securities.add(*v.value)
		// Alone, the balance is that part already.
		p.valued = !securities
	}
	return points
}

// netWorthLines makes the line of each currency from its points, over the days of texts, and names apart
// the currencies with a figure that no amount can hold.
func netWorthLines(points netPoints, texts []string) ([]NetWorthLine, []string) {
	lines, bad := map[string][]NetWorthPoint{}, map[string]bool{}
	for currency, byDay := range points {
		held := sortedKeys(byDay)
		for _, day := range texts {
			// A step between two figures on which no account was open is a point without one.
			if day < held[0] || day > held[len(held)-1] {
				continue
			}
			p := byDay[day]
			if p == nil {
				p = &netPoint{}
			}
			point := NetWorthPoint{Date: Date(day)}
			for _, figure := range []struct {
				there bool
				sum   *apdSum
				into  **money.Money
			}{{p.known, &p.sum, &point.Balance}, {p.valued, &p.securities, &point.Securities}} {
				if !figure.there {
					continue
				}
				if m, ok := figure.sum.money(currency); ok {
					*figure.into = &m
				} else {
					bad[currency] = true
				}
			}
			slices.Sort(p.unpriced)
			point.Unpriced = p.unpriced
			lines[currency] = append(lines[currency], point)
		}
	}
	currencies := []NetWorthLine{}
	for _, currency := range slices.Sorted(maps.Keys(lines)) {
		if !bad[currency] {
			currencies = append(currencies, NetWorthLine{currency, lines[currency]})
		}
	}
	return currencies, slices.Sorted(maps.Keys(bad))
}
