package ledger

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/money"
	"github.com/jackc/pgx/v5"
)

// What becomes of each row of a preview, in the order of allocations.md: rejected, ignored, known,
// an operation to link, the other half of a transfer, new.

type editableAccount struct {
	currency, iban string
	opening        money.Money
	openingDate    string
	closed, holder bool
}

// editableAccounts are those the caller may edit, the only ones an import knows of.
func (s *Service) editableAccounts(ctx context.Context, tx pgx.Tx) (map[uuid.UUID]editableAccount, error) {
	level := " AND x.level >= 3"
	if s.SkipAccessChecks {
		level = ""
	}
	rows, err := tx.Query(ctx, `SELECT a.id, a.currency, coalesce(p.iban, ''), p.opening_balance::text, p.opening_date::text,
		a.closed_at IS NOT NULL, x.level >= 4
		FROM account a
		JOIN account_access x ON x.space_id = a.space_id AND x.account_id = a.id AND x.user_id = `+curUser+level+`
		JOIN account_private p ON p.space_id = a.space_id AND p.account_id = a.id
		WHERE a.space_id = `+curSpace)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]editableAccount{}
	var id uuid.UUID
	var a editableAccount
	var opening string
	_, err = pgx.ForEachRow(rows, []any{&id, &a.currency, &a.iban, &opening, &a.openingDate, &a.closed, &a.holder}, func() error {
		m, err := money.Parse(opening, a.currency)
		a.opening = m
		out[id] = a
		return err
	})
	return out, err
}

// lastChosen is the account the caller gave last to each key and currency of a format.
func (s *Service) lastChosen(ctx context.Context, tx pgx.Tx, format string) (map[[2]string]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `SELECT DISTINCT ON (a.key, a.currency) a.key, a.currency, a.account_id
		FROM import_account a JOIN import i ON i.space_id = a.space_id AND i.id = a.import_id
		WHERE a.space_id = `+curSpace+` AND i.author = `+curUser+` AND i.format = $1 AND a.account_id IS NOT NULL
		ORDER BY a.key, a.currency, i.created_at DESC, i.id DESC`, format)
	if err != nil {
		return nil, err
	}
	out := map[[2]string]uuid.UUID{}
	var key, currency string
	var id uuid.UUID
	_, err = pgx.ForEachRow(rows, []any{&key, &currency, &id}, func() error {
		out[[2]string{key, currency}] = id
		return nil
	})
	return out, err
}

