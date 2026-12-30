package ledger

import (
	"context"
	"errors"
	"slices"
	"time"
	"uuid"

	"github.com/cockroachdb/apd/v3"
	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// Budgets. A budget is seen by its owner and those it is shared with while they read all its accounts,
// and written by its owner. Nothing of what is spent is stored: budget_period.go computes it.

const (
	maxBudgetAccounts = 100
	maxBudgetLines    = 200
)

// BudgetInput creates a budget.
type BudgetInput struct {
	Name     string      `json:"name"`
	Currency string      `json:"currency"`
	Accounts []uuid.UUID `json:"account_ids"`
	Lines    []LineInput `json:"lines"`
}

// LineInput is a new line; without a category, that of the others.
type LineInput struct {
	Category *uuid.UUID  `json:"category_id"`
	Side     string      `json:"side"`
	Amount   money.Money `json:"amount"`
	Every    int         `json:"every"`
	Unit     string      `json:"unit"`
	Starts   terms.Date  `json:"starts_on"`
	Ends     *terms.Date `json:"ends_on"`
	Carry    bool        `json:"carry"`
}

// BudgetPatch changes the name or the accounts of a budget.
type BudgetPatch struct {
	Name     *string     `json:"name"`
	Accounts []uuid.UUID `json:"account_ids"`
}

// LinePatch changes a line. Amount applies to the period that holds Date and, by Scope, to those that
// follow ("from", the default), to it alone ("period") or to every one ("all").
type LinePatch struct {
	Amount *money.Money `json:"amount"`
	// Was, when given, is what the caller saw allowed in the period of Date: another amount refuses all.
	Was   *money.Money                 `json:"was,omitempty"`
	Scope string                       `json:"scope"`
	Date  terms.Date                   `json:"date"`
	Carry *bool                        `json:"carry"`
	Ends  entries.Nullable[terms.Date] `json:"ends_on"`
	// Amounts puts back the whole list that an earlier change answered, in place of Replacing, which the
	// line must still hold.
	Amounts   []LineAmount `json:"amounts,omitempty"`
	Replacing []LineAmount `json:"replacing,omitempty"`
}

// LineAmount is what a line allows in each period from the one that starts on From.
type LineAmount struct {
	From   terms.Date  `json:"from"`
	Amount money.Money `json:"amount"`
}

// LineAmounts are those of a line before and after a change.
type LineAmounts struct {
	Previous []LineAmount `json:"previous"`
	Amounts  []LineAmount `json:"amounts"`
}

func amountList(amounts []budgetAmount, currency string) ([]LineAmount, error) {
	out := make([]LineAmount, len(amounts))
	for i, a := range amounts {
		m := AsMoney(&a.Amount, currency)
		if m == nil {
			return nil, errors.New("budget amount out of range")
		}
		out[i] = LineAmount{Day2date(a.From), *m}
	}
	return out, nil
}

func sameAmounts(a, b []LineAmount) bool {
	return slices.EqualFunc(a, b, func(x, y LineAmount) bool {
		return x.From == y.From && x.Amount.Currency == y.Amount.Currency && x.Amount.Amount.Cmp(&y.Amount.Amount) == 0
	})
}

// givenBack reads a whole list of amounts of l: from its start on, each at the start of a period.
func givenBack(l budgetLine, list []LineAmount, currency string) ([]budgetAmount, error) {
	out := make([]budgetAmount, len(list))
	for i, a := range list {
		if err := base.CheckAmount(a.Amount, currency); err != nil {
			return nil, err
		}
		from, err := dayOfDate(a.From, "amounts")
		if err != nil {
			return nil, err
		}
		if i == 0 && !from.Equal(l.Starts) || i > 0 && (!from.After(out[i-1].From) || !l.periodStart(l.periodAt(from)).Equal(from)) {
			return nil, base.Invalid("amounts")
		}
		out[i] = budgetAmount{from, a.Amount.Amount}
	}
	return out, nil
}

// BudgetShare is one person a budget is shared with. Has is told to an owner who holds every account,
// and so already knows who reads them.
type BudgetShare struct {
	User uuid.UUID `json:"user_id"`
	Has  *bool     `json:"has,omitempty"`
}

// LineStatus is a line in the period that holds the day asked for. The figures are absent when no
// amount can hold one of them.
type LineStatus struct {
	ID       uuid.UUID   `json:"id"`
	Category *uuid.UUID  `json:"category_id,omitempty"`
	Side     string      `json:"side"`
	Every    int         `json:"every"`
	Unit     string      `json:"unit"`
	Starts   terms.Date  `json:"starts_on"`
	Ends     *terms.Date `json:"ends_on,omitempty"`
	Carry    bool        `json:"carry"`
	// Active: the line has a period that holds the day.
	Active  bool         `json:"active"`
	From    terms.Date   `json:"from"`
	To      terms.Date   `json:"to"`
	Amount  money.Money  `json:"amount"`
	Carried *money.Money `json:"carried,omitempty"`
	Spent   *money.Money `json:"spent,omitempty"`
	Left    *money.Money `json:"left,omitempty"`
	// Planned is what is still to come and would fall in the period. Left does not count it.
	Planned *money.Money `json:"planned,omitempty"`
	// Later are the amounts dated after the period shown: a change "from" this one replaces them.
	Later []LineAmount `json:"later,omitempty"`
}

// BudgetMonth adds up the monthly spending lines of one period. Amount holds what is carried, and Left is
// what remains once the planned is paid too.
type BudgetMonth struct {
	From    terms.Date  `json:"from"`
	To      terms.Date  `json:"to"`
	Lines   []uuid.UUID `json:"lines"`
	Amount  money.Money `json:"amount"`
	Spent   money.Money `json:"spent"`
	Planned money.Money `json:"planned"`
	Left    money.Money `json:"left"`
}

// Budget is a budget with what its lines have on one day.
type Budget struct {
	ID       uuid.UUID     `json:"id"`
	Name     string        `json:"name"`
	Currency string        `json:"currency"`
	Owner    uuid.UUID     `json:"owner_id"`
	Mine     bool          `json:"mine"`
	Accounts []uuid.UUID   `json:"account_ids"`
	Shares   []BudgetShare `json:"shares,omitempty"`
	Lines    []LineStatus  `json:"lines"`
	// Outside is what was spent that no line takes, over the period of Month, else the calendar month of
	// the day.
	Outside *money.Money `json:"outside,omitempty"`
	// OutsidePlanned is what is planned over the same days and that no line takes.
	OutsidePlanned *money.Money `json:"outside_planned,omitempty"`
	// Month is absent without an active monthly spending line.
	Month *BudgetMonth `json:"month,omitempty"`
}

// SeenBudget states for the budget alias b what the policies ask budgets_seen: owned, or shared with
// the caller, and every account of it read. It does not call that function, so that one wrong does not
// open both.
func (s *Service) SeenBudget(b string) string {
	if s.db.SkipAccessChecks() {
		return ""
	}
	return " AND (" + b + ".owner_id = " + base.CurUser + " OR budget_shared_with_me(" + b + ".id)" +
		" AND EXISTS (SELECT FROM budget_account ba WHERE ba.space_id = " + b + ".space_id AND ba.budget_id = " + b + ".id))" +
		" AND NOT EXISTS (SELECT FROM budget_account ba WHERE ba.space_id = " + b + ".space_id AND ba.budget_id = " + b + ".id" +
		" AND ba.account_id NOT IN (SELECT account_id FROM account_access WHERE space_id = " + base.CurSpace +
		" AND user_id = " + base.CurUser + " AND level >= 2))"
}

// budgetRow is a budget as the tables hold it.
type budgetRow struct {
	ID       uuid.UUID
	Owner    uuid.UUID
	Name     string
	Currency string
	// Accounts are those the budget counts.
	Accounts []uuid.UUID
	// Lines are those of the budget.
	Lines []budgetLine
}

// BudgetsTx reads the budgets that the caller sees, or only the one asked for; it filters by what the caller
// sees itself.
func (s *Service) BudgetsTx(ctx context.Context, tx pgx.Tx, only uuid.UUID) (list []*budgetRow, err error) {
	rows, err := tx.Query(ctx, "SELECT b.id, b.owner_id, b.name, b.currency FROM budget b WHERE b.space_id = "+base.CurSpace+
		" AND ($1 = '00000000-0000-0000-0000-000000000000'::uuid OR b.id = $1)"+s.SeenBudget("b")+" ORDER BY b.name, b.id", only)
	if err != nil {
		return nil, err
	}
	at := map[uuid.UUID]*budgetRow{}
	var b budgetRow
	if _, err := pgx.ForEachRow(rows, []any{&b.ID, &b.Owner, &b.Name, &b.Currency}, func() error {
		row := b
		list, at[b.ID] = append(list, &row), &row
		return nil
	}); err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(list))
	for i, b := range list {
		ids[i] = b.ID
	}
	rows, err = tx.Query(ctx, "SELECT budget_id, account_id FROM budget_account WHERE space_id = "+base.CurSpace+
		" AND budget_id = ANY($1) ORDER BY account_id", ids)
	if err != nil {
		return nil, err
	}
	var budget, account uuid.UUID
	if _, err := pgx.ForEachRow(rows, []any{&budget, &account}, func() error {
		at[budget].Accounts = append(at[budget].Accounts, account)
		return nil
	}); err != nil {
		return nil, err
	}
	lines, err := readLines(ctx, tx, ids)
	for id, l := range lines {
		at[id].Lines = l
	}
	return list, err
}

