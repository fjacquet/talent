package entries

import (
	"context"
	"encoding/base64"
	"errors"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
	"golang.org/x/text/unicode/norm"
)

// What people find: operations, and what they add up to.

const (
	defaultLimit = 100
	// MaxLimit is the longest page of a list.
	MaxLimit = 500
)

var unsigned = regexp.MustCompile(`^[0-9]{1,15}(\.[0-9]{1,8})?$`)

// ListFilter selects operations; an empty field selects all.
type ListFilter struct {
	Account, Category *uuid.UUID
	// Among keeps those of these accounts only; empty, all.
	Among []uuid.UUID
	// Subcategories takes those of Category with it; Uncategorized selects the lines without one.
	Subcategories, Uncategorized bool
	Payee                        *uuid.UUID
	// Alias keeps the payees that it takes.
	Alias    *uuid.UUID
	NoPayee  bool
	Project  *uuid.UUID
	Currency string
	// Side is "spent" or "received": the category lines of one side, as the reports have them.
	Side string
	// Budget selects the lines that its line Line counts in the period that holds Date, and without Line
	// those of the month that no line takes. With State "planned" they are the lines still to come, and the
	// totals are theirs.
	Budget, Line *uuid.UUID
	Date         terms.Date
	splits       []uuid.UUID
	From, To     terms.Date
	State        string
	// Only is "uncategorised" or "awaiting", what an import leaves to do, or "unmatched": an entry of a
	// history that no statement holds.
	Only string
	// Text is looked for in the payee name and in the note.
	Text string
	// The amount of an operation, compared without sign in its own currency: decimals such as "49.90".
	AmountGt, AmountGte, AmountLt, AmountLte string
	// OrAmount widens Text to the operations of exactly that amount.
	OrAmount       string
	AmountCurrency string
	Cursor         string
	// Limit is 100 when 0, and at most 500.
	Limit int
}

// Page is a part of a selection, newest first. Count and Totals are of the whole selection; the totals
// hold the posted operations only.
type Page struct {
	Operations       []Operation   `json:"operations"`
	Count            int           `json:"count"`
	Totals           []money.Money `json:"totals"`
	TotalsOutOfRange []string      `json:"totals_out_of_range,omitempty"`
	NextCursor       string        `json:"next_cursor,omitempty"`
}

// where builds the condition of a selection. Only placeholders come from the caller.
type where struct {
	// SQL holds the conditions appended so far.
	SQL strings.Builder
	// Args are the parameters of SQL.
	Args []any
}

// Add appends a condition in which ? stands for v. condition is SQL of the program, never of a request, joined
// by AND: an OR in it must be inside parentheses.
func (w *where) Add(condition string, v any) {
	w.Args = append(w.Args, v)
	w.SQL.WriteString(" AND " + strings.ReplaceAll(condition, "?", "$"+strconv.Itoa(len(w.Args))))
}

// Selection starts the condition of a query on operation o: the space, the accounts the caller reads, and these
// days. It gives no refusal: operations of other accounts are left out. Append with Add only; SQL and Args go
// to the database as they are.
func (s *Service) Selection(from, to terms.Date) (*where, error) {
	w := &where{}
	w.SQL.WriteString("o.space_id = " + base.CurSpace + s.db.Readable("o"))
	for _, d := range []struct {
		day              terms.Date
		field, condition string
	}{{from, "from", "o.op_date >= ?::text::date"}, {to, "to", "o.op_date <= ?::text::date"}} {
		if d.day != "" {
			if err := accounts.CheckDate(string(d.day), d.field); err != nil {
				return nil, err
			}
			w.Add(d.condition, string(d.day))
		}
	}
	return w, nil
}

// listQuery is what a filter asks of the database; filter is it with the limit and the text to use. aliasAt and splitsAt are the places of the arguments
// that only the books can give, those of Alias and of Budget.
type listQuery struct {
	filter            ListFilter
	where             *where
	source, value     string
	lines             bool
	aliasAt, splitsAt int
	day               string // of the cursor, "" for the first page
	last              uuid.UUID
	counted           string // the state that the totals add up
}

// money keeps the operations of the currency and the amounts that the filter asks.
func (w *where) money(f ListFilter) error {
	for _, c := range []struct{ code, field string }{{f.Currency, "currency"}, {f.AmountCurrency, "amount_currency"}} {
		if c.code != "" {
			if _, err := money.Parse("0", c.code); err != nil {
				return base.Invalid(c.field)
			}
			w.Add("o.currency = ?", c.code)
		}
	}
	for _, a := range []struct{ value, field, compare string }{
		{f.AmountGt, "amount_gt", ">"}, {f.AmountGte, "amount_gte", ">="},
		{f.AmountLt, "amount_lt", "<"}, {f.AmountLte, "amount_lte", "<="},
	} {
		if a.value != "" {
			if !unsigned.MatchString(a.value) {
				return base.Invalid(a.field)
			}
			w.Add("abs(o.amount) "+a.compare+" ?::text::numeric", a.value)
		}
	}
	return nil
}

