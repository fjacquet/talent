// Package statement reads bank statement files: CAMT.053, Viseca and Revolut
// exports, the standard CSV of camt-csv, the files of securities and crypto of Selma and Revolut, and any other CSV through a column
// mapping. It never guesses a value:
// what it cannot read is returned as a Rejection.
package statement

import (
	"bytes"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/csv"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/shopspring/decimal"
	"golang.org/x/text/cases"
	"golang.org/x/text/currency"
	"golang.org/x/text/language"
)

const (
	maxBytes = 10 << 20
	// An import writes what it reads in one request, and takes it back in one: this bounds both, and
	// stopping while reading bounds memory too.
	maxRows = 5000
	// A history is the years of another application in one file, and writes no bank line.
	maxHistoryRows = 10000
)

// ErrTooLarge means a file is beyond 10 MB, or 5,000 rows (10,000 for a history).
var ErrTooLarge = errors.New("statement: file too large")

// Rejection is a row that could not be read. Reason is "amount", "date",
// "currency" or "row". Raw is the only place file content appears.
type Rejection struct {
	Line        int
	Raw, Reason string
	// The money of the row, when a file of securities gives it and its way is known.
	Amount   *decimal.Decimal
	Currency string
}

// Part is one payment of a grouped entry.
type Part struct {
	Amount         decimal.Decimal
	Payee, Text    string
	Category, Note string // of a mapped CSV only
}

// Row is one movement on an account.
type Row struct {
	Line                          int    // in the file, from 1
	Ref                           string // stable reference of the bank, else ""
	Key                           string // what identifies the row without Ref; "" for a mapped CSV
	OperatedOn, BookedOn, ValueOn string // YYYY-MM-DD, or ""
	Amount                        decimal.Decimal
	Fee                           decimal.Decimal // >= 0, already included in Amount
	Currency                      string
	OriginalAmount                *decimal.Decimal // signed like Amount
	OriginalCurrency              string
	Rate                          *decimal.Decimal // only as printed by the bank
	Balance                       *decimal.Decimal // after the row, when the file gives it
	Payee, Text                   string           // cleaned party name; full original text
	Category                      string           // mapped CSV only
	Note                          string           // mapped CSV only
	Kind                          string           // "", "exchange", "transfer"
	// Merchant is the name of the shop that a card paid, only where the file itself says so; else "".
	// It alone may be shown to an AI service.
	Merchant string `json:",omitempty"`
	// Named is the party as the file writes it, where Payee is cleaned and Text does not say it.
	Named    string    `json:",omitempty"`
	At       string    // RFC 3339 without zone, when the file gives a time
	Pending  string    // not empty: not booked, with why
	Parts    []Part    // a grouped entry: at least two, their sum is Amount
	Security *Movement `json:",omitempty"` // of a file of securities or crypto
}

// Statement is the rows of one account.
type Statement struct {
	Account          string // IBAN, card or pocket as the file names it
	Name             string
	Currency         string
	From, To         string           // YYYY-MM-DD, or ""
	Opening, Closing *decimal.Decimal // nil when the file gives none
	Rows             []Row
}

// Result is what a file holds.
type Result struct {
	Format     string
	Statements []Statement
	Rejected   []Rejection
}

// Detect names the format from the first bytes of a file.
func Detect(head []byte) (string, bool) {
	head = bytes.TrimPrefix(head, []byte("\ufeff"))
	for _, b := range head {
		if b < 0x20 && b != '\t' && b != '\r' && b != '\n' {
			return "", false
		}
	}
	text := strings.TrimSpace(string(head))
	switch {
	case strings.HasPrefix(text, "<"):
		if strings.Contains(text, "camt.053") || strings.Contains(text, "BkToCstmrStmt") {
			return "camt053", true
		}
		return "", false
	case text == "", strings.HasPrefix(text, "%PDF"), strings.HasPrefix(text, "{"), strings.HasPrefix(text, "["):
		return "", false
	}
	first, _, _ := strings.Cut(text, "\n")
	r := csv.NewReader(strings.NewReader(first))
	if header, err := r.Read(); err == nil {
		cols := columns(header)
		// First: its columns hold those of other formats.
		if cols.has(camtcsvHeaders...) {
			return "camt-csv", true
		}
		if cols.has(visecaHeaders...) {
			return "viseca", true
		}
		if revolutColumns(header).has(revolutHeaders...) {
			return "revolut", true
		}
		if format, ok := securitiesFormat(cols); ok {
			return format, true
		}
	}
	// A mapped CSV may start with title lines.
	for _, line := range strings.SplitN(text, "\n", 11) {
		if strings.ContainsAny(line, ";,\t|") {
			return "csv", true
		}
	}
	return "", false
}

