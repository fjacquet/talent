package ledger

import (
	"context"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"
	"uuid"

	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// Import rules (IMP-9, reduced): « always file this text so ». A rule is its author's alone. It files
// the rows of their imports and, when they say so, the operations they may edit. It never writes an
// amount, a currency, an account or a date.

// ImportRule is one rule: conditions, then actions. Min and Max bound the amount without its sign.
type ImportRule struct {
	ID       uuid.UUID    `json:"id,omitzero"`
	Text     string       `json:"text"`
	Sense    string       `json:"sense"`
	Min      *money.Money `json:"min,omitempty"`
	Max      *money.Money `json:"max,omitempty"`
	Account  *uuid.UUID   `json:"account_id,omitempty"`
	Payee    string       `json:"payee,omitempty"`
	Category *uuid.UUID   `json:"category_id,omitempty"`
	Excluded bool         `json:"excluded,omitempty"`
}

// Filing is what a rule may set on an operation.
type Filing struct {
	Payee    string     `json:"payee,omitempty"`
	Category *uuid.UUID `json:"category_id,omitempty"`
	Excluded bool       `json:"excluded,omitempty"`
}

// RuleChange is an operation that a rule would change.
type RuleChange struct {
	ID      uuid.UUID   `json:"id"`
	Account uuid.UUID   `json:"account_id"`
	Date    Date        `json:"date"`
	Amount  money.Money `json:"amount"`
	Before  Filing      `json:"before"`
	After   Filing      `json:"after"`
}

// RulePreview is what saving a rule would change: how many operations, and the latest of them.
type RulePreview struct {
	Count      int          `json:"count"`
	Operations []RuleChange `json:"operations"`
}

// SavedRule is a rule as stored, and the operations that were changed with it.
type SavedRule struct {
	Rule    ImportRule `json:"rule"`
	Changed int        `json:"changed"`
}

const (
	maxRules   = 200
	maxRuled   = 5000
	shownRuled = 100
)

func (r *ImportRule) check() error {
	r.Text = strings.TrimSpace(r.Text)
	if n := utf8.RuneCountInString(labelKey(r.Text)); !searchable(r.Text) || n < 2 || utf8.RuneCountInString(r.Text) > maxLabel {
		return invalid("text")
	}
	if r.Sense != "expense" && r.Sense != "income" {
		return invalid("sense")
	}
	for field, m := range map[string]*money.Money{"min": r.Min, "max": r.Max} {
		if m != nil && m.Amount.Sign() < 0 {
			return invalid(field)
		}
	}
	if r.Min != nil && r.Max != nil && (r.Min.Currency != r.Max.Currency || r.Min.Amount.Cmp(&r.Max.Amount) > 0) {
		return invalid("max")
	}
	var err error
	if r.Payee, err = cleanPayee(r.Payee); err != nil {
		return err
	}
	if r.Payee == "" && r.Category == nil && !r.Excluded {
		return invalid("category_id")
	}
	return nil
}

func (r *ImportRule) bounds() (low, high *string, currency *string) {
	for _, x := range []struct {
		m   *money.Money
		dst **string
	}{{r.Min, &low}, {r.Max, &high}} {
		if x.m != nil {
			v := x.m.String()
			*x.dst, currency = &v, &x.m.Currency
		}
	}
	return low, high, currency
}

// matches says whether the conditions hold: one of texts, as labelKey writes it, contains the text of the
// rule, and the amount and account are those asked.
func (r *ImportRule) matches(account uuid.UUID, amount money.Money, texts ...string) bool {
	if senseOf(amount) != r.Sense || r.Account != nil && *r.Account != account {
		return false
	}
	figure := amount.Amount
	figure.Abs(&figure)
	for _, m := range []*money.Money{r.Min, r.Max} {
		if m != nil && m.Currency != amount.Currency {
			return false
		}
	}
	if r.Min != nil && figure.Cmp(&r.Min.Amount) < 0 || r.Max != nil && figure.Cmp(&r.Max.Amount) > 0 {
		return false
	}
	key := labelKey(r.Text)
	return slices.ContainsFunc(texts, func(t string) bool { return strings.Contains(labelKey(t), key) })
}

// rules are those of the caller, the one that wins first: the most conditions, then the newest.
func rules(ctx context.Context, tx pgx.Tx) ([]ImportRule, error) {
	rows, err := tx.Query(ctx, `SELECT id, text, sense, coalesce(min_amount::text, ''), coalesce(max_amount::text, ''),
		coalesce(currency, ''), account_id, payee, category_id, excluded
		FROM import_rule WHERE space_id = `+curSpace+` AND owner_id = `+curUser+`
		ORDER BY num_nonnulls(account_id, min_amount, max_amount) DESC, created_at DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	out := []ImportRule{}
	var r ImportRule
	var low, high, currency string
	_, err = pgx.ForEachRow(rows, []any{&r.ID, &r.Text, &r.Sense, &low, &high, &currency, &r.Account, &r.Payee, &r.Category, &r.Excluded}, func() error {
		x := r
		for text, dst := range map[string]**money.Money{low: &x.Min, high: &x.Max} {
			if text != "" {
				m, err := money.Parse(text, currency)
				if err != nil {
					return err
				}
				*dst = &m
			}
		}
		out = append(out, x)
		return nil
	})
	return out, err
}

// ImportRules lists the rules of the caller.
func (s *Service) ImportRules(ctx context.Context, who store.Who) (list []ImportRule, err error) {
	err = s.read(ctx, who, func(tx pgx.Tx) error {
		if err := isMember(ctx, tx); err != nil {
			return err
		}
		list, err = rules(ctx, tx)
		return err
	})
	return list, err
}

func isMember(ctx context.Context, tx pgx.Tx) error {
	var member bool
	if err := tx.QueryRow(ctx, "SELECT is_member()").Scan(&member); err != nil {
		return err
	}
	if !member {
		return ErrNotFound
	}
	return nil
}

// allowed checks what a rule names: an account the caller may edit, a category of the right side.
func (s *Service) allowed(ctx context.Context, tx pgx.Tx, r ImportRule) (category Category, err error) {
	if r.Account != nil {
		if err := s.require(ctx, tx, *r.Account, LevelEdit); err != nil {
			return category, err
		}
	}
	if r.Category == nil {
		return category, nil
	}
	rows, err := tx.Query(ctx, selectCategories+" AND id = $1", *r.Category)
	if err != nil {
		return category, err
	}
	category, err = pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Category])
	// Another family's or a gone one: the same answer as for none.
	if errors.Is(err, pgx.ErrNoRows) {
		return category, ErrNotFound
	}
	// An income category takes no expense; an expense category takes an income, as a refund.
	if err == nil && r.Sense == "expense" && category.Sense == "income" {
		return category, invalid("category_id")
	}
	return category, err
}

// filed are the operations that r would change, as they are and as they would be. Those are plain ones,
// with one category line, on an open account the caller edits, and not locked. Of a rule there already,
// id, those a person filed by hand after it was made are left as they are.
func (s *Service) filed(ctx context.Context, tx pgx.Tx, id uuid.UUID, r ImportRule, category Category) (old, next []*Operation, err error) {
	editable, err := s.editableAccounts(ctx, tx)
	if err != nil {
		return nil, nil, err
	}
	var accounts []uuid.UUID
	for account, a := range editable {
		if !a.closed && (r.Account == nil || *r.Account == account) {
			accounts = append(accounts, account)
		}
	}
	sign := 1
	if r.Sense == "expense" {
		sign = -1
	}
	// What a change in the history says of the filing.
	const said = `jsonb_build_array(lower(c.%[1]s ->> 'payee'), jsonb_path_query_array(c.%[1]s, '$.splits[*].category_id'),
		jsonb_path_query_array(c.%[1]s, '$.splits[*].excluded'))`
	rows, err := tx.Query(ctx, `SELECT o.id
		FROM operation o
		WHERE o.space_id = `+curSpace+` AND o.account_id = ANY($1) AND o.state <> 'cancelled' AND o.statement_id IS NULL
		  AND sign(o.amount) = $2
		  AND (SELECT count(*) = 1 AND bool_and(kind = 'category') FROM split WHERE space_id = o.space_id AND operation_id = o.id)
		  AND NOT EXISTS (SELECT FROM trade t WHERE t.space_id = o.space_id AND t.operation_id = o.id)
		  AND NOT EXISTS (SELECT FROM import_rule m JOIN change_log c ON c.space_id = m.space_id AND c.seq > m.since
		    WHERE m.space_id = o.space_id AND m.id = $3 AND c.object = 'operation' AND c.object_id = o.id
		    AND NOT EXISTS (SELECT FROM import_rule w WHERE w.space_id = c.space_id AND c.seq = ANY(w.applied))
		    AND (c.action IN ('update', 'undo') AND `+strings.ReplaceAll(said, "%[1]s", "before")+` <> `+
		strings.ReplaceAll(said, "%[1]s", "after")+`
		      OR c.action = 'create' AND jsonb_path_exists(c.after, '$.splits[*].category_id ? (@ != null)')
		        AND NOT EXISTS (SELECT FROM import i WHERE i.space_id = c.space_id AND i.seq = c.seq)))
		ORDER BY o.op_date DESC, o.id DESC`, accounts, sign, id)
	if err != nil {
		return nil, nil, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, nil, err
	}
	ops, err := s.operations(ctx, tx, ids)
	if err != nil {
		return nil, nil, err
	}
	bank := map[uuid.UUID][]string{}
	rows, err = tx.Query(ctx, `SELECT a.operation_id, l.text, coalesce(l.payee, '') FROM allocation a
		JOIN bank_line l ON (l.space_id, l.id) = (a.space_id, a.line_id)
		WHERE a.space_id = `+curSpace+` AND a.operation_id = ANY($1)`, ids)
	if err != nil {
		return nil, nil, err
	}
	var one uuid.UUID
	var text, payee string
	if _, err := pgx.ForEachRow(rows, []any{&one, &text, &payee}, func() error {
		bank[one] = append(bank[one], text, payee)
		return nil
	}); err != nil {
		return nil, nil, err
	}
	byID := map[uuid.UUID]*Operation{}
	for i := range ops {
		byID[ops[i].ID] = &ops[i]
	}
	for _, x := range ids {
		cur := byID[x]
		if cur == nil || !r.matches(cur.Account, cur.Amount, append(bank[x], cur.Payee)...) {
			continue
		}
		o := *cur
		o.Version++
		o.Splits = slices.Clone(cur.Splits)
		l := &o.Splits[0]
		if r.Category != nil {
			l.Category, l.Refund = r.Category, r.Sense == "income" && category.Sense == "expense"
		}
		l.Excluded = l.Excluded || r.Excluded
		if r.Payee != "" && !strings.EqualFold(r.Payee, cur.Payee) {
			o.PayeeID, o.Payee = nil, r.Payee
		}
		if o.Payee == cur.Payee && sameLines(o.Splits, cur.Splits) {
			continue
		}
		old, next = append(old, cur), append(next, &o)
	}
	return old, next, nil
}

func filing(o *Operation) Filing {
	return Filing{Payee: o.Payee, Category: o.Splits[0].Category, Excluded: o.Splits[0].Excluded}
}

// PreviewImportRule says what saving r would change. id is that of the rule being changed, or nil.
func (s *Service) PreviewImportRule(ctx context.Context, who store.Who, id uuid.UUID, r ImportRule) (out RulePreview, err error) {
	out.Operations = []RuleChange{}
	if err := r.check(); err != nil {
		return out, err
	}
	err = s.read(ctx, who, func(tx pgx.Tx) error {
		if err := isMember(ctx, tx); err != nil {
			return err
		}
		category, err := s.allowed(ctx, tx, r)
		if err != nil {
			return err
		}
		old, next, err := s.filed(ctx, tx, id, r, category)
		if err != nil {
			return err
		}
		out.Count = len(old)
		for i, o := range old[:min(len(old), shownRuled)] {
			out.Operations = append(out.Operations, RuleChange{o.ID, o.Account, o.effective(), o.Amount, filing(o), filing(next[i])})
		}
		return nil
	})
	return out, err
}

// SaveImportRule makes a rule, id nil, or changes one of the caller's, and with apply changes the
// operations it matches: one action, which its author can take back.
func (s *Service) SaveImportRule(ctx context.Context, who store.Who, id uuid.UUID, r ImportRule, apply bool) (out SavedRule, err error) {
	if err := r.check(); err != nil {
		return out, err
	}
	err = s.write(ctx, who, func(tx pgx.Tx, seq int64) error {
		category, err := s.allowed(ctx, tx, r)
		if err != nil {
			return err
		}
		low, high, currency := r.bounds()
		args := []any{r.Text, r.Sense, low, high, currency, r.Account, r.Payee, r.Category, r.Excluded}
		if id == uuid.Nil() {
			var count int
			if err := tx.QueryRow(ctx, "SELECT count(*) FROM import_rule WHERE space_id = "+curSpace).Scan(&count); err != nil {
				return err
			}
			if count >= maxRules {
				return &ErrRule{Code: "too_many_rules"}
			}
			r.ID = uuid.NewV7()
			if _, err := tx.Exec(ctx, `INSERT INTO import_rule (space_id, id, owner_id, text, sense, min_amount, max_amount,
				currency, account_id, payee, category_id, excluded, since)
				VALUES (`+curSpace+`, $10, `+curUser+`, $1, $2, $3::text::numeric, $4::text::numeric, $5, $6, $7, $8, $9, $11)`,
				append(args, r.ID, seq)...); err != nil {
				return err
			}
		} else {
			r.ID = id
			tag, err := tx.Exec(ctx, `UPDATE import_rule SET text = $1, sense = $2, min_amount = $3::text::numeric,
				max_amount = $4::text::numeric, currency = $5, account_id = $6, payee = $7, category_id = $8, excluded = $9
				WHERE space_id = `+curSpace+` AND id = $10`, append(args, id)...)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 {
				return ErrNotFound
			}
		}
		out = SavedRule{Rule: r}
		if !apply {
			return nil
		}
		old, next, err := s.filed(ctx, tx, id, r, category)
		if err != nil || len(old) == 0 {
			return err
		}
		if len(old) > maxRuled {
			return &ErrRule{Code: "too_large"}
		}
		if err := patient(ctx, tx); err != nil {
			return err
		}
		for i, o := range next {
			if o.Payee != old[i].Payee {
				if o.PayeeID, o.Payee, err = resolvePayee(ctx, tx, o.Payee); err != nil {
					return err
				}
			}
			if err := s.apply(ctx, tx, seq, "update", old[i], o, 0); err != nil {
				return err
			}
		}
		out.Changed = len(next)
		_, err = tx.Exec(ctx, "UPDATE import_rule SET applied = applied || $2::bigint WHERE space_id = "+curSpace+" AND id = $1", r.ID, seq)
		return err
	})
	return out, err
}

// DeleteImportRule forgets a rule of the caller. What it filed stays.
func (s *Service) DeleteImportRule(ctx context.Context, who store.Who, id uuid.UUID) error {
	return s.write(ctx, who, func(tx pgx.Tx, _ int64) error {
		tag, err := tx.Exec(ctx, "DELETE FROM import_rule WHERE space_id = "+curSpace+" AND id = $1", id)
		if err == nil && tag.RowsAffected() != 1 {
			return ErrNotFound
		}
		return err
	})
}
