package ledger

import (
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
}

// CommitImport writes the preview as it was shown, digest, or writes nothing.
func (s *Service) CommitImport(ctx context.Context, who store.Who, digest string) (out ImportResult, err error) {
	var changed *Preview
	err = s.write(ctx, who, func(tx pgx.Tx, seq int64) error {
		// next_seq has locked the space: nothing else writes these accounts until the end. Thousands of
		// rows run their deferred checks in the COMMIT alone.
		if _, err := tx.Exec(ctx, "SET LOCAL statement_timeout = '30s'"); err != nil {
			return err
		}
		d, err := s.decide(ctx, tx)
		if err != nil {
			return err
		}
		if d.digest() != digest {
			p := d.preview()
			changed = &p
			return d.save(ctx, tx)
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

func (s *Service) commit(ctx context.Context, tx pgx.Tx, who store.Who, seq int64, d *importDraft) (out ImportResult, err error) {
	out = ImportResult{ID: d.id, Accounts: []ImportBalance{}}
	for _, m := range d.moves {
		if err := s.moveOpening(ctx, tx, seq, m.account, m.balance, m.date); err != nil {
			return out, err
		}
	}

	// What each row does: nothing, a link, or a new operation.
	var creating, linking []*importRow
	for _, r := range d.rows {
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

	at := s.now().UTC().Truncate(time.Microsecond)
	latest, err := s.latest(ctx, tx)
	if err != nil {
		return out, err
	}
	var lines []bankLine
	line := func(r *importRow, operation uuid.UUID) {
		row := r.data.Row
		l := bankLine{ID: uuid.NewV7(), Account: r.account, Operation: operation, Currency: r.amount.Currency,
			Amount: r.amount.String(), OperatedOn: row.OperatedOn, BookedOn: row.BookedOn, ValueOn: row.ValueOn, At: row.At,
			Text: plainText(row.Text, 2000), Payee: plainText(row.Payee, 2000), Fingerprint: r.fingerprint}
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
		lines = append(lines, l)
	}

	// Links.
	for _, r := range linking {
		id := r.targets[0].Operation
		if r.choice != nil && r.choice.Link != nil {
			id = r.choice.Link
		}
		cur, err := s.operation(ctx, tx, *id)
		if err != nil {
			return out, err
		}
		if cur == nil {
			return out, ErrNotFound
		}
		row, next := r.data.Row, *cur
		next.Version++
		next.State = "posted"
		if row.BookedOn != "" {
			next.BookedOn = (*Date)(&row.BookedOn)
		}
		if row.ValueOn != "" {
			next.ValueOn = (*Date)(&row.ValueOn)
		}
		switch {
		case row.OperatedOn != "":
			next.OperatedOn = (*Date)(&row.OperatedOn)
		// A planned day after the bank's own would leave a posted operation in the future.
		case next.OperatedOn != nil && *next.OperatedOn > latest:
			day := Date(rowDate(row))
			next.OperatedOn = &day
		}
		if next.ClearedBy == nil {
			next.ClearedBy, next.ClearedAt = &who.User, &at
		}
		if err := s.apply(ctx, tx, seq, "link", cur, &next, 0); err != nil {
			return out, err
		}
		line(r, cur.ID)
	}

	payees, err := resolvePayees(ctx, tx, creating)
	if err != nil {
		return out, err
	}

	// New operations. The two halves of a pair in the file share a new transfer id.
	paired := map[*importRow]uuid.UUID{}
	var ops []*Operation
	for _, r := range creating {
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
		if p, ok := payees[r]; ok {
			o.PayeeID, o.Payee = &p.ID, p.Name
		}

		var transfer *uuid.UUID
		switch {
		case r.choice != nil && r.choice.New:
		case r.choice != nil && r.choice.Transfer != nil:
			if transfer, err = s.join(ctx, tx, seq, *r.choice.Transfer); err != nil {
				return out, err
			}
		case r.decision == "new" && r.pair == nil && r.reason == "other_half" && len(r.targets) == 1:
			if transfer, err = s.join(ctx, tx, seq, *r.targets[0].Operation); err != nil {
				return out, err
			}
		}
		if transfer == nil && r.pair != nil && !r.refuses() && !r.pair.refuses() {
			id, ok := paired[r.pair]
			if !ok {
				id = uuid.NewV7()
				paired[r] = id
			}
			transfer = &id
		} else if transfer == nil && row.Kind != "" && !r.moved.Amount.IsZero() && len(row.Parts) == 0 {
			// The other half is awaited.
			id := uuid.NewV7()
			transfer = &id
			out.Awaiting++
		}
		o.Splits = d.splits(r, transfer)
		if slices.ContainsFunc(o.Splits, func(l Split) bool { return l.Kind == "category" && l.Category == nil }) {
			out.Uncategorised++
		}
		o.Status = o.label()
		ops = append(ops, o)
		line(r, o.ID)
	}

	if err := insertOperations(ctx, tx, seq, ops); err != nil {
		return out, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO bank_line (space_id, id, account_id, import_id, currency, amount, operated_on,
		  booked_on, value_on, at, text, payee, original_amount, original_currency, printed_rate, balance, fingerprint)
		SELECT `+curSpace+`, x.id, x.account_id, $1, x.currency, x.amount::numeric, nullif(x.operated_on, '')::date,
		  nullif(x.booked_on, '')::date, nullif(x.value_on, '')::date, nullif(x.at, '')::timestamp, x.text, nullif(x.payee, ''),
		  x.original_amount::numeric, x.original_currency, x.printed_rate::numeric, x.balance::numeric, x.fingerprint
		FROM jsonb_to_recordset($2) x(id uuid, account_id uuid, currency text, amount text, operated_on text, booked_on text,
		  value_on text, at text, text text, payee text, original_amount text, original_currency text, printed_rate text,
		  balance text, fingerprint text)`, d.id, lines); err != nil {
		return out, err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO allocation (space_id, line_id, operation_id, account_id, currency, amount, method, author)
		SELECT `+curSpace+`, x.id, x.operation_id, x.account_id, x.currency, x.amount::numeric, 'import', `+curUser+`
		FROM jsonb_to_recordset($1) x(id uuid, operation_id uuid, account_id uuid, currency text, amount text)`, lines); err != nil {
		return out, err
	}

	if err := d.save(ctx, tx); err != nil {
		return out, err
	}
	if _, err := tx.Exec(ctx, "UPDATE import SET state = 'done', seq = $2, done_at = now() WHERE space_id = "+curSpace+
		" AND id = $1", d.id, seq); err != nil {
		return out, err
	}
	out.Accounts, err = importBalances(ctx, tx, d)
	return out, err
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
	switch {
	case transfer != nil:
		add("transfer", nil, *r.moved, "")
		out[0].Transfer = transfer
	case len(row.Parts) > 1 && len(row.Parts) <= maxSplits:
		for _, p := range row.Parts {
			m := *amountOf(p.Amount, r.amount.Currency)
			category := d.guess(p.Text, p.Payee, m)
			if c := r.choice; c != nil && c.Category.Present {
				category = c.Category.Value
			}
			add("category", category, m, plainText(p.Text, 2000))
		}
	case !r.moved.Amount.IsZero():
		add("category", r.category, *r.moved, "")
	}
	if r.fee != nil {
		var fees *uuid.UUID
		if d.fees != uuid.Nil() {
			fees = &d.fees
		}
		add("category", fees, r.fee.Neg(), "")
	}
	return out
}

// join gives the transfer id that a new side takes to be the other half of the operation id: that of
// its transfer, else a new one, which its single line takes.
func (s *Service) join(ctx context.Context, tx pgx.Tx, seq int64, id uuid.UUID) (*uuid.UUID, error) {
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
	l.Kind, l.Category, l.Transfer, l.Refund = "transfer", nil, &transfer, false
	next.Splits = []Split{l}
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
	result, err := tx.Query(ctx, `SELECT n.name, p.id, p.name FROM unnest($1::text[]) n(name)
		CROSS JOIN LATERAL (SELECT id, name FROM payee WHERE space_id = `+curSpace+` AND lower(name) = lower(n.name)
		  ORDER BY shared DESC, owner_id = `+curUser+` DESC, id LIMIT 1) p`, names)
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
	return out, err
}

// insertOperations is apply for the creation of many operations at once.
func insertOperations(ctx context.Context, tx pgx.Tx, seq int64, ops []*Operation) error {
	if len(ops) == 0 {
		return nil
	}
	for _, sql := range []string{
		`INSERT INTO operation (space_id, id, account_id, currency, amount, operated_on, booked_on, value_on,
		  original_amount, original_currency, state, cleared_by, cleared_at, payee_id, version, created_by)
		SELECT ` + curSpace + `, (o->>'id')::uuid, (o->>'account_id')::uuid, o->'amount'->>'currency',
		  (o->'amount'->>'amount')::numeric, (o->>'operated_on')::date, (o->>'booked_on')::date, (o->>'value_on')::date,
		  (o->'original'->>'amount')::numeric, o->'original'->>'currency', o->>'state', (o->>'cleared_by')::uuid,
		  (o->>'cleared_at')::timestamptz, (o->>'payee_id')::uuid, 1, (o->>'created_by')::uuid
		FROM jsonb_array_elements($1) o`,
		`INSERT INTO split (space_id, id, operation_id, account_id, currency, amount, kind, category_id, transfer_id,
		  refund, position, note)
		SELECT ` + curSpace + `, (l->>'id')::uuid, (o->>'id')::uuid, (o->>'account_id')::uuid, o->'amount'->>'currency',
		  (l->'amount'->>'amount')::numeric, l->>'kind', (l->>'category_id')::uuid, (l->>'transfer_id')::uuid,
		  (l->>'refund')::boolean, n - 1, l->>'note'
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
	rows, err := tx.Query(ctx, "SELECT object_id, before, after FROM change_log WHERE space_id = "+curSpace+
		" AND seq = $1 AND object = 'account' AND action = 'update'", seq)
	if err != nil {
		return nil, nil, err
	}
	var m movedOpening
	_, err = pgx.ForEachRow(rows, []any{&m.account, &m.before, &m.after}, func() error {
		moved = append(moved, m)
		return nil
	})
	return &found, moved, err
}

// openingStands reports that each opening an import moved is still where it left it, and that the
// caller may move it back.
func (s *Service) openingStands(ctx context.Context, tx pgx.Tx, seq int64) (bool, error) {
	_, moved, err := importOf(ctx, tx, seq)
	if err != nil {
		return false, err
	}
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

// unimport takes away what an import added beside the operations, and answers what is left to do once
// these are back.
func (s *Service) unimport(ctx context.Context, tx pgx.Tx, next, seq int64) (after func() error, err error) {
	id, moved, err := importOf(ctx, tx, seq)
	if id == nil || err != nil {
		return func() error { return nil }, err
	}
	// Here, so that « Défaire » and its dry run have the time that UndoImport has.
	if _, err := tx.Exec(ctx, "SET LOCAL statement_timeout = '30s'"); err != nil {
		return nil, err
	}
	for _, sql := range []string{
		"DELETE FROM allocation WHERE space_id = " + curSpace + " AND line_id IN (SELECT id FROM bank_line WHERE space_id = " +
			curSpace + " AND import_id = $1)",
		"DELETE FROM bank_line WHERE space_id = " + curSpace + " AND import_id = $1",
	} {
		if _, err := tx.Exec(ctx, sql, *id); err != nil {
			return nil, err
		}
	}
	return func() error {
		for _, m := range moved {
			if err := s.moveOpening(ctx, tx, next, m.account, m.before.Balance, m.before.Date); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, "UPDATE import SET state = 'undone' WHERE space_id = "+curSpace+" AND id = $1", *id)
		return err
	}, nil
}

// UndoImport takes back a whole import of the caller: its lines, the operations it made, and what it
// changed in those it linked. An account it made stays.
func (s *Service) UndoImport(ctx context.Context, who store.Who, id uuid.UUID) error {
	return s.write(ctx, who, func(tx pgx.Tx, next int64) error {
		var seq int64
		err := tx.QueryRow(ctx, "SELECT seq FROM import WHERE space_id = "+curSpace+" AND id = $1 AND author = "+curUser+
			" AND state = 'done'", id).Scan(&seq)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		p, steps, err := s.check(ctx, tx, seq)
		if err != nil {
			return err
		}
		if !p.Possible {
			reason := p.Reason
			if reason == "account_changed" {
				reason = "changed"
			}
			return conflict("undo_" + reason)
		}
		err = translate(s.takeBack(ctx, tx, next, seq, steps))
		var rule *ErrRule
		if errors.As(err, &rule) {
			return conflict("undo_changed")
		}
		return err
	})
}