// readLines gives the lines of the budgets, with their amounts.
func readLines(ctx context.Context, tx pgx.Tx, budgets []uuid.UUID) (map[uuid.UUID][]budgetLine, error) {
	// The side follows a category of one sense, unless the budget has a line for that side already.
	rows, err := tx.Query(ctx, `SELECT l.budget_id, l.id, l.category_id,
		CASE WHEN c.sense IN ('expense', 'income') AND NOT EXISTS (SELECT FROM budget_line o WHERE o.space_id = l.space_id
		  AND o.budget_id = l.budget_id AND o.category_id = l.category_id AND o.id <> l.id)
		THEN CASE c.sense WHEN 'expense' THEN 'spent' ELSE 'received' END ELSE l.side END, l.every, l.unit, l.carry, l.starts, l.ends,
		a.from_on, a.amount::text FROM budget_line l
		JOIN budget_amount a ON a.space_id = l.space_id AND a.line_id = l.id
		LEFT JOIN category c ON c.space_id = l.space_id AND c.id = l.category_id
		WHERE l.space_id = `+base.CurSpace+` AND l.budget_id = ANY($1) ORDER BY l.budget_id, l.side DESC, l.category_id NULLS LAST, l.id, a.from_on`, budgets)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID][]budgetLine{}
	var budget uuid.UUID
	var l budgetLine
	var from time.Time
	var amount string
	_, err = pgx.ForEachRow(rows, []any{&budget, &l.ID, &l.Category, &l.Side, &l.Every, &l.Unit, &l.Carry, &l.Starts, &l.Ends, &from, &amount}, func() error {
		lines := out[budget]
		if n := len(lines); n == 0 || lines[n-1].ID != l.ID {
			row := l
			row.Category = base.Clone(l.Category)
			if l.Ends != nil {
				end := *l.Ends
				row.Ends = &end
			}
			lines = append(lines, row)
		}
		d, _, err := apd.NewFromString(amount)
		if err != nil {
			return err
		}
		lines[len(lines)-1].Amounts = append(lines[len(lines)-1].Amounts, budgetAmount{from, *d})
		out[budget] = lines
		return nil
	})
	return out, err
}

