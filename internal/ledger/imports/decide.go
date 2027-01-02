package imports

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/fjacquet/go-bankfiles/payee"
	"github.com/fjacquet/go-bankfiles/statement"
	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/jackc/pgx/v5"
)

// What becomes of each row of a preview, in the order of allocations.md: rejected, ignored, known,
// an operation to link, the other half of a transfer, new.

type editableAccount struct {
	// The days that validated statements cover, "" for none.
	lockedFrom, lockedTo string
	currency, iban       string
	opening              money.Money
	openingDate          string
	closed, holder       bool
	invest               bool // of securities and crypto
}

// editableAccounts are those the caller may edit, the only ones an import knows of.
func (s *Service) editableAccounts(ctx context.Context, tx pgx.Tx) (map[uuid.UUID]editableAccount, error) {
	level := " AND x.level >= 3"
	if s.db.SkipAccessChecks() {
		level = ""
	}
	rows, err := tx.Query(ctx, `SELECT a.id, a.currency, coalesce(p.iban, ''), p.opening_balance::text, p.opening_date::text,
		a.closed_at IS NOT NULL, x.level >= 4, a.type = 'invest',
		coalesce((SELECT min(s.from_on)::text FROM statement s WHERE s.space_id = a.space_id AND s.account_id = a.id AND s.state = 'done'), ''),
		coalesce((SELECT max(s.to_on)::text FROM statement s WHERE s.space_id = a.space_id AND s.account_id = a.id AND s.state = 'done'), '')
		FROM account a
		JOIN account_access x ON x.space_id = a.space_id AND x.account_id = a.id AND x.user_id = `+base.CurUser+level+`
		JOIN account_private p ON p.space_id = a.space_id AND p.account_id = a.id
		WHERE a.space_id = `+base.CurSpace)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]editableAccount{}
	var id uuid.UUID
	var a editableAccount
	var opening string
	_, err = pgx.ForEachRow(rows, []any{&id, &a.currency, &a.iban, &opening, &a.openingDate, &a.closed, &a.holder, &a.invest, &a.lockedFrom, &a.lockedTo}, func() error {
		m, err := money.Parse(opening, a.currency)
		a.opening = m
		out[id] = a
		return err
	})
	return out, err
}

// lastChosen is the account the caller gave last to each key and currency of a format. A CSV often
// names no account: then only a file of the same layout says which it is.
func (s *Service) lastChosen(ctx context.Context, tx pgx.Tx, format, source string) (map[[2]string]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `SELECT a.key, a.currency, a.account_id, i.mapping, i.state
		FROM import_account a JOIN import i ON i.space_id = a.space_id AND i.id = a.import_id
		WHERE a.space_id = `+base.CurSpace+` AND i.author = `+base.CurUser+` AND a.account_id IS NOT NULL AND i.state <> 'undone'
		  -- A Revolut pocket has the same name in its own export and through camt-csv.
		  AND (i.format = $1 OR a.key LIKE 'revolut:%' AND i.format IN ('revolut', 'camt-csv') AND $1 IN ('revolut', 'camt-csv'))
		ORDER BY i.created_at DESC, i.id DESC`, format)
	if err != nil {
		return nil, err
	}
	out := map[[2]string]uuid.UUID{}
	var key, currency string
	var id uuid.UUID
	var mapping []byte
	var state string
	_, err = pgx.ForEachRow(rows, []any{&key, &currency, &id, &mapping, &state}, func() error {
		k := [2]string{key, currency}
		// A guess that waits is no choice; an import done with it is.
		if _, later := out[k]; !later && sourceOf(format, mapping) == source && (state != "preview" || !isGuess(mapping, k)) {
			out[k] = id
		}
		return nil
	})
	return out, err
}

// matchAccount is the account of a key: by IBAN or account number, else the one chosen last, else none.
// A pocket or a card number may name accounts of several people: only the holder's own is taken.
func matchAccount(editable map[uuid.UUID]editableAccount, format, key, currency string, last uuid.UUID) *uuid.UUID {
	// A file of securities goes to an account of securities.
	if securitiesFormats[format] != "" {
		editable = maps.Clone(editable)
		maps.DeleteFunc(editable, func(_ uuid.UUID, a editableAccount) bool { return !a.invest })
	}
	iban := strings.ToUpper(accounts.Separators.Replace(key))
	own := format != "camt053" && !accounts.IBANShape.MatchString(iban)
	var found []uuid.UUID
	for id, a := range editable {
		if iban != "" && strings.ToUpper(accounts.Separators.Replace(a.iban)) == iban && a.currency == currency && (a.holder || !own) {
			found = append(found, id)
		}
	}
	if len(found) == 1 {
		return &found[0]
	}
	if a, ok := editable[last]; ok && a.currency == currency && (len(found) == 0 || slices.Contains(found, last)) {
		return &last
	}
	return nil
}

type importAccount struct {
	key, masked, currency, name string
	from, to                    string
	opening, closing            *money.Money
	account                     *uuid.UUID
	earlier                     *EarlierStart
}

type importRow struct {
	position int
	data     storedRow
	given    *Choice // as stored
	choice   *Choice // given, when it still fits the row
	refused  bool
	acct     *importAccount
	account  uuid.UUID // of acct, or nil

	amount, moved, fee *money.Money // moved is the amount without the fee
	day                int          // of rowDate, counted
	payee              string
	category, known    *uuid.UUID // proposed; known is what a known name or word says
	refund             bool
	fingerprint        string
	spare              string // for a row held already that may be added all the same
	decision, reason   string
	targets            []ImportTarget
	pair               *importRow
	kept               bool // a side of a transfer of a history that was asked: adding it keeps the pair
	holding            *importPosition
	rule               *ImportRule  // the rule of the caller that files the row
	short              *money.Money // what the books lack of a row known with another amount
	owed               []owedCharge // charges of a movement to write by themselves
	paid               *uuid.UUID   // of a trade of crypto: the side of the bank that paid it, or got its money
}

// transfers reports a row that the bank marks as one side of a transfer, with money to move.
func (r *importRow) transfers() bool {
	return r.data.Row != nil && r.data.Row.Kind != "" && r.moved != nil && !r.moved.Amount.IsZero() && len(r.data.Row.Parts) == 0
}

// saysNew reports an answer that the row is a movement of its own: joined to nothing, no transfer.
func (r *importRow) saysNew() bool { return r.choice != nil && r.choice.New && !r.kept }

// parted is the number of lines of a grouped entry that is booked line by line.
func (r *importRow) parted() int {
	if n := len(r.data.Row.Parts); n > 1 && n <= entries.MaxSplits {
		return n
	}
	return 0
}

// open reports a row that may still become an operation or a link.
func (r *importRow) open() bool {
	return r.decision == "new" || r.decision == "link" || r.decision == "check"
}

// refuses reports that the choice of r says not to join anything.
func (r *importRow) refuses() bool { return r.saysNew() || r.choice != nil && r.choice.Ignore }

type openingMove struct {
	account       uuid.UUID
	balance       money.Money
	date, oldDate string
}

type importDraft struct {
	id, fees         uuid.UUID
	format, fileName string
	source           string // what its bank lines keep of where they come from
	loose            []looseLine
	accounts         []*importAccount
	rows             []*importRow
	editable         map[uuid.UUID]editableAccount
	moves            []openingMove
	positions        []*importPosition
	earlier          map[string]string // starts moved back, as answered
	checks           []storedCheck     // of a PDF file
	unproven         bool
	guessed          [][2]string // accounts that only the other Viseca format proposes
	categories       map[uuid.UUID]names.Category
	ordered          []names.Category // by id
	names            *names.KnownNames
	once             names.Once
	own              []ImportRule    // those of the caller, the winner first
	members          map[string]bool // words of the names of the family, when suggestions are offered
	suggestable      int             // merchants without category, when suggestions are offered

	// Of a history file: what was said of its categories, what they are, and the entries of the books
	// that rows of the file are known to be.
	history            bool
	chosen, remembered map[string]*uuid.UUID
	plan               map[string]*plannedCategory
	claimed            map[uuid.UUID]bool
	today              string
}

// dayNumber counts the days of a date, so that two are compared without reading them again.
func dayNumber(date string) int {
	t, _ := time.Parse(time.DateOnly, date)
	return int(t.Unix() / 86400)
}

// amountKey tells amounts apart: an account or a currency, and the figure.
type amountKey struct {
	account          uuid.UUID
	currency, amount string
}

// sense of a category for an amount.
func senseOf(m money.Money) string {
	if m.Amount.Sign() > 0 {
		return "income"
	}
	return "expense"
}

// sourceOf names the kind of file of an import: its format, and for a mapped CSV its layout.
func sourceOf(format string, mapping []byte) string {
	if format != "csv" {
		return format
	}
	var m savedMapping
	_ = json.Unmarshal(mapping, &m)
	// The layout is the columns: what precedes them and how they are written change from file to file.
	m.Categories = nil
	if m.Mapping != nil {
		m.Mapping.Skip, m.Mapping.Encoding, m.Mapping.Separator, m.Mapping.Money = 0, "", "", ""
	}
	layout, _ := json.Marshal(m)
	sum := sha256.Sum256(layout)
	return "csv:" + hex.EncodeToString(sum[:8])
}

