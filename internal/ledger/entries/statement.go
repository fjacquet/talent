package entries

import (
	"context"
	"errors"
	"slices"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// Checking an account against the statement of its bank (IMP-7), or against a balance counted on a
// day. A draft locks nothing; validating it puts its number on the operations it holds.

// Statement is one check of one account. Gap is what is left to explain: closing less opening and
// less what is ticked. A validated one has none.
type Statement struct {
	ID      uuid.UUID   `json:"id"`
	Account uuid.UUID   `json:"account_id"`
	State   string      `json:"state"`
	From    string      `json:"from"`
	To      string      `json:"to"`
	Opening money.Money `json:"opening"`
	Closing money.Money `json:"closing"`
}

// StatementView is one statement with its operations: every candidate of a draft, those it was
// validated with otherwise.
type StatementView struct {
	Statement
	Ticked money.Money     `json:"ticked"`
	Gap    money.Money     `json:"gap"`
	Lines  []StatementItem `json:"items"`
	// Unlinked are the bank lines of the period that no operation fully accounts for.
	Unlinked []UnlinkedLine `json:"unlinked"`
	// CanUnlock: validated, the latest, no draft in the way, and the caller holds the account.
	CanUnlock bool `json:"can_unlock"`
}

// StatementItem is one operation of a statement. Partial: its bank links do not add up to it, or
// some of them belong to another statement, so it must be split first. Lines are those of the bank
// on it, each with the part of it that is.
type StatementItem struct {
	Operation Operation    `json:"operation"`
	Ticked    bool         `json:"ticked"`
	Partial   bool         `json:"partial,omitempty"`
	Lines     []LinkedLine `json:"lines,omitempty"`
}

// UnlinkedLine is a bank line that blocks a statement.
type UnlinkedLine struct {
	ID     uuid.UUID   `json:"id"`
	Left   money.Money `json:"left"`
	Date   string      `json:"date"`
	Amount money.Money `json:"amount"`
	Text   string      `json:"text"`
}

// Statements lists those of one account, latest first, and what a new one could start from.
type Statements struct {
	Statements []Statement `json:"statements"`
	Proposal   *Proposal   `json:"proposal,omitempty"`
}

// Proposal is what the caller's latest imported file says of the days after the last statement.
// Missing: it does not start where that statement ended, so a statement is missing between them.
type Proposal struct {
	To      string      `json:"to"`
	Closing money.Money `json:"closing"`
	Missing bool        `json:"missing"`
}

// StatementInput opens a draft.
type StatementInput struct {
	To      string      `json:"to_on"`
	Closing money.Money `json:"closing"`
}

const statementColumns = `s.id, s.account_id, s.state, s.from_on::text, s.to_on::text, s.opening::text, s.closing::text, s.currency`

func scanStatement(row pgx.CollectableRow) (st Statement, err error) {
	var opening, closing, currency string
	if err := row.Scan(&st.ID, &st.Account, &st.State, &st.From, &st.To, &opening, &closing, &currency); err != nil {
		return st, err
	}
	var err1, err2 error
	st.Opening, err1 = money.Parse(opening, currency)
	st.Closing, err2 = money.Parse(closing, currency)
	return st, errors.Join(err1, err2)
}

// next is where a new statement of the account starts: the day after the last validated one and its
// closing, or the opening of the account.
func next(ctx context.Context, tx pgx.Tx, account uuid.UUID) (from string, opening money.Money, last *Statement, err error) {
	rows, err := tx.Query(ctx, "SELECT "+statementColumns+" FROM statement s WHERE s.space_id = "+base.CurSpace+
		" AND s.account_id = $1 AND s.state = 'done' ORDER BY s.to_on DESC LIMIT 1", account)
	if err != nil {
		return "", opening, nil, err
	}
	done, err := pgx.CollectRows(rows, scanStatement)
	if err != nil {
		return "", opening, nil, err
	}
	var amount, currency string
	if len(done) > 0 {
		err = tx.QueryRow(ctx, "SELECT ($1::text::date + 1)::text", done[0].To).Scan(&from)
		return from, done[0].Closing, &done[0], err
	}
	err = tx.QueryRow(ctx, `SELECT p.opening_date::text, p.opening_balance::text, a.currency FROM account a
		JOIN account_private p ON p.space_id = a.space_id AND p.account_id = a.id
		WHERE a.space_id = `+base.CurSpace+` AND a.id = $1`, account).Scan(&from, &amount, &currency)
	if errors.Is(err, pgx.ErrNoRows) {
		err = terms.ErrNotFound
	}
	if err != nil {
		return "", opening, nil, err
	}
	opening, err = money.Parse(amount, currency)
	return from, opening, nil, err
}

// statement reads one statement, for who has min on its account.
func (s *Service) statement(ctx context.Context, tx pgx.Tx, id uuid.UUID, min int) (Statement, error) {
	rows, err := tx.Query(ctx, "SELECT "+statementColumns+" FROM statement s WHERE s.space_id = "+base.CurSpace+" AND s.id = $1", id)
	if err != nil {
		return Statement{}, err
	}
	st, err := pgx.CollectExactlyOneRow(rows, scanStatement)
	if errors.Is(err, pgx.ErrNoRows) {
		return st, terms.ErrNotFound
	}
	if err != nil {
		return st, err
	}
	return st, s.db.Require(ctx, tx, st.Account, min)
}

// view reads the operations and the bank lines of st, and works out its figures. A draft starts
// where the books say now, whatever was stored when it was opened.
func (s *Service) view(ctx context.Context, tx pgx.Tx, st Statement) (out StatementView, err error) {
	draft := st.State == "draft"
	// first bounds what may be ticked: nothing booked before the first statement.
	var first string
	if draft {
		from, opening, last, err := next(ctx, tx, st.Account)
		if err != nil {
			return out, err
		}
		st.From, st.Opening, first = from, opening, from
		if last != nil {
			if err := tx.QueryRow(ctx, "SELECT min(from_on)::text FROM statement WHERE space_id = "+base.CurSpace+
				" AND account_id = $1 AND state = 'done'", st.Account).Scan(&first); err != nil {
				return out, err
			}
		}
	}
	out = StatementView{Statement: st, Lines: []StatementItem{}, Unlinked: []UnlinkedLine{}}
	currency := st.Opening.Currency

	ids, items, err := candidates(ctx, tx, st, first)
	if err != nil {
		return out, err
	}
	var ops []Operation
	var lines map[uuid.UUID][]LinkedLine
	if len(ids) > 0 {
		if ops, err = s.OperationsTx(ctx, tx, ids); err != nil {
			return out, err
		}
		if lines, err = linkedLines(ctx, tx, ids, currency); err != nil {
			return out, err
		}
	}
	if out.Lines, out.Ticked, out.Gap, err = tickedItems(st.Opening, st.Closing, ids, items, ops, lines); err != nil {
		return out, err
	}
	if !draft {
		err = tx.QueryRow(ctx, `SELECT NOT EXISTS (SELECT FROM statement x WHERE x.space_id = s.space_id
			AND x.account_id = s.account_id AND (x.state = 'draft' OR x.to_on > s.to_on))
			AND EXISTS (SELECT FROM account_access y JOIN account a ON a.space_id = y.space_id AND a.id = y.account_id
				WHERE y.space_id = s.space_id AND y.account_id = s.account_id AND y.user_id = `+base.CurUser+`
				AND y.level >= 4 AND a.closed_at IS NULL)
			FROM statement s WHERE s.space_id = `+base.CurSpace+` AND s.id = $1`, st.ID).Scan(&out.CanUnlock)
		return out, err
	}
	out.Unlinked, err = unlinkedLines(ctx, tx, st.Account, first, st.To, currency)
	return out, err
}

// candidates are the operations of st with what is said of each: whether it is ticked, and whether it
// must be split first. first bounds those of a draft.
func candidates(ctx context.Context, tx pgx.Tx, st Statement, first string) ([]uuid.UUID, map[uuid.UUID]StatementItem, error) {
	// shortcut: every candidate in one answer; page them when an account gets thousands unchecked.
	query := `SELECT o.id, true, false FROM operation o WHERE o.space_id = ` + base.CurSpace + ` AND o.statement_id = $1
		ORDER BY o.book_date DESC, o.id DESC`
	args := []any{st.ID}
	if st.State == "draft" {
		// Without a choice, what the bank links is ticked; where no bank states anything, everything.
		query = `SELECT o.id,
			coalesce(t.ticked, a.type IN ('cash', 'asset') OR coalesce(l.lines, 0) > 0),
			coalesce(l.total <> o.amount OR l.latest > $3::text::date OR (l.earliest < $5::text::date AND l.latest >= $5::text::date), false)
			FROM operation o
			JOIN account a ON a.space_id = o.space_id AND a.id = o.account_id
			LEFT JOIN statement_tick t ON t.space_id = o.space_id AND t.statement_id = $1 AND t.operation_id = o.id
			LEFT JOIN LATERAL (SELECT count(*) AS lines, sum(x.amount) AS total,
				min(coalesce(b.booked_on, b.operated_on, b.value_on)) AS earliest,
				max(coalesce(b.booked_on, b.operated_on, b.value_on)) AS latest
				FROM allocation x JOIN bank_line b ON b.space_id = x.space_id AND b.id = x.line_id
				WHERE x.space_id = o.space_id AND x.operation_id = o.id HAVING count(*) > 0) l ON true
			WHERE o.space_id = ` + base.CurSpace + ` AND o.account_id = $2 AND o.state = 'posted' AND o.statement_id IS NULL
				AND o.book_date <= $3::text::date AND (o.booked_on IS NULL OR o.booked_on >= $4::text::date)
			ORDER BY o.book_date DESC, o.id DESC`
		args = []any{st.ID, st.Account, st.To, first, st.From}
	}
	rows, err := tx.Query(ctx, query, args...)
	if err != nil {
		return nil, nil, err
	}
	var ids []uuid.UUID
	var id uuid.UUID
	var item StatementItem
	items := map[uuid.UUID]StatementItem{}
	_, err = pgx.ForEachRow(rows, []any{&id, &item.Ticked, &item.Partial}, func() error {
		ids, items[id] = append(ids, id), item
		return nil
	})
	return ids, items, err
}

// tickedItems lists the operations of ids with their bank lines, and works out what is ticked and what is
// left to explain between opening and closing.
func tickedItems(opening, closing money.Money, ids []uuid.UUID, items map[uuid.UUID]StatementItem, ops []Operation,
	lines map[uuid.UUID][]LinkedLine) (list []StatementItem, ticked, gap money.Money, err error) {
	byID := map[uuid.UUID]Operation{}
	for _, o := range ops {
		byID[o.ID] = o
	}
	list, ticked = []StatementItem{}, money.Money{Currency: opening.Currency}
	for _, id := range ids {
		item := items[id]
		item.Operation, item.Lines = byID[id], lines[id]
		list = append(list, item)
		if item.Ticked {
			if ticked, err = ticked.Add(item.Operation.Amount); err != nil {
				return nil, ticked, gap, err
			}
		}
	}
	explained, err := opening.Add(ticked)
	if err != nil {
		return nil, ticked, gap, err
	}
	gap, err = closing.Add(explained.Neg())
	return list, ticked, gap, err
}

// unlinkedLines are the bank lines from first to to that no operation fully accounts for.
func unlinkedLines(ctx context.Context, tx pgx.Tx, account uuid.UUID, first, to, currency string) ([]UnlinkedLine, error) {
	rows, err := tx.Query(ctx, `SELECT b.id, coalesce(b.booked_on, b.operated_on, b.value_on)::text, b.amount::text,
		(b.amount - coalesce((SELECT sum(x.amount) FROM allocation x WHERE x.space_id = b.space_id AND x.line_id = b.id), 0))::text, b.text
		FROM bank_line b WHERE b.space_id = `+base.CurSpace+` AND b.account_id = $1
		AND coalesce(b.booked_on, b.operated_on, b.value_on) BETWEEN $2::text::date AND $3::text::date
		AND b.amount <> coalesce((SELECT sum(x.amount) FROM allocation x WHERE x.space_id = b.space_id AND x.line_id = b.id), 0)
		ORDER BY 2, b.id`, account, first, to)
	if err != nil {
		return nil, err
	}
	list := []UnlinkedLine{}
	var line UnlinkedLine
	var amount, left string
	_, err = pgx.ForEachRow(rows, []any{&line.ID, &line.Date, &amount, &left, &line.Text}, func() error {
		var err1, err2 error
		line.Amount, err1 = money.Parse(amount, currency)
		line.Left, err2 = money.Parse(left, currency)
		list = append(list, line)
		return errors.Join(err1, err2)
	})
	return list, err
}

// Statements lists the statements of an account, for who reads it.
func (s *Service) Statements(ctx context.Context, who store.Who, account uuid.UUID) (out Statements, err error) {
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		if err := s.db.Require(ctx, tx, account, terms.LevelRead); err != nil {
			return err
		}
		// Without the Go check too, an account out of sight is not an account without statements.
		from, opening, last, err := next(ctx, tx, account)
		if err != nil {
			return err
		}
		rows, err := tx.Query(ctx, "SELECT "+statementColumns+" FROM statement s WHERE s.space_id = "+base.CurSpace+
			" AND s.account_id = $1 ORDER BY s.to_on DESC, s.id DESC", account)
		if err != nil {
			return err
		}
		if out.Statements, err = pgx.CollectRows(rows, scanStatement); err != nil {
			return err
		}
		// An import is seen by its author only, so the proposal comes from their own files.
		var p Proposal
		var closing string
		var fileFrom, fileOpening *string
		var missing bool
		err = tx.QueryRow(ctx, `SELECT a.to_on::text, a.closing::text, a.from_on::text, a.opening::text,
			coalesce(a.from_on >= $2::text::date AND a.opening <> $3::text::numeric, false)
			FROM import_account a JOIN import i ON i.space_id = a.space_id AND i.id = a.import_id
			WHERE a.space_id = `+base.CurSpace+` AND i.state = 'done' AND i.author = `+base.CurUser+` AND a.account_id = $1
			AND a.currency = $4 AND a.closing IS NOT NULL AND a.to_on >= $2::text::date
			ORDER BY a.to_on DESC, i.done_at DESC LIMIT 1`, account, from, opening.String(), opening.Currency).
			Scan(&p.To, &closing, &fileFrom, &fileOpening, &missing)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		p.Missing = last != nil && missing
		if p.Closing, err = money.Parse(closing, opening.Currency); err != nil {
			return err
		}
		out.Proposal = &p
		return nil
	})
	return out, err
}

