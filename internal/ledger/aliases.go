package ledger

import (
	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/budgets"
	"github.com/fjacquet/talent/internal/ledger/claims"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/export"
	"github.com/fjacquet/talent/internal/ledger/imports"
	"github.com/fjacquet/talent/internal/ledger/loans"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/plan"
	"github.com/fjacquet/talent/internal/ledger/reports"
	"github.com/fjacquet/talent/internal/ledger/securities"
	"github.com/fjacquet/talent/internal/ledger/tax"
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
	Wanted          = names.Wanted

	Filings         = entries.Filings
	FromLineInput   = entries.FromLineInput
	LineLink        = entries.LineLink
	ListFilter      = entries.ListFilter
	LogoOf          = entries.LogoOf
	Operation       = entries.Operation
	OperationInput  = entries.OperationInput
	OperationPatch  = entries.OperationPatch
	Page            = entries.Page
	ProjectInput    = entries.ProjectInput
	ProjectPatch    = entries.ProjectPatch
	Split           = entries.Split
	SplitInput      = entries.SplitInput
	StatementInput  = entries.StatementInput
	StatementView   = entries.StatementView
	Summary         = entries.Summary
	Transfer        = entries.Transfer
	TransferInput   = entries.TransferInput
	TransferPatch   = entries.TransferPatch
	TransferRef     = entries.TransferRef
	UndoPreview     = entries.UndoPreview
	Nullable[T any] = entries.Nullable[T]

	ClaimInput      = claims.ClaimInput
	ClaimLink       = claims.ClaimLink
	InstalmentInput = loans.InstalmentInput
	LoanInput       = loans.LoanInput
	LoanRate        = loans.LoanRate
	LoanView        = loans.LoanView
	Budget          = budgets.Budget
	BudgetInput     = budgets.BudgetInput
	BudgetPatch     = budgets.BudgetPatch
	GoalBook        = budgets.GoalBook
	GoalInput       = budgets.GoalInput
	LineInput       = budgets.LineInput
	LinePatch       = budgets.LinePatch
	Payment         = budgets.Payment
	RunningQuery    = budgets.RunningQuery
	AnnouncedSplit  = securities.AnnouncedSplit
	CurvePoint      = securities.CurvePoint
	Holding         = securities.Holding
	HoldingDetail   = securities.HoldingDetail
	HoldingPatch    = securities.HoldingPatch
	Markets         = securities.Markets
	Move            = securities.Move
	Portfolio       = securities.Portfolio
	Position        = securities.Position
	QuoteCandidate  = securities.QuoteCandidate
	StoredPrice     = securities.StoredPrice
	Trade           = securities.Trade
	TradeInput      = securities.TradeInput
	NetWorthQuery   = reports.NetWorthQuery
	ReportSettings  = reports.ReportSettings
	Section         = reports.Section
	Situation       = reports.Situation
	SpendingQuery   = reports.SpendingQuery
	SpendingReport  = reports.SpendingReport
	Rule            = plan.Rule
	Schedule        = plan.Schedule
	ScheduleInput   = plan.ScheduleInput
	Template        = plan.Template
	TaxReport       = tax.TaxReport
	AccountChoice   = imports.AccountChoice
	CategoryChoice  = imports.CategoryChoice
	Choice          = imports.Choice
	EarlierStart    = imports.EarlierStart
	ImportChoices   = imports.ImportChoices
	ImportFile      = imports.ImportFile
	ImportResult    = imports.ImportResult
	ImportRule      = imports.ImportRule
	ImportTarget    = imports.ImportTarget
	NewAccount      = imports.NewAccount
	OpeningChoice   = imports.OpeningChoice
	Preview         = imports.Preview
	PreviewAccount  = imports.PreviewAccount
	PreviewRow      = imports.PreviewRow
	Question        = imports.Question
	RowChoice       = imports.RowChoice
	SavedRule       = imports.SavedRule
	Copy            = export.Copy
	Document        = export.Document
	ExportPayee     = export.ExportPayee
)

// Set gives a field of a patch a value; nil clears it.
func Set[T any](v *T) Nullable[T] { return entries.Set(v) }

const (
	LevelNone    = terms.LevelNone
	LevelBalance = terms.LevelBalance
	LevelRead    = terms.LevelRead
	LevelEdit    = terms.LevelEdit
	LevelHolder  = terms.LevelHolder

	AccountLogo = entries.AccountLogo
	PayeeLogo   = entries.PayeeLogo
	IDsInOrder  = entries.IDsInOrder

	QuoteChoices = securities.QuoteChoices

	ExportFormat  = export.ExportFormat
	ExportVersion = export.ExportVersion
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

	ErrQuotesRefused = securities.ErrQuotesRefused

	ReadExport  = export.ReadExport
	DropRestore = export.DropRestore
)