// Parse reads all of r. Mapping is only for "csv".
func Parse(ctx context.Context, format string, r io.Reader, m *Mapping) (Result, error) {
	data, err := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if err != nil {
		return Result{}, fmt.Errorf("statement: read: %w", err)
	}
	if len(data) > maxBytes {
		return Result{}, ErrTooLarge
	}
	b := &builder{ctx: ctx, res: Result{Format: format}, index: map[string]int{}}
	switch format {
	case "camt053":
		err = parseCamt(b, data)
	case "camt-csv":
		err = parseCamtCSV(b, data)
	case "viseca":
		err = parseViseca(b, data)
	case "revolut":
		err = parseRevolut(b, data)
	case "selma":
		err = parseSelma(b, data)
	case "revolut-invest":
		err = parseInvest(b, data)
	case "revolut-crypto":
		err = parseCrypto(b, data)
	case "csv":
		err = parseMapped(b, data, m)
	default:
		err = errors.New("statement: unknown format")
	}
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		return Result{}, err
	}
	return b.res, nil
}

// builder collects the result and enforces the row limit and cancellation.
type builder struct {
	ctx   context.Context
	res   Result
	index map[string]int // account key to position in res.Statements
	rows  int
	limit int // 0 is maxRows
}

// next is called once for each row of the file, readable or not.
func (b *builder) next() error {
	if b.rows++; b.rows > max(b.limit, maxRows) {
		return ErrTooLarge
	}
	return b.ctx.Err()
}

func (b *builder) reject(line int, raw, reason string) {
	b.res.Rejected = append(b.res.Rejected, Rejection{Line: line, Raw: raw, Reason: reason})
}

// money says that of the row just rejected.
func (b *builder) money(amount decimal.Decimal, cur string) {
	r := &b.res.Rejected[len(b.res.Rejected)-1]
	r.Amount, r.Currency = &amount, cur
}

func (b *builder) add(account, cur string, row Row) {
	key := account + "\x00" + cur
	i, ok := b.index[key]
	if !ok {
		i = len(b.res.Statements)
		b.index[key] = i
		b.res.Statements = append(b.res.Statements, Statement{Account: account, Currency: cur})
	}
	b.res.Statements[i].Rows = append(b.res.Statements[i].Rows, row)
}

var (
	// thousands separators: apostrophes, spaces, and the sign not used for decimals.
	dotAmount   = regexp.MustCompile(`^[+-]?(\d+|\d{1,3}([,'’ \x{a0}\x{2009}\x{202f}]\d{3})+)(\.\d+)?$`)
	commaAmount = regexp.MustCompile(`^[+-]?(\d+|\d{1,3}([.'’ \x{a0}\x{2009}\x{202f}]\d{3})+)(,\d+)?$`)
)

func parseAmount(s, dec string) (decimal.Decimal, bool) {
	s = strings.TrimSpace(s)
	re, drop := dotAmount, ","
	if dec == "," {
		re, drop = commaAmount, "."
	}
	if len(s) > 40 || !re.MatchString(s) {
		return decimal.Zero, false
	}
	s = strings.Map(func(r rune) rune {
		if strings.ContainsRune(drop, r) || r == '\'' || r == '’' || unicode.IsSpace(r) {
			return -1
		}
		return r
	}, s)
	d, err := decimal.NewFromString(strings.Replace(s, ",", ".", 1))
	return d, err == nil
}

func parseCurrency(s string) (string, bool) {
	s = strings.TrimSpace(s)
	unit, err := currency.ParseISO(s)
	if err != nil {
		return "", false
	}
	return unit.String(), true
}

// parseTime reads "2006-01-02 15:04:05" or a date alone, and gives the date and,
// when there is a time of day, the timestamp.
func parseTime(s string) (date, at string, ok bool) {
	s = strings.TrimSpace(s)
	if t, err := time.Parse(time.DateTime, s); err == nil {
		if t.Hour()+t.Minute()+t.Second() != 0 {
			at = t.Format("2006-01-02T15:04:05")
		}
		return t.Format(time.DateOnly), at, true
	}
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return "", "", false
	}
	return t.Format(time.DateOnly), "", true
}

func key(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x1f")))
	return hex.EncodeToString(sum[:])
}

// header maps a column name to its position.
type header map[string]int

func columns(names []string) header {
	h := header{}
	for i, n := range names {
		h[strings.TrimSpace(strings.TrimPrefix(n, "\ufeff"))] = i
	}
	return h
}

func (h header) has(names ...string) bool {
	return !slices.ContainsFunc(names, func(n string) bool { _, ok := h[n]; return !ok })
}

