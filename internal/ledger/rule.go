package ledger

import "time"

// Rule says on which civil days a series falls. Days carry no time zone, so a change of hour moves none.
type Rule struct {
	Every int    `json:"every"`
	Unit  string `json:"unit"`
	Start Date   `json:"start"`
	// Until is the last day it may fall on; Count, how often it falls. Neither: for ever.
	Until *Date `json:"until,omitempty"`
	Count int   `json:"count,omitempty"`
}

// nth is the day number k, counted from 0, always from the start: a short month moves no later one.
func (r Rule) nth(start time.Time, k int) time.Time {
	months := r.Every * k
	switch r.Unit {
	case "day":
		return start.AddDate(0, 0, r.Every*k)
	case "week":
		return start.AddDate(0, 0, 7*r.Every*k)
	case "year":
		months *= 12
	}
	first := time.Date(start.Year(), start.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, months, 0)
	return first.AddDate(0, 0, min(start.Day(), first.AddDate(0, 1, -1).Day())-1)
}

// interval is the length of one step, in days, roughly.
func (r Rule) interval() int {
	return r.Every * map[string]int{"day": 1, "week": 7, "month": 30, "year": 365}[r.Unit]
}

// takesOver reports that what old wrote on day is an occurrence of r too: on a day of r or a few days
// beside one, less than half a step of old.
func (r Rule) takesOver(day Date, old Rule) bool {
	near := min(7, (old.interval()-1)/2)
	return len(r.Days(addDays(day, -near), addDays(day, near))) > 0
}

// ended reports that no day of the rule is left on or after day.
func (r Rule) ended(day Date) bool {
	if r.Until != nil && *r.Until < day {
		return true
	}
	start, err := time.Parse(time.DateOnly, string(r.Start))
	return err == nil && r.Count > 0 && Date(r.nth(start, r.Count-1).Format(time.DateOnly)) < day
}

// Days lists the days of the rule from from to to, both included.
func (r Rule) Days(from, to Date) (days []Date) {
	start, err := time.Parse(time.DateOnly, string(r.Start))
	if err != nil || r.Every < 1 {
		return nil
	}
	for k := 0; r.Count == 0 || k < r.Count; k++ {
		t := r.nth(start, k)
		d := Date(t.Format(time.DateOnly))
		// The books end in 2200; past year 9999 the text would not order.
		if t.Year() > 2200 || d > to || r.Until != nil && d > *r.Until {
			break
		}
		if d >= from {
			days = append(days, d)
		}
	}
	return days
}
