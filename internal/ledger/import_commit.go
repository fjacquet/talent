package ledger

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// Writing a preview into the books, and taking a whole import back.

// ImportResult says what an import did.
type ImportResult struct {
	ID            uuid.UUID       `json:"id"`
	Added         int             `json:"added"`
	Linked        int             `json:"linked"`
	Known         int             `json:"known"`
	Ignored       int             `json:"ignored"`
	Rejected      int             `json:"rejected"`
	Uncategorised int             `json:"uncategorised"`
	Awaiting      int             `json:"awaiting"` // halves of transfers
	Accounts      []ImportBalance `json:"accounts"`
	Missing       []money.Money   `json:"missing,omitempty"` // of a file of securities
}

// ImportBalance compares what the bank and the books hold at the end of a statement.
type ImportBalance struct {
	Account uuid.UUID   `json:"account_id"`
	Date    string      `json:"date"`
	Bank    money.Money `json:"bank"`
	Talent  money.Money `json:"talent"`
}

type bankLine struct {
	ID               uuid.UUID `json:"id"`
	Account          uuid.UUID `json:"account_id"`
	Operation        uuid.UUID `json:"operation_id"`
	Currency         string    `json:"currency"`
	Amount           string    `json:"amount"`
	OperatedOn       string    `json:"operated_on"`
	BookedOn         string    `json:"booked_on"`
	ValueOn          string    `json:"value_on"`
	At               string    `json:"at"`
	Text             string    `json:"text"`
	Payee            string    `json:"payee"`
	OriginalAmount   *string   `json:"original_amount"`
	OriginalCurrency *string   `json:"original_currency"`
	Rate             *string   `json:"printed_rate"`
	Balance          *string   `json:"balance"`
	Fingerprint      string    `json:"fingerprint"`
	Source           string    `json:"source"`
}

// CommitImport writes the preview as it was shown, digest, or writes nothing.
func (s *Service) CommitImport(ctx context.Context, who store.Who, digest string) (out ImportResult, err error) {
	var changed *Preview
	err = s.write(ctx, who, func(tx pgx.Tx, seq int64) error {
		// next_seq has locked the space: nothing else writes these accounts until the end. Thousands of
		// rows run their deferred checks in the COMMIT alone.
		if err := patient(ctx, tx); err != nil {
			return err
		}
		d, err := s.decide(ctx, tx)
		if err != nil {
			return err
		}
		if p := d.preview(); p.Digest != digest {
			changed = &p
			return d.save(ctx, tx, nil)
		}
		for _, r := range d.rows {
			if r.open() && !(r.choice != nil && r.choice.Ignore) {
				if r.account == uuid.Nil() || r.decision == "check" && (r.choice == nil ||
					!r.choice.New && r.choice.Link == nil && r.choice.Transfer == nil) {
					return &ErrRule{Code: "import_unresolved"}
				}
			}
		}
		out, err = s.commit(ctx, tx, who, seq, d)
		return err
	})
	if err == nil && changed != nil {
		return ImportResult{}, &ErrConflict{Code: "preview_changed", Current: *changed}
	}
	if err != nil {
		return ImportResult{}, err
	}
	return out, nil
}

// commitRun is what one commit gathers while it writes.
type commitRun struct {
	d       *importDraft
	who     store.Who
	seq     int64
	at      time.Time
	latest  Date
	out     ImportResult
	lines   []bankLine
	written []uuid.UUID // every account written on, which undoing the import needs the right to
	moved   []uuid.UUID // the holdings that movements changed
	paired  map[*importRow]uuid.UUID
	ops     []*Operation
	entries []entry
}

// wrote notes an account written on, once, in the order first written.
func (c *commitRun) wrote(account uuid.UUID) {
	if !slices.Contains(c.written, account) {
		c.written = append(c.written, account)
	}
}

// line keeps the bank lines of a row, for the operation that holds it.
func (c *commitRun) line(r *importRow, operation uuid.UUID) {
	c.lines = append(c.lines, bankLines(r, operation, c.d.source)...)
}

