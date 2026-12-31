package export

import (
	"archive/zip"
	"cmp"
	"context"
	"encoding/csv"
	"encoding/json"
	"io"
	"strconv"
	"strings"
	"time"
	"unicode"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/budgets"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/imports"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/loans"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/plan"
	"github.com/fjacquet/talent/internal/ledger/reports"
	"github.com/fjacquet/talent/internal/ledger/securities"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// Everything one person sees of a space, as a ZIP. docs/export.md describes every field.

// ExportFormat and ExportVersion are what talent.json says of itself; a restore reads no other.
const (
	ExportFormat  = "talent-export"
	ExportVersion = 1
	exportBatch   = 1000
)

// Document is talent.json. The long lists are written one item at a time, after the others.
type Document struct {
	Format     string            `json:"format"`
	Version    int               `json:"version"`
	ExportedAt time.Time         `json:"exported_at"`
	ExportedBy uuid.UUID         `json:"exported_by"`
	Family     ExportFamily      `json:"family"`
	Members    []accounts.Member `json:"members"`
	// Former are those who left and whose names the history still shows.
	Former     []ExportPerson     `json:"former_members"`
	Categories []ExportCategory   `json:"categories"`
	Projects   []ExportProject    `json:"projects,omitempty"`
	Known      []ExportKnownRow   `json:"known_labels"`
	Once       []names.OncePair   `json:"label_once,omitempty"`
	Aliases    []names.PayeeAlias `json:"payee_aliases,omitempty"`
	Sites      []ExportSite       `json:"known_sites"`
	Payees     []ExportPayee      `json:"payees"`
	Accounts   []ExportAccount    `json:"accounts"`
	Imports    []ExportImport     `json:"imports"`
	Statements []ExportStatement  `json:"statements"`
	Schedules  []ExportSchedule   `json:"schedules"`
	// Budgets are those the person sees, and Goals their own.
	Budgets    []ExportBudget        `json:"budgets"`
	Goals      []ExportGoal          `json:"goals"`
	Loans      []ExportLoan          `json:"loans,omitempty"`
	Claims     []ExportClaim         `json:"claims,omitempty"`
	Ignored    []ExportIgnored       `json:"ignored_regulars,omitempty"`
	Reports    []reports.SavedReport `json:"saved_reports"`
	Rules      []imports.ImportRule  `json:"import_rules"`
	Holdings   []securities.Holding  `json:"holdings,omitempty"`
	Trades     []securities.Trade    `json:"trades,omitempty"`
	Prices     []ExportPrice         `json:"prices,omitempty"`
	Quotes     []ExportQuote         `json:"quotes,omitempty"`
	Splits     []ExportSplit         `json:"quote_splits,omitempty"`
	Operations []entries.Operation   `json:"operations,omitempty"`
	BankLines  []ExportBankLine      `json:"bank_lines,omitempty"`
	Links      []ExportAllocation    `json:"allocations,omitempty"`
	Entries    []ExportEntry         `json:"history_entries,omitempty"`
	History    []ExportChange        `json:"history,omitempty"`
}

// ExportPerson names somebody who is no longer a member.
type ExportPerson struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// ExportCategory adds what the search for the sites of merchants asks of a category.
type ExportCategory struct {
	names.Category
	Shops  bool `json:"shops"`
	People bool `json:"people"`
}

// ExportProject is a project; the operations name theirs.
type ExportProject struct {
	ID       uuid.UUID   `json:"id"`
	Name     string      `json:"name"`
	Amount   money.Money `json:"amount"`
	ClosedAt *time.Time  `json:"closed_at,omitempty"`
}

// ExportSite is the site that the family keeps for a name; without one, it refused one.
type ExportSite struct {
	Label string `json:"label"`
	Site  string `json:"site,omitempty"`
	File  string `json:"file,omitempty"`
}

// ExportSchedule is a repeating operation with the days that it has written.
type ExportSchedule struct {
	plan.Series
	Occurrences []plan.Mark `json:"occurrences,omitempty"`
}

// ExportStatement is one check of an account against its bank, draft or validated.
type ExportStatement struct {
	ID         uuid.UUID    `json:"id"`
	Account    uuid.UUID    `json:"account_id"`
	State      string       `json:"state"`
	From       string       `json:"from"`
	To         string       `json:"to"`
	Opening    money.Money  `json:"opening"`
	Closing    money.Money  `json:"closing"`
	Author     uuid.UUID    `json:"author"`
	DoneAt     *time.Time   `json:"done_at,omitempty"`
	AuthorDone *uuid.UUID   `json:"author_done,omitempty"`
	Ticks      []ExportTick `json:"ticks,omitempty"`
}

// ExportBudget is a budget with every amount of its lines. SharedWith is told of one's own.
type ExportBudget struct {
	ID         uuid.UUID          `json:"id"`
	Owner      uuid.UUID          `json:"owner_id"`
	Name       string             `json:"name"`
	Currency   string             `json:"currency"`
	Accounts   []uuid.UUID        `json:"account_ids"`
	SharedWith []uuid.UUID        `json:"shared_with,omitempty"`
	Lines      []ExportBudgetLine `json:"lines"`
}

// ExportBudgetLine is a line of one.
type ExportBudgetLine struct {
	ID       uuid.UUID      `json:"id"`
	Category *uuid.UUID     `json:"category_id,omitempty"`
	Side     string         `json:"side"`
	Every    int            `json:"every"`
	Unit     string         `json:"unit"`
	Starts   terms.Date     `json:"starts_on"`
	Ends     *terms.Date    `json:"ends_on,omitempty"`
	Carry    bool           `json:"carry"`
	Amounts  []ExportAmount `json:"amounts"`
}

// ExportAmount is the amount of each period from the one that starts on From.
type ExportAmount struct {
	From   terms.Date  `json:"from_on"`
	Amount money.Money `json:"amount"`
}

// ExportGoal is a savings goal.
type ExportGoal struct {
	ID      uuid.UUID   `json:"id"`
	Name    string      `json:"name"`
	Account uuid.UUID   `json:"account_id"`
	Target  money.Money `json:"target"`
	Due     *terms.Date `json:"due_on,omitempty"`
	// SetAside is absent from older exports.
	SetAside *money.Money `json:"set_aside,omitempty"`
	// Every, Anchor and SetOn are those of a provision.
	Every  int         `json:"every_months,omitempty"`
	Anchor *terms.Date `json:"due_anchor,omitempty"`
	SetOn  *terms.Date `json:"set_on,omitempty"`
	// Raised is what was put aside in the month of RaisedOn, for the month of the export alone.
	Raised   *money.Money `json:"raised,omitempty"`
	RaisedOn *terms.Date  `json:"raised_on,omitempty"`
}

// ExportLoan is the terms of a loan account, with what recorded its instalments.
type ExportLoan struct {
	Account uuid.UUID `json:"account_id"`
	loans.LoanTerms
	Records []ExportInstalment `json:"records,omitempty"`
}

// ExportInstalment names the operations of the loan that recorded the instalment of Day.
type ExportInstalment struct {
	Day     terms.Date `json:"day"`
	Arrival uuid.UUID  `json:"arrival_id"`
	Expense *uuid.UUID `json:"expense_id,omitempty"`
}

// ExportClaim is an expense that somebody is to pay back, with the money entries linked to it.
type ExportClaim struct {
	Operation uuid.UUID         `json:"operation_id"`
	Account   uuid.UUID         `json:"account_id"`
	Amount    money.Money       `json:"amount"`
	From      *uuid.UUID        `json:"from_payee_id,omitempty"`
	ClosedAt  *time.Time        `json:"closed_at,omitempty"`
	Parts     []ExportClaimPart `json:"parts,omitempty"`
}

// ExportClaimPart is what one money entry, on its own account, paid back.
type ExportClaimPart struct {
	Refund  uuid.UUID   `json:"refund_id"`
	Account uuid.UUID   `json:"account_id"`
	Amount  money.Money `json:"amount"`
}

// ExportIgnored is a payment that comes back and that the exporter no longer wants proposed.
type ExportIgnored struct {
	Account uuid.UUID `json:"account_id"`
	Payee   uuid.UUID `json:"payee_id"`
}

// ExportTick is what a person said of one operation in a statement.
type ExportTick struct {
	Operation uuid.UUID `json:"operation_id"`
	Ticked    bool      `json:"ticked"`
}

// ExportFamily is the space the export was made of.
type ExportFamily struct {
	ID       uuid.UUID `json:"id"`
	Name     string    `json:"name"`
	Timezone string    `json:"timezone"`
}

// ExportKnownRow is a label that leads to a category.
type ExportKnownRow struct {
	Kind     string    `json:"kind"`
	Sense    string    `json:"sense"`
	Label    string    `json:"label"`
	Category uuid.UUID `json:"category_id"`
	Position int       `json:"position"`
}

// ExportLogo is a picture of the ZIP, and where it was found.
type ExportLogo struct {
	ID   uuid.UUID `json:"id"`
	File string    `json:"file"`
	Site string    `json:"site,omitempty"`
}

// ExportPayee is a payee as the person sees it.
type ExportPayee struct {
	ID     uuid.UUID   `json:"id"`
	Name   string      `json:"name"`
	Shared bool        `json:"shared"`
	Logo   *ExportLogo `json:"logo,omitempty"`
	// SiteRefused: no site is to be looked for.
	SiteRefused bool `json:"site_refused,omitempty"`
	// MergedInto: this name was merged into that payee, and still leads to it.
	MergedInto *uuid.UUID `json:"merged_into,omitempty"`
}

// ExportAccount holds, at the balance level, the balance and the arrangement only.
type ExportAccount struct {
	ID       uuid.UUID `json:"id"`
	Name     string    `json:"name"`
	Type     string    `json:"type"`
	Currency string    `json:"currency"`
	Closed   bool      `json:"closed"`
	Pension  string    `json:"pension,omitempty"`
	// ClosedAt is for who reads the account, as the rest of what is private to it.
	ClosedAt       *time.Time       `json:"closed_at,omitempty"`
	Level          string           `json:"level"`
	Balance        *money.Money     `json:"balance,omitempty"`
	IBAN           string           `json:"iban,omitempty"`
	Note           string           `json:"note,omitempty"`
	OpeningBalance *money.Money     `json:"opening_balance,omitempty"`
	OpeningDate    string           `json:"opening_date,omitempty"`
	Group          string           `json:"group,omitempty"`
	Position       int32            `json:"position"`
	Hidden         bool             `json:"hidden"`
	InTotal        bool             `json:"in_total"`
	Minimum        *money.Money     `json:"minimum,omitempty"`
	Logo           *ExportLogo      `json:"logo,omitempty"`
	Rights         []accounts.Right `json:"rights"`
	// Values and Unpriced are what the positions are worth, as the list of accounts says it.
	Values   []money.Money       `json:"values,omitempty"`
	Unpriced []accounts.Unpriced `json:"unpriced,omitempty"`
}

// ExportImport is one import of the person; Rows counts its rows by what became of them.
type ExportImport struct {
	ID       uuid.UUID      `json:"id"`
	FileName string         `json:"file_name"`
	Format   string         `json:"format"`
	FileHash string         `json:"file_hash"`
	DoneAt   time.Time      `json:"done_at"`
	Rows     map[string]int `json:"rows"`
	// Ref is the action of the import in the history.
	Ref *uuid.UUID `json:"action_ref,omitempty"`
}

// ExportBankLine is a line as the bank gave it.
type ExportBankLine struct {
	ID      uuid.UUID `json:"id"`
	Account uuid.UUID `json:"account_id"`
	// Import is named only when it is one of the person's own.
	Import      *uuid.UUID   `json:"import_id,omitempty"`
	Amount      money.Money  `json:"amount"`
	OperatedOn  string       `json:"operated_on,omitempty"`
	BookedOn    string       `json:"booked_on,omitempty"`
	ValueOn     string       `json:"value_on,omitempty"`
	At          string       `json:"at,omitempty"`
	Text        string       `json:"text"`
	Payee       string       `json:"payee,omitempty"`
	Original    *money.Money `json:"original,omitempty"`
	PrintedRate string       `json:"printed_rate,omitempty"`
	Balance     *money.Money `json:"balance,omitempty"`
	Fingerprint string       `json:"fingerprint"`
	Source      string       `json:"source,omitempty"`
}

// ExportAllocation is how much of a bank line one operation takes.
type ExportAllocation struct {
	Line      uuid.UUID   `json:"line_id"`
	Operation uuid.UUID   `json:"operation_id"`
	Account   uuid.UUID   `json:"account_id"`
	Amount    money.Money `json:"amount"`
	Method    string      `json:"method"`
	Author    uuid.UUID   `json:"author"`
	At        time.Time   `json:"at"`
}

// ExportEntry marks an operation that the history of another application made.
type ExportEntry struct {
	Operation uuid.UUID `json:"operation_id"`
	Account   uuid.UUID `json:"account_id"`
	// Import is named only when it is one of the person's own.
	Import      *uuid.UUID `json:"import_id,omitempty"`
	Fingerprint string     `json:"fingerprint"`
}

// ExportPrice is the price of one holding on one day, given by hand or by a file.
type ExportPrice struct {
	Holding uuid.UUID  `json:"holding_id"`
	Account uuid.UUID  `json:"account_id"`
	Day     terms.Date `json:"day"`
	Price   string     `json:"price"`
	Source  string     `json:"source"`
}

// ExportQuote is a close of the source of quotes, in the currency of its listing.
type ExportQuote struct {
	Holding  uuid.UUID  `json:"holding_id"`
	Account  uuid.UUID  `json:"account_id"`
	Day      terms.Date `json:"day"`
	Price    string     `json:"price"`
	Currency string     `json:"currency"`
}

// ExportSplit is a split that the source of quotes announced, and whether it was dismissed.
type ExportSplit struct {
	Holding     uuid.UUID  `json:"holding_id"`
	Account     uuid.UUID  `json:"account_id"`
	Day         terms.Date `json:"day"`
	Numerator   string     `json:"numerator"`
	Denominator string     `json:"denominator"`
	Dismissed   bool       `json:"dismissed"`
}

// ExportChange is one line of the history. The numbers of the space stay out: they count what others do.
type ExportChange struct {
	At       time.Time       `json:"at"`
	Author   uuid.UUID       `json:"author"`
	Object   string          `json:"object"`
	ID       uuid.UUID       `json:"object_id"`
	Account  *uuid.UUID      `json:"account_id,omitempty"`
	Personal bool            `json:"personal,omitempty"`
	Action   string          `json:"action"`
	Ref      uuid.UUID       `json:"action_ref"`
	UndoOf   *uuid.UUID      `json:"undo_of,omitempty"`
	Version  *int            `json:"version,omitempty"`
	Before   json.RawMessage `json:"before,omitempty"`
	After    json.RawMessage `json:"after,omitempty"`
}

// visibleHistory says again in SQL which lines of the history row-level security shows.
func (s *Service) visibleHistory() string {
	if s.db.SkipAccessChecks() {
		return ""
	}
	to := "coalesce(c.after ->> 'to_account_id', c.before ->> 'to_account_id')"
	return " AND (c.object <> 'schedule' OR " + to + " IS NULL OR " + to + "::uuid IN (SELECT account_id FROM account_access" +
		" WHERE space_id = " + base.CurSpace + " AND user_id = " + base.CurUser + " AND level >= 2))" +
		" AND (c.account_id IS NULL AND (c.owner_id IS NULL OR c.owner_id = " + base.CurUser + ")" +
		" OR c.account_id IN (SELECT account_id FROM account_access WHERE space_id = " + base.CurSpace + " AND user_id = " + base.CurUser +
		" AND level >= CASE WHEN c.object = 'access' THEN 4 ELSE 2 END))"
}

// batches reads a long selection through a cursor, so that memory does not grow with it and no one
// statement lasts as long as the reader takes. name is one per sql: a connection keeps its shape.
func batches(ctx context.Context, tx pgx.Tx, name, sql string, args []any, fn func(pgx.Rows) (int, error)) error {
	if _, err := tx.Exec(ctx, "DECLARE "+name+" NO SCROLL CURSOR FOR "+sql, args...); err != nil {
		return err
	}
	for {
		rows, err := tx.Query(ctx, "FETCH "+strconv.Itoa(exportBatch)+" FROM "+name)
		if err != nil {
			return err
		}
		n, err := fn(rows)
		rows.Close()
		if err == nil {
			err = rows.Err()
		}
		if err != nil {
			return err
		}
		if n < exportBatch {
			break
		}
	}
	_, err := tx.Exec(ctx, "CLOSE "+name)
	return err
}

// Export writes everything who sees into w, as a ZIP, in one view of the books. The ZIP gets its
// directory only when all of it is written: after an error, what was sent does not open.
func (s *Service) Export(ctx context.Context, who store.Who, language string, w io.Writer) error {
	return s.db.Read(ctx, who, func(tx pgx.Tx) error {
		// A slow reader leaves the transaction waiting between two batches.
		if _, err := tx.Exec(ctx, "SET LOCAL statement_timeout = '60s'; SET LOCAL idle_in_transaction_session_timeout = '60s'"); err != nil {
			return err
		}
		doc, logos, err := s.exportHead(ctx, tx, who)
		if err != nil {
			return err
		}
		z := zip.NewWriter(w)
		create := func(name string, method uint16) (io.Writer, error) {
			return z.CreateHeader(&zip.FileHeader{Name: name, Method: method, Modified: doc.ExportedAt})
		}
		f, err := create("LISEZMOI.txt", zip.Deflate)
		if err != nil {
			return err
		}
		if _, err := io.WriteString(f, Readmes[language]); err != nil {
			return err
		}
		if f, err = create("talent.json", zip.Deflate); err != nil {
			return err
		}
		if err := s.exportJSON(ctx, tx, f, doc); err != nil {
			return err
		}
		if err := s.exportCSV(ctx, tx, create, doc, language); err != nil {
			return err
		}
		for _, l := range logos {
			var image []byte
			if err := tx.QueryRow(ctx, "SELECT image FROM logo WHERE space_id = "+base.CurSpace+" AND id = $1"+s.entries.ReadableLogo(), l.ID).Scan(&image); err != nil {
				return err
			}
			if f, err = create(l.File, zip.Store); err != nil {
				return err
			}
			if _, err := f.Write(image); err != nil {
				return err
			}
		}
		written := map[string]bool{}
		for _, k := range doc.Sites {
			if k.File == "" || written[k.File] {
				continue
			}
			written[k.File] = true
			var image []byte
			if err := tx.QueryRow(ctx, "SELECT image FROM known_site WHERE space_id = "+base.CurSpace+" AND md5(image) = $1 LIMIT 1",
				strings.TrimSuffix(strings.TrimPrefix(k.File, "sites/"), ".png")).Scan(&image); err != nil {
				return err
			}
			if f, err = create(k.File, zip.Store); err != nil {
				return err
			}
			if _, err := f.Write(image); err != nil {
				return err
			}
		}
		return z.Close()
	})
}

// exportHead reads the short lists, and names the pictures to add.
func (s *Service) exportHead(ctx context.Context, tx pgx.Tx, who store.Who) (doc *Document, logos []*ExportLogo, err error) {
	doc = &Document{Format: ExportFormat, Version: ExportVersion, ExportedAt: s.db.Now().UTC().Truncate(time.Second), ExportedBy: who.User}
	err = tx.QueryRow(ctx, "SELECT id, name, timezone FROM space WHERE id = "+base.CurSpace).
		Scan(&doc.Family.ID, &doc.Family.Name, &doc.Family.Timezone)
	if err != nil {
		if err == pgx.ErrNoRows {
			err = terms.ErrNotFound
		}
		return nil, nil, err
	}
	for _, part := range []func() error{
		func() error { return s.exportPeople(ctx, tx, doc) },
		func() error { return s.exportNames(ctx, tx, doc) },
		func() error { return s.exportPayees(ctx, tx, doc, &logos) },
		func() error { return s.exportAccounts(ctx, tx, doc, &logos) },
		func() error { return s.exportSchedules(ctx, tx, doc) },
		func() error { return s.exportInvestments(ctx, tx, doc) },
		func() error { return s.exportStatements(ctx, tx, doc) },
		func() error { return s.exportImports(ctx, tx, doc) },
		func() error { return s.exportPlans(ctx, tx, doc, who) },
		func() error { return s.exportChoices(ctx, tx, doc) },
	} {
		if err := part(); err != nil {
			return nil, nil, err
		}
	}
	return doc, logos, nil
}

func (s *Service) exportLoans(ctx context.Context, tx pgx.Tx) (out []ExportLoan, err error) {
	rows, err := tx.Query(ctx, "SELECT l.account_id, a.currency FROM loan l JOIN account a ON (a.space_id, a.id) = (l.space_id, l.account_id)"+
		" WHERE l.space_id = "+base.CurSpace+s.db.Readable("l")+" ORDER BY l.account_id")
	if err != nil {
		return nil, err
	}
	var id uuid.UUID
	var currency string
	var list []ExportLoan
	var currencies []string
	if _, err := pgx.ForEachRow(rows, []any{&id, &currency}, func() error {
		list, currencies = append(list, ExportLoan{Account: id}), append(currencies, currency)
		return nil
	}); err != nil {
		return nil, err
	}
	for i := range list {
		t, err := s.loans.TermsTx(ctx, tx, list[i].Account, currencies[i])
		if err != nil {
			return nil, err
		}
		list[i].LoanTerms = *t
		records, err := loans.LoanRecordsTx(ctx, tx, list[i].Account)
		if err != nil {
			return nil, err
		}
		for _, r := range records {
			list[i].Records = append(list[i].Records, ExportInstalment{r.Day, r.Arrival, r.Expense})
		}
	}
	return list, nil
}

// exportClaims reads what is stored, not what is computed from it. A payer out of sight is left out, and
// a merged one is told as what it became: the file names no payee that it does not hold.
func (s *Service) exportClaims(ctx context.Context, tx pgx.Tx) (out []ExportClaim, err error) {
	seen := ""
	if !s.db.SkipAccessChecks() {
		seen = " AND (t.shared OR t.owner_id = " + base.CurUser + ")"
	}
	rows, err := tx.Query(ctx, `SELECT c.operation_id, c.account_id, c.amount::text, a.currency, t.id, c.closed_at
		FROM claim c JOIN account a ON a.space_id = c.space_id AND a.id = c.account_id
		LEFT JOIN payee f ON f.space_id = c.space_id AND f.id = c.from_payee_id
		LEFT JOIN payee t ON t.space_id = f.space_id AND t.id = coalesce(f.merged_into, f.id)`+seen+`
		WHERE c.space_id = `+base.CurSpace+s.db.Readable("c")+" ORDER BY c.operation_id")
	if err != nil {
		return nil, err
	}
	var x ExportClaim
	var amount, currency string
	at := map[uuid.UUID]int{}
	if _, err := pgx.ForEachRow(rows, []any{&x.Operation, &x.Account, &amount, &currency, &x.From, &x.ClosedAt}, func() (err error) {
		if x.Amount, err = money.Parse(amount, currency); err != nil {
			return err
		}
		if x.ClosedAt != nil {
			x.ClosedAt = new(x.ClosedAt.UTC())
		}
		at[x.Operation] = len(out)
		out = append(out, x)
		return nil
	}); err != nil {
		return nil, err
	}
	seen = s.db.Readable("p")
	if seen != "" {
		seen += " AND p.refund_account_id IN (SELECT account_id FROM account_access WHERE space_id = " + base.CurSpace +
			" AND user_id = " + base.CurUser + " AND level >= 2)"
	}
	rows, err = tx.Query(ctx, `SELECT p.operation_id, p.refund_id, p.refund_account_id, p.amount::text, a.currency
		FROM claim_part p JOIN account a ON a.space_id = p.space_id AND a.id = p.account_id
		WHERE p.space_id = `+base.CurSpace+seen+" ORDER BY p.operation_id, p.refund_id")
	if err != nil {
		return nil, err
	}
	var op uuid.UUID
	var part ExportClaimPart
	_, err = pgx.ForEachRow(rows, []any{&op, &part.Refund, &part.Account, &amount, &currency}, func() (err error) {
		// A part of a claim that was cancelled is not told.
		i, ok := at[op]
		if !ok {
			return nil
		}
		if part.Amount, err = money.Parse(amount, currency); err != nil {
			return err
		}
		out[i].Parts = append(out[i].Parts, part)
		return nil
	})
	return out, err
}

func (s *Service) exportBudgets(ctx context.Context, tx pgx.Tx, who store.Who) ([]ExportBudget, error) {
	list, err := s.budgets.BudgetsTx(ctx, tx, uuid.Nil())
	if err != nil {
		return nil, err
	}
	out := []ExportBudget{}
	for _, b := range list {
		x := ExportBudget{ID: b.ID, Owner: b.Owner, Name: b.Name, Currency: b.Currency, Accounts: b.Accounts, Lines: []ExportBudgetLine{}}
		if b.Owner == who.User {
			shares, err := s.budgets.SharesTx(ctx, tx, b)
			if err != nil {
				return nil, err
			}
			for _, share := range shares {
				x.SharedWith = append(x.SharedWith, share.User)
			}
		}
		for _, l := range b.Lines {
			line := ExportBudgetLine{ID: l.ID, Category: l.Category, Side: l.Side, Every: l.Every, Unit: l.Unit,
				Starts: budgets.DateOf(l.Starts), Carry: l.Carry, Amounts: []ExportAmount{}}
			if l.Ends != nil {
				end := budgets.DateOf(*l.Ends)
				line.Ends = &end
			}
			for _, a := range l.Amounts {
				m, err := money.Parse(a.Amount.Text('f'), b.Currency)
				if err != nil {
					return nil, err
				}
				line.Amounts = append(line.Amounts, ExportAmount{budgets.DateOf(a.From), m})
			}
			x.Lines = append(x.Lines, line)
		}
		out = append(out, x)
	}
	return out, nil
}

// exportJSON writes the head, then each long list as it is read.
func (s *Service) exportJSON(ctx context.Context, tx pgx.Tx, w io.Writer, doc *Document) error {
	head, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	if _, err := w.Write(head[:len(head)-1]); err != nil {
		return err
	}
	var sep string
	item := func(v any) error {
		b, err := json.Marshal(v)
		if err == nil {
			_, err = io.WriteString(w, sep)
		}
		if err == nil {
			_, err = w.Write(b)
		}
		sep = ",\n"
		return err
	}
	list := func(name string, fill func() error) error {
		sep = "\n"
		if _, err := io.WriteString(w, ",\n"+strconv.Quote(name)+":["); err != nil {
			return err
		}
		if err := fill(); err != nil {
			return err
		}
		_, err := io.WriteString(w, "]")
		return err
	}

	err = list("operations", func() error {
		return s.eachOperation(ctx, tx, doc.Accounts, func(_ ExportAccount, o *entries.Operation) error {
			o.Logo, o.Schedule = nil, nil
			return item(o)
		})
	})
	if err != nil {
		return err
	}
	err = list("bank_lines", func() error {
		return batches(ctx, tx, "export_lines", `SELECT b.id, b.account_id,
			(SELECT i.id FROM import i WHERE i.space_id = b.space_id AND i.id = b.import_id AND i.author = `+base.CurUser+` AND i.state = 'done'),
			b.amount::text, b.currency, coalesce(b.operated_on::text, ''), coalesce(b.booked_on::text, ''),
			coalesce(b.value_on::text, ''), coalesce(b.at::text, ''), b.text, coalesce(b.payee, ''), b.original_amount::text,
			b.original_currency, coalesce(b.printed_rate::text, ''), b.balance::text, b.fingerprint, b.source
			FROM bank_line b WHERE b.space_id = `+base.CurSpace+s.db.Readable("b")+` ORDER BY b.account_id, b.id`, nil,
			func(rows pgx.Rows) (n int, err error) {
				var l ExportBankLine
				var amount, currency string
				var original, originalCurrency, balance *string
				_, err = pgx.ForEachRow(rows, []any{&l.ID, &l.Account, &l.Import, &amount, &currency, &l.OperatedOn, &l.BookedOn,
					&l.ValueOn, &l.At, &l.Text, &l.Payee, &original, &originalCurrency, &l.PrintedRate, &balance, &l.Fingerprint, &l.Source},
					func() (err error) {
						n++
						if l.Amount, err = money.Parse(amount, currency); err != nil {
							return err
						}
						l.Original, l.Balance = nil, nil
						if original != nil {
							m, err := money.Parse(*original, *originalCurrency)
							if err != nil {
								return err
							}
							l.Original = &m
						}
						if balance != nil {
							m, err := money.Parse(*balance, currency)
							if err != nil {
								return err
							}
							l.Balance = &m
						}
						return item(l)
					})
				return n, err
			})
	})
	if err != nil {
		return err
	}
	err = list("history_entries", func() error {
		return batches(ctx, tx, "export_entries", `SELECT h.operation_id, h.account_id,
			(SELECT i.id FROM import i WHERE i.space_id = h.space_id AND i.id = h.import_id AND i.author = `+base.CurUser+` AND i.state = 'done'),
			h.fingerprint FROM history_entry h JOIN operation o ON o.space_id = h.space_id AND o.id = h.operation_id
			AND o.account_id = h.account_id
			WHERE h.space_id = `+base.CurSpace+s.db.Readable("h")+` ORDER BY h.account_id, h.operation_id`, nil,
			func(rows pgx.Rows) (n int, err error) {
				var e ExportEntry
				_, err = pgx.ForEachRow(rows, []any{&e.Operation, &e.Account, &e.Import, &e.Fingerprint}, func() error {
					n++
					return item(e)
				})
				return n, err
			})
	})
	if err != nil {
		return err
	}
	err = list("allocations", func() error {
		return batches(ctx, tx, "export_links", `SELECT a.line_id, a.operation_id, a.account_id, a.amount::text, a.currency,
			a.method, a.author, a.at FROM allocation a WHERE a.space_id = `+base.CurSpace+s.db.Readable("a")+
			` ORDER BY a.account_id, a.line_id, a.operation_id`, nil,
			func(rows pgx.Rows) (n int, err error) {
				var l ExportAllocation
				var amount, currency string
				_, err = pgx.ForEachRow(rows, []any{&l.Line, &l.Operation, &l.Account, &amount, &currency, &l.Method, &l.Author, &l.At},
					func() (err error) {
						n++
						if l.Amount, err = money.Parse(amount, currency); err != nil {
							return err
						}
						l.At = l.At.UTC()
						return item(l)
					})
				return n, err
			})
	})
	if err != nil {
		return err
	}
	err = list("history", func() error {
		// In the order of the numbers of the space, which stay here.
		return batches(ctx, tx, "export_history", `SELECT c.at, c.author, c.object, c.object_id, c.account_id, c.owner_id IS NOT NULL,
			c.action, c.action_ref,
			(SELECT u.action_ref FROM change_log u WHERE u.space_id = c.space_id AND u.seq = c.undoes LIMIT 1),
			c.version, c.before::text, c.after::text
			FROM change_log c WHERE c.space_id = `+base.CurSpace+s.visibleHistory()+`
			ORDER BY c.seq, c.object_id, c.account_id`, nil,
			func(rows pgx.Rows) (n int, err error) {
				var c ExportChange
				var before, after *string
				_, err = pgx.ForEachRow(rows, []any{&c.At, &c.Author, &c.Object, &c.ID, &c.Account, &c.Personal, &c.Action, &c.Ref,
					&c.UndoOf, &c.Version, &before, &after}, func() error {
					n++
					c.At, c.Before, c.After = c.At.UTC(), nil, nil
					if before != nil {
						c.Before = json.RawMessage(*before)
					}
					if after != nil {
						c.After = json.RawMessage(*after)
					}
					return item(c)
				})
				return n, err
			})
	})
	if err != nil {
		return err
	}
	_, err = io.WriteString(w, "}\n")
	return err
}

// eachOperation gives the operations of the accounts that are read, by account then by date.
func (s *Service) eachOperation(ctx context.Context, tx pgx.Tx, accounts []ExportAccount, fn func(ExportAccount, *entries.Operation) error) error {
	for _, a := range accounts {
		if a.Level == terms.LevelNames[terms.LevelBalance] {
			continue
		}
		var ids []uuid.UUID
		err := batches(ctx, tx, "export_operations", `SELECT o.id FROM operation o WHERE o.space_id = `+base.CurSpace+
			` AND o.account_id = $1`+s.db.Readable("o")+` ORDER BY o.op_date, o.id`, []any{a.ID},
			func(rows pgx.Rows) (n int, err error) {
				ids, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
				if err != nil || len(ids) == 0 {
					return 0, err
				}
				list, err := s.entries.OperationsTx(ctx, tx, ids)
				for i := 0; err == nil && i < len(list); i++ {
					err = fn(a, &list[i])
				}
				return len(ids), err
			})
		if err != nil {
			return err
		}
	}
	return nil
}

// ExportWords are the words of the files of an export, by language.
var ExportWords = map[string]map[string]string{
	"fr": {"header": "date;bénéficiaire;catégorie;note;montant;devise;état;virement vers", "planned": "prévue", "posted": "enregistrée",
		"cancelled": "annulée", "not_shared": "compte non partagé", "awaited": "autre moitié attendue"},
	"en": {"header": "date;payee;category;note;amount;currency;state;transfer to", "planned": "planned", "posted": "posted",
		"cancelled": "cancelled", "not_shared": "account not shared", "awaited": "other half awaited"},
	"de": {"header": "Datum;Empfänger;Kategorie;Notiz;Betrag;Währung;Status;Übertrag an", "planned": "geplant", "posted": "gebucht",
		"cancelled": "storniert", "not_shared": "nicht freigegebenes Konto", "awaited": "zweite Hälfte ausstehend"},
	"it": {"header": "data;beneficiario;categoria;nota;importo;valuta;stato;trasferimento a", "planned": "prevista", "posted": "registrata",
		"cancelled": "annullata", "not_shared": "conto non condiviso", "awaited": "altra metà in attesa"},
}

// fileName is the name of an account as every system accepts it, distinct from those in used.
func fileName(name string, used map[string]bool) string {
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || strings.ContainsRune(`/\:*?"<>|`, r) {
			return '_'
		}
		return r
	}, name)
	if r := []rune(name); len(r) > 60 {
		name = string(r[:60])
	}
	name = strings.Trim(name, " .")
	out := name
	for n := 2; out == "" || used[strings.ToLower(out)]; n++ {
		out = name + " (" + strconv.Itoa(n) + ")"
	}
	used[strings.ToLower(out)] = true
	return out
}

