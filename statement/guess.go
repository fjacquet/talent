package statement

import (
	"bytes"
	"encoding/csv"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

const guessRows = 200

var (
	numberCell = regexp.MustCompile(`^[+-]?\d[\d.,'’ \x{a0}\x{202f}]*$`)
	commaCell  = regexp.MustCompile(`,\d{1,2}$`)
)

// Guess proposes a mapping for a CSV and gives its header and first rows,
// decoded. It never guesses Money: a file without a currency column needs it
// from the user.
func Guess(data []byte) (m Mapping, head []string, sample [][]string, err error) {
	if len(data) > maxBytes || longLine(data) {
		return m, nil, nil, ErrTooLarge
	}
	m = Mapping{Encoding: "utf-8", Decimal: "."}
	if !utf8.Valid(data) {
		m.Encoding = "windows-1252"
	}
	decoded, err := decode(data, m.Encoding)
	if err != nil {
		return m, nil, nil, err
	}
	// Only a head is read, cut at the end of a line: the cells of many long lines would cost gigabytes,
	// and guessRows honest lines are far shorter.
	if len(decoded) > 4*maxLine {
		decoded = decoded[:bytes.LastIndexByte(decoded[:4*maxLine], '\n')+1]
	}
	lines := strings.SplitN(strings.TrimPrefix(string(decoded), "\ufeff"), "\n", guessRows+1)
	lines = lines[:min(len(lines), guessRows)]

	// The separator is the one giving the most cells over the most lines.
	var records [][]string
	var numbers []int // line of each record, from 0
	width, best := 0, 0
	for _, sep := range []rune{';', ',', '\t', '|'} {
		var recs [][]string
		var at []int
		count := map[int]int{}
		for i, line := range lines {
			r := csv.NewReader(strings.NewReader(line))
			r.Comma, r.LazyQuotes = sep, true
			rec, err := r.Read()
			if err != nil {
				continue
			}
			recs, at = append(recs, rec), append(at, i)
			count[len(rec)]++
		}
		for w, n := range count {
			if score := (w - 1) * n * n; score > best || (score == best && w > width) {
				best, width, records, numbers, m.Separator = score, w, recs, at, string(sep)
			}
		}
	}
	if width < 2 {
		return m, nil, nil, errors.New("statement: no columns found")
	}
	for len(records[0]) != width {
		records, numbers = records[1:], numbers[1:]
	}
	m.Skip = numbers[0]

	m.Header = !hasDate(records[0])
	if m.Header {
		head, records = records[0], records[1:]
	}
	var rows [][]string
	for _, rec := range records {
		if len(rec) == width {
			rows = append(rows, rec)
		}
	}
	sample = rows[:min(len(rows), 5)]

	m.byName(head)
	m.byContent(rows, width)
	// A bank does not know the categories of a family.
	m.History = m.Category > 0
	// A column of that title may as well hold a payment type: which one numbers the operations of a
	// history is for the person to say.
	if m.History {
		m.Ref = 0
	}
	return m, head, sample, nil
}

func hasDate(cells []string) bool {
	for _, c := range cells {
		for _, f := range dateFormats {
			if _, err := time.Parse(f, strings.TrimSpace(c)); err == nil {
				return true
			}
		}
	}
	return false
}

// byName places the columns whose title is known, in French, English or German.
func (m *Mapping) byName(head []string) {
	used := map[int]bool{}
	for _, c := range []struct {
		column *int
		words  []string
	}{
		// Debit and credit before amount: "Montant débit" is a debit.
		{&m.Debit, []string{"débit", "debit", "lastschrift", "belastung"}},
		{&m.Credit, []string{"crédit", "credit", "gutschrift"}},
		{&m.Currency, []string{"devise", "monnaie", "currency", "währung"}},
		{&m.Amount, []string{"montant", "amount", "betrag"}},
		{&m.Date, []string{"date", "datum"}},
		{&m.Payee, []string{"bénéficiaire", "beneficiaire", "payee", "merchant", "empfänger"}},
		{&m.Text, []string{"libellé", "libelle", "description", "communication", "text", "buchung"}},
		{&m.Category, []string{"catégorie", "category", "kategorie"}},
		{&m.Ref, []string{"référence", "reference", "referenz"}},
		{&m.Account, []string{"compte", "account", "konto", "iban"}},
		{&m.Note, []string{"note", "notiz", "mémo", "memo"}},
	} {
		for i, title := range head {
			title = strings.ToLower(title)
			if *c.column == 0 && !used[i] && containsAny(title, c.words) {
				*c.column, used[i] = i+1, true
			}
		}
	}
}

func containsAny(s string, words []string) bool {
	for _, w := range words {
		if strings.Contains(s, w) {
			return true
		}
	}
	return false
}

// byContent finds what the titles did not say: date and its format, amount,
// decimal sign and text.
func (m *Mapping) byContent(rows [][]string, width int) {
	values := func(column int) []string {
		var v []string
		for _, r := range rows {
			if s := strings.TrimSpace(r[column]); s != "" {
				v = append(v, s)
			}
		}
		return v
	}
	format := func(column int) string {
		v := values(column)
		best, hits := "", len(v)/2 // more than half: a total line must not hide the format
		for _, f := range dateFormats {
			n := 0
			for _, s := range v {
				if _, err := time.Parse(f, s); err == nil {
					n++
				}
			}
			if n > hits {
				best, hits = f, n
			}
		}
		return best
	}
	if m.Date > 0 {
		m.DateFormat = format(m.Date - 1)
	}
	for i := 0; i < width && m.DateFormat == ""; i++ {
		if f := format(i); f != "" {
			m.Date, m.DateFormat = i+1, f
		}
	}
	if m.Amount == 0 && m.Debit == 0 && m.Credit == 0 {
		for i := 0; i < width; i++ {
			v := values(i)
			if i+1 != m.Date && len(v) > 0 && numberCell.MatchString(v[0]) && format(i) == "" && strings.ContainsAny(strings.Join(v, ""), ".,") {
				m.Amount = i + 1
				break
			}
		}
	}
	for _, column := range []int{m.Amount, m.Debit, m.Credit} {
		if column > 0 {
			for _, s := range values(column - 1) {
				if commaCell.MatchString(s) {
					m.Decimal = ","
				}
			}
		}
	}
	if m.Text == 0 && m.Payee == 0 {
		longest := 0
		for i := 0; i < width; i++ {
			if i+1 == m.Date || i+1 == m.Amount || i+1 == m.Currency {
				continue
			}
			if n := utf8.RuneCountInString(strings.Join(values(i), "")); n > longest {
				m.Text, longest = i+1, n
			}
		}
	}
}
