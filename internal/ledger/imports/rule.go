package imports

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"
	"uuid"

	"github.com/fjacquet/go-bankfiles/payee"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/terms"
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
	Date    terms.Date  `json:"date"`
	Amount  money.Money `json:"amount"`
	Before  Filing      `json:"before"`
	After   Filing      `json:"after"`
}

// RulePreview is what saving a rule would change: how many operations, and the latest of them.
type RulePreview struct {
	Count int `json:"count"`
	// TooMany: more than one save changes; the rule can then be kept for what comes alone.
	TooMany    bool         `json:"too_many,omitempty"`
	Operations []RuleChange `json:"operations"`
}

// SavedRule is a rule as stored, and the operations that were changed with it.
type SavedRule struct {
	Rule    ImportRule `json:"rule"`
	Changed int        `json:"changed"`
}

const (
	maxRules = 200
	// The undo of a change goes operation by operation: this many keep it to some seconds.
	maxRuled   = 1000
	shownRuled = 100
)

// Check verifies the conditions and the outcome of a rule.
func (r *ImportRule) Check() error {
	r.Text = strings.TrimSpace(r.Text)
	if n := utf8.RuneCountInString(payee.Key(r.Text)); !base.Searchable(r.Text) || n < 2 || utf8.RuneCountInString(r.Text) > base.MaxLabel {
		return base.Invalid("text")
	}
	if r.Sense != "expense" && r.Sense != "income" {
		return base.Invalid("sense")
	}
	for _, bound := range []struct {
		field string
		m     *money.Money
	}{{"min", r.Min}, {"max", r.Max}} {
		if bound.m != nil && bound.m.Amount.Sign() < 0 {
			return base.Invalid(bound.field)
		}
	}
	if r.Min != nil && r.Max != nil && (r.Min.Currency != r.Max.Currency || r.Min.Amount.Cmp(&r.Max.Amount) > 0) {
		return base.Invalid("max")
	}
	var err error
	if r.Payee, err = names.CleanPayee(r.Payee); err != nil {
		return err
	}
	if r.Payee == "" && r.Category == nil && !r.Excluded {
		return base.Invalid("category_id")
	}
	return nil
}