func (s *Service) exportCSV(ctx context.Context, tx pgx.Tx, create func(string, uint16) (io.Writer, error), doc *Document,
	language string) error {
	words := ExportWords[language]
	categories, names := map[uuid.UUID]string{}, map[string]string{}
	for _, c := range doc.Categories {
		categories[c.ID] = cmp.Or(s.names.NamesOf(c.Name)[language], c.Name)
	}
	for _, a := range doc.Accounts {
		names[a.ID.String()] = a.Name
	}
	used := map[string]bool{}
	for _, a := range doc.Accounts {
		if a.Level == terms.LevelNames[terms.LevelBalance] {
			continue
		}
		f, err := create("comptes/"+fileName(a.Name, used)+".csv", zip.Deflate)
		if err != nil {
			return err
		}
		if _, err := io.WriteString(f, "\ufeff"); err != nil {
			return err
		}
		out := csv.NewWriter(f)
		out.Comma, out.UseCRLF = ';', true
		if err := out.Write(strings.Split(words["header"], ";")); err != nil {
			return err
		}
		err = s.eachOperation(ctx, tx, []ExportAccount{a}, func(_ ExportAccount, o *entries.Operation) error {
			day := o.OperatedOn
			if day == nil {
				day = o.BookedOn
			}
			var cats []string
			for _, l := range o.Splits {
				if l.Category != nil {
					cats = append(cats, categories[*l.Category])
				}
			}
			var to string
			if t := o.Transfer; t != nil {
				if to = names[t.Counterpart]; to == "" {
					to = words[t.Counterpart]
				}
			}
			return out.Write([]string{string(*day), base.SpreadsheetSafe(o.Payee), base.SpreadsheetSafe(strings.Join(cats, " + ")),
				base.SpreadsheetSafe(o.Note), o.Amount.String(), o.Amount.Currency, words[o.State], base.SpreadsheetSafe(to)})
		})
		if err != nil {
			return err
		}
		out.Flush()
		if err := out.Error(); err != nil {
			return err
		}
	}
	return nil
}

