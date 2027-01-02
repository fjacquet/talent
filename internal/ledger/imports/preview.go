package imports

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"uuid"

	"github.com/fjacquet/go-bankfiles/statement"
	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
	"golang.org/x/text/unicode/norm"
)

// Bank imports, as private/docs/design/allocations.md says: one file is read into the preview of one
// person, decided again at every look, and written in one transaction.

// ImportFile is a file to preview. Mapping is only for a CSV whose layout is not known yet; Remap
// asks for its columns again, known or not.
type ImportFile struct {
	Name    string
	Data    []byte
	Mapping *statement.Mapping
	Remap   bool
	// Peek reads the period of the file and writes nothing: several files are sorted by it.
	Peek bool
}

// Preview is what an import would do. NeedsMapping is set alone, when that is all that is missing.
type Preview struct {
	ID           uuid.UUID        `json:"id,omitzero"`
	FileName     string           `json:"file_name,omitempty"`
	Format       string           `json:"format,omitempty"`
	Digest       string           `json:"digest,omitempty"`
	Accounts     []PreviewAccount `json:"accounts,omitempty"`
	Counts       map[string]int   `json:"counts,omitempty"`
	Rows         []PreviewRow     `json:"rows,omitempty"`
	NeedsMapping *NeedsMapping    `json:"needs_mapping,omitempty"`
	// Rows held already that may not be the same movement, by reason.
	EdgeDay  int `json:"edge_day,omitempty"`
	Unlinked int `json:"unlinked,omitempty"`
	// Trades of crypto left out until the line of the bank that paid them is there.
	Waiting int `json:"waiting,omitempty"`
	// Of an answer alone: the rows it changed, and whether one of them left its decision.
	Changed []PreviewRow `json:"changed,omitempty"`
	Moved   bool         `json:"moved,omitempty"`
	// Of the history of another application: its categories, and what becomes of each.
	History    bool              `json:"history,omitempty"`
	Categories []PreviewCategory `json:"categories,omitempty"`
	// Of a file of securities or crypto: it goes to an account of securities, and these positions are
	// created by it.
	Securities bool              `json:"securities,omitempty"`
	Positions  []PreviewPosition `json:"positions,omitempty"`
	// Of such a file: the money of its refused rows, which the balance of the account lacks, per
	// currency.
	Missing []money.Money `json:"missing,omitempty"`
	// Of a PDF file: the totals it prints, whether the person must compare the rows with it, and the
	// number of rows read and their sum per currency.
	Checks   []PreviewCheck `json:"checks,omitempty"`
	Unproven bool           `json:"unproven,omitempty"`
	ReadRows int            `json:"read_rows,omitempty"`
	Sums     []money.Money  `json:"sums,omitempty"`
	// Rows of a history dated after today, which would be written as done.
	Future int `json:"future,omitempty"`
	// Suggest is how many merchants have no category and could be asked about.
	Suggest int `json:"suggest,omitempty"`
	// Of a peek alone.
	From string `json:"from,omitempty"`
	To   string `json:"to,omitempty"`
}

// PreviewCategory is one category as a history file names it: an existing one, a new one, or none.
type PreviewCategory struct {
	Name     string     `json:"name"`
	Rows     int        `json:"rows"`
	Category *uuid.UUID `json:"category_id"`
	New      bool       `json:"new,omitempty"`
}

// CategoryChoice says what a category of the file is: an absent one is made, null is none.
type CategoryChoice struct {
	Name     string                      `json:"name"`
	Category entries.Nullable[uuid.UUID] `json:"category_id,omitzero"`
}

// NeedsMapping proposes columns for a CSV that is not known yet.
type NeedsMapping struct {
	Mapping statement.Mapping `json:"mapping"`
	Header  []string          `json:"header"`
	Sample  [][]string        `json:"sample"`
}

// PreviewAccount is an account as the file names it, all but the last four characters masked.
type PreviewAccount struct {
	Key       string             `json:"key"`
	Currency  string             `json:"currency"`
	Name      string             `json:"name,omitempty"`
	From      string             `json:"from,omitempty"`
	To        string             `json:"to,omitempty"`
	Opening   *money.Money       `json:"opening,omitempty"`
	Closing   *money.Money       `json:"closing,omitempty"`
	Account   *uuid.UUID         `json:"account_id"`
	Suggested *AccountSuggestion `json:"suggested,omitempty"`
	// Unsure: nothing in the file names the account, and the caller may write to several of its
	// currency. It is shown; several files are not written one after the other onto it.
	Unsure bool `json:"unsure,omitempty"`
	// Earlier: the file starts before the account does, and the start may be moved back.
	Earlier *EarlierStart `json:"earlier,omitempty"`
}

// EarlierStart moves the start of an account back to the first day of a file, when the person says so.
type EarlierStart struct {
	Date        string      `json:"date"`         // the first day of the file
	OpeningDate string      `json:"opening_date"` // where the account starts now
	Balance     money.Money `json:"balance"`      // at Date: proposed, or as answered
	Taken       bool        `json:"taken"`
}

// AccountSuggestion fills the form that creates an unknown account.
type AccountSuggestion struct {
	Name           string      `json:"name"`
	Type           string      `json:"type"`
	OpeningBalance money.Money `json:"opening_balance"`
	OpeningDate    string      `json:"opening_date,omitempty"`
}