// Bounds are the amounts and the currency of the rule as its row holds them.
func (r *ImportRule) Bounds() (low, high *string, currency *string) {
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

// matches says whether the conditions hold: one of texts, as payee.Key writes it, contains key, that of the
// text of the rule, and the amount and account are those asked.
func (r *ImportRule) matches(key string, account uuid.UUID, amount money.Money, texts ...string) bool {
	return r.takes(account, amount) && slices.ContainsFunc(texts, func(t string) bool { return strings.Contains(payee.Key(t), key) })
}

// takes says whether the conditions other than the text hold.
func (r *ImportRule) takes(account uuid.UUID, amount money.Money) bool {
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
	return true
}

// RulesTx are those of the caller, the one that wins first: the most conditions, then the newest. It reads the
// caller's own rules only. It checks no right: the caller checks membership, and a rule may name an account
// that its owner reads no longer: ImportRules gives it back to that owner, the export must drop it.
func RulesTx(ctx context.Context, tx pgx.Tx) ([]ImportRule, error) {
	rows, err := tx.Query(ctx, `SELECT id, text, sense, coalesce(min_amount::text, ''), coalesce(max_amount::text, ''),
		coalesce(currency, ''), account_id, payee, category_id, excluded
		FROM import_rule WHERE space_id = `+base.CurSpace+` AND owner_id = `+base.CurUser+`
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
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		if err := isMember(ctx, tx); err != nil {
			return err
		}
		list, err = RulesTx(ctx, tx)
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
		return terms.ErrNotFound
	}
	return nil
}

// allowed checks what a rule names: an account the caller may edit, a category of the right side.
func (s *Service) allowed(ctx context.Context, tx pgx.Tx, r ImportRule) (category names.Category, err error) {
	if r.Account != nil {
		if err := s.db.Require(ctx, tx, *r.Account, terms.LevelEdit); err != nil {
			return category, err
		}
	}
	if r.Category == nil {
		return category, nil
	}
	rows, err := tx.Query(ctx, names.SelectCategories+" AND id = $1", *r.Category)
	if err != nil {
		return category, err
	}
	category, err = pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[names.Category])
	// Another family's or a gone one: the same answer as for none.
	if errors.Is(err, pgx.ErrNoRows) {
		return category, terms.ErrNotFound
	}
	// An income category takes no expense; an expense category takes an income, as a refund.
	if err == nil && r.Sense == "expense" && category.Sense == "income" {
		return category, base.Invalid("category_id")
	}
	return category, err
}

// filable are the accounts whose operations a rule may file: open, and only the one of the rule when
// it names one.
func filable(editable map[uuid.UUID]editableAccount, only *uuid.UUID) (accounts []uuid.UUID) {
	for account, a := range editable {
		if !a.closed && (only == nil || *only == account) {
			accounts = append(accounts, account)
		}
	}
	return accounts
}

// refile is what r makes of the filing of c, and whether that changes anything. name is the payee that
// the rule gives, "" for none; refund is what the line of the operation says now.
func (r ImportRule) refile(c RuleChange, name string, category names.Category, refund bool) (RuleChange, bool) {
	c.After = c.Before
	if r.Category != nil {
		c.After.Category = r.Category
	}
	c.After.Excluded = c.After.Excluded || r.Excluded
	if name != "" && !strings.EqualFold(name, c.Before.Payee) {
		c.After.Payee = name
	}
	return c, c.After.Payee != c.Before.Payee || c.After.Excluded != c.Before.Excluded || !entries.Same(c.After.Category, c.Before.Category) ||
		r.Category != nil && refund != (r.Sense == "income" && category.Sense == "expense")
}

// filed are the operations that r would change, as they are and as they would be, the latest first. Those
// are plain ones, with one category line, on an open account the caller edits, and not locked. Of a rule
// there already, id, those a person filed by hand after it was made are left as they are. All that is
// matched comes in one reading, however large the books.
func (s *Service) filed(ctx context.Context, tx pgx.Tx, id uuid.UUID, r ImportRule, category names.Category) (out []RuleChange, err error) {
	editable, err := s.editableAccounts(ctx, tx)
	if err != nil {
		return nil, err
	}
	accounts := filable(editable, r.Account)
	// The payee that the name leads to: one merged since is its target.
	name := r.Payee
	if name != "" {
		var payee uuid.UUID
		if err := tx.QueryRow(ctx, names.PayeeByName("$1"), name).Scan(&payee, &name); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
	}
	byHand := map[uuid.UUID]bool{}
	if id != uuid.Nil() {
		if byHand, err = filedByHand(ctx, tx, id); err != nil {
			return nil, err
		}
	}
	sign := 1
	if r.Sense == "expense" {
		sign = -1
	}
	// Apart, not joined: the policy of payees is asked once for each, not once for each operation.
	payees := map[uuid.UUID]string{}
	rows, err := tx.Query(ctx, "SELECT id, name FROM payee WHERE space_id = "+base.CurSpace)
	if err != nil {
		return nil, err
	}
	var found uuid.UUID
	var text string
	if _, err := pgx.ForEachRow(rows, []any{&found, &text}, func() error {
		payees[found] = text
		return nil
	}); err != nil {
		return nil, err
	}
	rows, err = tx.Query(ctx, `SELECT o.id, o.account_id, o.currency, o.amount::text, o.op_date::text, o.payee_id,
		  s.category, s.excluded, s.refund, coalesce(b.texts, '{}')
		FROM operation o
		JOIN (SELECT operation_id, (array_agg(category_id))[1] AS category, bool_or(excluded) AS excluded, bool_or(refund) AS refund
		  FROM split WHERE space_id = `+base.CurSpace+` AND account_id = ANY($1)
		  GROUP BY operation_id HAVING count(*) = 1 AND bool_and(kind = 'category')) s ON s.operation_id = o.id
		LEFT JOIN (SELECT a.operation_id, array_agg(l.text) || array_agg(coalesce(l.payee, '')) AS texts,
		    bool_or(l.source = ANY($3)) AS securities
		  FROM allocation a JOIN bank_line l ON (l.space_id, l.id) = (a.space_id, a.line_id)
		  WHERE a.space_id = `+base.CurSpace+` AND a.account_id = ANY($1) GROUP BY a.operation_id) b ON b.operation_id = o.id
		LEFT JOIN trade t ON t.space_id = o.space_id AND t.operation_id = o.id
		WHERE o.space_id = `+base.CurSpace+` AND o.account_id = ANY($1) AND o.state <> 'cancelled' AND o.statement_id IS NULL
		  AND sign(o.amount) = $2 AND t.operation_id IS NULL
		  -- The money of a file of securities is filed by its movements.
		  AND b.securities IS NOT TRUE
		  -- What a series wrote ahead follows it: a change would detach it.
		  AND NOT (o.state = 'planned' AND EXISTS (SELECT FROM schedule_occurrence m
		    WHERE m.space_id = o.space_id AND m.operation_id = o.id))`, accounts, sign, slices.Collect(maps.Keys(securitiesFormats)))
	if err != nil {
		return nil, err
	}
	var c RuleChange
	var currency, amount, day string
	var refund bool
	var texts []string
	var payeeID *uuid.UUID
	key := payee.Key(r.Text)
	// A payee comes back on many operations: its name is read once.
	seen := map[string]bool{}
	holds := func(t string) bool {
		yes, there := seen[t]
		if !there {
			yes = strings.Contains(payee.Key(t), key)
			seen[t] = yes
		}
		return yes
	}
	_, err = pgx.ForEachRow(rows, []any{&c.ID, &c.Account, &currency, &amount, &day, &payeeID, &c.Before.Category,
		&c.Before.Excluded, &refund, &texts}, func() error {
		c.Before.Payee = ""
		if payeeID != nil {
			c.Before.Payee = payees[*payeeID]
		}
		if byHand[c.ID] {
			return nil
		}
		if !holds(c.Before.Payee) && !slices.ContainsFunc(texts, holds) {
			return nil
		}
		m, err := money.Parse(amount, currency)
		if err != nil || !r.takes(c.Account, m) {
			return err
		}
		x := c
		x.Amount, x.Date = m, terms.Date(day)
		if x, changes := r.refile(x, name, category, refund); changes {
			out = append(out, x)
		}
		return nil
	})
	slices.SortFunc(out, func(a, b RuleChange) int {
		return cmp.Or(cmp.Compare(b.Date, a.Date), b.ID.Compare(a.ID))
	})
	return out, err
}

// filedByHand are the operations whose filing somebody set after the rule id was made: by a change of
// their own, an undo of the rule's included, or by what they typed or answered when it was entered.
func filedByHand(ctx context.Context, tx pgx.Tx, id uuid.UUID) (map[uuid.UUID]bool, error) {
	// What a change in the history says of the filing.
	const said = `jsonb_build_array(lower(c.%[1]s ->> 'payee'), jsonb_path_query_array(c.%[1]s, '$.splits[*].category_id'),
		jsonb_path_query_array(c.%[1]s, '$.splits[*].excluded'))`
	rows, err := tx.Query(ctx, `SELECT c.object_id FROM import_rule m
		JOIN change_log c ON c.space_id = m.space_id AND c.seq > m.since AND c.object = 'operation'
		WHERE m.space_id = `+base.CurSpace+` AND m.id = $1
		  AND NOT EXISTS (SELECT FROM import_rule w WHERE w.space_id = c.space_id AND c.seq = ANY(w.applied))
		  AND (c.action IN ('update', 'undo') AND `+strings.ReplaceAll(said, "%[1]s", "before")+` <> `+
		strings.ReplaceAll(said, "%[1]s", "after")+`
		    OR c.action = 'create' AND (coalesce((c.after ->> 'filed')::boolean, false)
		      OR jsonb_path_exists(c.after, '$.splits[*].category_id ? (@ != null)')
		      AND NOT EXISTS (SELECT FROM import i WHERE i.space_id = c.space_id AND i.seq = c.seq)))`, id)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]bool{}
	var operation uuid.UUID
	_, err = pgx.ForEachRow(rows, []any{&operation}, func() error {
		out[operation] = true
		return nil
	})
	return out, err
}

// PreviewImportRule says what saving r would change. id is that of the rule being changed, or nil.
func (s *Service) PreviewImportRule(ctx context.Context, who store.Who, id uuid.UUID, r ImportRule) (out RulePreview, err error) {
	out.Operations = []RuleChange{}
	if err := r.Check(); err != nil {
		return out, err
	}
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		if err := isMember(ctx, tx); err != nil {
			return err
		}
		category, err := s.allowed(ctx, tx, r)
		if err != nil {
			return err
		}
		changes, err := s.filed(ctx, tx, id, r, category)
		if err != nil {
			return err
		}
		out.Count, out.TooMany = len(changes), len(changes) > maxRuled
		out.Operations = append(out.Operations, changes[:min(len(changes), shownRuled)]...)
		return nil
	})
	return out, err
}

// SaveImportRule makes a rule, id nil, or changes one of the caller's, and with apply changes the
// operations it matches: one action, which its author can take back.
func (s *Service) SaveImportRule(ctx context.Context, who store.Who, id uuid.UUID, r ImportRule, apply bool) (out SavedRule, err error) {
	if err := r.Check(); err != nil {
		return out, err
	}
	err = s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		category, err := s.allowed(ctx, tx, r)
		if err != nil {
			return err
		}
		low, high, currency := r.Bounds()
		args := []any{r.Text, r.Sense, low, high, currency, r.Account, r.Payee, r.Category, r.Excluded}
		if id == uuid.Nil() {
			var count int
			if err := tx.QueryRow(ctx, "SELECT count(*) FROM import_rule WHERE space_id = "+base.CurSpace).Scan(&count); err != nil {
				return err
			}
			if count >= maxRules {
				return &terms.ErrRule{Code: "too_many_rules"}
			}
			r.ID = uuid.NewV7()
			if _, err := tx.Exec(ctx, `INSERT INTO import_rule (space_id, id, owner_id, text, sense, min_amount, max_amount,
				currency, account_id, payee, category_id, excluded, since)
				VALUES (`+base.CurSpace+`, $10, `+base.CurUser+`, $1, $2, $3::text::numeric, $4::text::numeric, $5, $6, $7, $8, $9, $11)`,
				append(args, r.ID, seq)...); err != nil {
				return err
			}
		} else {
			r.ID = id
			tag, err := tx.Exec(ctx, `UPDATE import_rule SET text = $1, sense = $2, min_amount = $3::text::numeric,
				max_amount = $4::text::numeric, currency = $5, account_id = $6, payee = $7, category_id = $8, excluded = $9
				WHERE space_id = `+base.CurSpace+` AND id = $10`, append(args, id)...)
			if err != nil {
				return err
			}
			if tag.RowsAffected() != 1 {
				return terms.ErrNotFound
			}
		}
		out = SavedRule{Rule: r}
		if !apply {
			return nil
		}
		changes, err := s.filed(ctx, tx, id, r, category)
		if err != nil || len(changes) == 0 {
			return err
		}
		if len(changes) > maxRuled {
			return &terms.ErrRule{Code: "too_large"}
		}
		if err := PatientTx(ctx, tx); err != nil {
			return err
		}
		ids, after := make([]uuid.UUID, len(changes)), map[uuid.UUID]Filing{}
		for i, c := range changes {
			ids[i], after[c.ID] = c.ID, c.After
		}
		old, err := s.entries.OperationsTx(ctx, tx, ids)
		if err != nil {
			return err
		}
		next := make([]entries.Operation, len(old))
		named := map[string]*uuid.UUID{}
		stored := map[string]string{}
		for i, o := range old {
			to := after[o.ID]
			// As apply does: the history keeps what the books hold, never what one person saw.
			old[i].Status, old[i].Transfer, old[i].Logo, old[i].Schedule, old[i].Trade = o.Label(), nil, nil, nil, nil
			x := old[i]
			x.Version++
			x.Splits = slices.Clone(o.Splits)
			l := &x.Splits[0]
			if r.Category != nil {
				l.Category, l.Refund = r.Category, r.Sense == "income" && category.Sense == "expense"
			}
			l.Excluded = to.Excluded
			if to.Payee != o.Payee {
				if _, there := named[to.Payee]; !there {
					if named[to.Payee], stored[to.Payee], err = names.ResolvePayeeTx(ctx, tx, to.Payee); err != nil {
						return err
					}
				}
				x.PayeeID, x.Payee = named[to.Payee], stored[to.Payee]
			}
			next[i] = x
		}
		if err := writeFiled(ctx, tx, seq, old, next); err != nil {
			return err
		}
		out.Changed = len(old)
		_, err = tx.Exec(ctx, "UPDATE import_rule SET applied = applied || $2::bigint WHERE space_id = "+base.CurSpace+" AND id = $1", r.ID, seq)
		return err
	})
	return out, err
}

// writeFiled writes what a rule changes on plain operations, their payee and their one line, with their
// history, as ApplyTx would one by one: thousands of them answer in the time of a few statements.
func writeFiled(ctx context.Context, tx pgx.Tx, seq int64, old, next []entries.Operation) error {
	type change struct {
		Before entries.Operation `json:"before"`
		After  entries.Operation `json:"after"`
	}
	changes := make([]change, len(old))
	for i := range old {
		changes[i] = change{old[i], next[i]}
	}
	for _, sql := range []string{
		`UPDATE operation o SET payee_id = (x->'after'->>'payee_id')::uuid, version = (x->'after'->>'version')::int
		FROM jsonb_array_elements($1) x WHERE o.space_id = ` + base.CurSpace + ` AND o.id = (x->'after'->>'id')::uuid`,
		`UPDATE split s SET category_id = (l->>'category_id')::uuid, refund = (l->>'refund')::boolean,
		  excluded = coalesce((l->>'excluded')::boolean, false)
		FROM jsonb_array_elements($1) x, LATERAL (SELECT x->'after'->'splits'->0 AS l) y
		WHERE s.space_id = ` + base.CurSpace + ` AND s.id = (l->>'id')::uuid`,
	} {
		tag, err := tx.Exec(ctx, sql, changes)
		// A row that row-level security leaves untouched is a refusal.
		if err == nil && tag.RowsAffected() != int64(len(changes)) {
			err = terms.ErrNotFound
		}
		if err != nil {
			return err
		}
	}
	_, err := tx.Exec(ctx, `INSERT INTO change_log (space_id, seq, object, object_id, account_id, action, author, before, after, version)
		SELECT `+base.CurSpace+`, $2, 'operation', (x->'after'->>'id')::uuid, (x->'after'->>'account_id')::uuid, 'update', `+base.CurUser+`,
		  x->'before', x->'after', (x->'after'->>'version')::int
		FROM jsonb_array_elements($1) x`, changes, seq)
	return err
}

// DeleteImportRule forgets a rule of the caller. What it filed stays.
func (s *Service) DeleteImportRule(ctx context.Context, who store.Who, id uuid.UUID) error {
	return s.db.Write(ctx, who, func(tx pgx.Tx, _ int64) error {
		tag, err := tx.Exec(ctx, "DELETE FROM import_rule WHERE space_id = "+base.CurSpace+" AND id = $1", id)
		if err == nil && tag.RowsAffected() != 1 {
			return terms.ErrNotFound
		}
		return err
	})
}