func (s *Service) load(ctx context.Context, tx pgx.Tx) (*importDraft, error) {
	d := &importDraft{categories: map[uuid.UUID]names.Category{}}
	var mapping []byte
	err := tx.QueryRow(ctx, "SELECT id, format, file_name, mapping FROM import WHERE space_id = "+base.CurSpace+
		" AND author = "+base.CurUser+" AND state = 'preview'").Scan(&d.id, &d.format, &d.fileName, &mapping)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, terms.ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	d.source = sourceOf(d.format, mapping)
	if len(mapping) > 0 {
		var saved savedMapping
		if err := json.Unmarshal(mapping, &saved); err != nil {
			return nil, err
		}
		d.earlier, d.checks, d.unproven, d.guessed = saved.Openings, saved.Checks, saved.Unproven, saved.Guessed
	}
	d.today = s.db.Now().Format(time.DateOnly)
	if err := d.loadCategories(ctx, tx, mapping); err != nil {
		return nil, err
	}
	if d.editable, err = s.editableAccounts(ctx, tx); err != nil {
		return nil, err
	}
	if err := s.loadAccounts(ctx, tx, d); err != nil {
		return nil, err
	}
	if err := d.loadRows(ctx, tx); err != nil {
		return nil, err
	}

	rows, err := tx.Query(ctx, names.SelectCategories+" ORDER BY id")
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[names.Category])
	if err != nil {
		return nil, err
	}
	s.names.Translate(list)
	d.setCategories(list)
	if s.Suggests {
		if d.members, err = memberWords(ctx, tx); err != nil {
			return nil, err
		}
	}
	if d.own, err = RulesTx(ctx, tx); err != nil {
		return nil, err
	}
	d.names, err = names.LoadKnownTx(ctx, tx)
	if err == nil {
		d.once, err = names.OnceTx(ctx, tx)
	}
	return d, err
}