// PreviewRow is one row of the file and what would become of it.
type PreviewRow struct {
	Position   int          `json:"position"`
	Account    string       `json:"account_key"`
	Currency   string       `json:"currency,omitempty"`
	OperatedOn string       `json:"operated_on,omitempty"`
	BookedOn   string       `json:"booked_on,omitempty"`
	Amount     *money.Money `json:"amount,omitempty"`
	Payee      string       `json:"payee,omitempty"`
	Logo       *uuid.UUID   `json:"logo,omitempty"` // that of the payee there already is
	Text       string       `json:"text,omitempty"`
	Decision   string       `json:"decision"`
	Reason     string       `json:"reason,omitempty"`
	Category   *uuid.UUID   `json:"category_id,omitempty"`
	// CategoryName is that of a category the commit would make.
	CategoryName string `json:"category_name,omitempty"`
	// Rule is the text of the rule of the caller that files the row.
	Rule    string         `json:"rule,omitempty"`
	Targets []ImportTarget `json:"targets,omitempty"`
	Choice  *Choice        `json:"choice,omitempty"`
	// Kind is "transfer" or "exchange" for a row that is booked as one unless an answer says not.
	Kind  string `json:"kind,omitempty"`
	Parts int    `json:"parts,omitempty"` // of a grouped entry, each in its own category
	// Kept: one side of a transfer of a history, asked about. Adding it does not make it a plain entry.
	Kept  bool          `json:"kept,omitempty"`
	Trade *PreviewTrade `json:"trade,omitempty"`
	// Label names money alone of a file of securities.
	Label string `json:"label,omitempty"`
}

// ImportTarget is what a row may join: an operation of the books, or another row of the file.
type ImportTarget struct {
	Kind      string      `json:"kind"` // "link" or "transfer"
	Operation *uuid.UUID  `json:"operation_id,omitempty"`
	Position  *int        `json:"position,omitempty"`
	Account   *uuid.UUID  `json:"account_id,omitempty"`
	Amount    money.Money `json:"amount"`
	Date      string      `json:"date,omitempty"`
	Payee     string      `json:"payee,omitempty"`
	Category  *uuid.UUID  `json:"category_id,omitempty"`
	// Of a "same" target that a line of the bank holds already: its day, and its text when the caller
	// imported it.
	LineDate string `json:"line_date,omitempty"`
	LineText string `json:"line_text,omitempty"`
}

// Choice answers one row. At most one of New, Ignore, Link and Transfer; an absent category is the
// proposed one, null is none.
type Choice struct {
	New      bool                        `json:"new,omitempty"`
	Ignore   bool                        `json:"ignore,omitempty"`
	Link     *uuid.UUID                  `json:"link,omitempty"`
	Transfer *uuid.UUID                  `json:"transfer,omitempty"`
	Category entries.Nullable[uuid.UUID] `json:"category_id,omitzero"`
	Payee    *string                     `json:"payee,omitempty"`
}

// ImportChoices answers a preview.
type ImportChoices struct {
	Accounts []AccountChoice `json:"accounts"`
	Rows     []RowChoice     `json:"rows"`
	// Of a history file.
	Categories []CategoryChoice `json:"categories,omitempty"`
	// Of a file that starts before its account.
	Openings []OpeningChoice `json:"openings,omitempty"`
}

// OpeningChoice moves the start of the account of a key back, with its balance at that day; no balance
// takes the answer back.
type OpeningChoice struct {
	Key      string       `json:"key"`
	Currency string       `json:"currency"`
	Balance  *money.Money `json:"balance"`
}

// AccountChoice names the account of a key of the preview, or makes it.
type AccountChoice struct {
	Key      string      `json:"key"`
	Currency string      `json:"currency"`
	Account  *uuid.UUID  `json:"account_id"`
	Create   *NewAccount `json:"create"`
}

// NewAccount creates an account from a file; what it leaves out the file says.
type NewAccount struct {
	// Chosen by the client, so that a creation sent again makes no second account. None from an older one.
	ID             uuid.UUID    `json:"id"`
	Name           string       `json:"name"`
	Type           string       `json:"type"`
	OpeningBalance *money.Money `json:"opening_balance"`
	OpeningDate    *string      `json:"opening_date"`
}

// RowChoice is the choice of one row.
type RowChoice struct {
	Position int    `json:"position"`
	Choice   Choice `json:"choice"`
}

// storedRow is what import_row.data holds: the row as read.
type storedRow struct {
	Key      string         `json:"key"`
	Currency string         `json:"currency"`
	Name     string         `json:"name,omitempty"`
	Row      *statement.Row `json:"row,omitempty"`
	Rejected string         `json:"rejected,omitempty"`
	Raw      string         `json:"raw,omitempty"`
	// Of a rejected row, what could be read of it: the amount of a file of securities, a workbook or a
	// PDF, the day of a PDF.
	Amount   string `json:"amount,omitempty"`
	BookedOn string `json:"booked_on,omitempty"`
}

type savedMapping struct {
	Mapping *statement.Mapping `json:"mapping"`
	Header  []string           `json:"header"`
	// Of a history: what each category of the file stands for, by its name. null is none.
	Categories map[string]*uuid.UUID `json:"categories,omitempty"`
	// Of a file of securities: the start moved back, the balance then, by currency.
	Openings map[string]string `json:"openings,omitempty"`
	// Of a PDF file: where it stands.
	Checks   []storedCheck `json:"checks,omitempty"`
	Unproven bool          `json:"unproven,omitempty"`
	// The accounts, by key and currency, that were taken from the other Viseca format: nothing says
	// that the card is the same until the person answers or imports.
	Guessed [][2]string `json:"guessed,omitempty"`
}

