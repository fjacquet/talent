package ledger

import (
	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/terms"
)

// The names that moved and that others still read here. The façade leaves with them.

type (
	Account       = accounts.Account
	Accounts      = accounts.Accounts
	AccountInput  = accounts.AccountInput
	AccountPatch  = accounts.AccountPatch
	OpeningChange = accounts.OpeningChange
	Unpriced      = accounts.Unpriced
	View          = accounts.View
	Date          = terms.Date
	ErrConflict   = terms.ErrConflict
	ErrRule       = terms.ErrRule

	AliasInput      = names.AliasInput
	Category        = names.Category
	CategoryInput   = names.CategoryInput
	CategoryPatch   = names.CategoryPatch
	KnownFiles      = names.KnownFiles
	KnownLabel      = names.KnownLabel
	LogoChoice      = names.LogoChoice
	PayeeSuggestion = names.PayeeSuggestion
	PayeeSummary    = names.PayeeSummary
	UnknownLabel    = names.UnknownLabel
	Wanted          = names.Wanted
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
	Colors       = names.Colors
	Icons        = names.Icons
	Titled       = names.Titled
)
