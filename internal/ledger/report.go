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
		type key struct {
			currency string
			spent    bool
			top      uuid.UUID
		}
		parents, children := map[key]ReportRow{}, map[key][]ReportRow{}
		bad := map[string]bool{}
		var currency, name, total string
		var spent, isWhole bool
		var topID, subID *uuid.UUID
		var n int
		_, err = pgx.ForEachRow(rows, []any{&currency, &spent, &topID, &subID, &isWhole, &name, &n, &total}, func() error {
			m, err := money.Parse(total, currency)
			if errors.Is(err, money.ErrAmount) {
				bad[currency] = true
				return nil
			}
			if err != nil {
				return err
			}
			k := key{currency: currency, spent: spent}
			if topID != nil {
				k.top = *topID
			}
			if isWhole {
				parents[k] = ReportRow{ID: clone(topID), Name: name, Total: m, Count: n}
			} else if subID != nil {
				children[k] = append(children[k], ReportRow{ID: clone(subID), Name: name, Total: m, Count: n, Direct: *subID == k.top})
			}
			return nil
		})
		if err != nil {
			return err
		}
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
				sum := new(apd.Decimal)
				for _, row := range section.Rows {
					if _, err := apd.BaseContext.WithPrecision(38).Add(sum, sum, &row.Total.Amount); err != nil {
						return err
					}
				}
				section.Total, err = money.Parse(sum.Text('f'), currency)
				if errors.Is(err, money.ErrAmount) {
					bad[currency] = true
				} else if err != nil {
					return err
				}
			}
			if !bad[currency] {
				out.Currencies = append(out.Currencies, report)
			}
		}
		out.OutOfRange = slices.Sorted(maps.Keys(bad))
		return nil
	})
	return out, err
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
// Account alone.
type NetWorthQuery struct {
	From, To Date
	Step     string
	Account  *uuid.UUID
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
	return " WHERE a.space_id = " + curSpace + " AND CASE WHEN " + id + " IS NULL THEN coalesce(v.in_total, true) ELSE a.id = " + id + " END"
}

// atRead keeps those of counted that the caller reads.
func (s *Service) atRead() string {
	if s.SkipAccessChecks {
		return ""
	}
	return " AND x.level >= 2"
}

