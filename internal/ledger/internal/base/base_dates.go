package base

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/jackc/pgx/v5"
)

// Today is the day it is in the time zone of the space, as a time at midnight UTC; Day gives it as a Date.
func (s *DB) Today(ctx context.Context, tx pgx.Tx) (time.Time, error) {
	var zone string
	if err := tx.QueryRow(ctx, "SELECT timezone FROM space WHERE id = "+CurSpace).Scan(&zone); err != nil {
		if errors.Is(err, pgx.ErrNoRows) { // not a member
			err = terms.ErrNotFound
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

// StepMonths are the long steps and their length in months.
var StepMonths = map[string]int{"month": 1, "quarter": 3, "year": 12}

// StepDays are the short steps, counted back from the last day, and how many of them reach a month or a
// year back when nobody says from when.
var StepDays = map[string]struct{ Days, Back int }{"day": {1, 30}, "week": {7, 52}}

// MaxShort keeps a daily history from being asked over a century.
const MaxShort = 400

// BackTo are the days from to back to from, days apart, oldest first.
func BackTo(from, to time.Time, days int) (out []time.Time) {
	for d := to; !d.Before(from); d = d.AddDate(0, 0, -days) {
		out = append(out, d)
	}
	slices.Reverse(out)
	return out
}

// Finest is the shortest step whose points from first to last fit in MaxShort, quarters at worst.
func Finest(first, last time.Time) string {
	switch {
	case last.Sub(first) < MaxShort*24*time.Hour:
		return "day"
	case last.Sub(first) < MaxShort*7*24*time.Hour:
		return "week"
	case len(Ends(first, last, 1)) <= MaxShort:
		return "month"
	}
	return "quarter"
}

// Ends are the last days of the steps from the one that holds from, the last being to itself.
func Ends(from, to time.Time, months int) (days []time.Time) {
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

// Day is Today as a terms.Date.
func (s *DB) Day(ctx context.Context, tx pgx.Tx) (terms.Date, error) {
	t, err := s.Today(ctx, tx)
	return terms.Date(t.Format(time.DateOnly)), err
}

// AddDays is d moved by n days, or d itself when it is not a date.
func AddDays(d terms.Date, n int) terms.Date {
	t, err := time.Parse(time.DateOnly, string(d))
	if err != nil {
		return d
	}
	return terms.Date(t.AddDate(0, 0, n).Format(time.DateOnly))
}

// AddMonths keeps the day, or takes the last one of a month that is too short.
func AddMonths(d time.Time, n int) time.Time {
	first := time.Date(d.Year(), d.Month()+time.Month(n), 1, 0, 0, 0, 0, time.UTC)
	return first.AddDate(0, 0, min(d.Day(), first.AddDate(0, 1, -1).Day())-1)
}

// Apart is the distance between two numbers.
func Apart(a, b int) int { return max(a-b, b-a) }