func (s *Service) commit(ctx context.Context, tx pgx.Tx, who store.Who, seq int64, d *importDraft) (out ImportResult, err error) {
	out = ImportResult{ID: d.id, Accounts: []ImportBalance{}, Missing: d.missing()}
	if d.history {
		if err := d.makeCategories(ctx, tx, seq); err != nil {
			return out, err
		}
	}
	for _, m := range d.moves {
		if err := s.moveOpening(ctx, tx, seq, m.account, m.balance, m.date); err != nil {
			return out, err
		}
	}
	out, creating, linking := sortRows(d.rows, out)

	c := &commitRun{d: d, who: who, seq: seq, at: s.now().UTC().Truncate(time.Microsecond), out: out,
		paired: map[*importRow]uuid.UUID{}}
	if c.latest, err = s.latest(ctx, tx); err != nil {
		return c.out, err
	}
	if err := s.linkRows(ctx, tx, c, linking); err != nil {
		return c.out, err
	}
	payees, err := resolvePayees(ctx, tx, creating)
	if err != nil {
		return c.out, err
	}
	if err := namePositions(ctx, tx, seq, d, c.wrote); err != nil {
		return c.out, err
	}
	if err := s.createRows(ctx, tx, c, creating, payees); err != nil {
		return c.out, err
	}

	if err := insertOperations(ctx, tx, seq, c.ops); err != nil {
		return c.out, err
	}
	// Two files read meanwhile say nothing: what was written is checked once more, under the lock.
	slices.SortFunc(c.moved, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	if err := s.checkHeld(ctx, tx, slices.Compact(c.moved)...); err != nil {
		return c.out, err
	}
	if err := insertBankLines(ctx, tx, d.id, c.lines); err != nil {
		return c.out, err
	}
	if d.history {
		if err := addEntries(ctx, tx, d.id, c.entries); err != nil {
			return c.out, err
		}
	}
	for _, l := range c.lines {
		c.wrote(l.Account)
	}
	// The next file must not be planned as if these were not there.
	if len(c.ops) >= 1000 {
		if _, err := tx.Exec(ctx, "SELECT import_analyze()"); err != nil {
			return c.out, err
		}
	}
	if err := recordWritten(ctx, tx, d.id, c.written); err != nil {
		return c.out, err
	}
	if err := d.save(ctx, tx, nil); err != nil {
		return c.out, err
	}
	if _, err := tx.Exec(ctx, "UPDATE import SET state = 'done', seq = $2, done_at = now() WHERE space_id = "+curSpace+
		" AND id = $1", d.id, seq); err != nil {
		return c.out, err
	}
	c.out.Accounts, err = importBalances(ctx, tx, d)
	return c.out, err
}

// sortRows decides what each row does, which it notes on the row: nothing, a link, or a new
// operation. It gives out with the rows counted, and those to create and to link.
func sortRows(rows []*importRow, out ImportResult) (_ ImportResult, creating, linking []*importRow) {
	for _, r := range rows {
		switch c := r.choice; {
		case r.open() && c != nil && c.Ignore:
			r.decision, r.reason = "ignored", "user"
		case r.decision == "link" && (c == nil || !c.New && c.Link == nil) || c != nil && c.Link != nil && r.open():
			r.decision = "link"
			linking = append(linking, r)
		case r.open():
			r.decision = "new"
			creating = append(creating, r)
		}
		switch r.decision {
		case "new":
			out.Added++
		case "link":
			out.Linked++
		case "known":
			out.Known++
		case "ignored":
			out.Ignored++
		case "rejected":
			out.Rejected++
		}
	}
	return out, creating, linking
}

// bankLines are what the bank says of a row, for the operation that holds it: one line, or one for
// each charge.
func bankLines(r *importRow, operation uuid.UUID, source string) []bankLine {
	row := r.data.Row
	l := bankLine{ID: uuid.NewV7(), Account: r.account, Operation: operation, Currency: r.amount.Currency,
		Amount: r.amount.String(), OperatedOn: row.OperatedOn, BookedOn: row.BookedOn, ValueOn: row.ValueOn, At: row.At,
		Text: plainText(row.Text, 2000), Payee: plainText(cmp.Or(row.Named, row.Payee), 2000), Fingerprint: r.fingerprint, Source: source}
	text := func(m *money.Money) *string {
		if m == nil {
			return nil
		}
		v := m.String()
		return &v
	}
	if o := r.original(); o != nil {
		l.OriginalAmount, l.OriginalCurrency = text(o), &o.Currency
	}
	if row.Rate != nil && row.Rate.IsPositive() {
		if v := row.Rate.String(); len(v) < 30 {
			l.Rate = &v
		}
	}
	if row.Balance != nil {
		l.Balance = text(amountOf(row.Balance, r.amount.Currency))
	}
	if len(r.owed) == 0 {
		return []bankLine{l}
	}
	// A line for each charge, so that a later file finds every one.
	var out []bankLine
	for _, c := range r.owed {
		l.ID, l.Amount, l.Fingerprint = uuid.NewV7(), c.amount.String(), c.print
		out = append(out, l)
	}
	return out
}

// linkRows ties rows to the operations already in the books, which take what the bank says.
func (s *Service) linkRows(ctx context.Context, tx pgx.Tx, c *commitRun, linking []*importRow) error {
	target := func(r *importRow) uuid.UUID {
		if r.choice != nil && r.choice.Link != nil {
			return *r.choice.Link
		}
		return *r.targets[0].Operation
	}
	linked := map[uuid.UUID]bool{}
	for _, r := range linking {
		linked[target(r)] = true
	}
	for _, r := range linking {
		cur, err := s.operation(ctx, tx, target(r))
		if err != nil {
			return err
		}
		if cur == nil {
			return ErrNotFound
		}
		row, next := r.data.Row, *cur
		next.Version++
		takeBank(&next, row.OperatedOn, row.BookedOn, row.ValueOn, Date(rowDate(row)), c.latest)
		// Only an occurrence asked about within its tolerance differs: the bank's amount is what was paid.
		if !sameMoney(&next.Amount, r.amount) && len(next.Splits) == 1 && next.transferLine() == nil {
			reamount(&next, *r.amount)
		}
		if next.ClearedBy == nil {
			next.ClearedBy, next.ClearedAt = &c.who.User, &c.at
		}
		// Both sides of a planned transfer happened, for who may say so of both. A side that a row of this
		// file links is left to its row.
		var other *Operation
		if cur.State == "planned" {
			if other, err = s.partner(ctx, tx, cur); err != nil {
				return err
			}
		}
		if err := s.apply(ctx, tx, c.seq, "link", cur, &next, 0); err != nil {
			return err
		}
		c.line(r, cur.ID)
		if other != nil && other.State == "planned" && !linked[other.ID] {
			both := *other
			both.Version++
			both.State = "posted"
			if both.effective() > c.latest {
				day := Date(rowDate(row))
				both.OperatedOn = &day
			}
			if err := s.apply(ctx, tx, c.seq, "link", other, &both, 0); err != nil {
				return err
			}
			c.wrote(both.Account)
		}
	}
	return nil
}

// createRows makes the new operations of rows, with their movements. The operations are gathered to
// be inserted together.
func (s *Service) createRows(ctx context.Context, tx pgx.Tx, c *commitRun, creating []*importRow,
	payees map[*importRow]PayeeSuggestion) (err error) {
	for _, r := range creating {
		if r.movement() != nil && r.amount.Amount.IsZero() {
			if err := s.moveRow(ctx, tx, c, r, nil); err != nil {
				return err
			}
			c.wrote(r.account)
			continue
		}
		o := newOperation(r, c.who, c.at, payees)
		transfer, err := s.transferOf(ctx, tx, c, r)
		if err != nil {
			return err
		}
		o.Splits = c.d.splits(r, transfer)
		if r.movement() != nil {
			if o.Splits, err = s.movementLines(ctx, tx, r); err != nil {
				return err
			}
			if err := s.moveRow(ctx, tx, c, r, o); err != nil {
				return err
			}
		}
		if slices.ContainsFunc(o.Splits, func(l Split) bool { return l.Kind == "category" && l.Category == nil && !l.Excluded }) {
			c.out.Uncategorised++
		}
		o.Status = o.label()
		c.ops = append(c.ops, o)
		// An entry of a history is no line of a bank: the statements link to it later.
		if c.d.history {
			c.entries = append(c.entries, entry{o.ID, r.account, r.fingerprint})
			c.wrote(r.account)
			continue
		}
		c.line(r, o.ID)
	}
	return nil
}

// moveRow writes the movement of a row of securities, for its operation if it has one.
func (s *Service) moveRow(ctx context.Context, tx pgx.Tx, c *commitRun, r *importRow, o *Operation) error {
	// Rows of one day keep the order of the file.
	h, err := s.writeMovement(ctx, tx, c.seq, r, o, c.at.Add(time.Duration(r.position)*time.Microsecond))
	c.moved = append(c.moved, h)
	return err
}

// newOperation is the posted operation that a row makes, without its splits.
func newOperation(r *importRow, who store.Who, at time.Time, payees map[*importRow]PayeeSuggestion) *Operation {
	row := r.data.Row
	o := &Operation{ID: uuid.NewV7(), Account: r.account, Amount: *r.amount, State: "posted", CreatedBy: who.User,
		Version: 1, ClearedBy: &who.User, ClearedAt: &at, Original: r.original()}
	for _, x := range []struct {
		dst **Date
		day string
	}{{&o.OperatedOn, row.OperatedOn}, {&o.BookedOn, row.BookedOn}, {&o.ValueOn, row.ValueOn}} {
		if x.day != "" {
			day := Date(x.day)
			*x.dst = &day
		}
	}
	if o.OperatedOn == nil && o.BookedOn == nil {
		o.BookedOn = o.ValueOn
	}
	o.Note = plainText(row.Note, 500)
	o.Filed = r.choice != nil && (r.choice.Category.Present || r.choice.Payee != nil)
	if p, ok := payees[r]; ok {
		o.PayeeID, o.Payee = &p.ID, p.Name
	}
	return o
}

// transferOf is the transfer id of the new operation of a row, nil when it is no transfer. The two
// halves of a pair in the file share a new one.
func (s *Service) transferOf(ctx context.Context, tx pgx.Tx, c *commitRun, r *importRow) (transfer *uuid.UUID, err error) {
	switch {
	case r.choice != nil && r.choice.New:
	case r.choice != nil && r.choice.Transfer != nil:
		if transfer, err = s.join(ctx, tx, c.seq, *r.choice.Transfer, c.wrote); err != nil {
			return nil, err
		}
	case r.decision == "new" && r.pair == nil && r.reason == "other_half" && len(r.targets) == 1:
		if transfer, err = s.join(ctx, tx, c.seq, *r.targets[0].Operation, c.wrote); err != nil {
			return nil, err
		}
	}
	if transfer == nil && r.pair != nil {
		id, ok := c.paired[r.pair]
		if !ok {
			id = uuid.NewV7()
			c.paired[r] = id
		}
		transfer = &id
	} else if transfer == nil && r.transfers() && !r.saysNew() {
		// The other half is awaited.
		id := uuid.NewV7()
		transfer = &id
		c.out.Awaiting++
	}
	return transfer, nil
}

// insertBankLines writes the bank lines of an import and allocates each to its operation.
func insertBankLines(ctx context.Context, tx pgx.Tx, importID uuid.UUID, lines []bankLine) error {
	if _, err := tx.Exec(ctx, `INSERT INTO bank_line (space_id, id, account_id, import_id, currency, amount, operated_on,
		  booked_on, value_on, at, text, payee, original_amount, original_currency, printed_rate, balance, fingerprint, source)
		SELECT `+curSpace+`, x.id, x.account_id, $1, x.currency, x.amount::numeric, nullif(x.operated_on, '')::date,
		  nullif(x.booked_on, '')::date, nullif(x.value_on, '')::date, nullif(x.at, '')::timestamp, x.text, nullif(x.payee, ''),
		  x.original_amount::numeric, x.original_currency, x.printed_rate::numeric, x.balance::numeric, x.fingerprint, x.source
		FROM jsonb_to_recordset($2) x(id uuid, account_id uuid, currency text, amount text, operated_on text, booked_on text,
		  value_on text, at text, text text, payee text, original_amount text, original_currency text, printed_rate text,
		  balance text, fingerprint text, source text)`, importID, lines); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO allocation (space_id, line_id, operation_id, account_id, currency, amount, method, author)
		SELECT `+curSpace+`, x.id, x.operation_id, x.account_id, x.currency, x.amount::numeric, 'import', `+curUser+`
		FROM jsonb_to_recordset($1) x(id uuid, operation_id uuid, account_id uuid, currency text, amount text)`, lines)
	return err
}

func (r *importRow) original() *money.Money {
	row := r.data.Row
	if row.OriginalAmount == nil {
		return nil
	}
	return amountOf(row.OriginalAmount, row.OriginalCurrency)
}

// splits are the lines of the new operation of a row: its parts or its category, or the line of its
// transfer, and the fee apart.
func (d *importDraft) splits(r *importRow, transfer *uuid.UUID) (out []Split) {
	row := r.data.Row
	add := func(kind string, category *uuid.UUID, amount money.Money, note string) {
		sense := senseOf(amount)
		out = append(out, Split{ID: uuid.NewV7(), Kind: kind, Category: category, Amount: amount, Note: note,
			Refund: category != nil && sense == "income" && d.categories[*category].Sense == "expense"})
	}
	if r.movement() != nil {
		add("trade", nil, *r.amount, "")
		return out
	}
	switch {
	case transfer != nil:
		add("transfer", nil, *r.moved, "")
		out[0].Transfer = transfer
	case r.parted() > 0:
		for _, p := range row.Parts {
			m := *amountOf(p.Amount, r.amount.Currency)
			var category *uuid.UUID
			note := p.Text
			if d.history {
				category, note = d.partCategory(p), p.Note
			} else {
				category = d.guess(p.Text, p.Payee, m)
			}
			if id, ok := d.chosenCategory(r.choice); ok {
				category = id
			}
			add("category", category, m, plainText(note, 500))
		}
	case !r.moved.Amount.IsZero():
		add("category", r.category, *r.moved, "")
	}
	// Before the fee, which a rule does not file.
	for i := range out {
		out[i].Excluded = out[i].Kind == "category" && r.rule != nil && r.rule.Excluded
	}
	if r.fee != nil {
		var fees *uuid.UUID
		if d.fees != uuid.Nil() {
			fees = &d.fees
		}
		// The fee alone is the row: its category is the one answered.
		if id, ok := d.chosenCategory(r.choice); ok && r.moved.Amount.IsZero() {
			fees = id
		}
		add("category", fees, r.fee.Neg(), "")
	}
	return out
}

// join gives the transfer id that a new side takes to be the other half of the operation id: that of
// its transfer, else a new one, which its single line takes; wrote hears of the account then.
func (s *Service) join(ctx context.Context, tx pgx.Tx, seq int64, id uuid.UUID, wrote func(uuid.UUID)) (*uuid.UUID, error) {
	cur, err := s.operation(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	if cur == nil {
		return nil, ErrNotFound
	}
	if l := cur.transferLine(); l != nil {
		return l.Transfer, nil
	}
	if len(cur.Splits) != 1 || cur.Splits[0].Kind != "category" {
		return nil, &ErrRule{Code: "transfer_lines"}
	}
	transfer := uuid.NewV7()
	next := *cur
	next.Version++
	l := cur.Splits[0]
	l.Kind, l.Category, l.Transfer, l.Refund, l.Excluded, l.BudgetShift = "transfer", nil, &transfer, false, false, 0
	next.Splits = []Split{l}
	wrote(cur.Account)
	return &transfer, s.apply(ctx, tx, seq, "link", cur, &next, 0)
}

// resolvePayees is resolvePayee for many rows at once.
func resolvePayees(ctx context.Context, tx pgx.Tx, rows []*importRow) (map[*importRow]PayeeSuggestion, error) {
	var names []string
	for _, r := range rows {
		if r.payee != "" && !slices.Contains(names, r.payee) {
			names = append(names, r.payee)
		}
	}
	found := map[string]PayeeSuggestion{}
	result, err := tx.Query(ctx, payeesByName, names)
	if err != nil {
		return nil, err
	}
	var name string
	var p PayeeSuggestion
	if _, err := pgx.ForEachRow(result, []any{&name, &p.ID, &p.Name}, func() error {
		found[name] = p
		return nil
	}); err != nil {
		return nil, err
	}
	out := map[*importRow]PayeeSuggestion{}
	made := map[string]PayeeSuggestion{}
	var ids []uuid.UUID
	var fresh []string
	for _, r := range rows {
		if r.payee == "" {
			continue
		}
		p, ok := found[r.payee]
		if !ok {
			key := strings.ToLower(r.payee)
			if p, ok = made[key]; !ok {
				p = PayeeSuggestion{ID: uuid.NewV7(), Name: r.payee}
				made[key] = p
				ids, fresh = append(ids, p.ID), append(fresh, p.Name)
			}
		}
		out[r] = p
	}
	_, err = tx.Exec(ctx, "INSERT INTO payee (space_id, id, name, owner_id) SELECT "+curSpace+", id, name, "+curUser+
		" FROM unnest($1::uuid[], $2::text[]) x(id, name)", ids, fresh)
	if err == nil {
		err = takeKnownLogos(ctx, tx, ids, fresh)
	}
	return out, err
}

// insertOperations is apply for the creation of many operations at once.
func insertOperations(ctx context.Context, tx pgx.Tx, seq int64, ops []*Operation) error {
	if len(ops) == 0 {
		return nil
	}
	for _, sql := range []string{
		`INSERT INTO operation (space_id, id, account_id, currency, amount, operated_on, booked_on, value_on,
		  original_amount, original_currency, state, cleared_by, cleared_at, payee_id, note, version, created_by)
		SELECT ` + curSpace + `, (o->>'id')::uuid, (o->>'account_id')::uuid, o->'amount'->>'currency',
		  (o->'amount'->>'amount')::numeric, (o->>'operated_on')::date, (o->>'booked_on')::date, (o->>'value_on')::date,
		  (o->'original'->>'amount')::numeric, o->'original'->>'currency', o->>'state', (o->>'cleared_by')::uuid,
		  (o->>'cleared_at')::timestamptz, (o->>'payee_id')::uuid, o->>'note', 1, (o->>'created_by')::uuid
		FROM jsonb_array_elements($1) o`,
		`INSERT INTO split (space_id, id, operation_id, account_id, currency, amount, kind, category_id, transfer_id,
		  refund, position, note, excluded)
		SELECT ` + curSpace + `, (l->>'id')::uuid, (o->>'id')::uuid, (o->>'account_id')::uuid, o->'amount'->>'currency',
		  (l->'amount'->>'amount')::numeric, l->>'kind', (l->>'category_id')::uuid, (l->>'transfer_id')::uuid,
		  (l->>'refund')::boolean, n - 1, l->>'note',
		  coalesce((l->>'excluded')::boolean, false)
		FROM jsonb_array_elements($1) o, jsonb_array_elements(o->'splits') WITH ORDINALITY x(l, n)`,
	} {
		if _, err := tx.Exec(ctx, sql, ops); err != nil {
			return err
		}
	}
	_, err := tx.Exec(ctx, `INSERT INTO change_log (space_id, seq, object, object_id, account_id, action, author, after, version)
		SELECT `+curSpace+`, $2, 'operation', (o->>'id')::uuid, (o->>'account_id')::uuid, 'create', `+curUser+`, o, 1
		FROM jsonb_array_elements($1) o`, ops, seq)
	return err
}

func importBalances(ctx context.Context, tx pgx.Tx, d *importDraft) ([]ImportBalance, error) {
	out := []ImportBalance{}
	for _, a := range d.accounts {
		if a.account == nil || a.closing == nil || a.to == "" {
			continue
		}
		var text string
		if err := tx.QueryRow(ctx, `SELECT (p.opening_balance + coalesce((SELECT sum(o.amount) FROM operation o
			  WHERE o.space_id = p.space_id AND o.account_id = p.account_id AND o.state = 'posted' AND o.book_date <= $2::text::date), 0))::text
			FROM account_private p WHERE p.space_id = `+curSpace+` AND p.account_id = $1`, *a.account, a.to).Scan(&text); err != nil {
			return nil, err
		}
		m, err := money.Parse(text, a.currency)
		if errors.Is(err, money.ErrAmount) {
			continue
		}
		if err != nil {
			return nil, err
		}
		out = append(out, ImportBalance{*a.account, a.to, *a.closing, m})
	}
	return out, nil
}

// moveOpening sets the opening of an account, with its history, which undoing an import reads.
func (s *Service) moveOpening(ctx context.Context, tx pgx.Tx, seq int64, id uuid.UUID, balance money.Money, date string) error {
	before, err := s.account(ctx, tx, id)
	if err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE account_private SET opening_balance = $2::text::numeric, opening_date = $3::text::date
		WHERE space_id = `+curSpace+` AND account_id = $1`, id, balance.String(), date)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrNotFound
	}
	after, err := s.account(ctx, tx, id)
	if err != nil {
		return err
	}
	return record(ctx, tx, seq, Change{Object: "account", ID: id, Account: id, Action: "update",
		Before: snapshot(before), After: snapshot(after)})
}

