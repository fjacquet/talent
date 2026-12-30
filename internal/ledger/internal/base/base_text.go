package base

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/fjacquet/talent/internal/label"
)

// Searchable refuses what a query string can hold and the database cannot, and an endless search.
func Searchable(text string) bool {
	return utf8.ValidString(text) && !strings.ContainsRune(text, 0) && utf8.RuneCountInString(text) <= maxText
}

const maxText = 100

// MaxLabel is the most characters of the label, or the key of a label, that a rule or a merchant is known by.
const MaxLabel = 200

// LabelKey writes a text of a bank for comparison: words in lower case, without accents or signs.
func LabelKey(text string) string {
	var b strings.Builder
	for _, r := range norm.NFKD.String(text) {
		switch {
		case unicode.Is(unicode.Mn, r):
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(unicode.ToLower(r))
		default:
			b.WriteByte(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// SpreadsheetSafe keeps a spreadsheet from taking a text for a formula.
func SpreadsheetSafe(text string) string {
	if text != "" && strings.ContainsRune("=+-@\t\r\n＝＋－＠", []rune(text)[0]) {
		return "'" + text
	}
	return text
}

func CleanName(s, field string) (string, error) {
	s, ok := label.Clean(s)
	if !ok {
		return "", Invalid(field)
	}
	return s, nil
}
