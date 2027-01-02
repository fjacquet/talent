package imports

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"uuid"

	"github.com/fjacquet/go-bankfiles/payee"
	"github.com/fjacquet/go-bankfiles/statement"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// Taking over the history of another application (private/docs/design/allocations.md, mode reprise).
// Its export is imported first, as entries that no bank line holds; the statements link to them after.

// The categories of a history file.

type plannedCategory struct {
	PreviewCategory
	in, out bool // the signs of its amounts, for the sense of a new one
}

// loadCategories reads what the preview says of the categories of the file, and what past imports of
// the caller said.
func (d *importDraft) loadCategories(ctx context.Context, tx pgx.Tx, mapping []byte) error {
	var saved savedMapping
	if len(mapping) > 0 {
		if err := json.Unmarshal(mapping, &saved); err != nil {
			return err
		}
	}
	d.history = saved.Mapping != nil && saved.Mapping.History
	if !d.history {
		return nil
	}
	d.chosen, d.remembered = saved.Categories, map[string]*uuid.UUID{}
	rows, err := tx.Query(ctx, `SELECT mapping->'categories' FROM import WHERE space_id = `+base.CurSpace+` AND author = `+base.CurUser+`
		AND state = 'done' AND mapping ? 'categories' ORDER BY done_at, id`)
	if err != nil {
		return err
	}
	var said []byte
	_, err = pgx.ForEachRow(rows, []any{&said}, func() error {
		// The latest wins.
		return json.Unmarshal(said, &d.remembered)
	})
	return err
}

// category is what a name of the file stands for: what was said of it, here or before, else the
// category of that name, else a new one.
func (d *importDraft) category(name string) *plannedCategory {
	key := cmp.Or(payee.Key(name), name)
	if p, ok := d.plan[key]; ok {
		return p
	}
	p := &plannedCategory{PreviewCategory: PreviewCategory{Name: name}}
	d.plan[key] = p
	for _, said := range []map[string]*uuid.UUID{d.chosen, d.remembered} {
		id, ok := said[key]
		if !ok {
			continue
		}
		// One that was deleted since counts as not said.
		if id == nil {
			return p
		}
		if _, ok := d.categories[*id]; ok {
			p.Category = id
			return p
		}
	}
	for _, c := range d.ordered {
		if payee.Key(c.Name) == key {
			p.Category = &c.ID
			return p
		}
	}
	// Or, of a starting category, its name in another language, which the screen may show.
	for _, c := range d.ordered {
		for _, language := range terms.Languages {
			if payee.Key(c.Names[language]) == key {
				p.Category = &c.ID
				return p
			}
		}
	}
	p.New = true
	return p
}

// planned counts a line written under name, and gives its category: nil for none, and for one that the
// commit will make.
func (d *importDraft) planned(name string, m money.Money) *uuid.UUID {
	if name = plainText(name, 100); name == "" {
		return nil
	}
	p := d.category(name)
	p.Rows++
	p.in = p.in || m.Amount.Sign() > 0
	p.out = p.out || m.Amount.Sign() < 0
	return p.Category
}

// planCategories gives the rows of a history file the categories the file names, and no other.
func (d *importDraft) planCategories() {
	d.plan = map[string]*plannedCategory{}
	for _, r := range d.rows {
		if !r.open() || r.pair != nil || r.choice != nil && r.choice.Ignore {
			continue
		}
		if _, chosen := d.chosenCategory(r.choice); chosen {
			continue
		}
		if r.parted() > 0 {
			for _, p := range r.data.Row.Parts {
				d.planned(p.Category, *amountOf(p.Amount, r.amount.Currency))
			}
			continue
		}
		r.category = d.planned(r.data.Row.Category, *r.amount)
		r.refund = r.category != nil && r.amount.Amount.Sign() > 0 && d.categories[*r.category].Sense == "expense"
	}
}

// partCategory is the category of one part of a split of a history file.
func (d *importDraft) partCategory(p statement.Part) *uuid.UUID {
	name := plainText(p.Category, 100)
	if name == "" {
		return nil
	}
	return d.category(name).Category
}

