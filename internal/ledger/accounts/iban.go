package accounts

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/fjacquet/talent/internal/ledger/internal/base"
)

// IBANShape is what an IBAN looks like. Two letters, two check digits, then 11 to 30 letters or digits. Anything of another shape is an
// account number, kept as typed.
var IBANShape = regexp.MustCompile(`^[A-Z]{2}[0-9]{2}[A-Z0-9]{11,30}$`)

// Separators removes what banks and web pages put between the groups.
var Separators = strings.NewReplacer(" ", "", "\u00a0", "", "\u202f", "", "-", "")

// CleanIBAN normalises an IBAN and checks its digits (ISO 7064, mod 97). Empty stays empty.
func CleanIBAN(s string) (string, error) {
	s = strings.TrimSpace(s)
	if compact := strings.ToUpper(Separators.Replace(s)); IBANShape.MatchString(compact) {
		rest := 0
		for _, c := range compact[4:] + compact[:4] {
			if c >= 'A' {
				rest = (rest*100 + int(c-'A') + 10) % 97
			} else {
				rest = (rest*10 + int(c-'0')) % 97
			}
		}
		if rest != 1 {
			return "", base.Invalid("iban")
		}
		return compact, nil
	}
	if utf8.RuneCountInString(s) > 34 || strings.ContainsFunc(s, unicode.IsControl) {
		return "", base.Invalid("iban")
	}
	return s, nil
}

// Last4 is all that ever leaves the server, even for the holder.
func Last4(s string) string {
	r := []rune(s)
	return string(r[max(0, len(r)-4):])
}