// GetStatement is one statement as it stands, for who reads its account.
func (s *Service) GetStatement(ctx context.Context, who store.Who, id uuid.UUID) (out StatementView, err error) {
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		st, err := s.statement(ctx, tx, id, terms.LevelRead)
		if err == nil {
			out, err = s.view(ctx, tx, st)
		}
		return err
	})
	return out, err
}

// An account of securities shows a value at its bank, not the balance of its money: nothing new is checked
// there. Call it after the rights, so that an account out of sight stays not found.
func checkable(ctx context.Context, tx pgx.Tx, account uuid.UUID) error {
	var kind string
	err := tx.QueryRow(ctx, "SELECT type FROM account WHERE space_id = "+base.CurSpace+" AND id = $1", account).Scan(&kind)
	if err == nil && kind == "invest" {
		err = &terms.ErrRule{Code: "statement_securities"}
	}
	return err
}

// fits says whether a draft may start on from and end as asked, in the currency of the account.
func (in StatementInput) fits(from, currency string, latest terms.Date) error {
	switch {
	case in.Closing.Currency != currency:
		return &terms.ErrRule{Code: "currency_mismatch"}
	case terms.Date(in.To) > latest:
		return &terms.ErrRule{Code: "date_in_future"}
	case in.To < from:
		return &terms.ErrRule{Code: "statement_period", Field: "to_on"}
	}
	return nil
}