func (h header) get(record []string, name string) string {
	if i, ok := h[name]; ok && i < len(record) {
		return record[i]
	}
	return ""
}

var (
	paymentPrefix = regexp.MustCompile(`(?i)^(PMT CARTE|PMT TWINT|BCV-NET|VIRT BANC)\s+`)
	cardMask      = regexp.MustCompile(`(?i)\s*(\d{4,6})?(X{4,}|\*{4,})[\s-]*\d{0,4}\b`)
	// A number after a name, with the place that may follow it. With a place and short, it is that of a shop;
	// else it may be a reference, another one on each payment.
	shopNumber = regexp.MustCompile(`^(.*\p{L}{2}.*?)(?:-(\d{2,})|\s+(\d{4,}))([\s,]+[\p{L}. -]+)?$`)
	// Not a shop but a period, a year or before the name of a month: the same payment has another each time.
	dated = regexp.MustCompile(`(?i)^(?:20[23]\d|\d+[\s,.-]+(?:janvier|février|fevrier|mars|avril|mai|juin|juillet|août|aout|septembre|octobre|novembre|décembre|decembre|` +
		`january|february|march|april|may|june|july|august|september|october|november|december|` +
		`januar|februar|märz|maerz|juni|juli|oktober|dezember|` +
		`gennaio|febbraio|marzo|aprile|maggio|giugno|luglio|agosto|settembre|ottobre|dicembre))(?:[^\p{L}\d]|$)`)
	// the same where more may be lost: names are compared by it, never written
	anyNumber = regexp.MustCompile(`^(.*?\p{L}{2}.*?)(?:-\d{2,}|\s+\d{4,})\b.*$`)
	// The town and the country that a card payment writes after the name. A closed list: SA, AG, CO, SE and LI are
	// countries too, but far more often the end of a company or of a person.
	townCountry = regexp.MustCompile(`(?i)^(.*\S)\s*,[^,]*\s(?:AT|BE|CA|CH|CY|CZ|DE|DK|ES|FR|GB|GR|HK|IE|IT|LU|NL|PL|PT|US)$`)

	//go:embed intermediaries.txt
	intermediaryNames string
	intermediary      = starred(intermediaryNames)
)

// starred finds one of the names of a list, a line each, and the star after it, before a name: a number is none.
func starred(list string) *regexp.Regexp {
	var names []string
	for line := range strings.Lines(list) {
		if line = strings.TrimSpace(line); line != "" && line[0] != '#' {
			names = append(names, regexp.QuoteMeta(line))
		}
	}
	return regexp.MustCompile(`(?i)^(?:` + strings.Join(names, "|") + `)\s*\*\s*(\S*\p{L}.*)$`)
}

// WithoutTown leaves out the ", town country" at the end of a bank's text.
func WithoutTown(text string) string {
	if m := townCountry.FindStringSubmatch(text); m != nil {
		return m[1]
	}
	return text
}

// shopName is Merchant of a card payment whose shop the file names apart, as the file gives it: who reads
// it counts its words before any cleaning. TWINT pays persons as well.
func shopName(name string, texts ...string) string {
	if slices.ContainsFunc(append(texts, name), func(t string) bool { return strings.Contains(strings.ToLower(t), "twint") }) {
		return ""
	}
	return strings.TrimSpace(name)
}

// unsaid is the name that a file gives apart, unless its text holds it.
func unsaid(name, text string) string {
	if strings.Contains(strings.ToLower(text), strings.ToLower(name)) {
		return ""
	}
	return name
}

// Alike is what the names of the shops of one chain have in common: without the number of the shop nor its
// town. Two names are compared by it; it is never shown or kept, since it says less than the name.
func Alike(name string) string {
	s := CleanPayee(WithoutTown(strings.TrimSpace(name)))
	if m := anyNumber.FindStringSubmatch(s); m != nil {
		s = m[1]
	}
	return s
}

// CleanPayee turns a bank's text into a name to read. When unsure it keeps the text.
func CleanPayee(text string) string {
	s := strings.Join(strings.Fields(text), " ")
	s = paymentPrefix.ReplaceAllString(s, "")
	if t := strings.TrimSpace(cardMask.ReplaceAllString(s, "")); t != "" {
		s = t
	}
	s = intermediary.ReplaceAllString(s, "$1")
	if m := shopNumber.FindStringSubmatch(s); m != nil && (m[4] == "" || len(m[2]+m[3]) > 5 || dated.MatchString(m[2]+m[3]+m[4])) {
		s = strings.TrimSpace(m[1])
	}
	if strings.ContainsFunc(s, unicode.IsUpper) && !strings.ContainsFunc(s, unicode.IsLower) {
		s = cases.Title(language.Und).String(s)
	}
	return s
}