// parentsOf maps each subcategory to its parent.
func parentsOf(ctx context.Context, tx pgx.Tx) (map[uuid.UUID]uuid.UUID, error) {
	rows, err := tx.Query(ctx, "SELECT id, parent_id FROM category WHERE space_id = "+base.CurSpace+" AND parent_id IS NOT NULL")
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]uuid.UUID{}
	var id, parent uuid.UUID
	_, err = pgx.ForEachRow(rows, []any{&id, &parent}, func() error { out[id] = parent; return nil })
	return out, err
}

// window is the days whose entries can show in the periods that hold asOf, or be carried into them,
// a shift from a neighbouring period included.
func window(lines []budgetLine, asOf time.Time) (from, to time.Time) {
	month := budgetLine{Every: 1, Unit: "month", Starts: time.Date(asOf.Year(), asOf.Month(), 1, 0, 0, 0, 0, time.UTC)}
	from, to = month.periodStart(-1), month.periodStart(2)
	for _, l := range lines {
		k := l.shown(asOf)
		first := k - 1
		if l.Carry {
			first = -1
		}
		if d := l.periodStart(first); d.Before(from) {
			from = d
		}
		if d := l.periodStart(k + 2); d.After(to) {
			to = d
		}
	}
	return from, to
}

// budgetEntries reads what the budget counts: the category lines, not excluded, of the operations of its
// accounts in one state, "posted" or "planned". With ids, one entry per line and its id.
// A planned entry is still to be paid: its floor is today, so that a late one counts no earlier than that.
func (s *Service) budgetEntries(ctx context.Context, tx pgx.Tx, b *budgetRow, asOf, today time.Time, state string, ids bool) (list []budgetEntry, splits []uuid.UUID, err error) {
	id := "'00000000-0000-0000-0000-000000000000'::uuid"
	if ids {
		id = "s.id"
	}
	from, to := window(b.Lines, asOf)
	if state == "planned" {
		// However late, it is still to come.
		from = time.Time{}
	} else {
		today = time.Time{}
	}
	rows, err := tx.Query(ctx, `SELECT `+id+`, s.category_id, x.spent, o.op_date, s.budget_shift,
		(CASE WHEN x.spent THEN -sum(s.amount) ELSE sum(s.amount) END)::text
		FROM operation o
		JOIN split s ON s.space_id = o.space_id AND s.operation_id = o.id AND s.kind = 'category' AND NOT s.excluded
		LEFT JOIN category c ON c.space_id = s.space_id AND c.id = s.category_id
		CROSS JOIN LATERAL (SELECT `+entries.SpentSide+` AS spent) x
		WHERE o.space_id = `+base.CurSpace+s.db.Readable("o")+` AND o.account_id = ANY($1) AND o.currency = $2 AND o.state = $5
		AND o.project_id IS NULL
		AND o.op_date >= $3::date AND o.op_date < $4::date
		GROUP BY 1, 2, 3, 4, 5`, b.Accounts, b.Currency, from, to, state)
	if err != nil {
		return nil, nil, err
	}
	var split uuid.UUID
	var e budgetEntry
	var value string
	_, err = pgx.ForEachRow(rows, []any{&split, &e.category, &e.spent, &e.day, &e.shift, &value}, func() error {
		d, _, err := apd.NewFromString(value)
		if err != nil {
			return err
		}
		row := e
		row.category, row.value = base.Clone(e.category), *d
		row.floor = today
		list = append(list, row)
		if ids {
			splits = append(splits, split)
		}
		return nil
	})
	return list, splits, err
}

// AsMoney is nil when no amount can hold d.
func AsMoney(d *apd.Decimal, currency string) *money.Money {
	m, err := money.Parse(d.Text('f'), currency)
	if err != nil {
		return nil
	}
	return &m
}

// Day2date is the date of a time, without its hour.
func Day2date(t time.Time) terms.Date { return terms.Date(t.Format(time.DateOnly)) }

// shown is the period a line shows for asOf: before its start its first, after its end its last.
func (l budgetLine) shown(asOf time.Time) int {
	k := l.periodAt(asOf)
	for k > 0 && !l.activeAt(k) {
		k--
	}
	return max(k, 0)
}

