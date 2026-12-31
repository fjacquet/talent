// Package rates reads the reference rates that the European Central Bank publishes each working day, and turns
// an amount into another currency at the rate of its day. Nothing of a family leaves: one public file is asked
// for, whole, the same for all.
package rates

import (
	"archive/zip"
	"bytes"
	"cmp"
	"encoding/csv"
	"errors"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/cockroachdb/apd/v3"
)

const (
	// maxOpened bounds the file once it is out of its archive: a quarter of a century of days is 2 MB.
	maxOpened = 8 << 20
	// stale is how many days a rate is good for: the longest holidays, and no more.
	stale = 10
)

var errFile = errors.New("rates: not the file of the European Central Bank")

// euros is what one euro was worth on a day.
type euros struct {
	day  string
	rate apd.Decimal
}

// Table is the rates of some days, by currency, oldest first. A nil Table knows none.
type Table struct{ of map[string][]euros }

// exact is wide enough for a balance and two rates.
var exact = apd.BaseContext.WithPrecision(60)

// Known reports that the table has rates of currency.
func (t *Table) Known(currency string) bool {
	return t != nil && (currency == "EUR" || len(t.of[currency]) > 0)
}

// good reports that the last rates serve for the day of now.
func (t *Table) good(now time.Time) bool {
	if t == nil {
		return false
	}
	day := now.UTC().Format(time.DateOnly)
	for currency := range t.of {
		if _, _, ok := t.at(currency, day); ok {
			return true
		}
	}
	return false
}

// at gives the rate of a day, or of the last day before it that has one, ten days earlier at most.
func (t *Table) at(currency, day string) (rate *apd.Decimal, on string, ok bool) {
	if currency == "EUR" {
		return apd.New(1, 0), "", t != nil
	}
	if t == nil {
		return nil, "", false
	}
	list := t.of[currency]
	i, found := slices.BinarySearchFunc(list, day, func(e euros, day string) int { return cmp.Compare(e.day, day) })
	if !found {
		i--
	}
	if i < 0 {
		return nil, "", false
	}
	asked, err := time.Parse(time.DateOnly, day)
	last, err2 := time.Parse(time.DateOnly, list[i].day)
	if err != nil || err2 != nil || asked.Sub(last) > stale*24*time.Hour {
		return nil, "", false
	}
	return &list[i].rate, list[i].day, true
}

// Convert turns amount of from into to at the rates of day, and gives the oldest day whose rate it took, "" when
// it took none. ok is false without a rate: never is one supposed.
func (t *Table) Convert(amount *apd.Decimal, from, to, day string) (out apd.Decimal, on string, ok bool) {
	if from == to {
		out.Set(amount)
		return out, "", true
	}
	a, dayA, okA := t.at(from, day)
	b, dayB, okB := t.at(to, day)
	if !okA || !okB {
		return out, "", false
	}
	if _, err := exact.Mul(&out, amount, b); err != nil {
		return out, "", false
	}
	if _, err := exact.Quo(&out, &out, a); err != nil {
		return out, "", false
	}
	switch {
	case dayA == "":
		on = dayB
	case dayB == "":
		on = dayA
	default:
		on = min(dayA, dayB)
	}
	return out, on, true
}

// Parse reads the file: a line for each day, the latest first, a column for each currency, "N/A" without a rate.
// Days before since are left out.
func Parse(r io.Reader, since string) (*Table, error) {
	lines := csv.NewReader(r)
	head, err := lines.Read()
	if err != nil || head[0] != "Date" {
		return nil, errFile
	}
	t := &Table{of: map[string][]euros{}}
	for {
		line, err := lines.Read()
		if err == io.EOF {
			break
		}
		if err != nil { // a line cut short too: the reader counts its cells
			return nil, errFile
		}
		if _, err := time.Parse(time.DateOnly, line[0]); err != nil {
			return nil, errFile
		}
		if line[0] < since {
			continue
		}
		for i, cell := range line[1:] {
			if cell = strings.TrimSpace(cell); cell == "" || cell == "N/A" {
				continue
			}
			rate, _, err := apd.NewFromString(cell)
			if err != nil || rate.Form != apd.Finite || rate.Sign() <= 0 {
				return nil, errFile
			}
			t.of[head[i+1]] = append(t.of[head[i+1]], euros{line[0], *rate})
		}
	}
	if len(t.of) == 0 {
		return nil, errFile
	}
	for _, list := range t.of {
		slices.SortFunc(list, func(a, b euros) int { return cmp.Compare(a.day, b.day) })
	}
	return t, nil
}

// unzip reads the archive that holds the file, and only it.
func unzip(data []byte, since string) (*Table, error) {
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil || len(archive.File) != 1 {
		return nil, errFile
	}
	f, err := archive.File[0].Open()
	if err != nil {
		return nil, errFile
	}
	defer f.Close()
	text, err := io.ReadAll(io.LimitReader(f, maxOpened+1))
	if err != nil || len(text) > maxOpened {
		return nil, errFile
	}
	return Parse(bytes.NewReader(text), since)
}
