package learnt

import (
	"cmp"
	"context"
	"slices"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// Doubt is a payee whose last operation has another category than its known name. Count of the Total
// operations of the payee that the caller reads are in the Chosen one already.
type Doubt struct {
	Payee  uuid.UUID `json:"payee_id"`
	Name   string    `json:"name"`
	Sense  string    `json:"sense"`
	Known  uuid.UUID `json:"known_category_id"`
	Chosen uuid.UUID `json:"chosen_category_id"`
	Count  int       `json:"count"`
	Total  int       `json:"total"`
}

// line is what is read of one operation. category is that of an operation of one category line.
type line struct {
	id, payee        uuid.UUID
	name             string
	amount           money.Money
	category         *uuid.UUID
	locked, editable bool
}

func (l line) sense() string {
	if l.amount.Amount.Sign() > 0 {
		return "income"
	}
	return "expense"
}

// groupKey is one name in one direction: payees that read alike are one, as for the known names.
type groupKey struct{ sense, label string }

type group struct {
	// payee and name are those of the last operation that the caller may edit; chosen is its category,
	// when it teaches one. Without such an operation there is nothing to settle.
	payee  uuid.UUID
	name   string
	chosen *uuid.UUID
	lines  []line
}

// books is what the caller has to settle, from the operations that they read.
type books struct {
	groups map[groupKey]*group
	// of finds the group of a payee in one direction.
	of    map[groupKey]*group
	known *names.KnownNames
	once  names.Once
}

func payeeKey(sense string, payee uuid.UUID) groupKey { return groupKey{sense, payee.String()} }

// grouped puts the lines, the latest first, under their names.
func grouped(lines []line, categories map[uuid.UUID]names.Category) books {
	b := books{groups: map[groupKey]*group{}, of: map[groupKey]*group{}}
	for _, l := range lines {
		k := groupKey{l.sense(), base.LabelKey(l.name)}
		g := b.groups[k]
		if g == nil {
			g = &group{}
			b.groups[k] = g
		}
		g.lines = append(g.lines, l)
		b.of[payeeKey(k.sense, l.payee)] = g
		if !l.editable || g.payee != uuid.Nil() {
			continue
		}
		g.payee, g.name = l.payee, l.name
		if l.category == nil {
			continue
		}
		if c, ok := categories[*l.category]; ok {
			if lesson, ok := names.Lesson(l.name, l.amount, c); ok {
				g.chosen = &lesson.Category
			}
		}
	}
	return b
}

// open are the doubts, by name, and what the list lacks.
func (b books) open() (doubts []Doubt, missing []names.Learnt) {
	doubts = []Doubt{}
	for k, g := range b.groups {
		if g.chosen == nil || b.once.Has(k.sense, g.name, *g.chosen) {
			continue
		}
		switch exact := b.known.Exact(k.sense, g.name); {
		case exact == nil:
			if l := (names.Learnt{Payee: g.name, Sense: k.sense, Category: *g.chosen}); b.known.Lacks(l) {
				missing = append(missing, l)
			}
		case *exact != *g.chosen:
			d := Doubt{Payee: g.payee, Name: g.name, Sense: k.sense, Known: *exact, Chosen: *g.chosen, Total: len(g.lines)}
			for _, l := range g.lines {
				if l.category != nil && *l.category == d.Chosen {
					d.Count++
				}
			}
			doubts = append(doubts, d)
		}
	}
	slices.SortFunc(doubts, func(a, b Doubt) int {
		return cmp.Or(cmp.Compare(base.LabelKey(a.Name), base.LabelKey(b.Name)), cmp.Compare(a.Sense, b.Sense))
	})
	// A map has no order: the list keeps one.
	slices.SortFunc(missing, func(a, b names.Learnt) int {
		return cmp.Or(cmp.Compare(a.Payee, b.Payee), cmp.Compare(a.Sense, b.Sense))
	})
	return doubts, missing
}

// loadTx reads the operations that the caller reads, cancelled ones left out: the planned count, as for the
// category that an import takes from the last use of a payee.
func (s *Service) loadTx(ctx context.Context, tx pgx.Tx) (b books, err error) {
	// The level to edit is what is asked for, not a check: it stands without the Go checks too.
	rows, err := tx.Query(ctx, `SELECT o.id, p.id, p.name, o.amount::text, o.currency,
		CASE WHEN l.n = 1 AND l.kind = 'category' THEN l.category_id END, o.statement_id IS NOT NULL,
		o.account_id IN (SELECT account_id FROM account_access WHERE space_id = `+base.CurSpace+`
			AND user_id = `+base.CurUser+` AND level >= $1)
		FROM operation o JOIN payee p ON p.space_id = o.space_id AND p.id = o.payee_id
		CROSS JOIN LATERAL (SELECT count(*) AS n, (array_agg(kind))[1] AS kind, (array_agg(category_id))[1] AS category_id
			FROM split WHERE space_id = o.space_id AND operation_id = o.id) l
		WHERE o.space_id = `+base.CurSpace+` AND o.state <> 'cancelled'`+s.db.Readable("o")+`
		ORDER BY o.op_date DESC, o.id DESC`, terms.LevelEdit)
	if err != nil {
		return b, err
	}
	lines, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (l line, err error) {
		var amount, currency string
		if err = row.Scan(&l.id, &l.payee, &l.name, &amount, &currency, &l.category, &l.locked, &l.editable); err != nil {
			return l, err
		}
		l.amount, err = money.Parse(amount, currency)
		return l, err
	})
	if err != nil {
		return b, err
	}
	rows, err = tx.Query(ctx, names.SelectCategories)
	if err != nil {
		return b, err
	}
	categories, err := pgx.CollectRows(rows, pgx.RowToStructByPos[names.Category])
	if err != nil {
		return b, err
	}
	byID := map[uuid.UUID]names.Category{}
	for _, c := range categories {
		byID[c.ID] = c
	}
	b = grouped(lines, byID)
	if b.known, err = names.LoadKnownTx(ctx, tx); err != nil {
		return b, err
	}
	b.once, err = names.OnceTx(ctx, tx)
	return b, err
}

// PendingTx gives the doubts, and how many payees the list lacks, in a transaction of the caller.
func (s *Service) PendingTx(ctx context.Context, tx pgx.Tx) ([]Doubt, int, error) {
	b, err := s.loadTx(ctx, tx)
	if err != nil {
		return nil, 0, err
	}
	doubts, missing := b.open()
	return doubts, len(missing), nil
}

// Pending gives what who has to settle.
func (s *Service) Pending(ctx context.Context, who store.Who) (doubts []Doubt, missing int, err error) {
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		doubts, missing, err = s.PendingTx(ctx, tx)
		return err
	})
	return doubts, missing, err
}
