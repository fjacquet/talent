package ledger

import (
	"context"
	"slices"
	"strconv"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// The year on one page (version 0.8). Every figure is that of Summary, Spending or NetWorth, so that none
// differs from the page it comes from.

const yearPayees = 5

// YearAccount is an account that the year names.
type YearAccount struct {
	ID     uuid.UUID `json:"id"`
	Name   string    `json:"name"`
	Opened Date      `json:"opened_on"`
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
	Provisional bool    `json:"provisional"`
	Day         Date    `json:"day"`
	Years       []int   `json:"years"`
	Flows       Summary `json:"flows"`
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

// Year reports the year asked for, 0 being the current one, in January and February the one before.
func (s *Service) Year(ctx context.Context, who store.Who, year int) (out YearReport, err error) {
	var today time.Time
	complete := false
	out.Pension, out.Started, out.BeforeStarted = []YearPension{}, []YearAccount{}, []YearAccount{}
	err = s.read(ctx, who, func(tx pgx.Tx) error {
		if today, err = s.today(ctx, tx); err != nil {
			return err
		}
		// The opening day answers only to who reads the account.
		rows, err := tx.Query(ctx, "SELECT a.id, a.name, p.opening_date::text, "+inTotal+", a.pension IS NOT NULL"+counted+
			" JOIN account_private p ON p.space_id = a.space_id AND p.account_id = a.id WHERE a.space_id = "+curSpace+
			s.atRead()+" ORDER BY a.name, a.id")
		if err != nil {
			return err
		}
		var accounts, all []YearAccount
		var pension []uuid.UUID
		var a YearAccount
		var total, retirement bool
		first := today.Year()
		if _, err := pgx.ForEachRow(rows, []any{&a.ID, &a.Name, &a.Opened, &total, &retirement}, func() error {
			opened, err := time.Parse(time.DateOnly, string(a.Opened))
			if err != nil {
				return err
			}
			first = min(first, opened.Year())
			all = append(all, a)
			if total || retirement {
				accounts = append(accounts, a)
			}
			if retirement && !total {
				pension = append(pension, a.ID)
			}
			return nil
		}); err != nil {
			return err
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
		for y := first; y <= today.Year(); y++ {
			out.Years = append(out.Years, y)
		}
		// The year before is whole when an account was open on its first day.
		firstDay := Date(strconv.Itoa(year-1) + "-01-01")
		rows, err = tx.Query(ctx, "SELECT EXISTS (SELECT"+counted+
			" JOIN account_private p ON p.space_id = a.space_id AND p.account_id = a.id WHERE a.space_id = "+curSpace+
			s.atRead()+" AND p.opening_date <= $1::text::date)", string(firstDay))
		if err != nil {
			return err
		}
		if complete, err = pgx.CollectExactlyOneRow(rows, pgx.RowTo[bool]); err != nil {
			return err
		}
		prefix := strconv.Itoa(year)
		for _, a := range accounts {
			if string(a.Opened)[:4] == prefix && string(a.Opened) <= today.Format(time.DateOnly) {
				out.Started = append(out.Started, a)
			}
		}
		for _, a := range all {
			if complete && a.Opened > firstDay && string(a.Opened) < prefix {
				out.BeforeStarted = append(out.BeforeStarted, a)
			}
		}
		for _, id := range pension {
			i := slices.IndexFunc(accounts, func(a YearAccount) bool { return a.ID == id })
			out.Pension = append(out.Pension, YearPension{ID: id, Name: accounts[i].Name})
		}
		return nil
	})
	if err != nil {
		return out, err
	}

	out.Year, out.Provisional = year, year == today.Year()
	span := func(y int) (Date, Date) {
		return Date(strconv.Itoa(y) + "-01-01"), Date(strconv.Itoa(y) + "-12-31")
	}
	from, to := span(year)
	eve := Date(strconv.Itoa(year-1) + "-12-31")
	out.Day = to
	// As the net worth page asks them: with no day asked for, what is dated up to tomorrow counts.
	end := NetWorthQuery{From: to, To: to, Step: "day"}
	if out.Provisional {
		out.Day = day2date(today)
		end = NetWorthQuery{From: out.Day, Step: "day"}
	}
	if out.Flows, err = s.Summary(ctx, who, from, to); err != nil {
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
	for i := range out.Payees.Currencies {
		c := &out.Payees.Currencies[i]
		rows := slices.DeleteFunc(c.Spent.Rows, func(r ReportRow) bool { return r.ID == nil || r.Total.Amount.Sign() <= 0 })
		c.Spent.Rows = rows[:min(yearPayees, len(rows))]
		c.Received.Rows = []ReportRow{}
	}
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