// OpenStatement starts the draft of an account, one at most.
func (s *Service) OpenStatement(ctx context.Context, who store.Who, account uuid.UUID, in StatementInput) (out StatementView, err error) {
	if err := accounts.CheckDate(in.To, "to_on"); err != nil {
		return out, err
	}
	if in.Closing.Currency == "" {
		return out, base.Invalid("closing")
	}
	err = s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		if err := s.db.Require(ctx, tx, account, terms.LevelEdit); err != nil {
			return err
		}
		from, opening, _, err := next(ctx, tx, account)
		if err != nil {
			return err
		}
		if err := checkable(ctx, tx, account); err != nil {
			return err
		}
		latest, err := s.LatestTx(ctx, tx)
		if err != nil {
			return err
		}
		if err := in.fits(from, opening.Currency, latest); err != nil {
			return err
		}
		st := Statement{ID: uuid.NewV7(), Account: account, State: "draft", From: from, To: in.To, Opening: opening, Closing: in.Closing}
		_, err = tx.Exec(ctx, `INSERT INTO statement (space_id, id, account_id, currency, state, from_on, to_on, opening, closing, author)
			VALUES (`+base.CurSpace+`, $1, $2, $3, 'draft', $4::text::date, $5::text::date, $6::text::numeric, $7::text::numeric, `+base.CurUser+`)`,
			st.ID, account, opening.Currency, from, in.To, opening.String(), in.Closing.String())
		if err != nil {
			return err
		}
		if err := base.Record(ctx, tx, seq, base.Change{Object: "statement", ID: st.ID, Account: account, Action: "create", After: st}); err != nil {
			return err
		}
		out, err = s.view(ctx, tx, st)
		return err
	})
	return out, err
}