// loadAccounts reads the keys of the preview, each with the account it goes to.
func (s *Service) loadAccounts(ctx context.Context, tx pgx.Tx, d *importDraft) error {
	chosen, err := s.lastChosen(ctx, tx, d.format, d.source)
	if err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT key, currency, account_id, coalesce(opening::text, ''), coalesce(closing::text, ''),
		coalesce(from_on::text, ''), coalesce(to_on::text, '') FROM import_account
		WHERE space_id = `+base.CurSpace+` AND import_id = $1 ORDER BY key, currency`, d.id)
	if err != nil {
		return err
	}
	var a importAccount
	var opening, closing string
	used := map[string]bool{}
	_, err = pgx.ForEachRow(rows, []any{&a.key, &a.currency, &a.account, &opening, &closing, &a.from, &a.to}, func() error {
		d.addAccount(a, opening, closing, used, chosen)
		a = importAccount{}
		return nil
	})
	return err
}

// addAccount completes a key as stored: its mask, its balances, and its account. The one stored stays
// while it still takes the file; else it is matched again.
func (d *importDraft) addAccount(x importAccount, opening, closing string, used map[string]bool, chosen map[[2]string]uuid.UUID) {
	x.masked = maskKey(d.shownAs(), x.key, used, x.currency)
	if m, err := money.Parse(opening, x.currency); err == nil {
		x.opening = &m
	}
	if m, err := money.Parse(closing, x.currency); err == nil {
		x.closing = &m
	}
	if x.account != nil {
		if e, ok := d.editable[*x.account]; !ok || e.currency != x.currency || securitiesFormats[d.format] != "" && !e.invest {
			x.account = nil
		}
	}
	if x.account == nil {
		x.account = matchAccount(d.editable, d.format, x.key, x.currency, chosen[[2]string{x.key, x.currency}])
	}
	d.accounts = append(d.accounts, &x)
}

func (d *importDraft) loadRows(ctx context.Context, tx pgx.Tx) error {
	rows, err := tx.Query(ctx, "SELECT position, data, choice FROM import_row WHERE space_id = "+base.CurSpace+
		" AND import_id = $1 ORDER BY position", d.id)
	if err != nil {
		return err
	}
	var position int
	var data, choice []byte
	_, err = pgx.ForEachRow(rows, []any{&position, &data, &choice}, func() error {
		r := &importRow{position: position}
		if err := json.Unmarshal(data, &r.data); err != nil {
			return err
		}
		if choice != nil {
			if err := json.Unmarshal(choice, &r.given); err != nil {
				return err
			}
		}
		d.addRow(r)
		return nil
	})
	return err
}

// addRow gives a row the account of its key. A row whose key has none is of a currency the books do
// not know.
func (d *importDraft) addRow(r *importRow) {
	for _, x := range d.accounts {
		if r.data.Row != nil && x.key == r.data.Key && x.currency == r.data.Currency {
			r.acct = x
			if x.account != nil {
				r.account = *x.account
			}
			if r.data.Name != "" && x.name == "" {
				x.name = r.data.Name
			}
		}
	}
	if r.data.Row != nil && r.acct == nil {
		r.data.Rejected = "currency"
	}
	d.rows = append(d.rows, r)
}

// setCategories takes the categories of the family, by id. That of fees is the first with its icon.
func (d *importDraft) setCategories(list []names.Category) {
	d.ordered = list
	for _, c := range list {
		d.categories[c.ID] = c
		if c.Icon == "receipt" && d.fees == uuid.Nil() {
			d.fees = c.ID
		}
	}
}

// read sets the figures of a row, or rejects it.
func (r *importRow) read() {
	row := r.data.Row
	reject := func(reason string) { r.decision, r.reason = "rejected", reason }
	if r.data.Rejected != "" {
		reject(r.data.Rejected)
		return
	}
	currency := r.data.Currency
	r.amount = amountOf(row.Amount, currency)
	r.moved = amountOf(row.Amount.Add(row.Fee), currency)
	if !row.Fee.IsZero() {
		r.fee = amountOf(row.Fee, currency)
	}
	bad := r.amount == nil || r.moved == nil || !row.Fee.IsZero() && r.fee == nil
	for _, p := range row.Parts {
		bad = bad || amountOf(p.Amount, currency) == nil
	}
	if bad {
		reject("amount")
		return
	}
	for _, day := range []string{row.OperatedOn, row.BookedOn, row.ValueOn} {
		if day != "" && accounts.CheckDate(day, "date") != nil {
			reject("date")
			return
		}
	}
	switch {
	case rowDate(row) == "":
		reject("date")
	case row.Pending != "":
		// A bank has its own words for what it did not book: the screens know these.
		reason := row.Pending
		if !slices.Contains([]string{"pending", "reverted", "declined"}, reason) {
			reason = "other"
		}
		r.decision, r.reason = "ignored", reason
	// A reward moves no money and is a movement all the same.
	case r.amount.Amount.IsZero() && (r.movement() == nil || r.movement().Kind != "reward"):
		r.decision, r.reason = "ignored", "zero"
	default:
		r.decision, r.day = "new", dayNumber(rowDate(row))
	}
}

// heldLine is what the books hold of a movement of a file: a line of the bank or, of a history, an
// entry it made.
type heldLine struct {
	account             uuid.UUID
	fingerprint, source string
	amount              money.Money
	date                string
	linked              bool
	operation           *uuid.UUID // of an entry of a history
}

// heldLines reads them, of the accounts of the rows. A history is told apart by the entries it made and
// that are still there, a bank file by its lines.
func (s *Service) heldLines(ctx context.Context, tx pgx.Tx, d *importDraft) ([]heldLine, error) {
	var accounts []uuid.UUID
	for _, r := range d.rows {
		if r.account != uuid.Nil() && !slices.Contains(accounts, r.account) {
			accounts = append(accounts, r.account)
		}
	}
	query := `SELECT l.account_id, l.fingerprint, l.amount::text, l.currency,
		  coalesce(l.booked_on, l.operated_on, l.value_on)::text, EXISTS (SELECT FROM allocation a
		  WHERE a.space_id = l.space_id AND a.line_id = l.id), l.source, NULL::uuid
		FROM bank_line l WHERE l.space_id = ` + base.CurSpace + ` AND l.account_id = ANY($1)`
	if d.history {
		query = `SELECT h.account_id, h.fingerprint, o.amount::text, o.currency, o.op_date::text, true, '', o.id
			FROM history_entry h JOIN operation o ON o.space_id = h.space_id AND o.id = h.operation_id
			WHERE h.space_id = ` + base.CurSpace + ` AND h.account_id = ANY($1)` + s.db.Readable("o")
	}
	rows, err := tx.Query(ctx, query, accounts)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (l heldLine, err error) {
		var amount, currency string
		if err = row.Scan(&l.account, &l.fingerprint, &amount, &currency, &l.date, &l.linked, &l.source, &l.operation); err != nil {
			return l, err
		}
		l.amount, err = money.Parse(amount, currency)
		return l, err
	})
}

// fingerprints finds the rows that the books hold already, and gives the others theirs. It returns the
// fingerprints of this file that the books hold.
func (s *Service) fingerprints(ctx context.Context, tx pgx.Tx, d *importDraft) (held map[uuid.UUID]map[string]bool, err error) {
	lines, err := s.heldLines(ctx, tx, d)
	if err != nil {
		return nil, err
	}
	return d.identify(lines)
}

type printKey struct {
	account uuid.UUID
	text    string
}

// bookPrints is what the books hold, by fingerprint.
type bookPrints struct {
	linked     map[printKey]bool     // every one that is held is there, linked or not
	ranks      map[printKey][]string // by fingerprint without rank
	amounts    map[printKey]money.Money
	dates      map[printKey]string
	operations map[printKey]uuid.UUID // of a history
}

// withoutRank is the fingerprint of a row told by its figures, less the rank that tells identical ones
// apart.
func withoutRank(f string) string {
	if strings.HasPrefix(f, "row:") && strings.Count(f, ":") == 3 {
		return f[:strings.LastIndexByte(f, ':')]
	}
	return f
}

// printsOf indexes the held lines.
func printsOf(lines []heldLine) bookPrints {
	b := bookPrints{map[printKey]bool{}, map[printKey][]string{}, map[printKey]money.Money{}, map[printKey]string{}, map[printKey]uuid.UUID{}}
	for _, l := range lines {
		p := printKey{l.account, l.fingerprint}
		b.linked[p], b.amounts[p], b.dates[p] = l.linked, l.amount, l.date
		if l.operation != nil {
			b.operations[p] = *l.operation
		}
		k := printKey{l.account, withoutRank(l.fingerprint)}
		b.ranks[k] = append(b.ranks[k], l.fingerprint)
	}
	return b
}

// free reports that no line holds the fingerprint.
func (b bookPrints) free(account uuid.UUID, f string) bool {
	_, held := b.linked[printKey{account, f}]
	return !held
}

// rowPrint is the fingerprint of a row, without rank.
func rowPrint(format string, row *statement.Row, amount money.Money) string {
	switch {
	// The reference of a mapped CSV may repeat from one month to the next: only a bank's is stable.
	case row.Ref != "" && format != "csv":
		return "ref:1:" + row.Ref
	case row.Key != "" && format != "csv":
		return "row:1:" + row.Key
	}
	sum := sha256.Sum256([]byte(rowDate(row) + "\x1f" + amount.String() + "\x1f" + payee.Key(row.Text)))
	return "row:1:" + hex.EncodeToString(sum[:])
}

// ranked is the nth of the rows of the fingerprint b.
func ranked(format, b string, n int) string {
	if n == 1 && !(format == "csv") {
		return b
	}
	return b + ":" + strconv.Itoa(n)
}

// printGroup is the rows of the file that nothing tells apart: one fingerprint on one account.
type printGroup struct {
	account uuid.UUID
	print   string
	rows    []*importRow
}

// printGroups puts the new rows in their groups, in the order of the first row of each.
func (d *importDraft) printGroups() []*printGroup {
	groups := map[printKey]*printGroup{}
	var order []*printGroup
	for _, r := range d.rows {
		if r.decision != "new" || r.acct == nil {
			continue
		}
		b := rowPrint(d.format, r.data.Row, *r.amount)
		// An unknown account is told apart by its key, so that ranks stay apart.
		k := printKey{r.account, b}
		if r.account == uuid.Nil() {
			k.text = r.data.Key + "\x00" + r.data.Currency + "\x00" + b
		}
		g := groups[k]
		if g == nil {
			g = &printGroup{account: k.account, print: k.text[strings.LastIndexByte(k.text, 0)+1:]}
			groups[k], order = g, append(order, g)
		}
		g.rows = append(g.rows, r)
	}
	return order
}

// identify is fingerprints without the database. Among rows that nothing tells apart, those beyond the
// number held are new.
func (d *importDraft) identify(lines []heldLine) (held map[uuid.UUID]map[string]bool, err error) {
	books := printsOf(lines)
	for _, l := range lines {
		if !l.linked {
			d.loose = append(d.loose, looseLine{l.account, l.amount.String(), dayNumber(l.date), l.source, l.fingerprint})
		}
	}
	d.claimed = map[uuid.UUID]bool{}
	held = map[uuid.UUID]map[string]bool{}
	for _, g := range d.printGroups() {
		var fresh []*importRow
		if strings.HasPrefix(g.print, "ref:") {
			fresh = d.pairByRef(g, books)
		} else {
			fresh = d.pairByCount(g, books)
		}
		for _, r := range g.rows {
			if r.decision == "known" {
				if held[g.account] == nil {
					held[g.account] = map[string]bool{}
				}
				held[g.account][r.fingerprint] = true
			}
		}
		d.rankFresh(g, fresh, books)
		d.spares(g, books)
	}
	if securitiesFormats[d.format] != "" {
		if err := d.reconcile(func(account uuid.UUID, f string) money.Money { return books.amounts[printKey{account, f}] },
			func(account uuid.UUID, b string) []string { return books.ranks[printKey{account, b}] }); err != nil {
			return nil, err
		}
	}
	return held, nil
}

// known says that the books hold r under f, and why that may be doubted.
func (d *importDraft) known(r *importRow, f string, books bookPrints) {
	p := printKey{r.account, f}
	r.fingerprint, r.decision = f, "known"
	if id, ok := books.operations[p]; ok {
		d.claimed[id] = true
	}
	switch day := bookDate(r.data.Row); {
	case !books.linked[p]:
		r.reason = "unlinked"
	// Two files may cut a day in two, and identical rows of each then pass for one.
	// The key of a PDF of an unknown bank holds the first line of a payment alone: the same holds of it.
	case (d.format == "csv" || d.format == "pdf-generic") && (day == r.acct.from || day == r.acct.to):
		r.reason = "edge_day"
	}
}

// pairByRef pairs the rows of a reference with what is held of it, and gives the others.
func (d *importDraft) pairByRef(g *printGroup, books bookPrints) (fresh []*importRow) {
	// A reference may hold colons, so a fingerprint does not say whether its end is a rank, and no
	// line keeps its reference: the ranks of this one are read up from the first, past as many
	// free ones as the file has rows, for an undo leaves gaps.
	// shortcut: a rank beyond that many free ones is not found and its row is written twice, and
	// with two rows of "A" a held "A:2" of their amount and day passes for one of them; to end
	// both, bank lines need their reference in a column.
	var have []string
	for n, free := 1, 0; free < len(g.rows); n++ {
		if f := ranked(d.format, g.print, n); !books.free(g.account, f) {
			have = append(have, f)
		} else {
			free++
		}
	}
	// The rows held already first, each under a rank of its own amount and day: a reference
	// held with another amount or day names another movement, which is not lost.
	for _, r := range g.rows {
		i := slices.IndexFunc(have, func(f string) bool {
			amount := books.amounts[printKey{g.account, f}]
			return base.SameMoney(&amount, r.amount) && books.dates[printKey{g.account, f}] == bookDate(r.data.Row)
		})
		if i < 0 {
			fresh = append(fresh, r)
			continue
		}
		d.known(r, have[i], books)
		have = slices.Delete(have, i, i+1)
	}
	return fresh
}

// pairByCount takes as many rows as are held for known, and gives the others.
func (d *importDraft) pairByCount(g *printGroup, books bookPrints) (fresh []*importRow) {
	have := slices.Sorted(slices.Values(books.ranks[printKey{g.account, g.print}]))
	if securitiesFormats[d.format] != "" {
		// Rows that only their fee tells apart pair with the line of their own amount first.
		have = pairByAmount(g.rows, have, func(f string) money.Money { return books.amounts[printKey{g.account, f}] })
	}
	for i, r := range g.rows {
		if i < len(have) {
			d.known(r, have[i], books)
		} else {
			fresh = append(fresh, r)
		}
	}
	return fresh
}

// rankFresh gives the rows that are not held the next ranks that nothing holds.
func (d *importDraft) rankFresh(g *printGroup, fresh []*importRow, books bookPrints) {
	n := 1
	for _, r := range fresh {
		for !books.free(g.account, ranked(d.format, g.print, n)) {
			n++
		}
		r.fingerprint = ranked(d.format, g.print, n)
		n++
	}
}

// spares gives a row held on a doubt a fingerprint of its own, should it be added all the same.
func (d *importDraft) spares(g *printGroup, books bookPrints) {
	used := map[string]bool{}
	for _, r := range g.rows {
		used[r.fingerprint] = true
	}
	n := 0
	for _, r := range g.rows {
		if r.decision != "known" || r.reason == "" {
			continue
		}
		for {
			n++
			if f := ranked(d.format, g.print, n); books.free(g.account, f) && !used[f] {
				break
			}
		}
		r.spare = ranked(d.format, g.print, n)
	}
}

// shownAs is the format under which the accounts of the file are shown: a history and a Revolut pocket
// name them in words that are no secret.
func (d *importDraft) shownAs() string {
	if d.history {
		return "revolut"
	}
	return d.format
}

// writes reports that r will enter a new operation.
func (r *importRow) writes() bool {
	c := r.choice
	switch {
	case !r.open() || c != nil && (c.Ignore || c.Link != nil):
		return false
	case r.decision == "link":
		return c != nil && c.New
	}
	return true
}

// openings rejects the rows before the opening of their account, unless the file proves the balance
// of an earlier one with the very rows that will be written: the opening then moves back, and the
// balance of today stays. One older row left out, and it does not move.
func (d *importDraft) openings() {
	d.moves = nil
	var done []uuid.UUID
	for _, first := range d.accounts {
		if first.account == nil || slices.Contains(done, *first.account) {
			continue
		}
		id := *first.account
		done = append(done, id)
		acct := d.editable[id]
		// The earliest statement of the account gives the balance to prove.
		a := first
		for _, x := range d.accounts {
			if x.account != nil && *x.account == id && x.from != "" && (a.from == "" || x.from < a.from) {
				a = x
			}
		}
		var before []*importRow
		sum, proof := a.opening, a.opening != nil
		for _, r := range d.rows {
			if r.account != id || r.data.Row == nil || r.data.Row.Pending != "" || r.decision == "known" ||
				bookDate(r.data.Row) >= acct.openingDate || r.amount != nil && r.amount.Amount.IsZero() && r.movement() == nil {
				continue
			}
			if r.decision == "rejected" || r.given != nil && r.given.Ignore {
				proof = false
			}
			if !r.open() {
				continue
			}
			before = append(before, r)
			if proof && r.writes() {
				m, err := sum.Add(*r.amount)
				sum, proof = &m, err == nil
			}
		}
		if len(before) == 0 || acct.closed {
			continue
		}
		if securitiesFormats[d.format] != "" && d.moveBack(first, a, id, before) {
			continue
		}
		if acct.holder && proof && a.from != "" && a.from < acct.openingDate && base.SameMoney(sum, &acct.opening) {
			d.moves = append(d.moves, openingMove{id, *a.opening, a.from, acct.openingDate})
			continue
		}
		for _, r := range before {
			r.refuse("before_opening")
		}
	}
}

// validated rejects the rows that the bank books inside a period already checked with it.
func (d *importDraft) validated() {
	for _, r := range d.rows {
		if !r.open() || r.account == uuid.Nil() {
			continue
		}
		booked := r.data.Row.BookedOn
		if booked == "" && r.data.Row.OperatedOn == "" {
			booked = r.data.Row.ValueOn
		}
		if a := d.editable[r.account]; booked != "" && booked >= a.lockedFrom && booked <= a.lockedTo {
			r.refuse("period_locked")
		}
	}
}

// refuse rejects a row that its account does not take. The other half it had in the file awaits it
// again.
func (r *importRow) refuse(reason string) {
	unpair(r)
	r.decision, r.reason, r.targets, r.category = "rejected", reason, nil, nil
	r.choice, r.refused = nil, false
	if r.given != nil && r.given.Ignore {
		r.choice = r.given
	}
}

// unpair takes apart the two halves of the file that r is one of, if it is.
func unpair(r *importRow) {
	if p := r.pair; p != nil {
		r.pair, r.targets, r.reason = nil, nil, ""
		p.pair, p.targets, p.reason = nil, nil, ""
	}
}

type candidate struct {
	id, account         uuid.UUID
	amount, transferred money.Money
	day                 int
	date, state, payee  string
	locked              bool
	transfer            *uuid.UUID
	awaiting, simple    bool
	history             bool // made by a history
	trade               bool // the money of a movement
	category            *uuid.UUID
	// How far a bank line may be from the amount of an occurrence of a series; zero otherwise.
	tolerance money.Money
	// Of the bank lines linked to it: their fingerprints, sources and seconds.
	fingerprints, sources, seconds []string
	lineDates, lineTexts           []string // the text of a line of another's import stays empty
}

// candidates are the operations that a row of the file could join: of the same figure, or a transfer
// that a row may complete by its moment, on an open account the caller edits, around the dates of the file.
func (s *Service) candidates(ctx context.Context, tx pgx.Tx, d *importDraft) (list []*candidate, err error) {
	var from, to string
	var moments bool
	figures := map[string]bool{}
	for _, r := range d.rows {
		if r.decision == "new" {
			day := rowDate(r.data.Row)
			if from == "" || day < from {
				from = day
			}
			to = max(to, day)
			figures[strings.TrimPrefix(r.amount.String(), "-")] = true
			figures[strings.TrimPrefix(r.moved.String(), "-")] = true
			moments = moments || r.data.Row.At != "" && (r.data.Row.Kind != "" || r.movement() != nil)
		}
	}
	if from == "" {
		return nil, nil
	}
	var accounts []uuid.UUID
	for id, a := range d.editable {
		// A closed pocket paid for crypto all the same: joining its line changes nothing there.
		if !a.closed || d.format == revolutCrypto {
			accounts = append(accounts, id)
		}
	}
	rows, err := tx.Query(ctx, `SELECT o.id, o.account_id, o.currency, o.amount::text, o.op_date::text, o.state,
		  o.statement_id IS NOT NULL, coalesce(p.name, ''), s.transfer, coalesce(s.transferred::text, '0'),
		  coalesce(s.transfer IS NOT NULL AND transfer_state(s.transfer) = 'awaiting', false), s.lines = 1 AND s.plain = 1 AND NOT EXISTS (SELECT FROM trade t WHERE t.space_id = o.space_id AND t.operation_id = o.id),
		  EXISTS (SELECT FROM history_entry h WHERE h.space_id = o.space_id AND h.operation_id = o.id),
		  EXISTS (SELECT FROM trade t WHERE t.space_id = o.space_id AND t.operation_id = o.id),
		  s.category, coalesce(b.fingerprints, '{}'), coalesce(b.sources, '{}'), coalesce(b.seconds, '{}'),
		  coalesce(b.dates, '{}'), coalesce(b.texts, '{}'), coalesce(t.tolerance::text, '0')
		FROM operation o
		LEFT JOIN payee p ON p.space_id = o.space_id AND p.id = o.payee_id
		CROSS JOIN LATERAL (SELECT count(*) AS lines, count(*) FILTER (WHERE kind = 'category') AS plain,
		    (array_agg(category_id))[1] AS category,
		    (array_agg(transfer_id) FILTER (WHERE kind = 'transfer'))[1] AS transfer,
		    (array_agg(amount) FILTER (WHERE kind = 'transfer'))[1] AS transferred
		  FROM split WHERE space_id = o.space_id AND operation_id = o.id) s
		LEFT JOIN LATERAL (SELECT array_agg(l.fingerprint) AS fingerprints, array_agg(l.source) AS sources,
		    array_agg(to_char(l.at, 'YYYY-MM-DD"T"HH24:MI:SS')) FILTER (WHERE l.at IS NOT NULL) AS seconds,
		    array_agg(coalesce(l.booked_on, l.operated_on, l.value_on)::text ORDER BY l.id) AS dates,
		    array_agg(CASE WHEN EXISTS (SELECT FROM import i WHERE i.space_id = l.space_id AND i.id = l.import_id
		      AND i.author = `+base.CurUser+`) THEN l.text ELSE '' END ORDER BY l.id) AS texts
		  FROM allocation a JOIN bank_line l ON (l.space_id, l.id) = (a.space_id, a.line_id)
		  WHERE a.space_id = o.space_id AND a.operation_id = o.id) b ON true
		LEFT JOIN LATERAL (SELECT c.tolerance FROM schedule_occurrence m
		  JOIN schedule c ON c.space_id = m.space_id AND c.id = m.schedule_id
		    AND c.template->'amount'->>'currency' = o.currency
		  WHERE m.space_id = o.space_id AND m.operation_id = o.id LIMIT 1) t ON true
		WHERE o.space_id = `+base.CurSpace+` AND o.account_id = ANY($1) AND o.state <> 'cancelled'
		  AND o.op_date BETWEEN $2::text::date - 3 AND $3::text::date + 3
		  AND (abs(o.amount) = ANY($4::text[]::numeric[]) OR t.tolerance > 0 AND EXISTS (
		    SELECT FROM unnest($4::text[]::numeric[]) f WHERE abs(abs(o.amount) - f) <= t.tolerance) OR s.transfer IS NOT NULL
		    AND ($5 OR abs(s.transferred) = ANY($4::text[]::numeric[])))
		ORDER BY o.op_date, o.id`, accounts, from, to, slices.Collect(maps.Keys(figures)), moments)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (*candidate, error) {
		c := &candidate{}
		var currency, amount, transferred, tolerance string
		err := row.Scan(&c.id, &c.account, &currency, &amount, &c.date, &c.state, &c.locked, &c.payee, &c.transfer,
			&transferred, &c.awaiting, &c.simple, &c.history, &c.trade, &c.category, &c.fingerprints, &c.sources, &c.seconds, &c.lineDates, &c.lineTexts, &tolerance)
		if err != nil {
			return nil, err
		}
		c.day = dayNumber(c.date)
		if c.amount, err = money.Parse(amount, currency); err != nil {
			return nil, err
		}
		if c.tolerance, err = money.Parse(tolerance, currency); err != nil {
			return nil, err
		}
		c.transferred, err = money.Parse(transferred, currency)
		return c, err
	})
}

func (c *candidate) target(kind string) ImportTarget {
	t := ImportTarget{Kind: kind, Operation: &c.id, Account: &c.account, Amount: c.amount, Date: c.date, Payee: c.payee}
	if c.simple {
		t.Category = c.category
	}
	return t
}

// shared turns into questions the rows that claim one operation.
func shared(rows []*importRow, kind string) {
	claims := map[uuid.UUID]int{}
	for _, r := range rows {
		for _, t := range r.targets {
			if t.Kind == kind {
				claims[*t.Operation]++
			}
		}
	}
	for _, r := range rows {
		for _, t := range r.targets {
			if t.Kind == kind && claims[*t.Operation] > 1 {
				r.decision, r.reason = "check", "shared_target"
			}
		}
	}
}

// looseLine is a bank line of the books that nothing is linked to.
type looseLine struct {
	account             uuid.UUID
	amount              string
	day                 int
	source, fingerprint string
}

// inLots gives the accounts and amounts that a history made entries of, still unlinked, each with all
// its free operations: they are linked in lots.
func inLots(same map[amountKey][]*candidate) map[amountKey][]*candidate {
	entries := map[amountKey][]*candidate{}
	for k, all := range same {
		var free []*candidate
		for _, c := range all {
			if len(c.fingerprints) == 0 && !c.locked {
				free = append(free, c)
			}
		}
		if slices.ContainsFunc(free, func(c *candidate) bool { return c.history }) {
			entries[k] = free
		}
	}
	return entries
}

// near reports an operation of the amount of r that may be its movement by its day.
func (d *importDraft) near(r *importRow, c *candidate) bool {
	// The money of a movement is not a deposit or a fee.
	return base.Apart(c.day, r.day) <= entries.NearDays && !(c.trade && securitiesFormats[d.format] != "")
}

// otherSource gives the rows, all of one account and amount, that the books may hold already: they have
// a line for the amount and a near day, from another kind of file, that this one does not name, and no
// fingerprint can tell it is the same movement. One line takes one operation at most: a row beyond the
// operations there are is new without a question only when an asked row has its days, text and payee;
// any other near a line may be the one that the books hold. same are the operations of the amount, held the
// fingerprints of this file that the books hold.
func (d *importDraft) otherSource(rows []*importRow, same []*candidate, held map[string]bool) map[*importRow]bool {
	var lines []int
	for _, c := range same {
		for i, f := range c.fingerprints {
			// The money of a movement is not a deposit or a fee.
			if !held[f] && c.sources[i] != d.source && !(c.trade && securitiesFormats[d.format] != "") {
				lines = append(lines, c.day)
				break
			}
		}
	}
	// A line that was detached is the same question: its operation is free again.
	for _, l := range d.loose {
		if l.account == rows[0].account && l.amount == rows[0].amount.String() && !held[l.fingerprint] && l.source != d.source {
			lines = append(lines, l.day)
		}
	}
	days := make([]int, len(rows))
	for i, r := range rows {
		days[i] = r.day
	}
	out, said := map[*importRow]bool{}, map[string]bool{}
	what := func(r *importRow) string {
		row := r.data.Row
		return strings.Join([]string{rowDate(row), bookDate(row), payee.Key(row.Text), payee.Key(row.Payee)}, "\x1f")
	}
	claimed := claim(days, lines)
	for i, r := range rows {
		if claimed[i] {
			out[r], said[what(r)] = true, true
		}
	}
	near := func(r *importRow) bool {
		return slices.ContainsFunc(lines, func(day int) bool { return base.Apart(day, r.day) <= entries.NearDays })
	}
	for _, r := range rows {
		if !out[r] && near(r) && !said[what(r)] {
			out[r] = true
		}
	}
	return out
}

// claim says which rows, by their day, take one of the lines, each line once and entries.NearDays apart
// at most. As many rows as can be take one, those of the very day of a line first when that costs none.
func claim(rows, lines []int) []bool {
	order := make([]int, len(rows))
	for i := range order {
		order[i] = i
	}
	slices.SortStableFunc(order, func(a, b int) int { return rows[a] - rows[b] })
	lines = slices.Sorted(slices.Values(lines))
	match := func(exact bool) (took []bool, n int) {
		took = make([]bool, len(rows))
		used := make([]bool, len(lines))
		near := []int{0, entries.NearDays}
		if !exact {
			near = near[1:]
		}
		for _, apart := range near {
			// The earliest line in reach, rows in the order of their days: no other choice takes more.
			for _, i := range order {
				if took[i] {
					continue
				}
				from, _ := slices.BinarySearch(lines, rows[i]-apart)
				for j := from; j < len(lines) && lines[j] <= rows[i]+apart; j++ {
					if !used[j] {
						took[i], used[j], n = true, true, n+1
						break
					}
				}
			}
		}
		return took, n
	}
	near, most := match(false)
	if exact, n := match(true); n == most {
		return exact
	}
	return near
}

// elsewhere is otherSource for every new row, by account and amount.
func (d *importDraft) elsewhere(same map[amountKey][]*candidate, held map[uuid.UUID]map[string]bool) map[*importRow]bool {
	rows := map[amountKey][]*importRow{}
	for _, r := range d.rows {
		if r.decision == "new" && r.account != uuid.Nil() && r.movement() == nil {
			k := amountKey{account: r.account, amount: r.amount.String()}
			rows[k] = append(rows[k], r)
		}
	}
	out := map[*importRow]bool{}
	for k, of := range rows {
		maps.Copy(out, d.otherSource(of, same[k], held[k.account]))
	}
	return out
}

// link is step 4: an operation of the same account and amount, not linked, three days apart at most.
func link(d *importDraft, list []*candidate, held map[uuid.UUID]map[string]bool) (claimed map[uuid.UUID]bool) {
	same := map[amountKey][]*candidate{}
	for _, c := range list {
		k := amountKey{account: c.account, amount: c.amount.String()}
		same[k] = append(same[k], c)
	}
	claimed = map[uuid.UUID]bool{}
	free, rows := inLots(same), map[amountKey][]*importRow{}
	var keys []amountKey
	elsewhere := d.elsewhere(same, held)
	for _, r := range d.rows {
		if r.decision != "new" || r.account == uuid.Nil() || r.movement() != nil {
			continue
		}
		k := amountKey{account: r.account, amount: r.amount.String()}
		// One of the free may be this row: decided with the others of its amount.
		lot := slices.ContainsFunc(free[k], func(c *candidate) bool { return base.Apart(c.day, r.day) <= entries.NearDays })
		if !lot {
			for _, c := range same[k] {
				if d.near(r, c) && len(c.fingerprints) == 0 && !c.locked {
					r.targets = append(r.targets, c.target("link"))
					claimed[c.id] = true
				}
			}
		}
		switch other := elsewhere[r]; {
		case lot:
			if rows[k] == nil {
				keys = append(keys, k)
			}
			rows[k] = append(rows[k], r)
		case other:
			r.decision, r.reason = "check", "other_source"
		case len(r.targets) == 1:
			r.decision, r.reason = "link", "match"
		case len(r.targets) > 1:
			r.decision, r.reason = "check", "several"
		}
	}
	about(d, list, claimed)
	shared(d.rows, "link")
	for _, k := range keys {
		lots(rows[k], free[k], claimed)
		// An entry linked or asked about is never another source. A row that none is left for is asked
		// like any other: the books may hold it already.
		for _, r := range rows[k] {
			if r.decision == "new" && elsewhere[r] {
				r.decision, r.reason = "check", "other_source"
			}
		}
	}
	nearHistory(d, list)
	return claimed
}

// about asks of every row still to be written whether it is an occurrence of a series at another
// amount, within the tolerance of the series. An amount that differs is never sure.
func about(d *importDraft, list []*candidate, claimed map[uuid.UUID]bool) {
	// What a line at the exact amount has taken is offered to no other.
	exact := maps.Clone(claimed)
	for _, r := range d.rows {
		if r.decision != "new" || r.account == uuid.Nil() || r.movement() != nil {
			continue
		}
		for _, c := range list {
			if c.account != r.account || exact[c.id] || c.tolerance.Amount.IsZero() || !c.simple || c.locked || len(c.fingerprints) > 0 ||
				c.amount.Currency != r.amount.Currency || c.amount.Amount.Sign() != r.amount.Amount.Sign() || base.Apart(c.day, r.day) > entries.NearDays {
				continue
			}
			gap, err := entries.Minus(*r.amount, c.amount)
			if err != nil {
				continue
			}
			if gap.Amount.Abs(&gap.Amount).Cmp(&c.tolerance.Amount) > 0 {
				continue
			}
			r.targets = append(r.targets, c.target("link"))
			claimed[c.id] = true
		}
		if len(r.targets) > 0 {
			r.decision, r.reason = "check", "about_amount"
		}
	}
}

// nearHistory asks about every row still to be written that may be an entry of a history: same
// account, same amount, within the window. Whether that entry is free, linked by an earlier file or
// locked changes nothing: written without a word, the movement could be in the books twice.
func nearHistory(d *importDraft, list []*candidate) {
	byAmount := map[amountKey][]*candidate{}
	for _, c := range list {
		if c.history {
			k := amountKey{account: c.account, amount: c.amount.String()}
			byAmount[k] = append(byAmount[k], c)
		}
	}
	// The byAmount that a row of this very file is linked to: held by a line as much as the others.
	taken := map[uuid.UUID]*importRow{}
	for _, r := range d.rows {
		if r.decision == "link" {
			taken[*r.targets[0].Operation] = r
		}
	}
	for _, r := range d.rows {
		if r.account == uuid.Nil() || r.decision != "new" && (r.decision != "check" || len(r.targets) > 0) {
			continue
		}
		// The nearest, and an entry may hold the fee that the bank gives apart.
		var found *candidate
		for _, amount := range []string{r.amount.String(), r.moved.String()} {
			for _, c := range byAmount[amountKey{account: r.account, amount: amount}] {
				if base.Apart(c.day, r.day) <= entries.NearDays && (found == nil || base.Apart(c.day, r.day) < base.Apart(found.day, r.day)) {
					found = c
				}
			}
		}
		if found == nil {
			continue
		}
		if r.decision == "new" {
			r.decision, r.reason = "check", "in_books"
		}
		// Shown with the question, never a choice.
		t := found.target("same")
		if len(found.lineDates) > 0 {
			t.LineDate, t.LineText = found.lineDates[0], plainText(found.lineTexts[0], 200)
		} else if other := taken[found.id]; other != nil {
			t.LineDate, t.LineText = bookDate(other.data.Row), plainText(other.data.Row.Text, 200)
		}
		r.targets = []ImportTarget{t}
	}
}

// halves is step 5: the other side of a transfer or of an exchange, on another account.
func halves(d *importDraft, list []*candidate, claimed map[uuid.UUID]bool) {
	twins(d)
	shared(halvesInBooks(d, list, claimed), "transfer")
	halvesInFile(d)
}

// halvesInBooks offers each row the operations that may be its other side, and returns the rows asked.
func halvesInBooks(d *importDraft, list []*candidate, claimed map[uuid.UUID]bool) (asked []*importRow) {
	// Incomplete transfers by what their line moves, plain operations by their amount, and the
	// incomplete ones again by the second of their bank line, for exchanges.
	moving, plain, at := map[amountKey][]*candidate{}, map[amountKey][]*candidate{}, map[string][]*candidate{}
	for _, c := range list {
		if claimed[c.id] || c.locked || c.state != "posted" {
			continue
		}
		if c.awaiting {
			k := amountKey{currency: c.transferred.Currency, amount: c.transferred.String()}
			moving[k] = append(moving[k], c)
			for _, second := range c.seconds {
				at[second] = append(at[second], c)
			}
		} else if c.simple {
			k := amountKey{currency: c.amount.Currency, amount: c.amount.String()}
			plain[k] = append(plain[k], c)
		}
	}
	for _, r := range d.rows {
		row := r.data.Row
		if r.decision != "new" || r.pair != nil || r.account == uuid.Nil() || r.movement() != nil || len(row.Parts) > 0 || r.moved.Amount.IsZero() {
			continue
		}
		opposite := r.moved.Neg()
		near := func(from []*candidate, fits func(*candidate) bool) (out []*candidate) {
			for _, c := range from {
				if c.account != r.account && base.Apart(c.day, r.day) <= entries.NearDays && fits(c) {
					out = append(out, c)
				}
			}
			return out
		}
		every := func(*candidate) bool { return true }
		k := amountKey{currency: opposite.Currency, amount: opposite.String()}
		var found []*candidate
		reason := "other_half"
		if row.Kind == "exchange" {
			if row.At != "" {
				found = near(at[row.At], func(c *candidate) bool {
					return c.amount.Currency != opposite.Currency && c.transferred.Amount.Sign() == opposite.Amount.Sign()
				})
			}
			if len(found) == 0 {
				found = near(moving[k], func(c *candidate) bool { return d.moneyOfTrade(r, c) })
			}
		} else if found = near(d.atMoment(r, at), every); len(found) == 0 {
			found = near(moving[k], func(c *candidate) bool { return !d.anotherMoment(r, c) })
			if len(found) == 0 && r.known == nil {
				found, reason = near(plain[k], every), "same_amount"
			}
		}
		if len(found) == 0 {
			continue
		}
		// Offered whatever the decision.
		for _, c := range found {
			r.targets = append(r.targets, c.target("transfer"))
		}
		r.halfFound(len(found), reason)
		asked = append(asked, r)
	}
	return asked
}

// halfFound decides on r, that found operations may be the other side of, for reason.
func (r *importRow) halfFound(found int, reason string) {
	switch {
	case found > 1:
		r.decision, r.reason = "check", "several_halves"
	case reason == "same_amount":
		r.decision, r.reason = "check", reason
	// A purchase may have the amount of a transfer that awaits its other side.
	case r.data.Row.Kind == "" && (r.known != nil || r.rule != nil && r.rule.Category != nil):
		r.decision, r.reason = "check", "maybe_half"
	default:
		r.reason = reason
	}
}

// atMoment gives the incomplete transfers of the very moment of r between a broker and an account of money,
// whose currencies may differ: at are the incomplete ones by the second of their bank line.
func (d *importDraft) atMoment(r *importRow, at map[string][]*candidate) (out []*candidate) {
	if r.data.Row.Kind == "" {
		return nil
	}
	opposite := r.moved.Neg()
	for _, second := range entries.Around(r.data.Row.At, entries.BrokerSeconds) {
		for _, c := range at[second] {
			if d.editable[c.account].invest != d.editable[r.account].invest && !slices.Contains(out, c) &&
				c.transferred.Amount.Sign() == opposite.Amount.Sign() &&
				(c.transferred.Currency != opposite.Currency || base.SameMoney(&c.transferred, &opposite)) {
				out = append(out, c)
			}
		}
	}
	return out
}

// halvesInFile pairs the rows of the file that are both halves: rows that the bank marks, one and only
// one for each other.
func halvesInFile(d *importDraft) {
	type half struct{ kind, at, currency, amount string }
	var free []*importRow
	groups := map[half][]*importRow{}
	for _, r := range d.rows {
		row := r.data.Row
		if r.decision != "new" || r.account == uuid.Nil() || row.Kind == "" || len(r.targets) > 0 || r.moved.Amount.IsZero() {
			continue
		}
		k := half{kind: row.Kind, at: row.At}
		if row.Kind != "exchange" {
			k = half{kind: row.Kind, currency: r.moved.Currency, amount: r.moved.String()}
		}
		free, groups[k] = append(free, r), append(groups[k], r)
	}
	only := func(a *importRow) *importRow {
		x := a.data.Row
		k := half{kind: x.Kind, at: x.At}
		if x.Kind != "exchange" {
			opposite := a.moved.Neg()
			k = half{kind: x.Kind, currency: opposite.Currency, amount: opposite.String()}
		}
		var found, exact []*importRow
		for _, b := range groups[k] {
			fits := a.account != b.account && a.moved.Amount.Sign()*b.moved.Amount.Sign() < 0
			if x.Kind == "exchange" {
				fits = fits && x.At != "" && a.moved.Currency != b.moved.Currency
			} else {
				fits = fits && base.Apart(a.day, b.day) <= entries.NearDays
			}
			if fits {
				found = append(found, b)
				if x.At != "" && x.At == b.data.Row.At {
					exact = append(exact, b)
				}
			}
		}
		// Moves of one amount, day after day: that of its own second.
		if len(found) > 1 {
			found = exact
		}
		if len(found) != 1 {
			return nil
		}
		return found[0]
	}
	for _, a := range free {
		if b := only(a); b != nil && only(b) == a {
			a.joins(b)
		}
	}
}

// joins makes b, of the same file, the other side of r.
func (r *importRow) joins(b *importRow) {
	r.pair, r.reason = b, "other_half"
	p := b.position
	r.targets = []ImportTarget{{Kind: "transfer", Position: &p, Account: &b.account, Amount: *b.amount,
		Date: rowDate(b.data.Row), Payee: b.data.Row.Payee}}
}

// fits keeps the stored choice when the row still allows it.
func (r *importRow) fits() {
	c := r.given
	if c == nil {
		return
	}
	n := 0
	for _, set := range []bool{c.New, c.Ignore, c.Link != nil, c.Transfer != nil} {
		if set {
			n++
		}
	}
	has := func(kind string, id *uuid.UUID) bool {
		return id == nil || slices.ContainsFunc(r.targets, func(t ImportTarget) bool {
			return t.Kind == kind && t.Operation != nil && *t.Operation == *id
		})
	}
	// Such a row may be added, and taken back.
	if r.spare != "" && n == 0 && !c.Category.Present && c.Payee == nil {
		return
	}
	if !r.open() || n > 1 || !has("link", c.Link) || !has("transfer", c.Transfer) {
		r.refused = true
		return
	}
	r.choice = c
}

// propose fills the payee and the category: the choice, else the CSV's when the family has one of
// that name, else the last one used for the payee, else what the known names and words say, else the last one used for the
// chain of the payee. The column of camt-csv gives way to the last use, then to the exact known name: it
// still says what the family has since corrected. A last use that was for once is not repeated.
func (d *importDraft) propose(r *importRow, used map[string]uuid.UUID) {
	row := r.data.Row
	sense := senseOf(*r.amount)
	lastUse := func(name string) (uuid.UUID, bool) {
		id, ok := used[strings.ToLower(name)]
		return id, ok && !d.once.Has(sense, name, id)
	}
	if id, ok := lastUse(r.payee); ok {
		r.category = &id
	}
	if row.Category != "" {
		want := payee.Key(row.Category)
		for _, c := range d.ordered {
			if payee.Key(c.Name) == want {
				r.category = &c.ID
				break
			}
		}
	}
	if d.format == "camt-csv" {
		if id := d.names.Exact(sense, r.payee, row.Text); id != nil {
			r.category = id
		}
		if id, ok := lastUse(r.payee); ok {
			r.category = &id
		}
	}
	if r.category == nil {
		r.category = r.known
	}
	// Else that of the chain: "Coop" for "Coop-2231 Montreux".
	if id, ok := lastUse(payee.Alike(r.payee)); ok && r.category == nil {
		r.category = &id
	}
	// A rule of the caller wins over the file, the last use and the known names.
	if r.rule != nil && r.rule.Category != nil {
		r.category = r.rule.Category
	}
	if id, ok := d.chosenCategory(r.given); ok {
		r.category = id
	}
	r.refund = r.category != nil && sense == "income" && d.categories[*r.category].Sense == "expense"
}

// ruleFor gives a row the rule that files it. A history says its own categories, and a movement has
// none to say.
func (d *importDraft) ruleFor(r *importRow) {
	r.rule = nil
	if d.history || r.movement() != nil || securitiesFormats[d.format] != "" {
		return
	}
	for i, x := range d.own {
		// An expense category takes an income as a refund, never the other way round.
		if x.Category != nil && x.Sense == "expense" && d.categories[*x.Category].Sense == "income" {
			continue
		}
		if r.account != uuid.Nil() && x.matches(payee.Key(x.Text), r.account, *r.amount, r.data.Row.Text, r.data.Row.Payee, r.data.Row.Named) {
			r.rule = &d.own[i]
			return
		}
	}
}

// stillFiles reports that the person has not replaced all that the rule of r says.
func (d *importDraft) stillFiles(r *importRow) bool {
	_, category := d.chosenCategory(r.choice)
	return r.rule.Excluded || r.rule.Category != nil && !category || r.rule.Payee != "" && (r.choice == nil || r.choice.Payee == nil)
}

// chosenCategory is the category a choice names, nil for none. One that was deleted since counts as
// no choice.
func (d *importDraft) chosenCategory(c *Choice) (*uuid.UUID, bool) {
	if c == nil || !c.Category.Present {
		return nil, false
	}
	if id := c.Category.Value; id != nil {
		if _, ok := d.categories[*id]; !ok {
			return nil, false
		}
	}
	return c.Category.Value, true
}

func (d *importDraft) guess(text, name string, m money.Money) *uuid.UUID {
	return d.names.Guess(senseOf(m), text, name)
}

// usedFor is the category of the last operation of each payee, by name in lower case, when that one had
// a single line, as SuggestPayees sees it.
func (s *Service) usedFor(ctx context.Context, tx pgx.Tx, payees []string) (map[string]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `SELECT u.key, l.category_id
		FROM (SELECT lower(p.name) AS key, (array_agg(o.id ORDER BY o.op_date DESC, o.id DESC))[1] AS last
		  FROM payee p JOIN operation o ON o.space_id = p.space_id AND o.payee_id = coalesce(p.merged_into, p.id)
		  WHERE p.space_id = `+base.CurSpace+` AND o.state <> 'cancelled' AND lower(p.name) = ANY($1)`+s.db.Readable("o")+`
		  GROUP BY lower(p.name)) u
		CROSS JOIN LATERAL (SELECT count(*) AS n, (array_agg(category_id))[1] AS category_id
		  FROM split WHERE space_id = `+base.CurSpace+` AND operation_id = u.last) l
		WHERE l.n = 1 AND l.category_id IS NOT NULL`, payees)
	if err != nil {
		return nil, err
	}
	out := map[string]uuid.UUID{}
	var name string
	var id uuid.UUID
	_, err = pgx.ForEachRow(rows, []any{&name, &id}, func() error {
		out[name] = id
		return nil
	})
	return out, err
}

// decide reads the preview of the caller and what the books say of it now.
func (s *Service) decide(ctx context.Context, tx pgx.Tx) (*importDraft, error) {
	d, err := s.load(ctx, tx)
	if err != nil {
		return nil, err
	}
	payees := d.readRows()
	held, err := s.fingerprints(ctx, tx, d)
	if err != nil {
		return nil, err
	}
	d.closedTakeNothing()
	list, err := s.candidates(ctx, tx, d)
	if err != nil {
		return nil, err
	}
	// A history links to nothing, and its transfers are whole within it.
	if d.history {
		inBooks(d, list)
		historyPairs(d)
	} else {
		halves(d, list, link(d, list, held))
	}
	if securitiesFormats[d.format] != "" {
		if err := s.positions(ctx, tx, d); err != nil {
			return nil, err
		}
		if d.format == revolutCrypto {
			paidByBank(d, list)
		}
		if err := s.apartFromTrades(ctx, tx, d, list); err != nil {
			return nil, err
		}
		if d.format == revolutCrypto {
			waitForBank(d)
		}
	}
	d.addSpares()
	used, err := s.usedFor(ctx, tx, payees)
	if err != nil {
		return nil, err
	}
	s.applyChoices(d, used)
	d.validated()
	// Last: whether an opening moves depends on the answers.
	d.openings()
	if securitiesFormats[d.format] != "" {
		if err := s.refuseAhead(ctx, tx, d); err != nil {
			return nil, err
		}
		if err := s.sellWhatIsHeld(ctx, tx, d); err != nil {
			return nil, err
		}
	}
	if d.history {
		d.planCategories()
	}
	if s.Suggests {
		d.suggestable = countMerchants(s.askable(d))
	}
	return d, nil
}

// readRows reads each row, and gives it its payee, what is known of it and its rule. It returns the
// names whose last category is to be looked up.
func (d *importDraft) readRows() (payees []string) {
	for _, r := range d.rows {
		r.read()
		if r.amount == nil || r.decision == "rejected" {
			continue
		}
		r.payee = plainText(r.data.Row.Payee, 100)
		if r.given != nil && r.given.Payee != nil {
			r.payee = *r.given.Payee
		}
		r.known = d.guess(r.data.Row.Text, r.data.Row.Payee, *r.amount)
		d.ruleFor(r)
		if r.rule != nil && r.rule.Payee != "" && (r.given == nil || r.given.Payee == nil) {
			r.payee = r.rule.Payee
		}
		if r.payee != "" {
			payees = append(payees, strings.ToLower(r.payee), strings.ToLower(payee.Alike(r.payee)))
		}
	}
	return payees
}

// closedTakeNothing rejects what a closed account would get.
func (d *importDraft) closedTakeNothing() {
	for _, r := range d.rows {
		if r.account == uuid.Nil() || !d.editable[r.account].closed {
			continue
		}
		switch r.decision {
		case "new":
			r.decision, r.reason = "rejected", "account_closed"
		case "known":
			// Nothing to offer: it could not be added.
			r.reason, r.spare = "", ""
		}
	}
}

// addSpares makes new again the rows held on a doubt that are added all the same.
func (d *importDraft) addSpares() {
	for _, r := range d.rows {
		if r.spare != "" && r.given != nil && r.given.New {
			r.decision, r.fingerprint = "new", r.spare
		}
	}
}

// applyChoices applies the choices to the rows and proposes what they leave open. used is the last category
// of each payee.
func (s *Service) applyChoices(d *importDraft, used map[string]uuid.UUID) {
	for _, r := range d.rows {
		r.fits()
		if !r.open() {
			continue
		}
		d.propose(r, used)
		if sec := r.data.Row.Security; sec != nil {
			if sec.Kind != "" {
				r.category = nil
			} else if _, chosen := d.chosenCategory(r.given); !chosen && sec.Charge != "" {
				r.category = s.chargeCategory(d, sec.Charge)
			}
		}
	}
	// Halves of the file, one of which is said to be no transfer, are not a pair.
	for _, r := range d.rows {
		if p := r.pair; p != nil && (r.refuses() || p.refuses()) {
			unpair(r)
		}
	}
}

// countMerchants counts the merchants of list, each once.
func countMerchants(list []asked) int {
	var names []string
	for _, x := range list {
		if !slices.Contains(names, x.merchant) {
			names = append(names, x.merchant)
		}
	}
	return len(names)
}

// namedByFile says that the file itself names an account the caller edits: none is made in its place.
func (d *importDraft) namedByFile(a *importAccount) bool {
	return matchAccount(d.editable, d.format, a.key, a.currency, uuid.Nil()) != nil
}

// suggest is the account to create for a key that nothing matches.
func (d *importDraft) suggest(a *importAccount) *AccountSuggestion {
	out := &AccountSuggestion{Name: a.name, Type: "current", OpeningDate: a.from}
	// The accounts of a history are named, not numbered. A bank may book an entry a few days before
	// its date there.
	if d.history {
		out.Name = plainText(a.key, 100)
		if t, err := time.Parse(time.DateOnly, a.from); err == nil {
			out.OpeningDate = t.AddDate(0, 0, -3).Format(time.DateOnly)
		}
	}
	if name := securitiesFormats[d.format]; name != "" {
		out.Type, out.Name = "invest", name+" "+a.currency
	}
	switch {
	case d.format == "viseca" || d.format == "viseca-pdf":
		out.Type = "card"
	case (d.format == "revolut" || strings.HasPrefix(a.key, "revolut:")) && (strings.Contains(a.key, ":savings:") || strings.Contains(a.key, ":deposit:")):
		out.Type = "savings"
	}
	if out.Name == "" {
		switch d.format {
		case "viseca-pdf":
			out.Name = "Viseca " + a.currency
		case "revolut", "viseca":
			out.Name = strings.ToUpper(d.format[:1]) + d.format[1:] + " " + a.currency
		default:
			out.Name = strings.TrimSpace(a.currency + " " + accounts.Last4(a.key))
		}
	}
	if a.opening != nil {
		out.OpeningBalance = *a.opening
	} else {
		out.OpeningBalance, _ = money.Parse("0", a.currency)
	}
	return out
}

// digest names what was shown and what the commit would write of it, this preview and no other.
func (d *importDraft) digest(shown Preview) string {
	h := sha256.New()
	w := json.NewEncoder(h)
	// What could be asked of an AI service is not written: a change of it alone changes nothing to confirm.
	shown.Suggest = 0
	_ = w.Encode(shown)
	for _, r := range d.rows {
		var splits []entries.Split
		if r.open() {
			splits = d.splits(r, nil)
			for i := range splits {
				splits[i].ID = uuid.Nil()
			}
		}
		_ = w.Encode([]any{r.data, r.account, r.fingerprint, splits, r.paid})
	}
	for _, m := range d.moves {
		_ = w.Encode([]any{m.account, m.date, m.oldDate, m.balance.String()})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (d *importDraft) preview() Preview {
	p := Preview{ID: d.id, FileName: d.fileName, Format: d.format, Counts: map[string]int{},
		History: d.history, Categories: d.previewCategories(),
		Securities: securitiesFormats[d.format] != "", Positions: d.newPositions(), Suggest: d.suggestable,
		Accounts: []PreviewAccount{}, Rows: []PreviewRow{}}
	for _, a := range d.accounts {
		out := PreviewAccount{Key: a.masked, Currency: a.currency, Name: a.name, From: a.from, To: a.to, Opening: a.opening,
			Closing: a.closing, Account: a.account, Earlier: a.earlier}
		// Also of a chosen account: the screen can replace it with a new one.
		if !d.namedByFile(a) {
			out.Suggested = d.suggest(a)
		}
		if a.account != nil && a.key == "" {
			// Only the account used last for these titles says which it is.
			open := 0
			for _, e := range d.editable {
				if !e.closed && e.currency == a.currency && (e.invest || !p.Securities) {
					open++
				}
			}
			out.Unsure = open > 1
		}
		out.Unsure = out.Unsure || a.account != nil && slices.Contains(d.guessed, [2]string{a.key, a.currency})
		p.Accounts = append(p.Accounts, out)
	}
	for _, r := range d.rows {
		out := PreviewRow{Position: r.position, Kept: r.kept, Currency: r.data.Currency, Amount: r.shownAmount(), Payee: r.payee,
			Decision: r.decision, Reason: r.reason, Category: r.category, Targets: r.targets, Choice: r.choice, Text: r.data.Raw}
		if r.acct != nil {
			out.Account = r.acct.masked
		}
		out.BookedOn = r.data.BookedOn
		if row := r.data.Row; row != nil {
			out.OperatedOn, out.BookedOn, out.Text = row.OperatedOn, row.BookedOn, plainText(row.Text, 2000)
		}
		out.Trade = d.previewTrade(r)
		if row := r.data.Row; row != nil && row.Security != nil {
			out.Label = row.Security.Label
		}
		if r.open() {
			d.booked(r, &out)
		}
		// Said only of a row that will be written: a link keeps what its entry has.
		if r.rule != nil && r.writes() && d.stillFiles(r) {
			out.Rule = r.rule.Text
		}
		switch {
		case r.decision == "known" && r.reason == "edge_day":
			p.EdgeDay++
		case r.decision == "known" && r.reason == "unlinked":
			p.Unlinked++
		case r.decision == "ignored" && r.reason == "no_bank_line":
			p.Waiting++
		}
		p.Counts[r.decision]++
		if d.history && r.open() && rowDate(r.data.Row) > d.today {
			p.Future++
		}
		p.Rows = append(p.Rows, out)
	}
	p.Missing = d.missing()
	// The figures were written by savedProof: they read.
	_ = d.proof(&p)
	p.Digest = d.digest(p)
	return p
}

// shownAmount is the money of a row; of one that was not read whole, what could be read of it, so that it
// can be entered by hand.
func (r *importRow) shownAmount() *money.Money {
	if r.amount == nil && r.data.Row == nil && r.data.Amount != "" {
		if m, err := money.Parse(r.data.Amount, r.data.Currency); err == nil {
			return &m
		}
	}
	return r.amount
}

// booked makes a row of the preview say what the commit would write: a link keeps the category of its
// operation, a transfer has none.
func (d *importDraft) booked(r *importRow, out *PreviewRow) {
	if r.movement() != nil {
		out.Category = nil
		return
	}
	linking := r.choice != nil && r.choice.Link != nil || r.decision == "link" && !r.saysNew()
	if linking {
		out.Category = nil
		for _, t := range r.targets {
			if t.Kind == "link" && (r.choice == nil || r.choice.Link == nil || *t.Operation == *r.choice.Link) {
				out.Category = t.Category
			}
		}
		return
	}
	if r.decision != "link" && r.transfers() {
		out.Kind = r.data.Row.Kind
	}
	joins := r.choice != nil && r.choice.Transfer != nil ||
		!r.saysNew() && (out.Kind != "" || r.decision == "new" && len(r.targets) > 0)
	_, chosen := d.chosenCategory(r.choice)
	switch {
	case joins:
		out.Category = nil
	case r.parted() > 0:
		out.Parts = r.parted()
		if !chosen {
			out.Category = nil
		}
	case d.history && !chosen:
		if name := plainText(r.data.Row.Category, 100); name != "" && r.category == nil && d.category(name).New {
			out.CategoryName = name
		}
	// The fee alone is the row: what is written is the category of fees, when there is one.
	case r.moved.Amount.IsZero() && !chosen:
		out.Category = nil
		if d.fees != uuid.Nil() {
			out.Category = &d.fees
		}
	}
}

// save writes the decisions of the rows of only, or of all when nil, for the list and for the history
// of the preview.
func (d *importDraft) save(ctx context.Context, tx pgx.Tx, only map[int]bool) error {
	type saved struct {
		Position int         `json:"position"`
		Account  *uuid.UUID  `json:"account_id"`
		Decision string      `json:"decision"`
		Reason   string      `json:"reason"`
		Targets  []uuid.UUID `json:"targets"`
	}
	list := []saved{}
	for _, r := range d.rows {
		if only != nil && !only[r.position] {
			continue
		}
		x := saved{Position: r.position, Decision: r.decision, Reason: r.reason, Targets: []uuid.UUID{}}
		if r.account != uuid.Nil() {
			x.Account = &r.account
		}
		for _, t := range r.targets {
			if t.Operation != nil {
				x.Targets = append(x.Targets, *t.Operation)
			}
		}
		list = append(list, x)
	}
	if _, err := tx.Exec(ctx, `UPDATE import_row r SET account_id = x.account_id, decision = x.decision, reason = x.reason,
		  targets = x.targets
		FROM jsonb_to_recordset($2) x(position int, account_id uuid, decision text, reason text, targets uuid[])
		WHERE r.space_id = `+base.CurSpace+` AND r.import_id = $1 AND r.position = x.position`, d.id, list); err != nil {
		return err
	}
	for _, a := range d.accounts {
		if _, err := tx.Exec(ctx, "UPDATE import_account SET account_id = $1 WHERE space_id = "+base.CurSpace+
			" AND import_id = $2 AND key = $3 AND currency = $4", a.account, d.id, a.key, a.currency); err != nil {
			return err
		}
	}
	return nil
}
