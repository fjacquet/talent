package ledger

import (
	"archive/zip"
	"cmp"
	"context"
	"encoding/csv"
	"encoding/json"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"uuid"

	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// Everything one person sees of a space, as a ZIP. docs/export.md describes every field.

const (
	exportFormat  = "talent-export"
	exportVersion = 1
	exportBatch   = 1000
)

// Document is talent.json. The long lists are written one item at a time, after the others.
type Document struct {
	Format     string       `json:"format"`
	Version    int          `json:"version"`
	ExportedAt time.Time    `json:"exported_at"`
	ExportedBy uuid.UUID    `json:"exported_by"`
	Family     ExportFamily `json:"family"`
	Members    []Member     `json:"members"`
	// Former are those who left and whose names the history still shows.
	Former     []ExportPerson    `json:"former_members"`
	Categories []ExportCategory  `json:"categories"`
	Known      []ExportKnownRow  `json:"known_labels"`
	Sites      []ExportSite      `json:"known_sites"`
	Payees     []ExportPayee     `json:"payees"`
	Accounts   []ExportAccount   `json:"accounts"`
	Imports    []ExportImport    `json:"imports"`
	Statements []ExportStatement `json:"statements"`
	Schedules  []ExportSchedule  `json:"schedules"`
	// Budgets are those the person sees, and Goals their own.
	Budgets    []ExportBudget     `json:"budgets"`
	Goals      []ExportGoal       `json:"goals"`
	Loans      []ExportLoan       `json:"loans,omitempty"`
	Claims     []ExportClaim      `json:"claims,omitempty"`
	Ignored    []ExportIgnored    `json:"ignored_regulars,omitempty"`
	Reports    []SavedReport      `json:"saved_reports"`
	Rules      []ImportRule       `json:"import_rules"`
	Holdings   []Holding          `json:"holdings,omitempty"`
	Trades     []Trade            `json:"trades,omitempty"`
	Prices     []ExportPrice      `json:"prices,omitempty"`
	Quotes     []ExportQuote      `json:"quotes,omitempty"`
	Splits     []ExportSplit      `json:"quote_splits,omitempty"`
	Operations []Operation        `json:"operations,omitempty"`
	BankLines  []ExportBankLine   `json:"bank_lines,omitempty"`
	Links      []ExportAllocation `json:"allocations,omitempty"`
	Entries    []ExportEntry      `json:"history_entries,omitempty"`
	History    []ExportChange     `json:"history,omitempty"`
}

type ExportPerson struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
}

// ExportCategory adds what the search for the sites of merchants asks of a category.
type ExportCategory struct {
	Category
	Shops  bool `json:"shops"`
	People bool `json:"people"`
}

// ExportSite is the site that the family keeps for a name; without one, it refused one.
type ExportSite struct {
	Label string `json:"label"`
	Site  string `json:"site,omitempty"`
	File  string `json:"file,omitempty"`
}

// ExportSchedule is a repeating operation with the days that it has written.
type ExportSchedule struct {
	series
	Occurrences []mark `json:"occurrences,omitempty"`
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
	Starts   Date           `json:"starts_on"`
	Ends     *Date          `json:"ends_on,omitempty"`
	Carry    bool           `json:"carry"`
	Amounts  []ExportAmount `json:"amounts"`
}

// ExportAmount is the amount of each period from the one that starts on From.
type ExportAmount struct {
	From   Date        `json:"from_on"`
	Amount money.Money `json:"amount"`
}

// ExportGoal is a savings goal.
type ExportGoal struct {
	ID      uuid.UUID   `json:"id"`
	Name    string      `json:"name"`
	Account uuid.UUID   `json:"account_id"`
	Target  money.Money `json:"target"`
	Due     *Date       `json:"due_on,omitempty"`
	// SetAside is absent from older exports.
	SetAside *money.Money `json:"set_aside,omitempty"`
	// Every, Anchor and SetOn are those of a provision.
	Every  int   `json:"every_months,omitempty"`
	Anchor *Date `json:"due_anchor,omitempty"`
	SetOn  *Date `json:"set_on,omitempty"`
}