// onStatement runs fn on a statement in the wanted state, and answers the statement as fn left it.
func (s *Service) onStatement(ctx context.Context, who store.Who, id uuid.UUID, min int, state string,
	fn func(tx pgx.Tx, seq int64, v StatementView) error) (out StatementView, err error) {
	err = s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		st, err := s.statement(ctx, tx, id, min)
		if err != nil {
			return err
		}
		if st.State != state {
			return base.Conflict(map[string]string{"draft": "statement_done", "done": "statement_draft"}[state])
		}
		v, err := s.view(ctx, tx, st)
		if err != nil {
			return err
		}
		if err := fn(tx, seq, v); err != nil {
			return err
		}
		if st, err = s.statement(ctx, tx, id, min); err != nil {
			return err
		}
		out, err = s.view(ctx, tx, st)
		return err
	})
	return out, err
}

func tick(ctx context.Context, tx pgx.Tx, st Statement, operations []uuid.UUID, ticked bool) error {
	tag, err := tx.Exec(ctx, `INSERT INTO statement_tick (space_id, statement_id, account_id, operation_id, ticked)
		SELECT `+base.CurSpace+`, $1, $2, x, $4 FROM unnest($3::uuid[]) x
		ON CONFLICT (space_id, statement_id, operation_id, account_id) DO UPDATE SET ticked = excluded.ticked`,
		st.ID, st.Account, operations, ticked)
	if err == nil && tag.RowsAffected() != int64(len(operations)) {
		return terms.ErrNotFound
	}
	return err
}

