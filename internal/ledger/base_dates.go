package ledger

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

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

// day is today as a Date.
func (s *Service) day(ctx context.Context, tx pgx.Tx) (Date, error) {
	t, err := s.today(ctx, tx)
	return Date(t.Format(time.DateOnly)), err
}

func addDays(d Date, n int) Date {
	t, err := time.Parse(time.DateOnly, string(d))
	if err != nil {
		return d
	}
	return Date(t.AddDate(0, 0, n).Format(time.DateOnly))
}

// addMonths keeps the day, or takes the last one of a month that is too short.
func addMonths(d time.Time, n int) time.Time {
	first := time.Date(d.Year(), d.Month()+time.Month(n), 1, 0, 0, 0, 0, time.UTC)
	return first.AddDate(0, 0, min(d.Day(), first.AddDate(0, 1, -1).Day())-1)
}

func apart(a, b int) int { return max(a-b, b-a) }