// onlyCondition is the condition of what an import leaves to do, or of the entries that no statement holds.
func onlyCondition(only string) (string, error) {
	switch only {
	case "":
		return "", nil
	case "uncategorised":
		return " AND EXISTS (SELECT FROM split x WHERE x.space_id = o.space_id AND x.operation_id = o.id" +
			" AND x.kind = 'category' AND x.category_id IS NULL AND NOT x.excluded)", nil
	case "awaiting":
		return " AND EXISTS (SELECT FROM split x WHERE x.space_id = o.space_id AND x.operation_id = o.id" +
			" AND x.kind = 'transfer' AND transfer_state(x.transfer_id) = 'awaiting')", nil
	case "unmatched":
		return " AND o.state <> 'cancelled' AND EXISTS (SELECT FROM history_entry h WHERE h.space_id = o.space_id" +
			" AND h.operation_id = o.id) AND NOT EXISTS (SELECT FROM allocation a WHERE a.space_id = o.space_id AND a.operation_id = o.id)", nil
	}
	return "", base.Invalid("only")
}

// search keeps the operations that hold text, or are of the amount orAmount.
func (w *where) search(text, orAmount string) error {
	exactly := ""
	if orAmount != "" {
		if text == "" || !unsigned.MatchString(orAmount) {
			return base.Invalid("or_amount")
		}
		w.Args = append(w.Args, orAmount)
		exactly = " OR abs(o.amount) = $" + strconv.Itoa(len(w.Args)) + "::text::numeric"
	}
	if text != "" {
		w.Add("(o.payee_id IN (SELECT id FROM payee WHERE space_id = "+base.CurSpace+" AND strpos("+base.Fold("name")+", "+base.Fold("?")+
			") > 0) OR strpos("+base.Fold("o.note")+", "+base.Fold("?")+") > 0"+
			// What the bank wrote holds the town and the number of the shop, which the name of the payee leaves out.
			" OR o.id IN (SELECT a.operation_id FROM allocation a JOIN bank_line l ON l.space_id = a.space_id AND l.id = a.line_id"+
			" WHERE a.space_id = "+base.CurSpace+" AND strpos("+base.Fold("l.text || ' ' || coalesce(l.payee, '')")+", "+base.Fold("?")+") > 0)"+exactly+")", text)
	}
	return nil
}

// listQuery checks the filter and builds what is asked.
func (s *Service) listQuery(f ListFilter) (q listQuery, err error) {
	if f.Limit == 0 {
		f.Limit = defaultLimit
	}
	if f.Limit < 0 || f.Limit > MaxLimit {
		return q, base.Invalid("limit")
	}
	if !base.Searchable(f.Text) {
		return q, base.Invalid("text")
	}
	f.Text = norm.NFC.String(f.Text) // as the names are stored
	w, err := s.Selection(f.From, f.To)
	if err != nil {
		return q, err
	}
	if f.Account != nil {
		w.Add("o.account_id = ?", *f.Account)
	}
	if len(f.Among) > 0 {
		w.Add("o.account_id = ANY(?)", f.Among)
	}
	if f.Payee != nil {
		w.Add("o.payee_id = ?", *f.Payee)
	}
	q.aliasAt = len(w.Args)
	if f.Alias != nil {
		// Filled in the transaction that reads the list.
		w.Add("o.payee_id = ANY(?)", nil)
	}
	if f.Project != nil {
		w.Add("o.project_id = ?", *f.Project)
	}
	if f.NoPayee {
		w.SQL.WriteString(" AND o.payee_id IS NULL")
	}
	if err := w.money(f); err != nil {
		return q, err
	}
	// With a category or a side, the sums are those of its lines and not of the whole operations.
	q.source, q.value = "operation o", "o.amount"
	q.lines = f.Category != nil || f.Uncategorized || f.Side != "" || f.Budget != nil
	if f.Side != "" && f.Side != "spent" && f.Side != "received" {
		return q, base.Invalid("side")
	}
	if q.lines {
		n, among := "", ""
		if f.Category != nil {
			w.Args = append(w.Args, *f.Category)
			n = "$" + strconv.Itoa(len(w.Args))
		}
		if f.Budget != nil {
			// Filled in the transaction that reads the list.
			w.Args = append(w.Args, nil)
			among = "$" + strconv.Itoa(len(w.Args))
		}
		q.source += " JOIN (" + f.Lines(n, among) + ") m ON m.operation_id = o.id"
		q.value = "m.amount"
	}
	q.splitsAt = len(w.Args) - 1
	switch f.State {
	case "":
	case "planned", "posted", "cancelled":
		w.Add("o.state = ?", f.State)
	default:
		return q, base.Invalid("state")
	}
	only, err := onlyCondition(f.Only)
	if err != nil {
		return q, err
	}
	w.SQL.WriteString(only)
	if err := w.search(f.Text, f.OrAmount); err != nil {
		return q, err
	}
	if f.Cursor != "" {
		if q.day, q.last, err = parseCursor(f.Cursor); err != nil {
			return q, err
		}
	}

	// What a budget counts, and so what the totals add up: the posted, or the planned when they are asked for.
	q.counted = "posted"
	if f.Budget != nil && f.State == "planned" {
		q.counted = "planned"
	}
	q.filter, q.where = f, w
	return q, nil
}