// leftOut counts the accounts of the line seen at the balance level only, and open after day.
func leftOut(ctx context.Context, tx pgx.Tx, day time.Time, account *uuid.UUID) (n int, err error) {
	err = tx.QueryRow(ctx, "SELECT count(*)"+counted+scope(2)+" AND x.level = 1 AND (a.closed_at IS NULL OR "+
		closedOn+" > $1::date)", day, account).Scan(&n)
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
func (s *Service) securities(ctx context.Context, tx pgx.Tx, account *uuid.UUID) (map[uuid.UUID][2]string, map[uuid.UUID][]*held, error) {
	rows, err := tx.Query(ctx, "SELECT a.id, p.opening_date::text, coalesce("+closedOn+"::text, '')"+counted+
		" JOIN account_private p ON p.space_id = a.space_id AND p.account_id = a.id"+scope(1)+s.atRead()+" AND a.type = 'invest'", account)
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
	from, to, step := q.From, q.To, q.Step
	auto := step == "auto"
	if _, ok := stepDays[step]; !ok && stepMonths[step] == 0 && !auto {
		return out, invalid("step")
	}
	for _, d := range []struct {
		day   Date
		field string
	}{{from, "from"}, {to, "to"}} {
		if d.day != "" {
			if err := checkDate(string(d.day), d.field); err != nil {
				return out, err
			}
		}
	}
	out.Currencies = []NetWorthLine{}
	err = s.read(ctx, who, func(tx pgx.Tx) error {
		last, err := s.today(ctx, tx)
		if err != nil {
			return err
		}
		if to != "" {
			if day, _ := time.Parse(time.DateOnly, string(to)); day.Before(last) {
				last = day
			}
		}
		asked, cut := last, false
		if q.Account != nil {
			// The opening day answers only to who reads the account, with the Go check or without it.
			var closed string
			err := tx.QueryRow(ctx, "SELECT coalesce("+closedOn+"::text, '')"+counted+
				" JOIN account_private p ON p.space_id = a.space_id AND p.account_id = a.id"+scope(1)+s.atRead(), q.Account).Scan(&closed)
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			if err != nil {
				return err
			}
			if closed != "" {
				day, err := time.Parse(time.DateOnly, closed)
				if err != nil {
					return err
				}
				if day = day.AddDate(0, 0, -1); day.Before(last) {
					last, cut = day, true
				}
			}
		}

		var first time.Time
		if from != "" {
			first, _ = time.Parse(time.DateOnly, string(from))
			if first.After(asked) {
				return invalid("from")
			}
			if first.After(last) {
				return nil
			}
		} else if auto {
			err := tx.QueryRow(ctx, "SELECT coalesce(min(p.opening_date), $1::date)"+counted+
				" JOIN account_private p ON p.space_id = a.space_id AND p.account_id = a.id"+scope(2)+s.atRead(), last, q.Account).Scan(&first)
			if err != nil {
				return err
			}
			if first.After(last) {
				first = last
			}
		}
		if auto {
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
			return invalid("from")
		} else {
			days = backTo(first, last, short.days)
		}
		if out.LeftOut, err = leftOut(ctx, tx, days[0], q.Account); err != nil {
			return err
		}
		// Balances and the values of positions count what is dated up to tomorrow: with no day asked for,
		// the last step, still dated today, does too.
		upTo := days[len(days)-1].Format(time.DateOnly)
		if to == "" && !cut {
			day, err := s.latest(ctx, tx)
			if err != nil {
				return err
			}
			upTo = string(day)
		}
		rows, err := tx.Query(ctx, s.balances()+"SELECT currency, day::text, sum(balance)::text FROM o GROUP BY currency, day ORDER BY currency, day",
			days, upTo, q.Account)
		if err != nil {
			return err
		}
		// Money and values per currency and day.
		type point struct {
			sum      apdSum
			known    bool
			unpriced []string
		}
		points := map[string]map[string]*point{}
		at := func(currency, day string) *point {
			if points[currency] == nil {
				points[currency] = map[string]*point{}
			}
			p := points[currency][day]
			if p == nil {
				p = &point{}
				points[currency][day] = p
			}
			return p
		}
		lines, bad := map[string][]NetWorthPoint{}, map[string]bool{}
		var currency, day, sum string
		_, err = pgx.ForEachRow(rows, []any{&currency, &day, &sum}, func() error {
			d, _, err := apd.BaseContext.WithPrecision(38).NewFromString(sum)
			if err != nil {
				return err
			}
			x := at(currency, day)
			x.known = true
			x.sum.sum.Set(d)
			return nil
		})
		if err != nil {
			return err
		}

		// The positions of the same accounts, over the days each was open.
		open, of, err := s.securities(ctx, tx, q.Account)
		if err != nil {
			return err
		}
		texts := make([]string, len(days))
		for i, d := range days {
			texts[i] = d.Format(time.DateOnly)
		}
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
					if values[i] == nil {
						p := at(h.currency, day)
						p.unpriced = append(p.unpriced, h.name)
					} else {
						p := at(values[i].Currency, day)
						p.sum.add(*values[i])
						p.known = true
					}
				}
			}
		}
		for currency, byDay := range points {
			held := sortedKeys(byDay)
			for _, day := range texts {
				// A step between two figures on which no account was open is a point without one.
				if day < held[0] || day > held[len(held)-1] {
					continue
				}
				p := byDay[day]
				if p == nil {
					p = &point{}
				}
				var balance *money.Money
				if p.known {
					m, ok := p.sum.money(currency)
					if !ok {
						bad[currency] = true
						continue
					}
					balance = &m
				}
				slices.Sort(p.unpriced)
				lines[currency] = append(lines[currency], NetWorthPoint{Date(day), balance, p.unpriced})
			}
		}
		for _, currency := range slices.Sorted(maps.Keys(lines)) {
			if !bad[currency] {
				out.Currencies = append(out.Currencies, NetWorthLine{currency, lines[currency]})
			}
		}
		out.OutOfRange = slices.Sorted(maps.Keys(bad))
		return nil
	})
	return out, err
}