// CountedSplitsTx are the splits that the line of a budget counts in the period of the day; without a line,
// those spent that no line takes, over the days of outsideDays. It is what status adds up as spent, or as
// planned. It checks itself that the caller sees the budget.
func (s *Service) CountedSplitsTx(ctx context.Context, tx pgx.Tx, budget uuid.UUID, line *uuid.UUID, date terms.Date, state string) ([]uuid.UUID, error) {
	b, err := s.budget(ctx, tx, budget)
	if err != nil {
		return nil, err
	}
	asOf, today, err := s.days(ctx, tx, date)
	if err != nil {
		return nil, err
	}
	want := -1
	if line != nil {
		if want = slices.IndexFunc(b.Lines, func(l budgetLine) bool { return l.ID == *line }); want < 0 {
			return nil, terms.ErrNotFound
		}
	}
	parents, err := parentsOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	// A list is of one period: what is carried into it need not be read. b is this call's own.
	for i := range b.Lines {
		b.Lines[i].Carry = false
	}
	entries, splits, err := s.budgetEntries(ctx, tx, b, asOf, today, state, true)
	if err != nil {
		return nil, err
	}
	return splitsCounted(b.Lines, parents, entries, splits, want, asOf), nil
}

// splitsCounted are those of splits, one per entry, that the line want counts in the period of asOf;
// with want -1, those spent that no line takes.
func splitsCounted(lines []budgetLine, parents map[uuid.UUID]uuid.UUID, entries []budgetEntry, splits []uuid.UUID, want int,
	asOf time.Time) []uuid.UUID {
	shown := make([]LineStatus, len(lines))
	for i, l := range lines {
		shown[i] = l.status(asOf)
	}
	first, last := outsideDays(shown, asOf)
	out := []uuid.UUID{}
	for n, e := range entries {
		i, k := assign(lines, parents, e)
		if want >= 0 && i == want && k == lines[want].shown(asOf) || want < 0 && isOutside(lines, parents, e, first, last) {
			out = append(out, splits[n])
		}
	}
	return out
}

// status computes the lines of b on the day asOf.
func (s *Service) status(ctx context.Context, tx pgx.Tx, b *budgetRow, parents map[uuid.UUID]uuid.UUID, asOf, today time.Time) (out Budget, err error) {
	out = Budget{ID: b.ID, Name: b.Name, Currency: b.Currency, Owner: b.Owner, Accounts: b.Accounts, Lines: []LineStatus{}}
	if out.Accounts == nil {
		out.Accounts = []uuid.UUID{}
	}
	entries, _, err := s.budgetEntries(ctx, tx, b, asOf, today, "posted", false)
	if err != nil {
		return out, err
	}
	coming, _, err := s.budgetEntries(ctx, tx, b, asOf, today, "planned", false)
	if err != nil {
		return out, err
	}
	return out.withFigures(b.Lines, parents, entries, coming, asOf)
}

// withFigures is the budget with what its lines have on asOf, from the entries posted and those still to
// come.
func (b Budget) withFigures(lines []budgetLine, parents map[uuid.UUID]uuid.UUID, entries, coming []budgetEntry,
	asOf time.Time) (Budget, error) {
	spent, planned := spread(lines, parents, entries), spread(lines, parents, coming)
	b.Lines = []LineStatus{}
	for i, l := range lines {
		v, err := lineFigures(l, spent[i], planned[i], b.Currency, asOf)
		if err != nil {
			return b, err
		}
		b.Lines = append(b.Lines, v)
	}
	first, last := outsideDays(b.Lines, asOf)
	outside, outsidePlanned := outsideBetween(lines, parents, entries, first, last), outsideBetween(lines, parents, coming, first, last)
	b.Outside, b.OutsidePlanned = AsMoney(&outside, b.Currency), AsMoney(&outsidePlanned, b.Currency)
	b.Month = budgetMonth(b.Currency, b.Lines)
	return b, nil
}

// lineFigures is a line in its period of asOf, with what was spent and planned in each period.
func lineFigures(l budgetLine, spent, planned map[int]*apd.Decimal, currency string, asOf time.Time) (LineStatus, error) {
	k := l.shown(asOf)
	amount := l.amountAt(k)
	m := AsMoney(&amount, currency)
	if m == nil {
		return LineStatus{}, errors.New("budget amount out of range")
	}
	v := l.status(asOf)
	v.Amount = *m
	carried := l.carried(k, spent)
	used, toCome := base.ValueOf(spent, k), base.ValueOf(planned, k)
	var left apd.Decimal
	if _, err := base.Sum.Add(&left, &amount, &carried); err != nil {
		return v, err
	}
	if _, err := base.Sum.Sub(&left, &left, &used); err != nil {
		return v, err
	}
	v.Carried, v.Spent, v.Left = AsMoney(&carried, currency), AsMoney(&used, currency), AsMoney(&left, currency)
	v.Planned = AsMoney(&toCome, currency)
	after := slices.DeleteFunc(slices.Clone(l.Amounts), func(a budgetAmount) bool { return !a.From.After(l.periodStart(k)) })
	var err error
	v.Later, err = amountList(after, currency)
	return v, err
}