// ExportLoan is the terms of a loan account, with what recorded its instalments.
type ExportLoan struct {
	Account uuid.UUID `json:"account_id"`
	LoanTerms
	Records []ExportInstalment `json:"records,omitempty"`
}

// ExportInstalment names the operations of the loan that recorded the instalment of Day.
type ExportInstalment struct {
	Day     Date       `json:"day"`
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

type ExportFamily struct {
	ID       uuid.UUID `json:"id"`
	Name     string    `json:"name"`
	Timezone string    `json:"timezone"`
}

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
	ClosedAt       *time.Time   `json:"closed_at,omitempty"`
	Level          string       `json:"level"`
	Balance        *money.Money `json:"balance,omitempty"`
	IBAN           string       `json:"iban,omitempty"`
	Note           string       `json:"note,omitempty"`
	OpeningBalance *money.Money `json:"opening_balance,omitempty"`
	OpeningDate    string       `json:"opening_date,omitempty"`
	Group          string       `json:"group,omitempty"`
	Position       int32        `json:"position"`
	Hidden         bool         `json:"hidden"`
	InTotal        bool         `json:"in_total"`
	Minimum        *money.Money `json:"minimum,omitempty"`
	Logo           *ExportLogo  `json:"logo,omitempty"`
	Rights         []Right      `json:"rights"`
	// Values and Unpriced are what the positions are worth, as the list of accounts says it.
	Values   []money.Money `json:"values,omitempty"`
	Unpriced []Unpriced    `json:"unpriced,omitempty"`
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
	Holding uuid.UUID `json:"holding_id"`
	Account uuid.UUID `json:"account_id"`
	Day     Date      `json:"day"`
	Price   string    `json:"price"`
	Source  string    `json:"source"`
}

// ExportQuote is a close of the source of quotes, in the currency of its listing.
type ExportQuote struct {
	Holding  uuid.UUID `json:"holding_id"`
	Account  uuid.UUID `json:"account_id"`
	Day      Date      `json:"day"`
	Price    string    `json:"price"`
	Currency string    `json:"currency"`
}

