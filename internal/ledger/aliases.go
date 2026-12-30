package ledger

import "github.com/fjacquet/talent/internal/ledger/terms"

// The names that moved and that others still read here. The façade leaves with them.

type (
	Date        = terms.Date
	ErrConflict = terms.ErrConflict
	ErrRule     = terms.ErrRule
)

const (
	LevelNone    = terms.LevelNone
	LevelBalance = terms.LevelBalance
	LevelRead    = terms.LevelRead
	LevelEdit    = terms.LevelEdit
	LevelHolder  = terms.LevelHolder
)

// The same values, for errors.Is.
var (
	ErrNotFound  = terms.ErrNotFound
	ErrForbidden = terms.ErrForbidden
	ErrNotAdmin  = terms.ErrNotAdmin
	ErrGone      = terms.ErrGone
	Languages    = terms.Languages
	ParseLevel   = terms.ParseLevel
)