func importError(err error) error {
	switch {
	case errors.Is(err, statement.ErrTooLarge):
		return &terms.ErrRule{Code: "too_large", Field: "file"}
	case errors.Is(err, statement.ErrUnknownDocument):
		return &terms.ErrRule{Code: "import_format", Field: "file"}
	case errors.Is(err, statement.ErrEncrypted):
		return &terms.ErrRule{Code: "encrypted_file", Field: "file"}
	case errors.Is(err, statement.ErrUnreliable):
		return &terms.ErrRule{Code: "unreliable_file", Field: "file"}
	case errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded):
		return err
	}
	// The reader's message names a line, never what the file holds.
	return &terms.ErrRule{Code: "unreadable_file", Field: "file"}
}

// escapes finds what a NUL is written as in JSON, and passes over escaped backslashes.
var escapes = regexp.MustCompile(`\\\\|\\u0000`)

// plainText drops what neither the database nor a screen takes, and cuts to max characters.
func plainText(s string, max int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp) {
			if unicode.IsSpace(r) {
				return ' '
			}
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, ""))
	s = strings.TrimSpace(norm.NFC.String(s))
	if r := []rune(s); len(r) > max {
		s = strings.TrimSpace(string(r[:max]))
	}
	return s
}

// amountOf is a figure of a file, or nil when the books cannot hold it in this currency.
func amountOf(d interface{ String() string }, currency string) *money.Money {
	m, err := money.Parse(d.String(), currency)
	if err != nil {
		return nil
	}
	return &m
}

func rowDate(r *statement.Row) string {
	for _, d := range []string{r.OperatedOn, r.BookedOn, r.ValueOn} {
		if d != "" {
			return d
		}
	}
	return ""
}

// bookDate is the day that the opening date of an account is compared with.
func bookDate(r *statement.Row) string {
	if r.BookedOn != "" {
		return r.BookedOn
	}
	return rowDate(r)
}

type fileAccount struct {
	key, currency, name string
	from, to            string
	opening, closing    *money.Money
}

// balances are what a file without balance records says before and after its rows: each row gives the
// balance after it, so the one before nothing else and the one after nothing else are the two ends.
func balances(rows []statement.Row, currency string) (opening, closing *money.Money) {
	with := slices.DeleteFunc(slices.Clone(rows), func(r statement.Row) bool { return r.Pending != "" || r.Balance == nil })
	if len(with) == 0 {
		return nil, nil
	}
	slices.SortStableFunc(with, func(a, b statement.Row) int { return strings.Compare(bookDate(&a), bookDate(&b)) })
	before, after := map[string]int{}, map[string]int{}
	for _, r := range with {
		before[r.Balance.Sub(r.Amount).String()]++
		after[r.Balance.String()]++
	}
	// ends counts the loose ends of one side; none means the rows come back to where they started.
	ends := func(have, other map[string]int, fallback string) (*money.Money, bool) {
		count := 0
		for v, n := range have {
			if n > other[v] {
				count += n - other[v]
				if count == 1 {
					fallback = v
				}
			}
		}
		m, err := money.Parse(fallback, currency)
		if err != nil {
			return nil, false
		}
		return &m, count <= 1
	}
	first, last := with[0], with[len(with)-1]
	start := first.Balance.Sub(first.Amount).String()
	opening, whole := ends(before, after, start)
	// A chain broken in the middle says nothing sure of its end: no closing to compare with.
	closing, _ = ends(after, before, last.Balance.String())
	if !whole {
		opening, _ = ends(nil, nil, start)
		closing = nil
	}
	return opening, closing
}

// nameCard gives the card of a Viseca file to the settlement rows, which name none: they are those
// of the card of the file, when there is one.
func nameCard(statements []statement.Statement) {
	cards := map[string]bool{}
	for _, st := range statements {
		if st.Account != "" {
			cards[st.Account] = true
		}
	}
	if len(cards) != 1 {
		return
	}
	for i := range statements {
		for card := range cards {
			statements[i].Account = card
		}
	}
}

// take widens the account by a statement of it: several statements of one account in a file are one
// period.
func (a *fileAccount) take(st statement.Statement) {
	first := st.From != "" && (a.from == "" || st.From < a.from)
	if st.Opening != nil && (a.opening == nil || first) {
		a.opening = amountOf(st.Opening, st.Currency)
	}
	if st.Closing != nil && (a.closing == nil || st.To >= a.to) {
		a.closing = amountOf(st.Closing, st.Currency)
	}
	if first {
		a.from = st.From
	}
	a.to = max(a.to, st.To)
}

// fromRows completes the account with what its rows say: the days of those booked and, for Revolut,
// the balances.
func (a *fileAccount) fromRows(format string, rows []statement.Row) {
	for _, r := range rows {
		if d := bookDate(&r); r.Pending == "" && d != "" {
			if a.from == "" || d < a.from {
				a.from = d
			}
			a.to = max(a.to, d)
		}
	}
	if format == "revolut" {
		a.opening, a.closing = balances(rows, a.currency)
	}
	for _, d := range []*string{&a.from, &a.to} {
		if *d != "" && accounts.CheckDate(*d, "date") != nil {
			*d = ""
		}
	}
}