// Tick says which candidates are on the statement of the bank, or which are not. It locks nothing.
func (s *Service) Tick(ctx context.Context, who store.Who, id uuid.UUID, operations []uuid.UUID, ticked bool) (StatementView, error) {
	slices.SortFunc(operations, uuid.UUID.Compare)
	operations = slices.Compact(operations)
	if len(operations) == 0 {
		return StatementView{}, base.Invalid("operation_ids")
	}
	return s.onStatement(ctx, who, id, terms.LevelEdit, "draft", func(tx pgx.Tx, _ int64, v StatementView) error {
		for _, op := range operations {
			if !slices.ContainsFunc(v.Lines, func(i StatementItem) bool { return i.Operation.ID == op }) {
				return terms.ErrNotFound
			}
		}
		return tick(ctx, tx, v.Statement, operations, ticked)
	})
}

// closable gives the operations that validating v locks, or why it may not be.
func (v StatementView) closable() (ids []uuid.UUID, err error) {
	for _, i := range v.Lines {
		if !i.Ticked {
			continue
		}
		if i.Partial {
			return nil, base.Conflict("statement_partial")
		}
		ids = append(ids, i.Operation.ID)
	}
	switch {
	case len(v.Unlinked) > 0:
		return nil, base.Conflict("statement_lines")
	case !v.Gap.Amount.IsZero():
		return nil, base.Conflict("statement_gap")
	}
	return ids, nil
}

