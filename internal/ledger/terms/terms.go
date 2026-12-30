// Package terms is what everybody names, httpapi included: refusals, levels of a right, days and
// languages.
package terms

import (
	"errors"
)

var (
	// ErrNotFound: missing, or not the caller's to know. Never tell the two apart.
	ErrNotFound = errors.New("not_found")
	// ErrForbidden: the caller sees the account but lacks the level.
	ErrForbidden = errors.New("forbidden")
	// ErrNotAdmin: a member who asks for what an administrator alone does.
	ErrNotAdmin = errors.New("admin_required")
	// ErrGone: an id that was deleted.
	ErrGone = errors.New("gone")
)

// ErrConflict is a refusal that comes from the present state. Current is what a version conflict shows.
type ErrConflict struct {
	Code    string
	Current any
}

func (e *ErrConflict) Error() string { return e.Code }

// ErrRule is a value that a rule of the books refuses; Field names the input at fault, if known.
type ErrRule struct{ Code, Field string }

func (e *ErrRule) Error() string { return e.Code }

// Levels of a right on an account, as account_access stores them (droits.md).
const (
	LevelNone = iota
	LevelBalance
	LevelRead
	LevelEdit
	LevelHolder
)

// LevelNames are the names the API gives the levels, at the index of each.
var LevelNames = [...]string{"none", "balance", "read", "edit", "holder"}

// ParseLevel reads the name the API gives a level.
func ParseLevel(name string) (int, bool) {
	for level, n := range LevelNames {
		if n == name {
			return level, true
		}
	}
	return 0, false
}

// Date is a civil day, "2026-03-31", without any time zone.
type Date string

// Text is the day, or "" when there is none.
func (d *Date) Text() string {
	if d == nil {
		return ""
	}
	return string(*d)
}

// Languages are those in which the server writes: names of categories, tax file, exports. French first:
// it is that of the "name" of categories.yaml and the default.
var Languages = []string{"fr", "en", "de", "it"}
