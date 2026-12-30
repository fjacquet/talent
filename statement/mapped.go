package statement

import (
	"context"
	"encoding/csv"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/shopspring/decimal"
	"golang.org/x/text/encoding/charmap"
)

// Mapping says how to read a CSV.
type Mapping struct {
	Encoding  string `json:"encoding"`  // "utf-8", "windows-1252"
	Separator string `json:"separator"` // one character
	Skip      int    `json:"skip"`      // lines before the header
	Header    bool   `json:"header"`

	// Columns from 1; 0 = none.
	Date     int `json:"date"`
	Amount   int `json:"amount"`
	Debit    int `json:"debit"`
	Credit   int `json:"credit"`
	Currency int `json:"currency"`
	Payee    int `json:"payee"`
	Text     int `json:"text"`
	Category int `json:"category"`
	Ref      int `json:"ref"`
	Account  int `json:"account"`

	Note int `json:"note"`
	// History is the export of another application: its rows are entries, not lines of a bank. Those
	// of one operation number are the parts of a split.
	History bool `json:"history,omitempty"`

	DateFormat string `json:"date_format"` // one of dateFormats
	Decimal    string `json:"decimal"`     // "." or ","
	Money      string `json:"money"`       // currency of every row when Currency is 0
}

// In the order Guess tries them: day before month.
var dateFormats = []string{"2006-01-02", "02.01.2006", "02/01/2006", "01/02/2006", "2006/01/02", "02.01.06", "02/01/06"}

func decode(data []byte, encoding string) ([]byte, error) {
	switch encoding {
	case "utf-8":
		if !utf8.Valid(data) {
			return nil, errors.New("statement: the file is not utf-8")
		}
		return data, nil
	case "windows-1252":
		return charmap.Windows1252.NewDecoder().Bytes(data)
	}
	return nil, errors.New("statement: unknown encoding")
}

func (m *Mapping) validate() error {
	sep, size := utf8.DecodeRuneInString(m.Separator)
	bad := func(what string) error { return errors.New("statement: invalid mapping: " + what) }
	switch {
	case size == 0 || size != len(m.Separator) || sep == '"' || sep == '\r' || sep == '\n' || sep == utf8.RuneError:
		return bad("separator")
	case m.Date <= 0 || (m.Amount <= 0 && m.Debit <= 0 && m.Credit <= 0):
		return bad("date and amount columns are required")
	case min(m.Skip, m.Amount, m.Debit, m.Credit, m.Currency, m.Payee, m.Text, m.Category, m.Ref, m.Account, m.Note) < 0:
		return bad("negative number")
	case !slices.Contains(dateFormats, m.DateFormat):
		return bad("date format")
	case m.Decimal != "." && m.Decimal != ",":
		return bad("decimal sign")
	}
	if _, ok := parseCurrency(m.Money); m.Currency == 0 && !ok {
		return bad("currency")
	}
	return nil
}

// amount reads the signed amount of a row, from one column or from debit and credit.
func (m *Mapping) amount(cell func(int) string) (decimal.Decimal, bool) {
	if m.Amount > 0 {
		return parseAmount(cell(m.Amount), m.Decimal)
	}
	var sum decimal.Decimal
	filled, moving := false, 0
	for i, column := range []int{m.Debit, m.Credit} {
		s := cell(column)
		if s == "" {
			continue
		}
		v, ok := parseAmount(s, m.Decimal)
		if !ok {
			return sum, false
		}
		filled = true
		if !v.IsZero() {
			moving++
		}
		if i == 0 {
			v = v.Abs().Neg() // debit always leaves
		}
		sum = sum.Add(v)
	}
	return sum, filled && moving < 2
}

// DataLines counts what a CSV holds under its header that a reading must account for, whatever its
// mapping says to pass over; skip lines of this very file precede the header. A line above that reads
// as a movement is given apart: a title, or a row that would be passed over without a word.
func DataLines(data []byte, m *Mapping, skip int) (n int, above []Rejection, err error) {
	if err := m.validate(); err != nil {
		return 0, nil, err
	}
	data, err = decode(data, m.Encoding)
	if err != nil {
		return 0, nil, err
	}
	sep, _ := utf8.DecodeRuneInString(m.Separator)
	b := &builder{ctx: context.Background()}
	if err := readCSV(b, data, sep, m.firstRow(skip), func(record) error { n++; return nil }); err != nil {
		return 0, nil, err
	}
	n += len(b.res.Rejected)
	title := &builder{}
	lines := strings.SplitN(strings.TrimPrefix(string(data), "\ufeff"), "\n", skip+1)
	for i, line := range lines[:min(skip, len(lines))] {
		r := csv.NewReader(strings.NewReader(line))
		r.Comma, r.LazyQuotes = sep, true
		fields, err := r.Read()
		if err != nil {
			continue
		}
		cell := func(column int) string {
			if column <= 0 || column > len(fields) {
				return ""
			}
			return strings.TrimSpace(fields[column-1])
		}
		if _, err := time.Parse(m.DateFormat, cell(m.Date)); err == nil {
			if _, ok := m.amount(cell); ok {
				title.reject(i+1, strings.TrimRight(line, "\r"), "above_header")
			}
		}
	}
	return n, title.res.Rejected, nil
}