// refuseUntaken turns the rows that talent does not take into rejections: a movement of staking, and a
// reward whose currency nothing in the file tells. A statement left without a row opens no account.
func refuseUntaken(res *statement.Result) {
	statements := res.Statements[:0]
	for _, st := range res.Statements {
		rows := st.Rows[:0]
		for _, r := range st.Rows {
			reason, m := "", r.Security
			switch {
			case m != nil && (m.Kind == "stake" || m.Kind == "unstake"):
				reason = "kind"
			case m != nil && m.Kind == "reward" && r.Currency == "":
				reason = "currency"
			default:
				rows = append(rows, r)
				continue
			}
			// The library keeps no text of the line: these figures let a person find it.
			raw := r.OperatedOn + " " + r.Text
			if m != nil {
				raw += " " + m.Quantity.String()
			}
			res.Rejected = append(res.Rejected, statement.Rejection{Line: r.Line, Raw: raw, Reason: reason})
		}
		if len(rows) > 0 || len(st.Rows) == 0 {
			st.Rows = rows
			statements = append(statements, st)
		}
	}
	res.Statements = statements
}

// read turns the parsed file into accounts and rows in file order.
func readImport(res statement.Result) (accounts []*fileAccount, rows []storedRow) {
	refuseUntaken(&res)
	if res.Format == "viseca" {
		nameCard(res.Statements)
	}
	at := map[[2]string]*fileAccount{}
	perAccount := map[*fileAccount][]statement.Row{}
	type placed struct {
		line int
		row  storedRow
	}
	var all []placed
	for _, st := range res.Statements {
		key := [2]string{st.Account, st.Currency}
		a := at[key]
		if a == nil {
			a = &fileAccount{key: st.Account, currency: st.Currency, name: plainText(st.Name, 100)}
			at[key] = a
			accounts = append(accounts, a)
		}
		a.take(st)
		for _, r := range st.Rows {
			perAccount[a] = append(perAccount[a], r)
			all = append(all, placed{r.Line, storedRow{Key: st.Account, Currency: st.Currency, Name: a.name, Row: &r}})
		}
	}
	for _, a := range accounts {
		a.fromRows(res.Format, perAccount[a])
	}
	for _, r := range res.Rejected {
		row := storedRow{Rejected: r.Reason, Raw: plainText(r.Raw, 2000), BookedOn: r.BookedOn}
		if r.Amount != nil {
			row.Amount, row.Currency = r.Amount.String(), r.Currency
		}
		all = append(all, placed{r.Line, row})
	}
	slices.SortStableFunc(all, func(a, b placed) int { return a.line - b.line })
	for _, p := range all {
		rows = append(rows, p.row)
	}
	return accounts, rows
}

// knownMapping is how the columns under header were read in the last import that was written, or,
// to correct them, in the preview that waits. ask reports that the currency cannot be taken for
// granted: the file names none and the caller keeps accounts in several.
func (s *Service) knownMapping(ctx context.Context, who store.Who, header []string, remap bool) (m *statement.Mapping, ask bool, err error) {
	if len(header) == 0 {
		return nil, false, nil
	}
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		var found savedMapping
		err := tx.QueryRow(ctx, `SELECT mapping FROM import WHERE space_id = `+base.CurSpace+` AND author = `+base.CurUser+`
			AND (state = 'done' OR $2 AND state = 'preview') AND mapping->'header' = $1
			ORDER BY state = 'preview' DESC, created_at DESC, id DESC LIMIT 1`, header, remap).Scan(&found)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if m = found.Mapping; m == nil || m.Currency != 0 {
			return nil
		}
		editable, err := s.editableAccounts(ctx, tx)
		currencies := map[string]bool{}
		for _, a := range editable {
			if !a.closed {
				currencies[a.currency] = true
			}
		}
		ask = len(currencies) > 1
		return err
	})
	return m, ask, err
}

// waitingAccounts puts into chosen the accounts of the preview that waits, when it is of the file of
// this hash.
func waitingAccounts(ctx context.Context, tx pgx.Tx, hash string, chosen map[[2]string]uuid.UUID) error {
	rows, err := tx.Query(ctx, `SELECT a.key, a.currency, a.account_id, i.mapping
		FROM import_account a JOIN import i ON i.space_id = a.space_id AND i.id = a.import_id
		WHERE a.space_id = `+base.CurSpace+` AND i.author = `+base.CurUser+` AND i.state = 'preview' AND i.file_hash = $1
		  AND a.account_id IS NOT NULL`, hash)
	if err != nil {
		return err
	}
	var key, currency string
	var id uuid.UUID
	var mapping []byte
	_, err = pgx.ForEachRow(rows, []any{&key, &currency, &id, &mapping}, func() error {
		// A guess is no choice to keep.
		if !isGuess(mapping, [2]string{key, currency}) {
			chosen[[2]string{key, currency}] = id
		}
		return nil
	})
	return err
}

// layoutFor is the columns of a known layout; where they start and how they are written are those
// guessed of this file.
func layoutFor(known, guessed statement.Mapping) *statement.Mapping {
	known.Skip, known.Encoding, known.Separator = guessed.Skip, guessed.Encoding, guessed.Separator
	return &known
}

// period is the first and the last day of the accounts of a file, "" for none.
func period(accounts []*fileAccount) (from, to string) {
	for _, a := range accounts {
		if a.from != "" && (from == "" || a.from < from) {
			from = a.from
		}
		to = max(to, a.to)
	}
	return from, to
}

// peek is the period of a file, so that several are imported oldest first. An unknown CSV is read
// with the guessed columns; a file that cannot be read has no period, and its preview says why.
func (s *Service) peek(ctx context.Context, who store.Who, format string, file ImportFile) (out Preview, err error) {
	mapping := file.Mapping
	if format == "csv" && mapping == nil {
		guessed, header, _, err := statement.Guess(file.Data)
		if err != nil {
			return out, nil
		}
		known, _, err := s.knownMapping(ctx, who, header, false)
		if err != nil {
			return out, err
		}
		if mapping = &guessed; known != nil {
			mapping = layoutFor(*known, guessed)
		}
		// Any currency: only the days are read here.
		if mapping.Currency == 0 && mapping.Money == "" {
			mapping.Money = "CHF"
		}
	}
	res, err := statement.Parse(ctx, format, bytes.NewReader(file.Data), mapping)
	if err != nil {
		return out, nil
	}
	accounts, _ := readImport(res)
	out.From, out.To = period(accounts)
	return out, nil
}

