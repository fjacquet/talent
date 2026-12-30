package reports

import (
	"context"
	"slices"
	"strconv"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/budgets"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// The year on one page (version 0.8). Every figure is that of Summary, Spending or NetWorth, so that none
// differs from the page it comes from.

const yearPayees = 5

// YearAccount is an account that the year names.
type YearAccount struct {
	ID     uuid.UUID  `json:"id"`
	Name   string     `json:"name"`
	Opened terms.Date `json:"opened_on"`
}

// YearPension is a pension account left out of the total, at both ends of the year.
type YearPension struct {
	ID    uuid.UUID      `json:"id"`
	Name  string         `json:"name"`
	Start NetWorthReport `json:"start"`
	End   NetWorthReport `json:"end"`
}

// YearReport is one year of what the caller reads.
type YearReport struct {
	Year int `json:"year"`
	// Provisional: the year is not over, and Day is today.
	Provisional bool            `json:"provisional"`
	Day         terms.Date      `json:"day"`
	Years       []int           `json:"years"`
	Flows       entries.Summary `json:"flows"`
	// Categories is the year by category; Before, the year before, absent when the books do not hold the
	// whole of it.
	Categories SpendingReport  `json:"categories"`
	Before     *SpendingReport `json:"before,omitempty"`
	// Payees has the largest spending payees alone.
	Payees SpendingReport `json:"payees"`
	// WorthStart is the net worth at the end of the year before, WorthEnd at the end of Day.
	WorthStart NetWorthReport `json:"worth_start"`
	WorthEnd   NetWorthReport `json:"worth_end"`
	Pension    []YearPension  `json:"pension"`
	// Started are the accounts opened during the year: they raise the net worth.
	Started []YearAccount `json:"started"`
	// BeforeStarted are those opened during the year before: Before lacks what they held until then.
	BeforeStarted []YearAccount `json:"before_started"`
}

// yearAccount is an account that the caller reads, as the year sorts it: in the total of the net worth,
// for retirement, both or neither.
type yearAccount struct {
	YearAccount
	total, retirement bool
}

// chooseYear gives the year to report, asked 0 being none, and the years there are: from that of the
// first account opened to that of today.
func chooseYear(accounts []yearAccount, asked int, today time.Time) (year int, years []int, err error) {
	first := today.Year()
	for _, a := range accounts {
		opened, err := time.Parse(time.DateOnly, string(a.Opened))
		if err != nil {
			return 0, nil, err
		}
		first = min(first, opened.Year())
	}
	year = asked
	if year == 0 {
		year = today.Year()
		if today.Month() <= time.February && year > first {
			year--
		}
	}
	if year < first || year > today.Year() {
		return 0, nil, base.Invalid("year")
	}
	for y := first; y <= today.Year(); y++ {
		years = append(years, y)
	}
	return year, years, nil
}

// named gives the accounts that the report names: those opened in the year, those opened the year before
// when that one is whole, and the pensions left out of the total. None is an empty list.
func named(accounts []yearAccount, year int, today time.Time, complete bool) (started, before []YearAccount, pensions []YearPension) {
	started, before, pensions = []YearAccount{}, []YearAccount{}, []YearPension{}
	prefix, firstDay := strconv.Itoa(year), terms.Date(strconv.Itoa(year-1)+"-01-01")
	for _, a := range accounts {
		if (a.total || a.retirement) && string(a.Opened)[:4] == prefix && string(a.Opened) <= today.Format(time.DateOnly) {
			started = append(started, a.YearAccount)
		}
		if complete && a.Opened > firstDay && string(a.Opened) < prefix {
			before = append(before, a.YearAccount)
		}
		if a.retirement && !a.total {
			pensions = append(pensions, YearPension{ID: a.ID, Name: a.Name})
		}
	}
	return started, before, pensions
}

// topPayees is r with, in each currency, the n payees spent most with alone: no row without a payee,
// nothing received.
func topPayees(r SpendingReport, n int) SpendingReport {
	r.Currencies = slices.Clone(r.Currencies)
	for i := range r.Currencies {
		c := &r.Currencies[i]
		rows := slices.DeleteFunc(slices.Clone(c.Spent.Rows), func(r ReportRow) bool { return r.ID == nil || r.Total.Amount.Sign() <= 0 })
		c.Spent.Rows = rows[:min(n, len(rows))]
		c.Received.Rows = []ReportRow{}
	}
	return r
}

// Year reports the year asked for, 0 being the current one, in January and February the one before.
// It is computed from what the caller reads, so two people may see two figures.
func (s *Service) Year(ctx context.Context, who store.Who, year int) (out YearReport, err error) {
	var today time.Time
	complete := false
	out.Pension, out.Started, out.BeforeStarted = []YearPension{}, []YearAccount{}, []YearAccount{}
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		if today, err = s.db.Today(ctx, tx); err != nil {
			return err
		}
		// The opening day answers only to who reads the account.
		rows, err := tx.Query(ctx, "SELECT a.id, a.name, p.opening_date::text, "+accounts.InTotal+", a.pension IS NOT NULL"+base.Counted+
			" JOIN account_private p ON p.space_id = a.space_id AND p.account_id = a.id WHERE a.space_id = "+base.CurSpace+
			s.db.AtRead()+" ORDER BY a.name, a.id")
		if err != nil {
			return err
		}
		var accounts []yearAccount
		var a yearAccount
		if _, err := pgx.ForEachRow(rows, []any{&a.ID, &a.Name, &a.Opened, &a.total, &a.retirement}, func() error {
			accounts = append(accounts, a)
			return nil
		}); err != nil {
			return err
		}
		if year, out.Years, err = chooseYear(accounts, year, today); err != nil {
			return err
		}
		// The year before is whole when an account was open on its first day.
		firstDay := terms.Date(strconv.Itoa(year-1) + "-01-01")
		rows, err = tx.Query(ctx, "SELECT EXISTS (SELECT"+base.Counted+
			" JOIN account_private p ON p.space_id = a.space_id AND p.account_id = a.id WHERE a.space_id = "+base.CurSpace+
			s.db.AtRead()+" AND p.opening_date <= $1::text::date)", string(firstDay))
		if err != nil {
			return err
		}
		if complete, err = pgx.CollectExactlyOneRow(rows, pgx.RowTo[bool]); err != nil {
			return err
		}
		out.Started, out.BeforeStarted, out.Pension = named(accounts, year, today, complete)
		return nil
	})
	if err != nil {
		return out, err
	}

	out.Year, out.Provisional = year, year == today.Year()
	span := func(y int) (terms.Date, terms.Date) {
		return terms.Date(strconv.Itoa(y) + "-01-01"), terms.Date(strconv.Itoa(y) + "-12-31")
	}
	from, to := span(year)
	eve := terms.Date(strconv.Itoa(year-1) + "-12-31")
	out.Day = to
	// As the net worth page asks them: with no day asked for, what is dated up to tomorrow counts.
	end := NetWorthQuery{From: to, To: to, Step: "day"}
	if out.Provisional {
		out.Day = budgets.DateOf(today)
		end = NetWorthQuery{From: out.Day, Step: "day"}
	}
	if out.Flows, err = s.entries.Summary(ctx, who, from, to); err != nil {
		return out, err
	}
	if out.Categories, err = s.Spending(ctx, who, SpendingQuery{From: from, To: to, By: "category"}); err != nil {
		return out, err
	}
	if complete {
		start, last := span(year - 1)
		before, err := s.Spending(ctx, who, SpendingQuery{From: start, To: last, By: "category"})
		if err != nil {
			return out, err
		}
		out.Before = &before
	}
	if out.Payees, err = s.Spending(ctx, who, SpendingQuery{From: from, To: to, By: "payee"}); err != nil {
		return out, err
	}
	out.Payees = topPayees(out.Payees, yearPayees)
	start := NetWorthQuery{From: eve, To: eve, Step: "day"}
	if out.WorthStart, err = s.NetWorth(ctx, who, start); err != nil {
		return out, err
	}
	if out.WorthEnd, err = s.NetWorth(ctx, who, end); err != nil {
		return out, err
	}
	for i := range out.Pension {
		p := &out.Pension[i]
		start.Account, end.Account = &p.ID, &p.ID
		if p.Start, err = s.NetWorth(ctx, who, start); err != nil {
			return out, err
		}
		if p.End, err = s.NetWorth(ctx, who, end); err != nil {
			return out, err
		}
	}
	return out, nil
}