// asOf is the day given, or today in the space.
func (s *Service) asOf(ctx context.Context, tx pgx.Tx, date terms.Date) (time.Time, error) {
	if date == "" {
		return s.db.Today(ctx, tx)
	}
	if err := accounts.CheckDate(string(date), "date"); err != nil {
		return time.Time{}, err
	}
	return time.Parse(time.DateOnly, string(date))
}

// days gives the day asked for, today without one, and today, read once for all the budgets.
func (s *Service) days(ctx context.Context, tx pgx.Tx, date terms.Date) (asOf, today time.Time, err error) {
	if today, err = s.db.Today(ctx, tx); err != nil || date == "" {
		return today, today, err
	}
	asOf, err = s.asOf(ctx, tx, date)
	return asOf, today, err
}

// SharesTx gives who a budget of the caller is shared with. It does not check rights: b must come from
// BudgetsTx, and be the caller's.
func (s *Service) SharesTx(ctx context.Context, tx pgx.Tx, b *budgetRow) (list []BudgetShare, err error) {
	rows, err := tx.Query(ctx, "SELECT user_id FROM budget_share WHERE space_id = "+base.CurSpace+" AND budget_id = $1 ORDER BY user_id", b.ID)
	if err != nil {
		return nil, err
	}
	users, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil || len(users) == 0 {
		return nil, err
	}
	var holds int
	if err := tx.QueryRow(ctx, "SELECT count(*) FROM account_access WHERE space_id = "+base.CurSpace+
		" AND user_id = "+base.CurUser+" AND level = 4 AND account_id = ANY($1)", b.Accounts).Scan(&holds); err != nil {
		return nil, err
	}
	for _, u := range users {
		share := BudgetShare{User: u}
		if len(b.Accounts) > 0 && holds == len(b.Accounts) {
			var n int
			if err := tx.QueryRow(ctx, `SELECT count(*) FROM account_access x JOIN membership m USING (space_id, user_id)
				WHERE x.space_id = `+base.CurSpace+` AND x.user_id = $1 AND x.level >= 2 AND x.account_id = ANY($2)`,
				u, b.Accounts).Scan(&n); err != nil {
				return nil, err
			}
			has := n == len(b.Accounts)
			share.Has = &has
		}
		list = append(list, share)
	}
	return list, nil
}

// Budgets gives the budgets the caller sees, as they stand on the day given; today without one.
func (s *Service) Budgets(ctx context.Context, who store.Who, date terms.Date) (out []Budget, err error) {
	out = []Budget{}
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		asOf, today, err := s.days(ctx, tx, date)
		if err != nil {
			return err
		}
		list, err := s.BudgetsTx(ctx, tx, uuid.Nil())
		if err != nil {
			return err
		}
		parents, err := parentsOf(ctx, tx)
		if err != nil {
			return err
		}
		for _, b := range list {
			v, err := s.status(ctx, tx, b, parents, asOf, today)
			if err != nil {
				return err
			}
			if v.Mine = b.Owner == who.User; v.Mine {
				if v.Shares, err = s.SharesTx(ctx, tx, b); err != nil {
					return err
				}
			}
			out = append(out, v)
		}
		return nil
	})
	return out, err
}

// budget is the one budget, or not_found when the caller does not see it.
func (s *Service) budget(ctx context.Context, tx pgx.Tx, id uuid.UUID) (*budgetRow, error) {
	if id == uuid.Nil() {
		return nil, terms.ErrNotFound
	}
	list, err := s.BudgetsTx(ctx, tx, id)
	if err != nil || len(list) == 0 {
		if err == nil {
			err = terms.ErrNotFound
		}
		return nil, err
	}
	return list[0], nil
}

// ownBudget is budget for a change: forbidden to who only sees it.
func (s *Service) ownBudget(ctx context.Context, tx pgx.Tx, who store.Who, id uuid.UUID) (*budgetRow, error) {
	b, err := s.budget(ctx, tx, id)
	if err == nil && !s.db.SkipAccessChecks() && b.Owner != who.User {
		err = terms.ErrForbidden
	}
	return b, err
}

// setBudgetAccounts replaces the accounts of a budget: of its currency, and read by the caller.
func (s *Service) setBudgetAccounts(ctx context.Context, tx pgx.Tx, budget uuid.UUID, currency string, accounts []uuid.UUID) error {
	slices.SortFunc(accounts, uuid.UUID.Compare)
	accounts = slices.Compact(accounts)
	if len(accounts) == 0 || len(accounts) > maxBudgetAccounts {
		return base.Invalid("account_ids")
	}
	if _, err := tx.Exec(ctx, "DELETE FROM budget_account WHERE space_id = "+base.CurSpace+" AND budget_id = $1", budget); err != nil {
		return err
	}
	for _, account := range accounts {
		if err := s.db.Require(ctx, tx, account, terms.LevelRead); err != nil {
			return err
		}
		of, err := base.AccountCurrency(ctx, tx, account)
		if err != nil {
			return err
		}
		if of != currency {
			return &terms.ErrRule{Code: "currency_mismatch"}
		}
		if _, err := tx.Exec(ctx, "INSERT INTO budget_account (space_id, budget_id, account_id) VALUES ("+base.CurSpace+", $1, $2)",
			budget, account); err != nil {
			return err
		}
	}
	return nil
}