// matchAccount is the account of a key: by IBAN, else the one chosen last, else none.
func matchAccount(editable map[uuid.UUID]editableAccount, key, currency string, last uuid.UUID) *uuid.UUID {
	iban := strings.ToUpper(separators.Replace(key))
	var found []uuid.UUID
	for id, a := range editable {
		if iban != "" && strings.ToUpper(separators.Replace(a.iban)) == iban && a.currency == currency {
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
	payee              string
	category, known    *uuid.UUID // proposed; known is what a known name or word says
	refund             bool
	fingerprint        string
	decision, reason   string
	targets            []ImportTarget
	pair               *importRow
}

// open reports a row that may still become an operation or a link.
func (r *importRow) open() bool {
	return r.decision == "new" || r.decision == "link" || r.decision == "check"
}

// refuses reports that the choice of r says not to join anything.
func (r *importRow) refuses() bool { return r.choice != nil && (r.choice.New || r.choice.Ignore) }

type openingMove struct {
	account       uuid.UUID
	balance       money.Money
	date, oldDate string
}

type knownRule struct {
	kind, sense, label, categorySense string
	category                          uuid.UUID
}

// guessKnown is GuessCategory on labels loaded once: the whole text among the names, else a word in it.
func guessKnown(rules []knownRule, text, sense string) *uuid.UUID {
	key := labelKey(text)
	spaced := " " + key + " "
	for _, k := range rules { // names first, then by position
		if k.kind == "name" && k.sense == sense && k.label == key ||
			k.kind == "word" && (k.categorySense == sense || k.categorySense == "both") && strings.Contains(spaced, " "+k.label+" ") {
			return &k.category
		}
	}
	return nil
}

type importDraft struct {
	id, fees         uuid.UUID
	format, fileName string
	mapping          any
	accounts         []*importAccount
	rows             []*importRow
	editable         map[uuid.UUID]editableAccount
	moves            []openingMove
	categories       map[uuid.UUID]Category
	rules            []knownRule
}

func days(a, b string) int {
	x, _ := time.Parse(time.DateOnly, a)
	y, _ := time.Parse(time.DateOnly, b)
	return int(x.Sub(y).Abs() / (24 * time.Hour))
}

// sense of a category for an amount.
func senseOf(m money.Money) string {
	if m.Amount.Sign() > 0 {
		return "income"
	}
	return "expense"
}

// lineClass says from which kind of source a fingerprint comes: a bank reference, a row of an export
// that tells it apart, or a row of a mapped CSV.
func lineClass(fingerprint string) string {
	switch {
	case strings.HasPrefix(fingerprint, "ref:"):
		return "ref"
	case strings.Count(fingerprint, ":") == 3:
		return "csv"
	}
	return "row"
}

func (s *Service) load(ctx context.Context, tx pgx.Tx) (*importDraft, error) {
	d := &importDraft{categories: map[uuid.UUID]Category{}}
	err := tx.QueryRow(ctx, "SELECT id, format, file_name FROM import WHERE space_id = "+curSpace+
		" AND author = "+curUser+" AND state = 'preview'").Scan(&d.id, &d.format, &d.fileName)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if d.editable, err = s.editableAccounts(ctx, tx); err != nil {
		return nil, err
	}
	chosen, err := s.lastChosen(ctx, tx, d.format)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT key, currency, account_id, coalesce(opening::text, ''), coalesce(closing::text, ''),
		coalesce(from_on::text, ''), coalesce(to_on::text, '') FROM import_account
		WHERE space_id = `+curSpace+` AND import_id = $1 ORDER BY key, currency`, d.id)
	if err != nil {
		return nil, err
	}
	var a importAccount
	var opening, closing string
	used := map[string]bool{}
	if _, err := pgx.ForEachRow(rows, []any{&a.key, &a.currency, &a.account, &opening, &closing, &a.from, &a.to}, func() error {
		x := a
		x.masked = maskKey(d.format, x.key, used, x.currency)
		if m, err := money.Parse(opening, x.currency); err == nil {
			x.opening = &m
		}
		if m, err := money.Parse(closing, x.currency); err == nil {
			x.closing = &m
		}
		if x.account != nil {
			if e, ok := d.editable[*x.account]; !ok || e.currency != x.currency {
				x.account = nil
			}
		}
		if x.account == nil {
			x.account = matchAccount(d.editable, x.key, x.currency, chosen[[2]string{x.key, x.currency}])
		}
		d.accounts = append(d.accounts, &x)
		a = importAccount{}
		return nil
	}); err != nil {
		return nil, err
	}

	rows, err = tx.Query(ctx, "SELECT position, data, choice FROM import_row WHERE space_id = "+curSpace+
		" AND import_id = $1 ORDER BY position", d.id)
	if err != nil {
		return nil, err
	}
	var position int
	var data, choice []byte
	if _, err := pgx.ForEachRow(rows, []any{&position, &data, &choice}, func() error {
		r := &importRow{position: position}
		if err := json.Unmarshal(data, &r.data); err != nil {
			return err
		}
		if choice != nil {
			if err := json.Unmarshal(choice, &r.given); err != nil {
				return err
			}
		}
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
		return nil
	}); err != nil {
		return nil, err
	}

	rows, err = tx.Query(ctx, selectCategories+" ORDER BY id")
	if err != nil {
		return nil, err
	}
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Category])
	if err != nil {
		return nil, err
	}
	for _, c := range list {
		d.categories[c.ID] = c
		if c.Icon == "receipt" && d.fees == uuid.Nil() {
			d.fees = c.ID
		}
	}
	return d, d.loadRules(ctx, tx)
}

// loadRules loads the known labels, in the order GuessCategory takes them.
func (d *importDraft) loadRules(ctx context.Context, tx pgx.Tx) error {
	rows, err := tx.Query(ctx, `SELECT k.kind, k.sense, k.label, c.sense, k.category_id
		FROM known_label k JOIN category c ON c.space_id = k.space_id AND c.id = k.category_id
		WHERE k.space_id = `+curSpace+` ORDER BY k.kind, k.position`)
	if err != nil {
		return err
	}
	var k knownRule
	_, err = pgx.ForEachRow(rows, []any{&k.kind, &k.sense, &k.label, &k.categorySense, &k.category}, func() error {
		d.rules = append(d.rules, k)
		return nil
	})
	return err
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
		if day != "" && checkDate(day, "date") != nil {
			reject("date")
			return
		}
	}
	switch {
	case rowDate(row) == "":
		reject("date")
	case row.Pending != "":
		r.decision, r.reason = "ignored", plainText(row.Pending, 40)
	case r.amount.Amount.IsZero():
		r.decision, r.reason = "ignored", "zero"
	default:
		r.decision = "new"
	}
}

// fingerprints finds the rows that the books hold already, and gives the others theirs. Among rows
// that nothing tells apart, those beyond the number held are new. It returns the fingerprints of this
// file that the books hold.
func (s *Service) fingerprints(ctx context.Context, tx pgx.Tx, d *importDraft) (held map[uuid.UUID]map[string]bool, err error) {
	var accounts []uuid.UUID
	for _, r := range d.rows {
		if r.account != uuid.Nil() && !slices.Contains(accounts, r.account) {
			accounts = append(accounts, r.account)
		}
	}
	rows, err := tx.Query(ctx, `SELECT l.account_id, l.fingerprint, l.amount::text, l.currency, EXISTS (SELECT FROM allocation a
		  WHERE a.space_id = l.space_id AND a.line_id = l.id)
		FROM bank_line l WHERE l.space_id = `+curSpace+` AND l.account_id = ANY($1)`, accounts)
	if err != nil {
		return nil, err
	}
	type print struct {
		account uuid.UUID
		text    string
	}
	linked := map[print]bool{}
	ranks := map[print][]string{} // by fingerprint without rank
	amounts := map[print]money.Money{}
	var p print
	var amount, currency string
	var has bool
	base := func(f string) string {
		if strings.HasPrefix(f, "row:") && strings.Count(f, ":") == 3 {
			return f[:strings.LastIndexByte(f, ':')]
		}
		return f
	}
	if _, err := pgx.ForEachRow(rows, []any{&p.account, &p.text, &amount, &currency, &has}, func() error {
		m, err := money.Parse(amount, currency)
		if err != nil {
			return err
		}
		linked[p], amounts[p] = has, m
		k := print{p.account, base(p.text)}
		ranks[k] = append(ranks[k], p.text)
		return nil
	}); err != nil {
		return nil, err
	}

	held = map[uuid.UUID]map[string]bool{}
	groups := map[print][]*importRow{}
	var order []print
	for _, r := range d.rows {
		if r.decision != "new" || r.acct == nil {
			continue
		}
		row := r.data.Row
		var b string
		switch {
		// The reference of a mapped CSV may repeat from one month to the next: only a bank's is stable.
		case row.Ref != "" && d.format != "csv":
			b = "ref:1:" + row.Ref
		case row.Key != "" && d.format != "csv":
			b = "row:1:" + row.Key
		default:
			sum := sha256.Sum256([]byte(rowDate(row) + "\x1f" + r.amount.String() + "\x1f" + labelKey(row.Text)))
			b = "row:1:" + hex.EncodeToString(sum[:])
		}
		// An unknown account is told apart by its key, so that ranks stay apart.
		k := print{r.account, b}
		if r.account == uuid.Nil() {
			k.text = r.data.Key + "\x00" + r.data.Currency + "\x00" + b
		}
		if _, ok := groups[k]; !ok {
			order = append(order, k)
		}
		groups[k] = append(groups[k], r)
	}
	for _, k := range order {
		list := groups[k]
		b := k.text[strings.LastIndexByte(k.text, 0)+1:]
		ranked := func(n int) string {
			if n == 1 && !(d.format == "csv") {
				return b
			}
			return b + ":" + strconv.Itoa(n)
		}
		mark := func(r *importRow, f string) {
			r.fingerprint, r.decision = f, "known"
			switch day := bookDate(r.data.Row); {
			case !linked[print{k.account, f}]:
				r.reason = "unlinked"
			// Two files may cut a day in two, and identical rows of each then pass for one.
			case d.format == "csv" && (day == r.acct.from || day == r.acct.to):
				r.reason = "edge_day"
			}
			if held[k.account] == nil {
				held[k.account] = map[string]bool{}
			}
			held[k.account][f] = true
		}
		var fresh []*importRow
		if strings.HasPrefix(b, "ref:") {
			n := 0
			for _, r := range list {
				// A reference held with another amount names another movement: it is not lost.
				for {
					n++
					held, ok := amounts[print{k.account, ranked(n)}]
					if !ok {
						r.fingerprint = ranked(n)
					} else if sameMoney(&held, r.amount) {
						mark(r, ranked(n))
					} else {
						continue
					}
					break
				}
			}
			continue
		}
		have := slices.Sorted(slices.Values(ranks[print{k.account, b}]))
		for i, r := range list {
			if i < len(have) {
				mark(r, have[i])
			} else {
				fresh = append(fresh, r)
			}
		}
		n := 1
		for _, r := range fresh {
			for slices.Contains(have, ranked(n)) {
				n++
			}
			r.fingerprint = ranked(n)
			n++
		}
	}
	return held, nil
}

// openings rejects the rows before the opening of their account, unless the file proves the balance
// of an earlier one: the opening then moves back.
func (d *importDraft) openings() {
	d.moves = nil
	for _, a := range d.accounts {
		if a.account == nil {
			continue
		}
		acct := d.editable[*a.account]
		var before []*importRow
		var sum *money.Money
		if a.opening != nil {
			sum = a.opening
		}
		for _, r := range d.rows {
			if r.acct != a || r.decision == "rejected" || r.decision == "ignored" || bookDate(r.data.Row) >= acct.openingDate {
				continue
			}
			before = append(before, r)
			if sum != nil {
				m, err := sum.Add(*r.amount)
				if err != nil {
					sum = nil
				} else {
					sum = &m
				}
			}
		}
		if len(before) == 0 || acct.closed {
			continue
		}
		if acct.holder && sum != nil && a.from != "" && a.from < acct.openingDate && sameMoney(sum, &acct.opening) &&
			!slices.ContainsFunc(d.moves, func(m openingMove) bool { return m.account == *a.account }) {
			d.moves = append(d.moves, openingMove{*a.account, *a.opening, a.from, acct.openingDate})
			continue
		}
		for _, r := range before {
			if r.decision == "new" {
				r.decision, r.reason = "rejected", "before_opening"
			}
		}
	}
}

type candidate struct {
	id, account           uuid.UUID
	amount, transferred   money.Money
	date, state, payee    string
	transfer              *uuid.UUID
	awaiting, simple      bool
	category              *uuid.UUID
	fingerprints, seconds []string
}

func (s *Service) candidates(ctx context.Context, tx pgx.Tx, d *importDraft) (list []*candidate, err error) {
	var from, to string
	for _, r := range d.rows {
		if r.decision == "new" {
			day := rowDate(r.data.Row)
			if from == "" || day < from {
				from = day
			}
			to = max(to, day)
		}
	}
	if from == "" {
		return nil, nil
	}
	var accounts []uuid.UUID
	for id, a := range d.editable {
		if !a.closed {
			accounts = append(accounts, id)
		}
	}
	rows, err := tx.Query(ctx, `SELECT o.id, o.account_id, o.currency, o.amount::text, o.op_date::text, o.state,
		  coalesce(p.name, ''), s.transfer, coalesce(s.transferred::text, '0'),
		  coalesce(s.transfer IS NOT NULL AND transfer_state(s.transfer) = 'awaiting', false), s.lines = 1 AND s.plain = 1,
		  s.category,
		  ARRAY(SELECT l.fingerprint FROM allocation a JOIN bank_line l ON (l.space_id, l.id) = (a.space_id, a.line_id)
		    WHERE a.space_id = o.space_id AND a.operation_id = o.id),
		  ARRAY(SELECT to_char(l.at, 'YYYY-MM-DD"T"HH24:MI:SS') FROM allocation a
		    JOIN bank_line l ON (l.space_id, l.id) = (a.space_id, a.line_id)
		    WHERE a.space_id = o.space_id AND a.operation_id = o.id AND l.at IS NOT NULL)
		FROM operation o
		LEFT JOIN payee p ON p.space_id = o.space_id AND p.id = o.payee_id
		CROSS JOIN LATERAL (SELECT count(*) AS lines, count(*) FILTER (WHERE kind = 'category') AS plain,
		    (array_agg(category_id))[1] AS category,
		    (array_agg(transfer_id) FILTER (WHERE kind = 'transfer'))[1] AS transfer,
		    (array_agg(amount) FILTER (WHERE kind = 'transfer'))[1] AS transferred
		  FROM split WHERE space_id = o.space_id AND operation_id = o.id) s
		WHERE o.space_id = `+curSpace+` AND o.account_id = ANY($1) AND o.state <> 'cancelled' AND o.statement_id IS NULL
		  AND o.op_date BETWEEN $2::text::date - 3 AND $3::text::date + 3
		ORDER BY o.op_date, o.id`, accounts, from, to)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (*candidate, error) {
		c := &candidate{}
		var currency, amount, transferred string
		err := row.Scan(&c.id, &c.account, &currency, &amount, &c.date, &c.state, &c.payee, &c.transfer, &transferred,
			&c.awaiting, &c.simple, &c.category, &c.fingerprints, &c.seconds)
		if err != nil {
			return nil, err
		}
		if c.amount, err = money.Parse(amount, currency); err != nil {
			return nil, err
		}
		c.transferred, err = money.Parse(transferred, currency)
		return c, err
	})
}

func (c *candidate) target(kind string) ImportTarget {
	return ImportTarget{Kind: kind, Operation: &c.id, Account: &c.account, Amount: c.amount, Date: c.date, Payee: c.payee,
		Category: c.category}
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

// link is step 4: an operation of the same account and amount, not linked, three days apart at most.
func link(d *importDraft, list []*candidate, held map[uuid.UUID]map[string]bool) (claimed map[uuid.UUID]bool) {
	claimed = map[uuid.UUID]bool{}
	for _, r := range d.rows {
		if r.decision != "new" || r.account == uuid.Nil() {
			continue
		}
		other := false
		for _, c := range list {
			if c.account != r.account || !sameMoney(&c.amount, r.amount) || days(c.date, rowDate(r.data.Row)) > 3 {
				continue
			}
			if len(c.fingerprints) == 0 {
				r.targets = append(r.targets, c.target("link"))
				claimed[c.id] = true
				continue
			}
			// The books hold a line for this amount and day, from another kind of source, that this
			// file does not name: it may be the same movement, which no fingerprint can tell.
			for _, f := range c.fingerprints {
				other = other || !held[r.account][f] && lineClass(f) != lineClass(r.fingerprint)
			}
		}
		switch {
		case len(r.targets) == 1:
			r.decision, r.reason = "link", "match"
		case len(r.targets) > 1:
			r.decision, r.reason = "check", "several"
		case other:
			r.decision, r.reason = "check", "other_source"
		}
	}
	shared(d.rows, "link")
	return claimed
}

// halves is step 5: the other side of a transfer or of an exchange, on another account.
func halves(d *importDraft, list []*candidate, claimed map[uuid.UUID]bool) {
	var asked []*importRow
	for _, r := range d.rows {
		row := r.data.Row
		if r.decision != "new" || r.account == uuid.Nil() || len(row.Parts) > 0 || r.moved.Amount.IsZero() {
			continue
		}
		opposite := r.moved.Neg()
		var incomplete, plain []*candidate
		for _, c := range list {
			if c.account == r.account || claimed[c.id] || c.state != "posted" || days(c.date, rowDate(row)) > 3 {
				continue
			}
			switch {
			case row.Kind == "exchange":
				if c.awaiting && row.At != "" && slices.Contains(c.seconds, row.At) && c.amount.Currency != opposite.Currency &&
					c.transferred.Amount.Sign() == opposite.Amount.Sign() {
					incomplete = append(incomplete, c)
				}
			case c.awaiting && sameMoney(&c.transferred, &opposite):
				incomplete = append(incomplete, c)
			case c.simple && sameMoney(&c.amount, &opposite):
				plain = append(plain, c)
			}
		}
		found, reason := incomplete, "other_half"
		if len(found) == 0 && r.known == nil {
			found, reason = plain, "same_amount"
		}
		for _, c := range found {
			r.targets = append(r.targets, c.target("transfer"))
		}
		switch {
		case len(found) == 0:
			continue
		case len(found) > 1:
			r.decision, r.reason = "check", "several_halves"
		case reason == "same_amount":
			r.decision, r.reason = "check", reason
		default:
			r.reason = reason
		}
		asked = append(asked, r)
	}
	shared(asked, "transfer")

	// Both halves in the file: rows that the bank marks, one and only one for each other.
	fits := func(a, b *importRow) bool {
		x, y := a.data.Row, b.data.Row
		if a.account == b.account || x.Kind != y.Kind || a.moved.Amount.Sign()*b.moved.Amount.Sign() >= 0 {
			return false
		}
		if x.Kind == "exchange" {
			return x.At != "" && x.At == y.At && a.moved.Currency != b.moved.Currency
		}
		opposite := b.moved.Neg()
		return sameMoney(a.moved, &opposite) && days(rowDate(x), rowDate(y)) <= 3
	}
	var free []*importRow
	for _, r := range d.rows {
		if r.decision == "new" && r.account != uuid.Nil() && r.data.Row.Kind != "" && len(r.targets) == 0 &&
			!r.moved.Amount.IsZero() {
			free = append(free, r)
		}
	}
	only := func(a *importRow) (found *importRow) {
		for _, b := range free {
			if fits(a, b) {
				if found != nil {
					return nil
				}
				found = b
			}
		}
		return found
	}
	for _, a := range free {
		if b := only(a); b != nil && only(b) == a {
			a.pair, a.reason = b, "other_half"
			p := b.position
			a.targets = []ImportTarget{{Kind: "transfer", Position: &p, Account: &b.account, Amount: *b.amount,
				Date: rowDate(b.data.Row), Payee: b.data.Row.Payee}}
		}
	}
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
	if !r.open() || n > 1 || !has("link", c.Link) || !has("transfer", c.Transfer) {
		r.refused = true
		return
	}
	r.choice = c
}

// propose fills the payee and the category: the choice, else the CSV's when the family has one of
// that name, else the last one used for the payee, else what the known names and words say.
func (d *importDraft) propose(r *importRow, used map[string]uuid.UUID) {
	row := r.data.Row
	sense := senseOf(*r.amount)
	if id, ok := used[strings.ToLower(r.payee)]; ok {
		r.category = &id
	}
	if row.Category != "" {
		want := labelKey(row.Category)
		for id, c := range d.categories {
			if labelKey(c.Name) == want {
				r.category = &id
			}
		}
	}
	if r.category == nil {
		r.category = r.known
	}
	if c := r.given; c != nil && c.Category.Present {
		r.category = c.Category.Value
		if r.category != nil {
			if _, ok := d.categories[*r.category]; !ok {
				r.category = nil
			}
		}
	}
	r.refund = r.category != nil && sense == "income" && d.categories[*r.category].Sense == "expense"
}

func (d *importDraft) guess(text, payee string, m money.Money) *uuid.UUID {
	if id := guessKnown(d.rules, text, senseOf(m)); id != nil {
		return id
	}
	return guessKnown(d.rules, payee, senseOf(m))
}

// usedFor is the category of the last operation of each payee, by name in lower case, when that one had
// a single line, as SuggestPayees sees it.
func (s *Service) usedFor(ctx context.Context, tx pgx.Tx, payees []string) (map[string]uuid.UUID, error) {
	rows, err := tx.Query(ctx, `SELECT u.key, l.category_id
		FROM (SELECT lower(p.name) AS key, (array_agg(o.id ORDER BY o.op_date DESC, o.id DESC))[1] AS last
		  FROM payee p JOIN operation o ON o.space_id = p.space_id AND o.payee_id = p.id
		  WHERE p.space_id = `+curSpace+` AND o.state <> 'cancelled' AND lower(p.name) = ANY($1)`+s.readable("o")+`
		  GROUP BY lower(p.name)) u
		CROSS JOIN LATERAL (SELECT count(*) AS n, (array_agg(category_id))[1] AS category_id
		  FROM split WHERE space_id = `+curSpace+` AND operation_id = u.last) l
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
	var payees []string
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
		if r.payee != "" {
			payees = append(payees, strings.ToLower(r.payee))
		}
	}
	held, err := s.fingerprints(ctx, tx, d)
	if err != nil {
		return nil, err
	}
	// A closed account takes nothing.
	for _, r := range d.rows {
		if r.decision == "new" && r.account != uuid.Nil() && d.editable[r.account].closed {
			r.decision, r.reason = "rejected", "account_closed"
		}
	}
	d.openings()
	list, err := s.candidates(ctx, tx, d)
	if err != nil {
		return nil, err
	}
	halves(d, list, link(d, list, held))
	used, err := s.usedFor(ctx, tx, payees)
	if err != nil {
		return nil, err
	}
	for _, r := range d.rows {
		r.fits()
		if r.open() {
			d.propose(r, used)
		}
	}
	return d, nil
}

// suggest is the account to create for a key that nothing matches.
func (d *importDraft) suggest(a *importAccount) *AccountSuggestion {
	out := &AccountSuggestion{Name: a.name, Type: "current", OpeningDate: a.from}
	switch {
	case d.format == "viseca":
		out.Type = "card"
	case d.format == "revolut" && (strings.Contains(a.key, ":savings:") || strings.Contains(a.key, ":deposit:")):
		out.Type = "savings"
	}
	if out.Name == "" {
		switch d.format {
		case "revolut", "viseca":
			out.Name = strings.ToUpper(d.format[:1]) + d.format[1:] + " " + a.currency
		default:
			out.Name = strings.TrimSpace(a.currency + " " + last4(a.key))
		}
	}
	if a.opening != nil {
		out.OpeningBalance = *a.opening
	} else {
		out.OpeningBalance, _ = money.Parse("0", a.currency)
	}
	return out
}

// digest names what was shown: the decisions, what they act on, and the answers.
func (d *importDraft) digest() string {
	h := sha256.New()
	w := json.NewEncoder(h)
	for _, a := range d.accounts {
		_ = w.Encode([]any{a.key, a.currency, a.account})
	}
	for _, r := range d.rows {
		var targets []any
		for _, t := range r.targets {
			targets = append(targets, []any{t.Kind, t.Operation, t.Position})
		}
		_ = w.Encode([]any{r.position, r.decision, r.reason, targets, r.choice})
	}
	for _, m := range d.moves {
		_ = w.Encode([]any{m.account, m.date, m.oldDate, m.balance.String()})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (d *importDraft) preview() Preview {
	p := Preview{ID: d.id, FileName: d.fileName, Format: d.format, Digest: d.digest(), Counts: map[string]int{},
		Accounts: []PreviewAccount{}, Rows: []PreviewRow{}}
	for _, a := range d.accounts {
		out := PreviewAccount{Key: a.masked, Currency: a.currency, Name: a.name, From: a.from, To: a.to, Opening: a.opening,
			Closing: a.closing, Account: a.account}
		if a.account == nil {
			out.Suggested = d.suggest(a)
		}
		p.Accounts = append(p.Accounts, out)
	}
	for _, r := range d.rows {
		out := PreviewRow{Position: r.position, Currency: r.data.Currency, Amount: r.amount, Payee: r.payee,
			Decision: r.decision, Reason: r.reason, Category: r.category, Targets: r.targets, Choice: r.choice, Text: r.data.Raw}
		if r.acct != nil {
			out.Account = r.acct.masked
		}
		if row := r.data.Row; row != nil {
			out.OperatedOn, out.BookedOn, out.Text = row.OperatedOn, row.BookedOn, plainText(row.Text, 2000)
			if len(row.Parts) > 0 {
				out.Category = nil
			}
		}
		p.Counts[r.decision]++
		p.Rows = append(p.Rows, out)
	}
	return p
}

// save writes the decisions of the rows, for the list and for the history of the preview.
func (d *importDraft) save(ctx context.Context, tx pgx.Tx) error {
	type saved struct {
		Position int         `json:"position"`
		Account  *uuid.UUID  `json:"account_id"`
		Decision string      `json:"decision"`
		Reason   string      `json:"reason"`
		Targets  []uuid.UUID `json:"targets"`
	}
	list := make([]saved, len(d.rows))
	for i, r := range d.rows {
		x := saved{Position: r.position, Decision: r.decision, Reason: r.reason, Targets: []uuid.UUID{}}
		if r.account != uuid.Nil() {
			x.Account = &r.account
		}
		for _, t := range r.targets {
			if t.Operation != nil {
				x.Targets = append(x.Targets, *t.Operation)
			}
		}
		list[i] = x
	}
	if _, err := tx.Exec(ctx, `UPDATE import_row r SET account_id = x.account_id, decision = x.decision, reason = x.reason,
		  targets = x.targets
		FROM jsonb_to_recordset($2) x(position int, account_id uuid, decision text, reason text, targets uuid[])
		WHERE r.space_id = `+curSpace+` AND r.import_id = $1 AND r.position = x.position`, d.id, list); err != nil {
		return err
	}
	for _, a := range d.accounts {
		if _, err := tx.Exec(ctx, "UPDATE import_account SET account_id = $1 WHERE space_id = "+curSpace+
			" AND import_id = $2 AND key = $3 AND currency = $4", a.account, d.id, a.key, a.currency); err != nil {
			return err
		}
	}
	return nil
}