// Readmes are the notice of the ZIP, by language.
var Readmes = map[string]string{
	"fr": `Talent : export de vos données

Ce qu'il y a ici
- talent.json : tout ce que vous voyez dans Talent : la famille et ses membres, les comptes (IBAN
  complet), les catégories, les noms connus, les tiers, les opérations, les lignes de banque,
  vos imports, les budgets que vous voyez, vos objectifs,
  vos rapports enregistrés, vos
  règles d'import et l'historique.
- comptes/ : un fichier CSV par compte, pour un tableur. UTF-8, séparateur « ; ».
  Un texte qui commence comme une formule est précédé d'une apostrophe.
- logos/ et sites/ : les images des comptes, des tiers et des commerçants.

Les montants sont écrits en texte, avec un point et leur devise. Les dates sont année-mois-jour.
Ce que vous ne voyez pas dans Talent (les comptes privés des autres) n'est pas ici.

Tout est en clair : gardez ce fichier en lieu sûr.

Le format est décrit champ par champ sur https://github.com/fjacquet/talent/blob/main/docs/export.md
La personne qui exploite un serveur Talent peut recréer votre famille à partir de ce fichier.
`,
	"en": `Talent: export of your data

What is here
- talent.json: everything you see in Talent: the family and its members, accounts (with full IBAN),
  categories, known names, payees, operations, bank lines, your imports, the budgets you see, your
  savings goals, your saved reports, your import rules and the history.
- comptes/: one CSV file per account, for a spreadsheet. UTF-8, separator ";".
  A text that starts like a formula is preceded by an apostrophe.
- logos/ and sites/: the pictures of accounts, payees and merchants.

Amounts are written as text, with a dot and their currency. Dates are year-month-day.
What you cannot see in Talent (other people's private accounts) is not here.

Everything is in clear: keep this file safe.

The format is described field by field at https://github.com/fjacquet/talent/blob/main/docs/export.md
The person who runs a Talent server can make your family again from this file.
`,
	"de": `Talent: Export Ihrer Daten

Was hier enthalten ist
- talent.json: alles, was Sie in Talent sehen: die Familie und ihre Mitglieder, die Konten (mit
  vollständiger IBAN), die Kategorien, die bekannten Namen, die Empfänger, die Buchungen, die
  Bankzeilen, Ihre Importe, die Budgets, die Sie sehen, Ihre Sparziele, Ihre gespeicherten
  Berichte, Ihre Importregeln und der Verlauf.
- comptes/: eine CSV-Datei pro Konto, für eine Tabellenkalkulation. UTF-8, Trennzeichen «;».
  Einem Text, der wie eine Formel beginnt, ist ein Apostroph vorangestellt.
- logos/ und sites/: die Bilder der Konten, Empfänger und Händler.

Die Beträge sind als Text geschrieben, mit Punkt und Währung. Die Daten sind Jahr-Monat-Tag.
Was Sie in Talent nicht sehen (die privaten Konten der anderen), ist hier nicht enthalten.

Alles ist unverschlüsselt: Bewahren Sie diese Datei sicher auf.

Das Format ist Feld für Feld beschrieben unter https://github.com/fjacquet/talent/blob/main/docs/export.md
Die Person, die einen Talent-Server betreibt, kann Ihre Familie aus dieser Datei wiederherstellen.
`,
	"it": `Talent: esportazione dei Suoi dati

Che cosa contiene
- talent.json: tutto ciò che Lei vede in Talent: la famiglia e i suoi membri, i conti (con l’IBAN
  completo), le categorie, i nomi conosciuti, i beneficiari, le operazioni, le righe bancarie, le
  Sue importazioni, i budget che vede, i Suoi obiettivi di risparmio, i Suoi rapporti salvati, le
  Sue regole d’importazione e la cronologia.
- comptes/: un file CSV per conto, per un foglio di calcolo. UTF-8, separatore «;».
  Un testo che inizia come una formula è preceduto da un apostrofo.
- logos/ e sites/: le immagini dei conti, dei beneficiari e dei commercianti.

Gli importi sono scritti come testo, con un punto e la loro valuta. Le date sono anno-mese-giorno.
Ciò che Lei non vede in Talent (i conti privati degli altri) non è qui.

Tutto è in chiaro: conservi questo file in un luogo sicuro.

Il formato è descritto campo per campo su https://github.com/fjacquet/talent/blob/main/docs/export.md
La persona che gestisce un server Talent può ricreare la Sua famiglia da questo file.
`,
}