// ListOperations gives one page of the selection, ordered by effective date then id.
func (s *Service) ListOperations(ctx context.Context, who store.Who, f ListFilter) (out Page, err error) {
	q, err := s.listQuery(f)
	if err != nil {
		return out, err
	}
	f, w := q.filter, q.where

	out.Operations = []Operation{}
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		if f.Alias != nil {
			if w.Args[q.aliasAt], err = names.PayeesOfTx(ctx, tx, *f.Alias); err != nil {
				return err
			}
		}
		if f.Budget != nil {
			if f.splits, err = s.budgets.CountedSplits(ctx, tx, *f.Budget, f.Line, f.Date, q.counted); err != nil {
				return err
			}
			w.Args[q.splitsAt] = f.splits
		}
		rows, err := tx.Query(ctx, `SELECT o.currency, count(*), coalesce(sum(`+q.value+`) FILTER (WHERE o.state = '`+q.counted+`'), 0)::text
			FROM `+q.source+` WHERE `+w.SQL.String()+` GROUP BY o.currency`, w.Args...)
		if err != nil {
			return err
		}
		sums := map[string]string{}
		var currency, sum string
		var n int
		if _, err := pgx.ForEachRow(rows, []any{&currency, &n, &sum}, func() error {
			out.Count, sums[currency] = out.Count+n, sum
			return nil
		}); err != nil {
			return err
		}
		if out.Totals, out.TotalsOutOfRange, err = amounts(sums); err != nil {
			return err
		}

		page := where{Args: slices.Clone(w.Args)}
		page.SQL.WriteString(w.SQL.String())
		if q.day != "" {
			page.Args = append(page.Args, q.day, q.last)
			page.SQL.WriteString(" AND (o.op_date, o.id) < ($" + strconv.Itoa(len(page.Args)-1) + "::text::date, $" +
				strconv.Itoa(len(page.Args)) + ")")
		}
		// One more than asked tells whether there is a next page.
		rows, err = tx.Query(ctx, "SELECT o.id FROM "+q.source+" WHERE "+page.SQL.String()+
			" ORDER BY o.op_date DESC, o.id DESC LIMIT "+strconv.Itoa(f.Limit+1), page.Args...)
		if err != nil {
			return err
		}
		ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil || len(ids) == 0 {
			return err
		}
		more := len(ids) > f.Limit
		ids = ids[:min(len(ids), f.Limit)]
		if out.Operations, err = s.OperationsTx(ctx, tx, ids); err != nil {
			return err
		}
		if q.lines {
			if err := matching(ctx, tx, out.Operations, f); err != nil {
				return err
			}
		}
		if more && len(out.Operations) > 0 {
			out.NextCursor = cursorAfter(out.Operations[len(out.Operations)-1])
		}
		return nil
	})
	return out, err
}

// Lines adds up, per operation, the category lines the filter selects; category is the placeholder
// of Category, and among that of the lines of Budget. It filters no account itself (only row-level security
// does): join it to operation o under Selection. category and among are placeholders such as $3, pasted into
// the SQL: never a value.
func (f *ListFilter) Lines(category, among string) string {
	q := "SELECT s.operation_id, sum(s.amount) AS amount FROM split s"
	// The category itself is needed for its parent and its sense only.
	if f.Subcategories || f.Side != "" {
		q += " LEFT JOIN category c ON c.space_id = s.space_id AND c.id = s.category_id"
	}
	q += " WHERE s.space_id = " + base.CurSpace + " AND s.kind = 'category'"
	if f.Category != nil {
		match := "s.category_id = " + category
		if f.Subcategories {
			match = "(" + match + " OR c.parent_id = " + category + ")"
		}
		q += " AND " + match
	}
	if f.Budget != nil {
		q += " AND s.id = ANY(" + among + ")"
	}
	if f.Uncategorized {
		q += " AND s.category_id IS NULL"
	}
	// The list behind a figure of the reports leaves out what they leave out.
	if f.Side != "" {
		q += " AND NOT s.excluded"
	}
	switch f.Side {
	case "spent":
		q += " AND " + SpentSide
	case "received":
		q += " AND NOT (" + SpentSide + ")"
	}
	return q + " GROUP BY s.operation_id"
}