// CloseStatement validates a draft with no gap: what is ticked is locked from here on. Nothing is
// rounded off or left aside: a gap, an unexplained bank line or a part link refuses the whole.
func (s *Service) CloseStatement(ctx context.Context, who store.Who, id uuid.UUID) (StatementView, error) {
	return s.onStatement(ctx, who, id, terms.LevelEdit, "draft", func(tx pgx.Tx, seq int64, v StatementView) error {
		ids, err := v.closable()
		if err != nil {
			return err
		}
		if len(ids) > 0 {
			// Kept for the draft that unlocking would make of it.
			if err := tick(ctx, tx, v.Statement, ids, true); err != nil {
				return err
			}
			tag, err := tx.Exec(ctx, `UPDATE operation SET statement_id = $1,
				cleared_by = coalesce(cleared_by, `+base.CurUser+`), cleared_at = coalesce(cleared_at, $3)
				WHERE space_id = `+base.CurSpace+` AND id = ANY($2)`, v.ID, ids, s.db.Now())
			if err != nil {
				return err
			}
			if tag.RowsAffected() != int64(len(ids)) {
				return terms.ErrNotFound
			}
		}
		tag, err := tx.Exec(ctx, `UPDATE statement SET state = 'done', from_on = $2::text::date, opening = $3::text::numeric,
			done_at = $4, author_done = `+base.CurUser+` WHERE space_id = `+base.CurSpace+` AND id = $1`,
			v.ID, v.From, v.Opening.String(), s.db.Now())
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return terms.ErrNotFound
		}
		done := v.Statement
		done.State = "done"
		return base.Record(ctx, tx, seq, base.Change{Object: "statement", ID: v.ID, Account: v.Account, Action: "close",
			Before: v.Statement, After: map[string]any{"statement": done, "operation_ids": ids}})
	})
}

// UnlockStatement makes a draft again of the latest validated statement, for a holder.
func (s *Service) UnlockStatement(ctx context.Context, who store.Who, id uuid.UUID) (StatementView, error) {
	return s.onStatement(ctx, who, id, terms.LevelHolder, "done", func(tx pgx.Tx, seq int64, v StatementView) error {
		// The statement first: its operations leave a draft only.
		tag, err := tx.Exec(ctx, "UPDATE statement SET state = 'draft', done_at = NULL, author_done = NULL WHERE space_id = "+
			base.CurSpace+" AND id = $1", id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return terms.ErrNotFound
		}
		rows, err := tx.Query(ctx, "UPDATE operation SET statement_id = NULL WHERE space_id = "+base.CurSpace+
			" AND statement_id = $1 RETURNING id", id)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return err
		}
		draft := v.Statement
		draft.State = "draft"
		return base.Record(ctx, tx, seq, base.Change{Object: "statement", ID: id, Account: v.Account, Action: "unlock",
			Before: map[string]any{"statement": v.Statement, "operation_ids": ids}, After: draft})
	})
}