// csvLayout is how the columns of a CSV are to be read.
type csvLayout struct {
	mapping *statement.Mapping
	header  []string
	// Where the header of this very file is, to check that no line under it is passed over; -1 for unknown.
	skip int
	// ask is set alone, when the columns are to be said first.
	ask *NeedsMapping
}

// csvColumns takes the columns given, else those of the known layout of this header.
func (s *Service) csvColumns(ctx context.Context, who store.Who, file ImportFile) (out csvLayout, err error) {
	out = csvLayout{mapping: file.Mapping, skip: -1}
	guessed, header, sample, err := statement.Guess(file.Data)
	// Too large is so with the columns given too: the check of DataLines needs what was guessed.
	if err != nil && (out.mapping == nil || errors.Is(err, statement.ErrTooLarge)) {
		return out, importError(err)
	}
	out.header = header
	if err == nil {
		out.skip = guessed.Skip
	}
	if out.mapping != nil && !file.Remap {
		return out, nil
	}
	known, ask, err := s.knownMapping(ctx, who, header, file.Remap)
	if err != nil {
		return out, err
	}
	filled := &guessed
	if known != nil {
		filled = layoutFor(*known, guessed)
	}
	if known == nil || ask || file.Remap {
		out.ask = &NeedsMapping{*filled, header, sample}
		return out, nil
	}
	out.mapping = filled
	return out, nil
}

// refusedFile is the error of a file that does not read: of the columns, when the caller gave them.
func refusedFile(file ImportFile, err error) error {
	said := importError(err)
	var rule *terms.ErrRule
	if file.Mapping != nil && errors.As(said, &rule) && rule.Code == "unreadable_file" {
		return &terms.ErrRule{Code: "unreadable_file", Field: "mapping"}
	}
	return said
}

// linesRead counts the lines of the file that res accounts for, as rows or as rejections.
func linesRead(res statement.Result) int {
	read := len(res.Rejected)
	for _, st := range res.Statements {
		for _, r := range st.Rows {
			// The row of a split stands for as many lines of the file.
			read += max(1, len(r.Parts))
		}
	}
	return read
}

// rowData writes the rows as import_row.data holds them.
func rowData(rows []storedRow) ([]string, error) {
	data := make([]string, len(rows))
	for i, r := range rows {
		b, err := json.Marshal(r)
		if err != nil {
			return nil, err
		}
		// jsonb takes no NUL. An escaped backslash comes first: what follows it is only text.
		data[i] = escapes.ReplaceAllStringFunc(string(b), func(e string) string {
			if e == `\u0000` {
				return ""
			}
			return e
		})
	}
	return data, nil
}

// figure is an amount as it is stored, nil for none.
func figure(m *money.Money) *string {
	if m == nil {
		return nil
	}
	v := m.String()
	return &v
}