type openingSnapshot struct {
	Balance money.Money `json:"opening_balance"`
	Date    string      `json:"opening_date"`
}

type movedOpening struct {
	account       uuid.UUID
	before, after openingSnapshot
}

// importOf is the standing import that made the action seq, with the openings it moved; nil when the
// action is not an import. An import is seen by its author only, as is their undo.
func importOf(ctx context.Context, tx pgx.Tx, seq int64) (id *uuid.UUID, moved []movedOpening, err error) {
	var found uuid.UUID
	err = tx.QueryRow(ctx, "SELECT id FROM import WHERE space_id = "+curSpace+" AND seq = $1 AND state = 'done'", seq).Scan(&found)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	moved, err = openingsOf(ctx, tx, seq)
	return &found, moved, err
}

// openingsOf are the openings that the action seq moved.
func openingsOf(ctx context.Context, tx pgx.Tx, seq int64) (moved []movedOpening, err error) {
	rows, err := tx.Query(ctx, "SELECT object_id, before, after FROM change_log WHERE space_id = "+curSpace+
		" AND seq = $1 AND object = 'account' AND action = 'update'", seq)
	if err != nil {
		return nil, err
	}
	var m movedOpening
	_, err = pgx.ForEachRow(rows, []any{&m.account, &m.before, &m.after}, func() error {
		moved = append(moved, m)
		return nil
	})
	return moved, err
}

// openingStands reports that each opening an action moved is still where it left it, and that the
// caller may move it back.
func (s *Service) openingStands(ctx context.Context, tx pgx.Tx, moved []movedOpening) (bool, error) {
	for _, m := range moved {
		a, err := s.account(ctx, tx, m.account)
		if err != nil {
			return false, err
		}
		if a.Level != levelNames[LevelHolder] || a.OpeningDate != m.after.Date || !sameMoney(a.OpeningBalance, &m.after.Balance) {
			return false, nil
		}
	}
	return true, nil
}