func dayOfDate(d terms.Date, field string) (time.Time, error) {
	if err := accounts.CheckDate(string(d), field); err != nil {
		return time.Time{}, err
	}
	return time.Parse(time.DateOnly, string(d))
}

// checkEnds gives the end of a line that starts on starts, nil without one.
func checkEnds(ends *terms.Date, starts time.Time) (*time.Time, error) {
	if ends == nil {
		return nil, nil
	}
	end, err := dayOfDate(*ends, "ends_on")
	if err == nil && end.Before(starts) {
		err = base.Invalid("ends_on")
	}
	return &end, err
}

// check refuses what a new line of a budget in currency may not hold, its category aside, and gives its
// first day and its end.
func (in LineInput) check(currency string) (starts time.Time, ends *time.Time, err error) {
	if in.Side != "spent" && in.Side != "received" {
		return starts, nil, base.Invalid("side")
	}
	if in.Every < 1 || in.Every > 120 {
		return starts, nil, base.Invalid("every")
	}
	if in.Unit != "week" && in.Unit != "month" && in.Unit != "year" {
		return starts, nil, base.Invalid("unit")
	}
	if err := base.CheckAmount(in.Amount, currency); err != nil {
		return starts, nil, err
	}
	if starts, err = dayOfDate(in.Starts, "starts_on"); err != nil {
		return starts, nil, err
	}
	ends, err = checkEnds(in.Ends, starts)
	return starts, ends, err
}

func addBudgetLine(ctx context.Context, tx pgx.Tx, budget uuid.UUID, currency string, in LineInput) error {
	starts, ends, err := in.check(currency)
	if err != nil {
		return err
	}
	if in.Category != nil {
		c, err := names.CategoryTx(ctx, tx, *in.Category)
		if errors.Is(err, terms.ErrNotFound) {
			return base.Invalid("category_id")
		} else if err != nil {
			return err
		}
		// A line that nothing could ever reach.
		if c.Sense == "expense" && in.Side != "spent" || c.Sense == "income" && in.Side != "received" {
			return base.Invalid("side")
		}
	}
	id := uuid.NewV7()
	if _, err := tx.Exec(ctx, `INSERT INTO budget_line (space_id, id, budget_id, category_id, side, every, unit, starts, ends, carry)
		VALUES (`+base.CurSpace+`, $1, $2, $3, $4, $5, $6, $7, $8, $9)`, id, budget, in.Category, in.Side, in.Every, in.Unit, starts, ends, in.Carry); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "INSERT INTO budget_amount (space_id, line_id, from_on, amount) VALUES ("+base.CurSpace+
		", $1, $2, $3::text::numeric)", id, starts, in.Amount.String())
	return err
}

// RecordOwnTx writes the history of a budget, a goal or a saved report: its owner's alone. It checks nothing:
// the caller must have written the object as that of who, under the seq of its write.
func RecordOwnTx(ctx context.Context, tx pgx.Tx, seq int64, who store.Who, object string, id uuid.UUID, action string, after any) error {
	return base.Record(ctx, tx, seq, base.Change{Object: object, ID: id, Owner: who.User, Action: action, After: after})
}

// CreateBudget makes a budget, the caller's.
func (s *Service) CreateBudget(ctx context.Context, who store.Who, in BudgetInput) (id uuid.UUID, err error) {
	name, err := base.CleanName(in.Name, "name")
	if err != nil {
		return id, err
	}
	if _, err := money.Parse("0", in.Currency); err != nil {
		return id, base.Invalid("currency")
	}
	if len(in.Lines) > maxBudgetLines {
		return id, base.Invalid("lines")
	}
	id = uuid.NewV7()
	err = s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		if _, err := tx.Exec(ctx, "INSERT INTO budget (space_id, id, owner_id, name, currency) VALUES ("+base.CurSpace+
			", $1, "+base.CurUser+", $2, $3)", id, name, in.Currency); err != nil {
			return err
		}
		if err := s.setBudgetAccounts(ctx, tx, id, in.Currency, slices.Clone(in.Accounts)); err != nil {
			return err
		}
		for _, l := range in.Lines {
			if err := addBudgetLine(ctx, tx, id, in.Currency, l); err != nil {
				return err
			}
		}
		return RecordOwnTx(ctx, tx, seq, who, "budget", id, "create", in)
	})
	return id, err
}

// changeBudget runs fn on a budget of the caller.
func (s *Service) changeBudget(ctx context.Context, who store.Who, id uuid.UUID, after any, fn func(pgx.Tx, *budgetRow) error) error {
	return s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		b, err := s.ownBudget(ctx, tx, who, id)
		if err != nil {
			return err
		}
		if err := fn(tx, b); err != nil {
			return err
		}
		return RecordOwnTx(ctx, tx, seq, who, "budget", id, "update", after)
	})
}

// UpdateBudget renames a budget or changes its accounts.
func (s *Service) UpdateBudget(ctx context.Context, who store.Who, id uuid.UUID, p BudgetPatch) error {
	if p.Name != nil {
		name, err := base.CleanName(*p.Name, "name")
		if err != nil {
			return err
		}
		p.Name = &name
	}
	return s.changeBudget(ctx, who, id, p, func(tx pgx.Tx, b *budgetRow) error {
		// The name first, so that who may not change the budget changes nothing.
		if err := base.One(ctx, tx, "UPDATE budget SET name = coalesce($2, name) WHERE space_id = "+base.CurSpace+" AND id = $1", id, p.Name); err != nil {
			return err
		}
		if p.Accounts == nil {
			return nil
		}
		return s.setBudgetAccounts(ctx, tx, id, b.Currency, slices.Clone(p.Accounts))
	})
}