// firstRow is the number of lines before the first movement, when skip lines precede the header. The
// header is that one line, however it reads: a bare quote in it must not pass the next row for it.
func (m *Mapping) firstRow(skip int) int {
	if m.Header {
		return skip + 1
	}
	return skip
}

func parseMapped(b *builder, data []byte, m *Mapping) error {
	if m == nil {
		return errors.New("statement: a CSV needs a mapping")
	}
	if err := m.validate(); err != nil {
		return err
	}
	data, err := decode(data, m.Encoding)
	if err != nil {
		return err
	}
	sep, _ := utf8.DecodeRuneInString(m.Separator)
	if m.History {
		b.limit = maxHistoryRows
	}
	var entries []entry
	if err := readCSV(b, data, sep, m.firstRow(m.Skip), func(rec record) error {
		if err := b.next(); err != nil {
			return err
		}
		if max(m.Date, m.Amount, m.Currency, m.Payee, m.Text, m.Category, m.Ref, m.Account, m.Note) > len(rec.fields) {
			b.reject(rec.line, rec.raw, "row")
			return nil
		}
		cell := func(column int) string {
			if column <= 0 || column > len(rec.fields) {
				return ""
			}
			return strings.TrimSpace(rec.fields[column-1])
		}
		amount, ok := m.amount(cell)
		if !ok {
			b.reject(rec.line, rec.raw, "amount")
			return nil
		}
		date, err := time.Parse(m.DateFormat, cell(m.Date))
		if err != nil {
			b.reject(rec.line, rec.raw, "date")
			return nil
		}
		money := m.Money
		if m.Currency > 0 {
			money = cell(m.Currency)
		}
		cur, ok := parseCurrency(money)
		if !ok {
			b.reject(rec.line, rec.raw, "currency")
			return nil
		}
		payee, text := cell(m.Payee), cell(m.Text)
		if payee == "" {
			payee = text
		}
		if text == "" {
			text = payee
		}
		day := date.Format(time.DateOnly)
		entries = append(entries, entry{cell(m.Account), Row{
			Line: rec.line, Ref: cell(m.Ref), OperatedOn: day, BookedOn: day, Amount: amount, Currency: cur,
			Payee: CleanPayee(payee), Named: unsaid(payee, text), Text: text, Category: cell(m.Category), Note: cell(m.Note),
		}})
		return nil
	}); err != nil {
		return err
	}
	if m.History {
		entries = grouped(entries)
	}
	for _, e := range entries {
		b.add(e.account, e.row.Currency, e.row)
	}
	return nil
}

type entry struct {
	account string
	row     Row
}

// maxParts is the most lines an operation of the books holds.
const maxParts = 100

// grouped makes one row, with its parts, of those of one operation number on one account and day.
// Rows that make no operation together stay apart: nothing of them is lost.
func grouped(entries []entry) (out []entry) {
	type number struct{ account, currency, ref, day string }
	of := func(e entry) number { return number{e.account, e.row.Currency, e.row.Ref, e.row.OperatedOn} }
	groups := map[number][]Row{}
	for _, e := range entries {
		if e.row.Ref != "" {
			groups[of(e)] = append(groups[of(e)], e.row)
		}
	}
	whole := func(rows []Row) (sum decimal.Decimal, ok bool) {
		ok = len(rows) > 1 && len(rows) <= maxParts
		for _, r := range rows {
			sum = sum.Add(r.Amount)
			ok = ok && !r.Amount.IsZero()
		}
		return sum, ok && !sum.IsZero()
	}
	done := map[number]bool{}
	for _, e := range entries {
		k := of(e)
		sum, ok := whole(groups[k])
		switch {
		case !ok:
			out = append(out, e)
		case !done[k]:
			done[k] = true
			one := e.row
			one.Amount, one.Category, one.Note = sum, "", ""
			for _, r := range groups[k] {
				one.Parts = append(one.Parts, Part{Amount: r.Amount, Payee: r.Payee, Text: r.Text, Category: r.Category, Note: r.Note})
			}
			out = append(out, entry{e.account, one})
		}
	}
	return out
}