func (d *importDraft) previewCategories() (out []PreviewCategory) {
	for _, p := range d.plan {
		if p.Rows > 0 {
			out = append(out, p.PreviewCategory)
		}
	}
	slices.SortFunc(out, func(a, b PreviewCategory) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// sayCategories keeps in the preview what the caller says of the categories of the file.
func (d *importDraft) sayCategories(ctx context.Context, tx pgx.Tx, choices []CategoryChoice) error {
	said := maps.Clone(d.chosen)
	if said == nil {
		said = map[string]*uuid.UUID{}
	}
	for _, c := range choices {
		key := cmp.Or(payee.Key(c.Name), c.Name)
		if p, ok := d.plan[key]; !ok || p.Rows == 0 {
			return base.Invalid("categories")
		}
		if !c.Category.Present {
			delete(said, key)
			continue
		}
		if id := c.Category.Value; id != nil {
			if _, ok := d.categories[*id]; !ok {
				return base.Invalid("category_id")
			}
		}
		said[key] = c.Category.Value
	}
	return saveCategories(ctx, tx, d.id, said)
}

func saveCategories(ctx context.Context, tx pgx.Tx, id uuid.UUID, said map[string]*uuid.UUID) error {
	_, err := tx.Exec(ctx, "UPDATE import SET mapping = jsonb_set(mapping, '{categories}', $2) WHERE space_id = "+base.CurSpace+
		" AND id = $1", id, said)
	return err
}

// makeCategories makes the new categories of the file, gives them to their rows, and remembers for the
// next file what each name stood for.
func (d *importDraft) makeCategories(ctx context.Context, tx pgx.Tx, seq int64) error {
	said := map[string]*uuid.UUID{}
	maps.Copy(said, d.chosen)
	for _, key := range slices.Sorted(maps.Keys(d.plan)) {
		p := d.plan[key]
		if p.Rows == 0 {
			continue
		}
		if p.New {
			c := names.Category{ID: uuid.NewV7(), Name: p.Name, Sense: "both", Icon: names.Icons[0], Color: names.Colors[0]}
			switch {
			case !p.in:
				c.Sense = "expense"
			case !p.out:
				c.Sense = "income"
			}
			if err := names.AddCategoryTx(ctx, tx, seq, c); err != nil {
				return err
			}
			d.categories[c.ID], p.Category = c, &c.ID
		}
		said[key] = p.Category
	}
	for _, r := range d.rows {
		if _, chosen := d.chosenCategory(r.choice); !chosen && r.open() && r.parted() == 0 && r.data.Row.Category != "" {
			r.category = d.partCategory(statement.Part{Category: r.data.Row.Category})
		}
	}
	return saveCategories(ctx, tx, d.id, said)
}

// inBooks asks about the rows of a history that the books may hold already: an operation of the same
// account and amount on the same day, or a few days apart when the bank dated it. Every row near one
// is asked: handing each operation to one row would let the order of the file decide which is added
// without a word.
func inBooks(d *importDraft, list []*candidate) {
	same := map[amountKey][]*candidate{}
	for _, c := range list {
		if !d.claimed[c.id] {
			k := amountKey{account: c.account, amount: c.amount.String()}
			same[k] = append(same[k], c)
		}
	}
	for _, r := range d.rows {
		if r.decision != "new" || r.account == uuid.Nil() {
			continue
		}
		for _, c := range same[amountKey{account: r.account, amount: r.amount.String()}] {
			if c.day == r.day || len(c.fingerprints) > 0 && base.Apart(c.day, r.day) <= 3 {
				r.decision, r.reason = "check", "in_books"
				// Shown with the question, never a choice: all of them, so that one's own is among them.
				r.targets = append(r.targets, c.target("same"))
			}
		}
	}
}

// historyPairs is step 5 for a history: the two sides of a transfer are two rows of the file, of
// opposite amounts on two accounts, on the same day, that no category tells apart, and one each.
func historyPairs(d *importDraft) {
	type side struct {
		day                        int
		currency, amount, category string
	}
	groups := map[side][]*importRow{}
	of := func(r *importRow, m money.Money) side {
		return side{r.day, m.Currency, m.String(), payee.Key(r.data.Row.Category)}
	}
	var free []*importRow
	for _, r := range d.rows {
		if (r.decision == "new" || r.decision == "check") && r.account != uuid.Nil() && len(r.data.Row.Parts) == 0 {
			free = append(free, r)
			groups[of(r, *r.moved)] = append(groups[of(r, *r.moved)], r)
		}
	}
	for _, a := range free {
		if a.pair != nil || a.moved.Amount.Sign() >= 0 {
			continue
		}
		outs, ins := groups[of(a, *a.moved)], groups[of(a, a.moved.Neg())]
		if len(outs) != 1 || len(ins) != 1 || ins[0].account == a.account {
			continue
		}
		b := ins[0]
		// Each side stays one side of a transfer: written without the other, it awaits it.
		a.data.Row.Kind, b.data.Row.Kind = "transfer", "transfer"
		for _, x := range [][2]*importRow{{a, b}, {b, a}} {
			from, to := x[0], x[1]
			p := to.position
			from.pair = to
			// One that is asked keeps its question; the answer « add it » leaves the pair whole.
			if from.kept = from.decision == "check"; !from.kept {
				from.reason = "other_half"
			}
			from.targets = append(from.targets, ImportTarget{Kind: "transfer", Position: &p, Account: &to.account,
				Amount: *to.amount, Date: rowDate(to.data.Row), Payee: to.data.Row.Payee})
		}
	}
}

// lots links the rows of one account and amount to its unlinked entries. A run with as many rows as
// entries is linked whole, in the order of the dates; else rows and entries of equal dates, when there
// are as many on each side, then the runs that are left and have as many. What is left undecided is
// asked.
func lots(rows []*importRow, entries []*candidate, claimed map[uuid.UUID]bool) {
	slices.SortStableFunc(rows, func(a, b *importRow) int { return a.day - b.day })
	slices.SortStableFunc(entries, func(a, b *candidate) int {
		return cmp.Or(a.day-b.day, bytes.Compare(a.id[:], b.id[:]))
	})
	link := func(r *importRow, c *candidate) {
		r.decision, r.reason, r.targets = "link", "match", []ImportTarget{c.target("link")}
		claimed[c.id] = true
	}
	left := func() {
		rows = slices.DeleteFunc(slices.Clone(rows), func(r *importRow) bool { return r.decision == "link" })
		entries = slices.DeleteFunc(slices.Clone(entries), func(c *candidate) bool { return claimed[c.id] })
	}
	// whole links the runs that have as many on each side, and gives the others to rest.
	whole := func(rest func(group []*importRow, others []*candidate)) {
		runs(rows, entries, func(group []*importRow, others []*candidate) {
			asMany := len(group) == len(others)
			for k := 0; asMany && k < len(group); k++ {
				asMany = base.Apart(group[k].day, others[k].day) <= 3
			}
			if !asMany {
				rest(group, others)
				return
			}
			for k, r := range group {
				link(r, others[k])
			}
		})
		left()
	}
	whole(func([]*importRow, []*candidate) {})
	byDay := map[int][]*candidate{}
	for _, c := range entries {
		byDay[c.day] = append(byDay[c.day], c)
	}
	ofDay := map[int][]*importRow{}
	for _, r := range rows {
		ofDay[r.day] = append(ofDay[r.day], r)
	}
	for day, list := range ofDay {
		if len(byDay[day]) != len(list) {
			continue
		}
		for i, r := range list {
			link(r, byDay[day][i])
		}
	}
	left()
	whole(func(group []*importRow, others []*candidate) {
		for _, r := range group {
			for _, c := range others {
				if base.Apart(r.day, c.day) <= 3 {
					r.targets = append(r.targets, c.target("link"))
					claimed[c.id] = true
				}
			}
			if len(r.targets) > 0 {
				r.decision, r.reason = "check", "several"
			}
		}
	})
}

// runs cuts rows and entries, both by date, into the runs that reach each other within three days.
func runs(rows []*importRow, entries []*candidate, do func([]*importRow, []*candidate)) {
	for i, j := 0, 0; i < len(rows); {
		for j < len(entries) && entries[j].day < rows[i].day-3 {
			j++
		}
		endR, endE := i+1, j
		for {
			if endE < len(entries) && slices.ContainsFunc(rows[i:endR], func(r *importRow) bool { return base.Apart(r.day, entries[endE].day) <= 3 }) {
				endE++
			} else if endR < len(rows) && slices.ContainsFunc(entries[j:endE], func(c *candidate) bool { return base.Apart(rows[endR].day, c.day) <= 3 }) {
				endR++
			} else {
				break
			}
		}
		do(rows[i:endR], entries[j:endE])
		i, j = endR, endE
	}
}

// entry is what history_entry keeps of an operation that a history made.
type entry struct {
	Operation   uuid.UUID `json:"operation_id"`
	Account     uuid.UUID `json:"account_id"`
	Fingerprint string    `json:"fingerprint"`
}

func addEntries(ctx context.Context, tx pgx.Tx, id uuid.UUID, list []entry) error {
	_, err := tx.Exec(ctx, `INSERT INTO history_entry (space_id, operation_id, account_id, import_id, fingerprint)
		SELECT `+base.CurSpace+`, x.operation_id, x.account_id, $1, x.fingerprint
		FROM jsonb_to_recordset($2) x(operation_id uuid, account_id uuid, fingerprint text)`, id, list)
	return err
}

// The control of the history.

// HistoryAccount is the control of the history of one account, month by month.
type HistoryAccount struct {
	Account uuid.UUID      `json:"account_id"`
	Months  []HistoryMonth `json:"months"`
}

// HistoryMonth compares one month of an account with its statements. Missing: no statement says
// anything of it. Unmatched: entries of the history that no statement holds. Bank and Talent are the
// two balances at Date, the last end of a statement of the month, when the caller imported one.
type HistoryMonth struct {
	Month     string       `json:"month"`
	Missing   bool         `json:"missing"`
	Unmatched int          `json:"unmatched"`
	Date      string       `json:"date,omitempty"`
	Bank      *money.Money `json:"bank,omitempty"`
	Talent    *money.Money `json:"talent,omitempty"`
}

// HistoryCheck is the control of the accounts the caller reads that hold a history.
func (s *Service) HistoryCheck(ctx context.Context, who store.Who) (out []HistoryAccount, err error) {
	out = []HistoryAccount{}
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		// ponytail: the statement balances are those of the caller's own imports, which alone they see.
		rows, err := tx.Query(ctx, `WITH entries AS (
			  SELECT o.account_id, date_trunc('month', o.op_date)::date AS month, count(*) FILTER (WHERE NOT EXISTS (
			      SELECT FROM allocation a WHERE a.space_id = o.space_id AND a.operation_id = o.id)) AS unmatched
			  FROM history_entry h JOIN operation o ON o.space_id = h.space_id AND o.id = h.operation_id
			  WHERE o.space_id = `+base.CurSpace+` AND o.state <> 'cancelled'`+s.db.Readable("o")+`
			  GROUP BY o.account_id, 2),
			statements AS (
			  SELECT ia.account_id, ia.currency, ia.closing, ia.from_on, ia.to_on, i.done_at
			  FROM import_account ia JOIN import i ON i.space_id = ia.space_id AND i.id = ia.import_id
			  WHERE ia.space_id = `+base.CurSpace+` AND i.author = `+base.CurUser+` AND i.state = 'done' AND i.format <> 'csv'
			    AND ia.from_on IS NOT NULL AND ia.to_on IS NOT NULL),
			lines AS (
			  SELECT account_id, date_trunc('month', coalesce(booked_on, operated_on, value_on))::date AS month
			  FROM bank_line WHERE space_id = `+base.CurSpace+` GROUP BY 1, 2),
			spans AS (
			  SELECT account_id, min(first) AS first, max(last) AS last FROM (
			    SELECT account_id, month AS first, month AS last FROM entries
			    UNION ALL SELECT account_id, month, month FROM lines
			    UNION ALL SELECT account_id, date_trunc('month', from_on)::date, date_trunc('month', to_on)::date FROM statements) x
			  WHERE account_id IN (SELECT account_id FROM entries)
			  GROUP BY account_id)
			SELECT s.account_id, to_char(m, 'YYYY-MM'), coalesce(e.unmatched, 0),
			  l.month IS NULL AND NOT EXISTS (SELECT FROM statements t WHERE t.account_id = s.account_id
			    AND t.from_on < (m + interval '1 month') AND t.to_on >= m),
			  coalesce(c.to_on::text, ''), c.closing::text, c.currency,
			  CASE WHEN c.to_on IS NOT NULL THEN (p.opening_balance + coalesce((SELECT sum(o.amount) FROM operation o
			    WHERE o.space_id = p.space_id AND o.account_id = p.account_id AND o.state = 'posted'
			      AND o.book_date <= c.to_on), 0))::text END
			FROM spans s
			CROSS JOIN LATERAL generate_series(s.first, s.last, interval '1 month') m
			JOIN account_private p ON p.space_id = `+base.CurSpace+` AND p.account_id = s.account_id
			LEFT JOIN entries e ON e.account_id = s.account_id AND e.month = m::date
			LEFT JOIN lines l ON l.account_id = s.account_id AND l.month = m::date
			LEFT JOIN LATERAL (SELECT t.to_on, t.closing, t.currency FROM statements t
			  WHERE t.account_id = s.account_id AND t.closing IS NOT NULL AND date_trunc('month', t.to_on) = m
			  ORDER BY t.to_on DESC, t.done_at DESC LIMIT 1) c ON true
			ORDER BY s.account_id, m`)
		if err != nil {
			return err
		}
		var account uuid.UUID
		var m HistoryMonth
		var bank, currency, talent *string
		_, err = pgx.ForEachRow(rows, []any{&account, &m.Month, &m.Unmatched, &m.Missing, &m.Date, &bank, &currency, &talent}, func() error {
			x := m
			if bank != nil && talent != nil && currency != nil {
				b, err := money.Parse(*bank, *currency)
				if err != nil {
					return err
				}
				// A balance that no amount can hold is not compared.
				if t, err := money.Parse(*talent, *currency); err == nil {
					x.Bank, x.Talent = &b, &t
				}
			}
			if n := len(out); n == 0 || out[n-1].Account != account {
				out = append(out, HistoryAccount{Account: account})
			}
			out[len(out)-1].Months = append(out[len(out)-1].Months, x)
			return nil
		})
		return err
	})
	return out, err
}
