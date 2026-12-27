// Package label holds the rule for the names that people give and that others read.
package label

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// Clean trims a name, composes its characters (NFC), so that one name typed on two keyboards is one, and reports whether it has 1 to 100 characters, all of them visible: no control,
// no bidirectional override, no zero-width or other format character, no line separator.
func Clean(s string) (string, bool) {
	s = norm.NFC.String(strings.TrimSpace(s))
	hidden := func(r rune) bool { return unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp) }
	return s, s != "" && utf8.RuneCountInString(s) <= 100 && !strings.ContainsFunc(s, hidden)
}