// DeleteBudget removes a budget of the caller.
func (s *Service) DeleteBudget(ctx context.Context, who store.Who, id uuid.UUID) error {
	return s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		b, err := s.ownBudget(ctx, tx, who, id)
		if err != nil {
			return err
		}
		if err := base.One(ctx, tx, "DELETE FROM budget WHERE space_id = "+base.CurSpace+" AND id = $1", id); err != nil {
			return err
		}
		return RecordOwnTx(ctx, tx, seq, who, "budget", id, "delete", map[string]any{"name": b.Name})
	})
}

// AddBudgetLine adds a line to a budget.
func (s *Service) AddBudgetLine(ctx context.Context, who store.Who, id uuid.UUID, in LineInput) error {
	return s.changeBudget(ctx, who, id, in, func(tx pgx.Tx, b *budgetRow) error {
		if len(b.Lines) >= maxBudgetLines {
			return base.Invalid("lines")
		}
		return addBudgetLine(ctx, tx, id, b.Currency, in)
	})
}

func (b *budgetRow) line(id uuid.UUID) (budgetLine, error) {
	i := slices.IndexFunc(b.Lines, func(l budgetLine) bool { return l.ID == id })
	if i < 0 {
		return budgetLine{}, terms.ErrNotFound
	}
	return b.Lines[i], nil
}

// amountsAfter gives the amounts of l once p, seen in period k, has changed them; nil when p leaves them.
// A change that says what it saw, with Was, is told the amounts before and after it.
func amountsAfter(l budgetLine, k int, p LinePatch, currency string) (amounts []budgetAmount, changed *LineAmounts, err error) {
	switch {
	case p.Amounts != nil:
		held, err := amountList(l.Amounts, currency)
		if err != nil {
			return nil, nil, err
		}
		if !sameAmounts(held, p.Replacing) {
			return nil, nil, base.Conflict("version_conflict")
		}
		amounts, err = givenBack(l, p.Amounts, currency)
		return amounts, nil, err
	case p.Amount != nil:
		if err := base.CheckAmount(*p.Amount, currency); err != nil {
			return nil, nil, err
		}
		amounts = setAmount(l, k, p.Amount.Amount, p.Scope)
		if p.Was != nil {
			changed = &LineAmounts{}
			if changed.Previous, err = amountList(l.Amounts, currency); err != nil {
				return nil, changed, err
			}
			if changed.Amounts, err = amountList(amounts, currency); err != nil {
				return nil, changed, err
			}
		}
	}
	return amounts, changed, nil
}

// UpdateBudgetLine changes the amount of a line, its carry-over or its end. A change that says what it
// saw, with Was, is told the amounts before and after it, to give the former ones back.
func (s *Service) UpdateBudgetLine(ctx context.Context, who store.Who, id, line uuid.UUID, p LinePatch) (changed *LineAmounts, err error) {
	// The list stands alone, and only in place of the one it names.
	if p.Amounts != nil && (p.Amount != nil || len(p.Amounts) == 0 || len(p.Replacing) == 0) {
		return nil, base.Invalid("amounts")
	}
	if p.Scope == "" {
		p.Scope = "from"
	}
	if p.Scope != "from" && p.Scope != "period" && p.Scope != "all" {
		return nil, base.Invalid("scope")
	}
	err = s.changeBudget(ctx, who, id, p, func(tx pgx.Tx, b *budgetRow) error {
		l, err := b.line(line)
		if err != nil {
			return err
		}
		asOf, err := s.asOf(ctx, tx, p.Date)
		if err != nil {
			return err
		}
		// Before the start, the first period.
		k := max(l.periodAt(asOf), 0)
		// Writings are one at a time in a space, so nothing comes between this look and the change.
		if held := l.amountAt(k); p.Was != nil && held.Cmp(&p.Was.Amount) != 0 {
			return base.Conflict("version_conflict")
		}
		ends := l.Ends
		if p.Ends.Present {
			if ends, err = checkEnds(p.Ends.Value, l.Starts); err != nil {
				return err
			}
		}
		if err := base.One(ctx, tx, "UPDATE budget_line SET carry = coalesce($2, carry), ends = $3 WHERE space_id = "+base.CurSpace+" AND id = $1",
			line, p.Carry, ends); err != nil {
			return err
		}
		var amounts []budgetAmount
		if amounts, changed, err = amountsAfter(l, k, p, b.Currency); err != nil || amounts == nil {
			return err
		}
		if _, err := tx.Exec(ctx, "DELETE FROM budget_amount WHERE space_id = "+base.CurSpace+" AND line_id = $1", line); err != nil {
			return err
		}
		for _, a := range amounts {
			if _, err := tx.Exec(ctx, "INSERT INTO budget_amount (space_id, line_id, from_on, amount) VALUES ("+base.CurSpace+
				", $1, $2, $3::text::numeric)", line, a.From, a.Amount.Text('f')); err != nil {
				return err
			}
		}
		return nil
	})
	return changed, err
}