// PreviewImport reads the file and stores the preview of the caller, in the place of the one there
// was. For an unknown CSV layout it stores nothing and gives NeedsMapping.
func (s *Service) PreviewImport(ctx context.Context, who store.Who, file ImportFile) (out Preview, err error) {
	head := file.Data[:min(len(file.Data), 4096)]
	format, ok := statement.Detect(head)
	if !ok && file.Mapping != nil && bytes.IndexByte(head, 0) < 0 {
		format, ok = "csv", true
	}
	if !ok {
		return out, &terms.ErrRule{Code: "import_format", Field: "file"}
	}
	if file.Peek {
		return s.peek(ctx, who, format, file)
	}
	layout := csvLayout{mapping: file.Mapping, skip: -1}
	var stored any
	if format == "csv" {
		if layout, err = s.csvColumns(ctx, who, file); err != nil {
			return out, err
		}
		if layout.ask != nil {
			return Preview{NeedsMapping: layout.ask}, nil
		}
		stored = savedMapping{Mapping: layout.mapping, Header: layout.header}
	}
	res, err := parseImport(ctx, format, file, layout)
	if err != nil {
		return out, err
	}
	// A workbook is "xlsx" until it is read: what is stored, shown and looked up is its bank.
	format = res.Format
	stored = withProof(stored, res)
	accounts, rows := readImport(res)
	name := plainText(file.Name, 255)
	if name == "" {
		name = format
	}
	sum := sha256.Sum256(file.Data)

	err = s.db.Write(ctx, who, func(tx pgx.Tx, _ int64) error {
		id, chosen, err := s.replacePreview(ctx, tx, format, name, hex.EncodeToString(sum[:]), stored)
		if err != nil {
			return err
		}
		if err := s.addPreviewAccounts(ctx, tx, id, format, accounts, chosen); err != nil {
			return err
		}
		data, err := rowData(rows)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO import_row (space_id, import_id, position, data, decision, reason)
			SELECT `+base.CurSpace+`, $1, n, d::jsonb, 'new', '' FROM unnest($2::text[]) WITH ORDINALITY x(d, n)`, id, data); err != nil {
			return err
		}
		d, err := s.decide(ctx, tx)
		if err != nil {
			return err
		}
		out = d.preview()
		if err := s.previewLogos(ctx, tx, &out); err != nil {
			return err
		}
		return d.save(ctx, tx, nil)
	})
	return out, err
}

// parseImport reads the file, and refuses one of which a line of a CSV would be lost.
func parseImport(ctx context.Context, format string, file ImportFile, layout csvLayout) (statement.Result, error) {
	res, err := statement.Parse(ctx, format, bytes.NewReader(file.Data), layout.mapping)
	if err != nil {
		return res, refusedFile(file, err)
	}
	if format == "csv" && layout.skip >= 0 {
		lines, above, err := statement.DataLines(file.Data, layout.mapping, layout.skip)
		if err != nil {
			return res, refusedFile(file, err)
		}
		// A row left out without a word is worse than a file refused.
		if linesRead(res) != lines {
			return res, &terms.ErrRule{Code: "unreadable_file", Field: "file"}
		}
		// Shown with their text, beside the rows: they neither vanish nor keep the file out.
		res.Rejected = append(res.Rejected, above...)
	}
	return res, nil
}

// replacePreview puts an empty preview in the place of the one there was, and gives the accounts that
// its keys are to take.
func (s *Service) replacePreview(ctx context.Context, tx pgx.Tx, format, name, hash string, stored any) (id uuid.UUID, chosen map[[2]string]uuid.UUID, err error) {
	id = uuid.NewV7()
	// What the preview being replaced had chosen is kept: an account made for it is not made twice.
	raw, err := json.Marshal(stored)
	if err != nil {
		return id, nil, err
	}
	if chosen, err = s.lastChosen(ctx, tx, format, sourceOf(format, raw)); err != nil {
		return id, nil, err
	}
	// The preview of this very file, its columns corrected: the account it was given stays.
	if err := waitingAccounts(ctx, tx, hash, chosen); err != nil {
		return id, nil, err
	}
	if _, err := tx.Exec(ctx, "DELETE FROM import WHERE space_id = "+base.CurSpace+" AND author = "+base.CurUser+
		" AND state = 'preview'"); err != nil {
		return id, nil, err
	}
	_, err = tx.Exec(ctx, `INSERT INTO import (space_id, id, author, state, format, file_name, file_hash, mapping)
		VALUES (`+base.CurSpace+`, $1, `+base.CurUser+`, 'preview', $2, $3, $4, $5)`, id, format, name, hash, stored)
	return id, chosen, err
}

func (s *Service) addPreviewAccounts(ctx context.Context, tx pgx.Tx, id uuid.UUID, format string, accounts []*fileAccount,
	chosen map[[2]string]uuid.UUID) error {
	editable, err := s.editableAccounts(ctx, tx)
	if err != nil {
		return err
	}
	other, err := otherViseca(ctx, tx, format, editable)
	if err != nil {
		return err
	}
	var guessed [][2]string
	for _, a := range accounts {
		k := [2]string{a.key, a.currency}
		account := matchAccount(editable, format, a.key, a.currency, cmp.Or(chosen[k], other[a.currency]))
		if chosen[k] == uuid.Nil() && account != nil && *account == other[a.currency] {
			guessed = append(guessed, k)
		}
		if _, err := tx.Exec(ctx, `INSERT INTO import_account
			(space_id, import_id, key, account_id, currency, opening, closing, from_on, to_on)
			SELECT `+base.CurSpace+`, $1, $2, $3, code, $5::text::numeric, $6::text::numeric,
			  nullif($7, '')::date, nullif($8, '')::date FROM currency WHERE code = $4`,
			id, a.key, account, a.currency, figure(a.opening), figure(a.closing), a.from, a.to); err != nil {
			return err
		}
	}
	if guessed == nil {
		return nil
	}
	return saveGuessed(ctx, tx, id, guessed)
}

// saveGuessed keeps, with the import id, which of its accounts are guesses.
func saveGuessed(ctx context.Context, tx pgx.Tx, id uuid.UUID, guessed [][2]string) error {
	_, err := tx.Exec(ctx, "UPDATE import SET mapping = coalesce(mapping, '{}') || jsonb_build_object('guessed', $2::jsonb) WHERE space_id = "+
		base.CurSpace+" AND id = $1", id, guessed)
	return err
}

// isGuess reports that mapping holds the account of k as a guess.
func isGuess(mapping []byte, k [2]string) bool {
	var m savedMapping
	_ = json.Unmarshal(mapping, &m)
	return slices.Contains(m.Guessed, k)
}

// otherViseca gives, per currency, the account that the caller chose for the other Viseca format: its
// CSV and its PDF do not name a card alike. With several, there is none and the person is asked.
func otherViseca(ctx context.Context, tx pgx.Tx, format string, editable map[uuid.UUID]editableAccount) (map[string]uuid.UUID, error) {
	other, ok := map[string]string{"viseca": "viseca-pdf", "viseca-pdf": "viseca"}[format]
	if !ok {
		return nil, nil
	}
	rows, err := tx.Query(ctx, `SELECT DISTINCT a.currency, a.account_id
		FROM import_account a JOIN import i ON i.space_id = a.space_id AND i.id = a.import_id
		WHERE a.space_id = `+base.CurSpace+` AND i.author = `+base.CurUser+` AND i.state = 'done' AND i.format = $1
		  AND a.account_id IS NOT NULL`, other)
	if err != nil {
		return nil, err
	}
	found := map[string][]uuid.UUID{}
	var currency string
	var id uuid.UUID
	if _, err := pgx.ForEachRow(rows, []any{&currency, &id}, func() error {
		if _, ok := editable[id]; ok {
			found[currency] = append(found[currency], id)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	out := map[string]uuid.UUID{}
	for currency, ids := range found {
		if len(ids) == 1 {
			out[currency] = ids[0]
		}
	}
	return out, nil
}

// CurrentPreview is the preview of the caller, decided anew.
func (s *Service) CurrentPreview(ctx context.Context, who store.Who) (out Preview, err error) {
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		d, err := s.decide(ctx, tx)
		if err != nil {
			return err
		}
		out = d.preview()
		return s.previewLogos(ctx, tx, &out)
	})
	return out, err
}

// ChooseImport names or makes accounts, and answers rows.
func (s *Service) ChooseImport(ctx context.Context, who store.Who, in ImportChoices) (out Preview, err error) {
	err = s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		d, err := s.decide(ctx, tx)
		if err != nil {
			return err
		}
		before := d.preview().Rows
		if err := s.chooseAccounts(ctx, tx, seq, d, in.Accounts); err != nil {
			return err
		}
		if len(in.Accounts) > 0 {
			if d, err = s.decide(ctx, tx); err != nil {
				return err
			}
		}
		if len(in.Openings) > 0 {
			if err := d.sayOpenings(ctx, tx, in.Openings); err != nil {
				return err
			}
			if d, err = s.decide(ctx, tx); err != nil {
				return err
			}
		}
		if len(in.Categories) > 0 {
			if err := d.sayCategories(ctx, tx, in.Categories); err != nil {
				return err
			}
			if d, err = s.decide(ctx, tx); err != nil {
				return err
			}
		}
		given, err := d.answerRows(ctx, tx, in.Rows)
		if err != nil {
			return err
		}
		if d, err = s.decide(ctx, tx); err != nil {
			return err
		}
		if d.refusesAnswers(given) {
			return base.Invalid("rows")
		}
		out = d.preview()
		if err := s.previewLogos(ctx, tx, &out); err != nil {
			return err
		}
		// An account or a category concerns every row: the screen asks for them all again.
		if len(in.Accounts)+len(in.Categories)+len(in.Openings) > 0 {
			return d.save(ctx, tx, nil)
		}
		var changed map[int]bool
		out.Changed, changed, out.Moved = changedRows(before, out.Rows, given)
		return d.save(ctx, tx, changed)
	})
	return out, err
}

// chooseAccounts gives each key of the choices its account, chosen or made.
func (s *Service) chooseAccounts(ctx context.Context, tx pgx.Tx, seq int64, d *importDraft, choices []AccountChoice) error {
	made := map[[2]string]bool{} // the keys given a new account by this request
	for _, c := range choices {
		i := slices.IndexFunc(d.accounts, func(a *importAccount) bool { return a.masked == c.Key && a.currency == c.Currency })
		if i < 0 || (c.Account == nil) == (c.Create == nil) {
			return base.Invalid("accounts")
		}
		a := d.accounts[i]
		var id uuid.UUID
		if c.Account != nil {
			id = *c.Account
			if err := d.canTake(a, id); err != nil {
				return err
			}
		} else {
			if err := d.canMake(a, made[[2]string{a.key, a.currency}], c.Create.Type); err != nil {
				return err
			}
			var err error
			if id, err = s.accountFor(ctx, tx, seq, d, a, *c.Create); err != nil {
				return err
			}
			made[[2]string{a.key, a.currency}] = true
		}
		if _, err := tx.Exec(ctx, "UPDATE import_account SET account_id = $1 WHERE space_id = "+base.CurSpace+
			" AND import_id = $2 AND key = $3 AND currency = $4", id, d.id, a.key, a.currency); err != nil {
			return err
		}
		// Answered: no longer a guess.
		if k := [2]string{a.key, a.currency}; slices.Contains(d.guessed, k) {
			d.guessed = slices.DeleteFunc(d.guessed, func(g [2]string) bool { return g == k })
			if err := saveGuessed(ctx, tx, d.id, d.guessed); err != nil {
				return err
			}
		}
	}
	return nil
}

// canTake says why the account id cannot take the rows of a, or nil.
func (d *importDraft) canTake(a *importAccount, id uuid.UUID) error {
	to, ok := d.editable[id]
	if !ok {
		return terms.ErrNotFound
	}
	if securitiesFormats[d.format] != "" && !to.invest {
		return &terms.ErrRule{Code: "not_invest", Field: "accounts"}
	}
	if to.currency != a.currency {
		return &terms.ErrRule{Code: "currency_mismatch", Field: "accounts"}
	}
	return nil
}

// canMake says why no account of this type is made for a, or nil. made reports that this request has
// made one already.
func (d *importDraft) canMake(a *importAccount, made bool, accountType string) error {
	// What the file itself names is not made again, nor a key sent twice.
	if d.namedByFile(a) || made {
		return base.Invalid("accounts")
	}
	if securitiesFormats[d.format] != "" && accountType != "invest" {
		return &terms.ErrRule{Code: "not_invest", Field: "accounts"}
	}
	return nil
}

// answerRows stores the choices of rows, and gives the positions answered.
func (d *importDraft) answerRows(ctx context.Context, tx pgx.Tx, choices []RowChoice) (map[int]bool, error) {
	given := map[int]bool{}
	for _, c := range choices {
		if c.Position < 1 || c.Position > len(d.rows) || given[c.Position] {
			return nil, base.Invalid("rows")
		}
		if p := c.Choice.Payee; p != nil {
			clean, err := names.CleanPayee(*p)
			if err != nil {
				return nil, err
			}
			c.Choice.Payee = &clean
		}
		if id := c.Choice.Category.Value; id != nil {
			if _, err := names.CategoryTx(ctx, tx, *id); err != nil {
				return nil, base.Invalid("category_id")
			}
		}
		given[c.Position] = true
		if _, err := tx.Exec(ctx, "UPDATE import_row SET choice = $1 WHERE space_id = "+base.CurSpace+
			" AND import_id = $2 AND position = $3", c.Choice, d.id, c.Position); err != nil {
			return nil, err
		}
	}
	return given, nil
}

// refusesAnswers reports that an answer just given does not fit its row, or that two rows take one
// operation.
func (d *importDraft) refusesAnswers(given map[int]bool) bool {
	taken := map[uuid.UUID]bool{}
	for _, r := range d.rows {
		if given[r.position] && r.refused {
			return true
		}
		if c := r.choice; c != nil {
			for _, id := range []*uuid.UUID{c.Link, c.Transfer} {
				if id != nil {
					if taken[*id] {
						return true
					}
					taken[*id] = true
				}
			}
		}
	}
	return false
}

// changedRows are the rows that an answer of rows alone changed: those answered and those that read
// otherwise, their logo aside. at holds their positions; moved reports that one of them left its
// decision.
func changedRows(before, after []PreviewRow, given map[int]bool) (rows []PreviewRow, at map[int]bool, moved bool) {
	at = map[int]bool{}
	for i, row := range after {
		was, now := before[i], row
		was.Logo, now.Logo = nil, nil
		if !given[row.Position] && reflect.DeepEqual(was, now) {
			continue
		}
		at[row.Position] = true
		rows = append(rows, row)
		// A list of one decision, or of the doubts, gains or loses this row.
		moved = moved || was.Decision != now.Decision || now.Decision == "known" && was.Reason != now.Reason
	}
	return rows, at, moved
}

// accountFor makes the account of a key of the file, with what the file says of it.
func (s *Service) accountFor(ctx context.Context, tx pgx.Tx, seq int64, d *importDraft, a *importAccount, n NewAccount) (uuid.UUID, error) {
	suggested := d.suggest(a)
	in := accounts.AccountInput{ID: n.ID, Name: n.Name, Type: n.Type, Currency: a.currency, OpeningBalance: suggested.OpeningBalance,
		OpeningDate: suggested.OpeningDate}
	if in.OpeningDate == "" {
		in.OpeningDate = s.db.Now().Format(time.DateOnly)
	}
	if n.OpeningBalance != nil {
		in.OpeningBalance = *n.OpeningBalance
	}
	if n.OpeningDate != nil {
		in.OpeningDate = *n.OpeningDate
	}
	// The IBAN, else what names a pocket or a card, so that a later file finds the account.
	if iban, err := accounts.CleanIBAN(a.key); err == nil {
		in.IBAN = iban
	}
	if err := in.Check(); err != nil {
		return uuid.Nil(), err
	}
	account, err := s.accounts.AddAccountTx(ctx, tx, seq, in)
	return account.ID, err
}

// DropPreview forgets the preview of the caller; an account it made stays.
func (s *Service) DropPreview(ctx context.Context, who store.Who) error {
	return s.db.Write(ctx, who, func(tx pgx.Tx, _ int64) error {
		_, err := tx.Exec(ctx, "DELETE FROM import WHERE space_id = "+base.CurSpace+" AND author = "+base.CurUser+" AND state = 'preview'")
		return err
	})
}

// ImportSummary is one import of the caller.
type ImportSummary struct {
	ID       uuid.UUID `json:"id"`
	FileName string    `json:"file_name"`
	Format   string    `json:"format"`
	DoneAt   time.Time `json:"done_at"`
	Added    int       `json:"added"`
	Linked   int       `json:"linked"`
	Known    int       `json:"known"`
	Ignored  int       `json:"ignored"`
	Rejected int       `json:"rejected"`
}

// Imports lists the caller's imports that still stand, the latest first, 50 at most.
func (s *Service) Imports(ctx context.Context, who store.Who) (list []ImportSummary, err error) {
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT i.id, i.file_name, i.format, i.done_at,
			count(*) FILTER (WHERE r.decision = 'new'), count(*) FILTER (WHERE r.decision = 'link'),
			count(*) FILTER (WHERE r.decision = 'known'), count(*) FILTER (WHERE r.decision = 'ignored'),
			count(*) FILTER (WHERE r.decision = 'rejected')
			FROM import i LEFT JOIN import_row r ON r.space_id = i.space_id AND r.import_id = i.id
			WHERE i.space_id = `+base.CurSpace+` AND i.author = `+base.CurUser+` AND i.state = 'done'
			GROUP BY i.space_id, i.id ORDER BY i.done_at DESC, i.id DESC LIMIT 50`)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, pgx.RowToStructByPos[ImportSummary])
		for i := range list {
			list[i].DoneAt = list[i].DoneAt.UTC()
		}
		return err
	})
	return list, err
}

// maskKey shows the last four characters of what names an account; a Revolut pocket is no secret, nor
// the one account of Lendosphere, named after its platform.
func maskKey(format, key string, used map[string]bool, currency string) string {
	shown := key
	if format != "revolut" && format != "lendosphere" && !strings.HasPrefix(key, "revolut:") && len([]rune(key)) > 4 {
		shown = "•••• " + accounts.Last4(key)
	}
	out := shown
	for n := 2; used[out+"\x00"+currency]; n++ {
		out = shown + " (" + strconv.Itoa(n) + ")"
	}
	used[out+"\x00"+currency] = true
	return out
}