// matching gives each operation of the page what its selected lines add up to; nil when no amount can
// hold it.
func matching(ctx context.Context, tx pgx.Tx, list []Operation, f ListFilter) error {
	ids := make([]uuid.UUID, len(list))
	at := map[uuid.UUID]int{}
	for i, o := range list {
		ids[i], at[o.ID] = o.ID, i
	}
	args, category, among := []any{ids}, "", ""
	if f.Category != nil {
		args = append(args, *f.Category)
		category = "$" + strconv.Itoa(len(args))
	}
	if f.Budget != nil {
		args = append(args, f.splits)
		among = "$" + strconv.Itoa(len(args))
	}
	rows, err := tx.Query(ctx, "SELECT m.operation_id, m.amount::text FROM ("+f.Lines(category, among)+
		") m WHERE m.operation_id = ANY($1)", args...)
	if err != nil {
		return err
	}
	var id uuid.UUID
	var sum string
	_, err = pgx.ForEachRow(rows, []any{&id, &sum}, func() error {
		o := &list[at[id]]
		m, err := money.Parse(sum, o.Amount.Currency)
		if errors.Is(err, money.ErrAmount) {
			return nil
		}
		o.MatchingAmount = &m
		return err
	})
	return err
}

// cursorAfter names the place of o, the last of a page.
func cursorAfter(o Operation) string {
	return base64.RawURLEncoding.EncodeToString([]byte(string(o.Effective()) + " " + o.ID.String()))
}

func parseCursor(cursor string) (string, uuid.UUID, error) {
	b, err := base64.RawURLEncoding.DecodeString(cursor)
	day, text, _ := strings.Cut(string(b), " ")
	id, bad := uuid.Parse(text)
	if err != nil || bad != nil || accounts.CheckDate(day, "cursor") != nil {
		return "", uuid.Nil(), base.Invalid("cursor")
	}
	return day, id, nil
}

// amounts reads one sum per currency; a sum that no amount can hold is named apart.
func amounts(sums map[string]string) (list []money.Money, outOfRange []string, err error) {
	list = []money.Money{}
	for _, currency := range slices.Sorted(maps.Keys(sums)) {
		m, err := money.Parse(sums[currency], currency)
		switch {
		case errors.Is(err, money.ErrAmount):
			outOfRange = append(outOfRange, currency)
		case err != nil:
			return nil, nil, err
		default:
			list = append(list, m)
		}
	}
	return list, outOfRange, nil
}

// Flow is what was spent and received in one currency.
type Flow struct {
	Spent    money.Money `json:"spent"`
	Received money.Money `json:"received"`
}

// Summary adds up the category lines of a period, per currency.
type Summary struct {
	Currencies []Flow   `json:"currencies"`
	OutOfRange []string `json:"out_of_range,omitempty"`
}

// Summary counts the category lines of the posted operations of the accounts the caller reads, each
// on its side (SpentSide). Transfers and adjustments are out.
func (s *Service) Summary(ctx context.Context, who store.Who, from, to terms.Date) (out Summary, err error) {
	w, err := s.Selection(from, to)
	if err != nil {
		return out, err
	}
	out.Currencies = []Flow{}
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT o.currency,
			coalesce(-sum(s.amount) FILTER (WHERE x.spent), 0)::text, coalesce(sum(s.amount) FILTER (WHERE NOT x.spent), 0)::text
			FROM operation o
			JOIN split s ON s.space_id = o.space_id AND s.operation_id = o.id AND s.kind = 'category' AND NOT s.excluded
			LEFT JOIN category c ON c.space_id = s.space_id AND c.id = s.category_id
			CROSS JOIN LATERAL (SELECT `+SpentSide+` AS spent) x
			WHERE o.state = 'posted' AND `+w.SQL.String()+` GROUP BY o.currency ORDER BY o.currency`, w.Args...)
		if err != nil {
			return err
		}
		var currency, spent, received string
		_, err = pgx.ForEachRow(rows, []any{&currency, &spent, &received}, func() error {
			flow, err := flowOf(currency, spent, received)
			switch {
			case errors.Is(err, money.ErrAmount):
				out.OutOfRange = append(out.OutOfRange, currency)
			case err != nil:
				return err
			default:
				out.Currencies = append(out.Currencies, flow)
			}
			return nil
		})
		return err
	})
	return out, err
}

// flowOf reads the figures of one currency.
func flowOf(currency, spent, received string) (Flow, error) {
	var f Flow
	var err1, err2 error
	f.Spent, err1 = money.Parse(spent, currency)
	f.Received, err2 = money.Parse(received, currency)
	return f, errors.Join(err1, err2)
}