// ExportSplit is a split that the source of quotes announced, and whether it was dismissed.
type ExportSplit struct {
	Holding     uuid.UUID `json:"holding_id"`
	Account     uuid.UUID `json:"account_id"`
	Day         Date      `json:"day"`
	Numerator   string    `json:"numerator"`
	Denominator string    `json:"denominator"`
	Dismissed   bool      `json:"dismissed"`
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
	if s.SkipAccessChecks {
		return ""
	}
	to := "coalesce(c.after ->> 'to_account_id', c.before ->> 'to_account_id')"
	return " AND (c.object <> 'schedule' OR " + to + " IS NULL OR " + to + "::uuid IN (SELECT account_id FROM account_access" +
		" WHERE space_id = " + curSpace + " AND user_id = " + curUser + " AND level >= 2))" +
		" AND (c.account_id IS NULL AND (c.owner_id IS NULL OR c.owner_id = " + curUser + ")" +
		" OR c.account_id IN (SELECT account_id FROM account_access WHERE space_id = " + curSpace + " AND user_id = " + curUser +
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
	return s.read(ctx, who, func(tx pgx.Tx) error {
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
		if _, err := io.WriteString(f, readme(language)); err != nil {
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
			if err := tx.QueryRow(ctx, "SELECT image FROM logo WHERE space_id = "+curSpace+" AND id = $1"+s.readableLogo(), l.ID).Scan(&image); err != nil {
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
			if err := tx.QueryRow(ctx, "SELECT image FROM known_site WHERE space_id = "+curSpace+" AND md5(image) = $1 LIMIT 1",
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
	doc = &Document{Format: exportFormat, Version: exportVersion, ExportedAt: s.now().UTC().Truncate(time.Second), ExportedBy: who.User}
	err = tx.QueryRow(ctx, "SELECT id, name, timezone FROM space WHERE id = "+curSpace).
		Scan(&doc.Family.ID, &doc.Family.Name, &doc.Family.Timezone)
	if err != nil {
		if err == pgx.ErrNoRows {
			err = ErrNotFound
		}
		return nil, nil, err
	}
	query := func(into func(pgx.Rows) error, sql string, args ...any) {
		if err != nil {
			return
		}
		var rows pgx.Rows
		if rows, err = tx.Query(ctx, sql, args...); err == nil {
			err = into(rows)
		}
	}
	query(func(rows pgx.Rows) (err error) {
		doc.Members, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Member])
		return err
		// No moment of recovery: the history says each of them.
	}, `SELECT u.id, u.name, m.role, NULL::timestamptz FROM membership m JOIN app_user u ON u.id = m.user_id
		WHERE m.space_id = `+curSpace+` ORDER BY u.name, u.id`)
	query(func(rows pgx.Rows) (err error) {
		doc.Former, err = pgx.CollectRows(rows, pgx.RowToStructByPos[ExportPerson])
		return err
	}, `SELECT u.id, u.name FROM app_user u
		WHERE u.id IN (SELECT c.object_id FROM change_log c WHERE c.space_id = `+curSpace+` AND c.object = 'membership'`+s.visibleHistory()+`)
		AND NOT EXISTS (SELECT FROM membership m WHERE m.space_id = `+curSpace+` AND m.user_id = u.id) ORDER BY u.name, u.id`)
	query(func(rows pgx.Rows) (err error) {
		doc.Categories, err = pgx.CollectRows(rows, pgx.RowToStructByPos[ExportCategory])
		return err
	}, "SELECT id, name, sense, parent_id, icon, color, coalesce(tax, ''), shops, people FROM category WHERE space_id = "+curSpace+" ORDER BY name, id")
	query(func(rows pgx.Rows) (err error) {
		doc.Sites, err = pgx.CollectRows(rows, pgx.RowToStructByPos[ExportSite])
		return err
	}, `SELECT label, coalesce(site, ''), coalesce('sites/' || md5(image) || '.png', '') FROM known_site
		WHERE space_id = `+curSpace+` ORDER BY label`)
	query(func(rows pgx.Rows) (err error) {
		doc.Known, err = pgx.CollectRows(rows, pgx.RowToStructByPos[ExportKnownRow])
		return err
	}, "SELECT kind, sense, written, category_id, position FROM known_label WHERE space_id = "+curSpace+" ORDER BY position, kind, sense, label")

	logo := func(id *uuid.UUID, site string) *ExportLogo {
		if id == nil {
			return nil
		}
		l := &ExportLogo{ID: *id, File: "logos/" + id.String() + ".png", Site: site}
		logos = append(logos, l)
		return l
	}
	// The payees of the operations the person reads, now or in their history, and their own. A merged name
	// comes only to who made it, merged it or reads it in the history: a merge into a common payee makes
	// the name common in the database, and the app still shows it to nobody else.
	seen := ""
	if !s.SkipAccessChecks {
		seen = " AND (p.shared OR p.owner_id = " + curUser + ")"
	}
	query(func(rows pgx.Rows) error {
		var p ExportPayee
		var id *uuid.UUID
		var site string
		doc.Payees = []ExportPayee{}
		_, err := pgx.ForEachRow(rows, []any{&p.ID, &p.Name, &p.Shared, &p.SiteRefused, &p.MergedInto, &id, &site}, func() error {
			p.Logo = nil
			if p.MergedInto == nil {
				p.Logo = logo(id, site)
			}
			doc.Payees = append(doc.Payees, p)
			return nil
		})
		return err
	}, `WITH used AS (
		  SELECT o.payee_id AS id FROM operation o WHERE o.space_id = `+curSpace+s.readable("o")+`
		  UNION
		  SELECT (side.data ->> 'payee_id')::uuid FROM change_log c CROSS JOIN LATERAL (VALUES (c.before), (c.after)) side (data)
		  WHERE c.space_id = `+curSpace+` AND c.object = 'operation'`+s.visibleHistory()+`
		  UNION
		  SELECT (s.template ->> 'payee_id')::uuid FROM schedule s WHERE s.space_id = `+curSpace+s.readableSeries("s")+`
		  UNION
		  SELECT coalesce(f.merged_into, f.id) FROM claim c JOIN payee f ON f.space_id = c.space_id AND f.id = c.from_payee_id
		  WHERE c.space_id = `+curSpace+s.readable("c")+`
		  UNION
		  SELECT coalesce(f.merged_into, f.id) FROM regular_ignored r JOIN payee f ON f.space_id = r.space_id AND f.id = r.payee_id
		  WHERE r.space_id = `+curSpace+` AND r.user_id = `+curUser+s.readable("r")+`
		  UNION
		  SELECT c.object_id FROM change_log c
		  WHERE c.space_id = `+curSpace+` AND c.object = 'payee' AND c.action = 'merge' AND c.owner_id = `+curUser+`),
		chosen AS (
		  SELECT p.id, p.merged_into FROM payee p WHERE p.space_id = `+curSpace+seen+`
		    AND (p.id IN (SELECT id FROM used) OR p.owner_id = `+curUser+` AND (NOT p.shared OR p.merged_into IS NOT NULL)))
		SELECT p.id, p.name, p.shared, p.site_refused, p.merged_into, l.id, coalesce(l.site, '') FROM payee p
		LEFT JOIN logo l ON l.space_id = p.space_id AND l.payee_id = p.id
		WHERE p.space_id = `+curSpace+seen+`
		  AND p.id IN (SELECT id FROM chosen UNION SELECT merged_into FROM chosen)
		ORDER BY p.name, p.id`)

	accounts, e := s.accounts(ctx, tx, uuid.Nil())
	if err == nil {
		err = e
	}
	// What the API never shows in full, for who reads the account.
	iban, closed := map[uuid.UUID]string{}, map[uuid.UUID]*time.Time{}
	rights := map[uuid.UUID][]Right{}
	var account uuid.UUID
	var text string
	var at *time.Time
	query(func(rows pgx.Rows) error {
		_, err := pgx.ForEachRow(rows, []any{&account, &text}, func() error { iban[account] = text; return nil })
		return err
	}, "SELECT p.account_id, coalesce(p.iban, '') FROM account_private p WHERE p.space_id = "+curSpace+s.readable("p"))
	query(func(rows pgx.Rows) error {
		_, err := pgx.ForEachRow(rows, []any{&account, &at}, func() error {
			if at != nil {
				utc := at.UTC()
				closed[account] = &utc
			}
			return nil
		})
		return err
	}, "SELECT id, closed_at FROM account WHERE space_id = "+curSpace)
	// One's own right, and all of them on the accounts one holds.
	mine := ""
	if !s.SkipAccessChecks {
		mine = " AND (user_id = " + curUser + " OR account_id IN (SELECT account_id FROM account_access WHERE space_id = " + curSpace +
			" AND user_id = " + curUser + " AND level = 4))"
	}
	var user uuid.UUID
	var level int
	query(func(rows pgx.Rows) error {
		_, err := pgx.ForEachRow(rows, []any{&account, &user, &level}, func() error {
			rights[account] = append(rights[account], Right{user, levelNames[level]})
			return nil
		})
		return err
	}, "SELECT account_id, user_id, level FROM account_access WHERE space_id = "+curSpace+mine+" ORDER BY account_id, level DESC, user_id")
	doc.Accounts = []ExportAccount{}
	for _, a := range accounts {
		out := ExportAccount{ID: a.ID, Name: a.Name, Type: a.Type, Currency: a.Currency, Closed: a.Closed, Level: a.Level, Pension: a.Pension,
			Balance: a.Balance, Note: a.Note, OpeningBalance: a.OpeningBalance, OpeningDate: a.OpeningDate, Group: a.Group,
			Position: a.Position, Hidden: a.Hidden, InTotal: a.InTotal, Logo: logo(a.Logo, a.LogoSite), Rights: rights[a.ID], Minimum: a.Minimum,
			Values: a.Values, Unpriced: a.Unpriced}
		if a.Level != levelNames[LevelBalance] {
			out.IBAN, out.ClosedAt = iban[a.ID], closed[a.ID]
		}
		doc.Accounts = append(doc.Accounts, out)
	}

	doc.Schedules = []ExportSchedule{}
	if err == nil {
		var all []series
		if all, err = s.loadSeries(ctx, tx, uuid.Nil()); err == nil {
			for _, se := range all {
				x := ExportSchedule{series: se}
				if x.Template, err = current(ctx, tx, se.Template); err != nil {
					break
				}
				if x.Occurrences, err = marksOf(ctx, tx, se.ID); err != nil {
					break
				}
				if x.Stopped != nil {
					utc := x.Stopped.UTC()
					x.Stopped = &utc
				}
				doc.Schedules = append(doc.Schedules, x)
			}
		}
	}
	if err == nil {
		doc.Holdings, err = s.holdings(ctx, tx, "true")
	}
	if err == nil {
		doc.Trades, err = s.trades(ctx, tx, "true")
		// The operation says what the account paid.
		for i := range doc.Trades {
			doc.Trades[i].Money = nil
		}
	}
	query(func(rows pgx.Rows) (err error) {
		doc.Prices, err = pgx.CollectRows(rows, pgx.RowToStructByPos[ExportPrice])
		return err
	}, "SELECT p.holding_id, p.account_id, p.day::text, trim_scale(p.price)::text, p.source FROM price p WHERE p.space_id = "+
		curSpace+s.readable("p")+" ORDER BY p.holding_id, p.day")
	query(func(rows pgx.Rows) (err error) {
		doc.Splits, err = pgx.CollectRows(rows, pgx.RowToStructByPos[ExportSplit])
		return err
	}, "SELECT p.holding_id, p.account_id, p.day::text, trim_scale(p.numerator)::text, trim_scale(p.denominator)::text, p.dismissed"+
		" FROM quote_split p WHERE p.space_id = "+curSpace+s.readable("p")+" ORDER BY p.holding_id, p.day")
	query(func(rows pgx.Rows) (err error) {
		doc.Quotes, err = pgx.CollectRows(rows, pgx.RowToStructByPos[ExportQuote])
		return err
	}, "SELECT p.holding_id, p.account_id, p.day::text, trim_scale(p.price)::text, p.currency FROM quote p WHERE p.space_id = "+
		curSpace+s.readable("p")+" ORDER BY p.holding_id, p.day")

	statementAt := map[uuid.UUID]int{}
	query(func(rows pgx.Rows) error {
		var x ExportStatement
		var opening, closing, currency string
		doc.Statements = []ExportStatement{}
		_, err := pgx.ForEachRow(rows, []any{&x.ID, &x.Account, &x.State, &x.From, &x.To, &opening, &closing, &currency,
			&x.Author, &x.DoneAt, &x.AuthorDone}, func() (err error) {
			if x.Opening, err = money.Parse(opening, currency); err != nil {
				return err
			}
			if x.Closing, err = money.Parse(closing, currency); err != nil {
				return err
			}
			if x.DoneAt != nil {
				utc := x.DoneAt.UTC()
				x.DoneAt = &utc
			}
			statementAt[x.ID] = len(doc.Statements)
			doc.Statements = append(doc.Statements, x)
			x.DoneAt, x.AuthorDone = nil, nil
			return nil
		})
		return err
	}, `SELECT s.id, s.account_id, s.state, s.from_on::text, s.to_on::text, s.opening::text, s.closing::text, s.currency,
		s.author, s.done_at, s.author_done FROM statement s WHERE s.space_id = `+curSpace+s.readable("s")+`
		ORDER BY s.account_id, s.to_on, s.id`)
	query(func(rows pgx.Rows) error {
		var statement uuid.UUID
		var tick ExportTick
		_, err := pgx.ForEachRow(rows, []any{&statement, &tick.Operation, &tick.Ticked}, func() error {
			if i, ok := statementAt[statement]; ok {
				doc.Statements[i].Ticks = append(doc.Statements[i].Ticks, tick)
			}
			return nil
		})
		return err
		// Only of operations still on the account: one that moved since may be out of sight.
	}, `SELECT t.statement_id, t.operation_id, t.ticked FROM statement_tick t
		JOIN operation o ON o.space_id = t.space_id AND o.id = t.operation_id AND o.account_id = t.account_id
		WHERE t.space_id = `+curSpace+s.readable("t")+` ORDER BY t.statement_id, t.operation_id`)

	query(func(rows pgx.Rows) error {
		var x ExportImport
		var decision *string
		var n int
		doc.Imports = []ExportImport{}
		_, err := pgx.ForEachRow(rows, []any{&x.ID, &x.FileName, &x.Format, &x.FileHash, &x.DoneAt, &x.Ref, &decision, &n}, func() error {
			if last := len(doc.Imports) - 1; last < 0 || doc.Imports[last].ID != x.ID {
				x.DoneAt, x.Rows = x.DoneAt.UTC(), map[string]int{}
				doc.Imports = append(doc.Imports, x)
			}
			if decision != nil {
				doc.Imports[len(doc.Imports)-1].Rows[*decision] = n
			}
			return nil
		})
		return err
	}, `SELECT i.id, i.file_name, i.format, i.file_hash, i.done_at,
		(SELECT c.action_ref FROM change_log c WHERE c.space_id = i.space_id AND c.seq = i.seq LIMIT 1),
		r.decision, count(r.decision)
		FROM import i LEFT JOIN import_row r ON r.space_id = i.space_id AND r.import_id = i.id
		WHERE i.space_id = `+curSpace+` AND i.author = `+curUser+` AND i.state = 'done'
		GROUP BY i.space_id, i.id, r.decision ORDER BY i.done_at, i.id, r.decision`)
	if err == nil {
		doc.Budgets, err = s.exportBudgets(ctx, tx, who)
	}
	if err == nil {
		var book GoalBook
		book, err = s.goals(ctx, tx)
		doc.Goals = []ExportGoal{}
		for _, g := range book.Goals {
			doc.Goals = append(doc.Goals, ExportGoal{g.ID, g.Name, g.Account, g.Target, g.Due, g.SetAside, g.Every, g.Anchor, g.SetOn})
		}
	}
	if err == nil {
		doc.Loans, err = s.exportLoans(ctx, tx)
	}
	if err == nil {
		doc.Claims, err = s.exportClaims(ctx, tx)
	}
	// A payee that is not the exporter's to see is not in the file: nothing names it.
	named := ""
	if !s.SkipAccessChecks {
		named = " AND (t.shared OR t.owner_id = " + curUser + ")"
	}
	query(func(rows pgx.Rows) (err error) {
		doc.Ignored, err = pgx.CollectRows(rows, pgx.RowToStructByPos[ExportIgnored])
		return err
	}, `SELECT DISTINCT i.account_id, t.id FROM regular_ignored i
		JOIN payee p ON p.space_id = i.space_id AND p.id = i.payee_id
		JOIN payee t ON t.space_id = p.space_id AND t.id = coalesce(p.merged_into, p.id)`+named+`
		WHERE i.space_id = `+curSpace+` AND i.user_id = `+curUser+s.readable("i")+`
		ORDER BY i.account_id, t.id`)
	if err == nil {
		doc.Reports, err = s.savedReports(ctx, tx)
	}
	if err == nil {
		doc.Rules, err = rules(ctx, tx)
		// A rule may name an account that its author reads no longer: it is not in the export, and a
		// family could not be made again with it.
		doc.Rules = slices.DeleteFunc(doc.Rules, func(r ImportRule) bool {
			return r.Account != nil && s.require(ctx, tx, *r.Account, LevelRead) != nil
		})
	}
	return doc, logos, err
}

func (s *Service) exportLoans(ctx context.Context, tx pgx.Tx) (out []ExportLoan, err error) {
	rows, err := tx.Query(ctx, "SELECT l.account_id, a.currency FROM loan l JOIN account a ON (a.space_id, a.id) = (l.space_id, l.account_id)"+
		" WHERE l.space_id = "+curSpace+s.readable("l")+" ORDER BY l.account_id")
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
		t, err := s.loanTerms(ctx, tx, list[i].Account, currencies[i])
		if err != nil {
			return nil, err
		}
		list[i].LoanTerms = *t
		records, err := loanRecords(ctx, tx, list[i].Account)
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
	if !s.SkipAccessChecks {
		seen = " AND (t.shared OR t.owner_id = " + curUser + ")"
	}
	rows, err := tx.Query(ctx, `SELECT c.operation_id, c.account_id, c.amount::text, a.currency, t.id, c.closed_at
		FROM claim c JOIN account a ON a.space_id = c.space_id AND a.id = c.account_id
		LEFT JOIN payee f ON f.space_id = c.space_id AND f.id = c.from_payee_id
		LEFT JOIN payee t ON t.space_id = f.space_id AND t.id = coalesce(f.merged_into, f.id)`+seen+`
		WHERE c.space_id = `+curSpace+s.readable("c")+" ORDER BY c.operation_id")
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
	seen = s.readable("p")
	if seen != "" {
		seen += " AND p.refund_account_id IN (SELECT account_id FROM account_access WHERE space_id = " + curSpace +
			" AND user_id = " + curUser + " AND level >= 2)"
	}
	rows, err = tx.Query(ctx, `SELECT p.operation_id, p.refund_id, p.refund_account_id, p.amount::text, a.currency
		FROM claim_part p JOIN account a ON a.space_id = p.space_id AND a.id = p.account_id
		WHERE p.space_id = `+curSpace+seen+" ORDER BY p.operation_id, p.refund_id")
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
	list, err := s.budgets(ctx, tx, uuid.Nil())
	if err != nil {
		return nil, err
	}
	out := []ExportBudget{}
	for _, b := range list {
		x := ExportBudget{ID: b.ID, Owner: b.Owner, Name: b.Name, Currency: b.Currency, Accounts: b.accounts, Lines: []ExportBudgetLine{}}
		if b.Owner == who.User {
			shares, err := s.shares(ctx, tx, b)
			if err != nil {
				return nil, err
			}
			for _, share := range shares {
				x.SharedWith = append(x.SharedWith, share.User)
			}
		}
		for _, l := range b.lines {
			line := ExportBudgetLine{ID: l.ID, Category: l.Category, Side: l.Side, Every: l.Every, Unit: l.Unit,
				Starts: day2date(l.starts), Carry: l.Carry, Amounts: []ExportAmount{}}
			if l.ends != nil {
				end := day2date(*l.ends)
				line.Ends = &end
			}
			for _, a := range l.amounts {
				m, err := money.Parse(a.amount.Text('f'), b.Currency)
				if err != nil {
					return nil, err
				}
				line.Amounts = append(line.Amounts, ExportAmount{day2date(a.from), m})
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
		return s.eachOperation(ctx, tx, doc.Accounts, func(_ ExportAccount, o *Operation) error {
			o.Logo, o.Schedule = nil, nil
			return item(o)
		})
	})
	if err != nil {
		return err
	}
	err = list("bank_lines", func() error {
		return batches(ctx, tx, "export_lines", `SELECT b.id, b.account_id,
			(SELECT i.id FROM import i WHERE i.space_id = b.space_id AND i.id = b.import_id AND i.author = `+curUser+` AND i.state = 'done'),
			b.amount::text, b.currency, coalesce(b.operated_on::text, ''), coalesce(b.booked_on::text, ''),
			coalesce(b.value_on::text, ''), coalesce(b.at::text, ''), b.text, coalesce(b.payee, ''), b.original_amount::text,
			b.original_currency, coalesce(b.printed_rate::text, ''), b.balance::text, b.fingerprint, b.source
			FROM bank_line b WHERE b.space_id = `+curSpace+s.readable("b")+` ORDER BY b.account_id, b.id`, nil,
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
			(SELECT i.id FROM import i WHERE i.space_id = h.space_id AND i.id = h.import_id AND i.author = `+curUser+` AND i.state = 'done'),
			h.fingerprint FROM history_entry h JOIN operation o ON o.space_id = h.space_id AND o.id = h.operation_id
			AND o.account_id = h.account_id
			WHERE h.space_id = `+curSpace+s.readable("h")+` ORDER BY h.account_id, h.operation_id`, nil,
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
			a.method, a.author, a.at FROM allocation a WHERE a.space_id = `+curSpace+s.readable("a")+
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
			FROM change_log c WHERE c.space_id = `+curSpace+s.visibleHistory()+`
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
func (s *Service) eachOperation(ctx context.Context, tx pgx.Tx, accounts []ExportAccount, fn func(ExportAccount, *Operation) error) error {
	for _, a := range accounts {
		if a.Level == levelNames[LevelBalance] {
			continue
		}
		var ids []uuid.UUID
		err := batches(ctx, tx, "export_operations", `SELECT o.id FROM operation o WHERE o.space_id = `+curSpace+
			` AND o.account_id = $1`+s.readable("o")+` ORDER BY o.op_date, o.id`, []any{a.ID},
			func(rows pgx.Rows) (n int, err error) {
				ids, err = pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
				if err != nil || len(ids) == 0 {
					return 0, err
				}
				list, err := s.operations(ctx, tx, ids)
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

var exportWords = map[string]map[string]string{
	"fr": {"header": "date;bénéficiaire;catégorie;note;montant;devise;état;virement vers", "planned": "prévue", "posted": "enregistrée",
		"cancelled": "annulée", "not_shared": "compte non partagé", "awaited": "autre moitié attendue"},
	"en": {"header": "date;payee;category;note;amount;currency;state;transfer to", "planned": "planned", "posted": "posted",
		"cancelled": "cancelled", "not_shared": "account not shared", "awaited": "other half awaited"},
}

// spreadsheetSafe keeps a spreadsheet from taking a text for a formula.
func spreadsheetSafe(text string) string {
	if text != "" && strings.ContainsRune("=+-@\t\r\n＝＋－＠", []rune(text)[0]) {
		return "'" + text
	}
	return text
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
	words := exportWords[language]
	categories, names := map[uuid.UUID]string{}, map[string]string{}
	for _, c := range doc.Categories {
		categories[c.ID] = cmp.Or(s.namesOf(c.Name)[language], c.Name)
	}
	for _, a := range doc.Accounts {
		names[a.ID.String()] = a.Name
	}
	used := map[string]bool{}
	for _, a := range doc.Accounts {
		if a.Level == levelNames[LevelBalance] {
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
		err = s.eachOperation(ctx, tx, []ExportAccount{a}, func(_ ExportAccount, o *Operation) error {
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
			return out.Write([]string{string(*day), spreadsheetSafe(o.Payee), spreadsheetSafe(strings.Join(cats, " + ")),
				spreadsheetSafe(o.Note), o.Amount.String(), o.Amount.Currency, words[o.State], spreadsheetSafe(to)})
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

func readme(language string) string {
	if language == "en" {
		return `Talent: export of your data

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
`
	}
	return `Talent : export de vos données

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
`
}