// DropStatement forgets a draft and its ticks. Operations, adjustments included, stay.
func (s *Service) DropStatement(ctx context.Context, who store.Who, id uuid.UUID) error {
	return s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		st, err := s.statement(ctx, tx, id, terms.LevelEdit)
		if err != nil {
			return err
		}
		if st.State != "draft" {
			return base.Conflict("statement_done")
		}
		tag, err := tx.Exec(ctx, "DELETE FROM statement WHERE space_id = "+base.CurSpace+" AND id = $1", id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return terms.ErrNotFound
		}
		return base.Record(ctx, tx, seq, base.Change{Object: "statement", ID: id, Account: st.Account, Action: "delete", Before: st})
	})
}

// AdjustStatement enters the gap as an adjustment on the last day, ticked: only when asked, and only
// for the figure that was seen.
func (s *Service) AdjustStatement(ctx context.Context, who store.Who, id uuid.UUID, amount money.Money) (StatementView, error) {
	return s.onStatement(ctx, who, id, terms.LevelEdit, "draft", func(tx pgx.Tx, seq int64, v StatementView) error {
		if err := checkable(ctx, tx, v.Account); err != nil {
			return err
		}
		if v.Gap.Amount.IsZero() || !base.SameMoney(&v.Gap, &amount) {
			return base.Conflict("statement_changed")
		}
		day := terms.Date(v.To)
		at := s.db.Now().UTC().Truncate(time.Microsecond)
		o := Operation{ID: uuid.NewV7(), Account: v.Account, Amount: v.Gap, OperatedOn: &day, BookedOn: &day,
			State: "posted", CreatedBy: who.User, ClearedBy: &who.User, ClearedAt: &at, Version: 1,
			Splits: []Split{{ID: uuid.NewV7(), Kind: "adjustment", Amount: v.Gap}}}
		if err := s.ApplyTx(ctx, tx, seq, "create", nil, &o, 0); err != nil {
			return err
		}
		return tick(ctx, tx, v.Statement, []uuid.UUID{o.ID}, true)
	})
}

// validatedDays are the first and last day that the validated statements of an account cover, "" for none.
func validatedDays(ctx context.Context, tx pgx.Tx, account uuid.UUID) (from, to terms.Date, err error) {
	err = tx.QueryRow(ctx, "SELECT coalesce(min(from_on)::text, ''), coalesce(max(to_on)::text, '') FROM statement"+
		" WHERE space_id = "+base.CurSpace+" AND account_id = $1 AND state = 'done'", account).Scan(&from, &to)
	return from, to, err
}

// BookingLockedTx says before the database does that bringing an operation from current to target, either nil,
// would change what a validated statement rests on. It gives a verdict, no refusal, and checks no right: the
// caller must have required edit on the accounts.
func BookingLockedTx(ctx context.Context, tx pgx.Tx, current, target *Operation) (bool, error) {
	if current != nil && target != nil && current.Account == target.Account && current.State == target.State &&
		Same(current.BookedOn, target.BookedOn) && base.SameMoney(&current.Amount, &target.Amount) {
		return false, nil
	}
	// Before the first statement, what is there makes its opening; inside, nothing new enters.
	for i, o := range []*Operation{current, target} {
		if o == nil || o.State != "posted" || o.BookedOn == nil {
			continue
		}
		from, to, err := validatedDays(ctx, tx, o.Account)
		if err != nil {
			return false, err
		}
		if from != "" && (*o.BookedOn < from || i == 1 && *o.BookedOn <= to) {
			return true, nil
		}
	}
	return false, nil
}