// DeleteBudgetLine removes a line; what it took goes to the parent, the others or outside.
func (s *Service) DeleteBudgetLine(ctx context.Context, who store.Who, id, line uuid.UUID) error {
	return s.changeBudget(ctx, who, id, map[string]any{"deleted_line": line}, func(tx pgx.Tx, b *budgetRow) error {
		if _, err := b.line(line); err != nil {
			return err
		}
		return base.One(ctx, tx, "DELETE FROM budget_line WHERE space_id = "+base.CurSpace+" AND id = $1", line)
	})
}

// ShareBudget sets who sees a budget of the caller: those of them who read all its accounts.
func (s *Service) ShareBudget(ctx context.Context, who store.Who, id uuid.UUID, users []uuid.UUID) error {
	slices.SortFunc(users, uuid.UUID.Compare)
	users = slices.Compact(users)
	return s.changeBudget(ctx, who, id, map[string]any{"shares": users}, func(tx pgx.Tx, b *budgetRow) error {
		if slices.Contains(users, b.Owner) {
			return base.Invalid("user_ids")
		}
		if _, err := tx.Exec(ctx, "DELETE FROM budget_share WHERE space_id = "+base.CurSpace+" AND budget_id = $1", id); err != nil {
			return err
		}
		for _, u := range users {
			if _, err := tx.Exec(ctx, "INSERT INTO budget_share (space_id, budget_id, user_id) VALUES ("+base.CurSpace+", $1, $2)", id, u); err != nil {
				return err
			}
		}
		return nil
	})
}

// BudgetProposal is the average spent per month and main category over the months before this one.
type BudgetProposal struct {
	Months int `json:"months"`
	// Lines is empty below three months of data.
	Lines []ProposedLine `json:"lines"`
}

// ProposedLine is one of them; without a category, the others.
type ProposedLine struct {
	Category *uuid.UUID  `json:"category_id,omitempty"`
	Amount   money.Money `json:"amount"`
}

// wholeMonths counts the months before month that hold all their days since first, 12 at most. A month
// entered part of the way would lower every average: the count starts at the first whole one.
func wholeMonths(first, month time.Time) int {
	start := MonthNumber(first)
	if first.Day() > 1 {
		start++
	}
	return max(min(MonthNumber(month)-start, 12), 0)
}

// monthlyAverage is total over months, rounded to the currency.
func monthlyAverage(total apd.Decimal, months int, currency string) (money.Money, error) {
	var average apd.Decimal
	if _, err := base.Sum.Quo(&average, &total, apd.New(int64(months), 0)); err != nil {
		return money.Money{}, err
	}
	return money.Round(average, currency)
}

// ProposeBudget averages what the accounts spent, over 12 months at most.
func (s *Service) ProposeBudget(ctx context.Context, who store.Who, currency string, accounts []uuid.UUID) (out BudgetProposal, err error) {
	out.Lines = []ProposedLine{}
	if _, err := money.Parse("0", currency); err != nil {
		return out, base.Invalid("currency")
	}
	if len(accounts) == 0 || len(accounts) > maxBudgetAccounts {
		return out, base.Invalid("account_ids")
	}
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		for _, a := range accounts {
			if err := s.db.Require(ctx, tx, a, terms.LevelRead); err != nil {
				return err
			}
		}
		today, err := s.db.Today(ctx, tx)
		if err != nil {
			return err
		}
		month := time.Date(today.Year(), today.Month(), 1, 0, 0, 0, 0, time.UTC)
		const from = ` FROM operation o
			JOIN split s ON s.space_id = o.space_id AND s.operation_id = o.id AND s.kind = 'category' AND NOT s.excluded
			LEFT JOIN category c ON c.space_id = s.space_id AND c.id = s.category_id
			CROSS JOIN LATERAL (SELECT ` + entries.SpentSide + ` AS spent) x
			WHERE o.state = 'posted' AND o.space_id = ` + base.CurSpace + " AND o.account_id = ANY($1) AND o.currency = $2 AND o.op_date < $3::date AND o.project_id IS NULL"
		var first *time.Time
		if err := tx.QueryRow(ctx, "SELECT min(o.op_date)"+from+s.db.Readable("o"), accounts, currency, month).Scan(&first); err != nil {
			return err
		}
		if first == nil {
			return nil
		}
		out.Months = wholeMonths(*first, month)
		if out.Months < 3 {
			return nil
		}
		rows, err := tx.Query(ctx, "SELECT coalesce(c.parent_id, c.id), (-sum(s.amount))::text"+from+s.db.Readable("o")+
			" AND x.spent AND o.op_date >= $4::date GROUP BY 1 ORDER BY sum(s.amount), 1",
			accounts, currency, month, base.AddMonths(month, -out.Months))
		if err != nil {
			return err
		}
		var category *uuid.UUID
		var total string
		_, err = pgx.ForEachRow(rows, []any{&category, &total}, func() error {
			d, _, err := apd.NewFromString(total)
			if err != nil {
				return err
			}
			m, err := monthlyAverage(*d, out.Months, currency)
			if errors.Is(err, money.ErrAmount) || err == nil && m.Amount.Sign() <= 0 {
				return nil
			}
			out.Lines = append(out.Lines, ProposedLine{base.Clone(category), m})
			return err
		})
		return err
	})
	return out, err
}
