package entries

import (
	"context"
	"errors"
	"slices"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// A project holds operations apart from the budgets of the month and from the averages. It is the
// family's, as a category is; its figures are of the operations that the caller reads.

// Project is one of them. Spent and Planned are absent when no amount can hold them.
type Project struct {
	ID      uuid.UUID    `json:"id"`
	Name    string       `json:"name"`
	Amount  money.Money  `json:"amount"`
	Closed  bool         `json:"closed"`
	Spent   *money.Money `json:"spent,omitempty"`
	Planned *money.Money `json:"planned,omitempty"`
	// Count is of the operations in it, cancelled ones left out.
	Count int `json:"count"`
}

// ProjectInput creates a project. Its currency never changes.
type ProjectInput struct {
	Name   string      `json:"name"`
	Amount money.Money `json:"amount"`
}

// ProjectPatch changes what it names.
type ProjectPatch struct {
	Name   *string      `json:"name"`
	Amount *money.Money `json:"amount"`
	Closed *bool        `json:"closed"`
}

// storedProject is what the history keeps of a project.
type storedProject struct {
	Name   string      `json:"name"`
	Amount money.Money `json:"amount"`
	Closed bool        `json:"closed"`
}

func storedAs(ctx context.Context, tx pgx.Tx, id uuid.UUID) (p storedProject, err error) {
	var amount, currency string
	err = tx.QueryRow(ctx, "SELECT name, amount::text, currency, closed_at IS NOT NULL FROM project WHERE space_id = "+base.CurSpace+
		" AND id = $1", id).Scan(&p.Name, &amount, &currency, &p.Closed)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, terms.ErrNotFound
	}
	if err == nil {
		p.Amount, err = money.Parse(amount, currency)
	}
	return p, err
}

// Projects lists those of the space, the ones under way first.
func (s *Service) Projects(ctx context.Context, who store.Who) (list []Project, err error) {
	list = []Project{}
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT p.id, p.name, p.amount::text, p.currency, p.closed_at IS NOT NULL,
			coalesce(-sum(x.amount) FILTER (WHERE x.state = 'posted'), 0)::text,
			coalesce(-sum(x.amount) FILTER (WHERE x.state = 'planned'), 0)::text, count(DISTINCT x.id)
			FROM project p LEFT JOIN LATERAL (SELECT o.id, o.state, l.amount FROM operation o
			  JOIN split l ON l.space_id = o.space_id AND l.operation_id = o.id AND l.kind = 'category'
			  WHERE o.space_id = p.space_id AND o.project_id = p.id AND o.state <> 'cancelled'`+s.db.Readable("o")+`) x ON true
			WHERE p.space_id = `+base.CurSpace+` GROUP BY p.space_id, p.id ORDER BY p.closed_at IS NOT NULL, p.name, p.id`)
		if err != nil {
			return err
		}
		var p Project
		var amount, currency, spent, planned string
		_, err = pgx.ForEachRow(rows, []any{&p.ID, &p.Name, &amount, &currency, &p.Closed, &spent, &planned, &p.Count}, func() error {
			x := p
			if x.Amount, err = money.Parse(amount, currency); err != nil {
				return err
			}
			for _, sum := range []struct {
				text string
				to   **money.Money
			}{{spent, &x.Spent}, {planned, &x.Planned}} {
				m, err := money.Parse(sum.text, currency)
				if err != nil && !errors.Is(err, money.ErrAmount) {
					return err
				}
				if err == nil {
					*sum.to = &m
				}
			}
			list = append(list, x)
			return nil
		})
		return err
	})
	return list, err
}

// CreateProject adds a project.
func (s *Service) CreateProject(ctx context.Context, who store.Who, in ProjectInput) (id uuid.UUID, err error) {
	if in.Name, err = base.CleanName(in.Name, "name"); err != nil {
		return id, err
	}
	if in.Amount.Currency == "" || in.Amount.Amount.Sign() <= 0 {
		return id, base.Invalid("amount")
	}
	id = uuid.NewV7()
	return id, s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		_, err := tx.Exec(ctx, "INSERT INTO project (space_id, id, name, amount, currency) VALUES ("+base.CurSpace+", $1, $2, $3::text::numeric, $4)",
			id, in.Name, in.Amount.String(), in.Amount.Currency)
		if err != nil {
			return err
		}
		return base.Record(ctx, tx, seq, base.Change{Object: "project", ID: id, Action: "create", After: storedProject{Name: in.Name, Amount: in.Amount}})
	})
}

// UpdateProject renames a project, changes its amount, ends it or takes it up again.
func (s *Service) UpdateProject(ctx context.Context, who store.Who, id uuid.UUID, p ProjectPatch) (err error) {
	if p.Name != nil {
		if *p.Name, err = base.CleanName(*p.Name, "name"); err != nil {
			return err
		}
	}
	return s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		before, err := storedAs(ctx, tx, id)
		if err != nil {
			return err
		}
		after := before
		if p.Name != nil {
			after.Name = *p.Name
		}
		if p.Amount != nil {
			if p.Amount.Currency != before.Amount.Currency || p.Amount.Amount.Sign() <= 0 {
				return base.Invalid("amount")
			}
			after.Amount = *p.Amount
		}
		if p.Closed != nil {
			after.Closed = *p.Closed
		}
		_, err = tx.Exec(ctx, `UPDATE project SET name = $2, amount = $3::text::numeric,
			closed_at = CASE WHEN $4 THEN coalesce(closed_at, now()) END WHERE space_id = `+base.CurSpace+` AND id = $1`,
			id, after.Name, after.Amount.String(), after.Closed)
		if err != nil {
			return err
		}
		return base.Record(ctx, tx, seq, base.Change{Object: "project", ID: id, Action: "update", Before: before, After: after})
	})
}

// DeleteProject forgets a project. Its operations stay, and count in the budgets again.
func (s *Service) DeleteProject(ctx context.Context, who store.Who, id uuid.UUID) error {
	return s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		before, err := storedAs(ctx, tx, id)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "DELETE FROM project WHERE space_id = "+base.CurSpace+" AND id = $1", id); err != nil {
			return err
		}
		return base.Record(ctx, tx, seq, base.Change{Object: "project", ID: id, Action: "delete", Before: before})
	})
}

// checkProject refuses a project that is not there, of another currency, or for a transfer, which is no expense.
func checkProject(ctx context.Context, tx pgx.Tx, o *Operation) error {
	if o.Project == nil {
		return nil
	}
	p, err := storedAs(ctx, tx, *o.Project)
	switch {
	case errors.Is(err, terms.ErrNotFound) || err == nil && o.TransferLine() != nil:
		return base.Invalid("project_id")
	case err != nil:
		return err
	case p.Amount.Currency != o.Amount.Currency:
		return &terms.ErrRule{Code: "currency_mismatch", Field: "project_id"}
	}
	return nil
}

// maxFiled is how many operations one filing changes.
const maxFiled = 1000

// Filings sets one thing, the category or the project, on several operations; null takes it off. Known gives
// each one without a category that of the known names, and leaves the others.
type Filings struct {
	Operations []uuid.UUID         `json:"operation_ids"`
	Category   Nullable[uuid.UUID] `json:"category_id"`
	Project    Nullable[uuid.UUID] `json:"project_id"`
	Known      bool                `json:"known_names"`
}

// guesser gives the category that the known names call for, by the bank's text of an operation, then its payee.
func guesser(ctx context.Context, tx pgx.Tx, ids []uuid.UUID) (func(*Operation) (*names.Category, error), error) {
	known, err := names.LoadKnownTx(ctx, tx)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, "SELECT a.operation_id, l.text FROM allocation a JOIN bank_line l ON (l.space_id, l.id) = (a.space_id, a.line_id)"+
		" WHERE a.space_id = "+base.CurSpace+" AND a.operation_id = ANY($1) ORDER BY l.id", ids)
	if err != nil {
		return nil, err
	}
	texts := map[uuid.UUID][]string{}
	var id uuid.UUID
	var text string
	if _, err := pgx.ForEachRow(rows, []any{&id, &text}, func() error { texts[id] = append(texts[id], text); return nil }); err != nil {
		return nil, err
	}
	read := map[uuid.UUID]*names.Category{}
	return func(o *Operation) (*names.Category, error) {
		sense := "expense"
		if o.Amount.Amount.Sign() > 0 {
			sense = "income"
		}
		id := known.Guess(sense, append(texts[o.ID], o.Payee)...)
		if id == nil {
			return nil, nil
		}
		if read[*id] == nil {
			c, err := names.CategoryTx(ctx, tx, *id)
			if err != nil {
				return nil, err
			}
			read[*id] = &c
		}
		return read[*id], nil
	}, nil
}

// refiled is the one category line of o, put in category, which is to.
func refiled(o *Operation, category *uuid.UUID, to names.Category) []Split {
	line := o.Splits[0]
	line.Category = category
	line.Refund = to.Sense == "expense" && o.Amount.Amount.Sign() > 0
	return []Split{line}
}

// RefileTx puts operations of one category line under to, as part of the write seq. It checks no right: the
// caller chose among those that the person may edit. It teaches nothing.
func (s *Service) RefileTx(ctx context.Context, tx pgx.Tx, seq int64, ids []uuid.UUID, to names.Category) error {
	list, err := s.OperationsTx(ctx, tx, ids)
	if err != nil {
		return err
	}
	for i := range list {
		cur := &list[i]
		next := *cur
		next.Version++
		next.Splits = refiled(cur, &to.ID, to)
		if err := s.ApplyTx(ctx, tx, seq, "update", cur, &next, 0); err != nil {
			return err
		}
	}
	return nil
}

// FileOperations changes them in one action, undone as one. All or none: one that the caller may not change
// refuses the whole, as does one with several lines, whose categories are not for one choice to replace.
func (s *Service) FileOperations(ctx context.Context, who store.Who, f Filings) (changed int, err error) {
	if len(f.Operations) == 0 || len(f.Operations) > maxFiled {
		return 0, base.Invalid("operation_ids")
	}
	if said := []bool{f.Category.Present, f.Project.Present, f.Known}; len(slices.DeleteFunc(said, func(x bool) bool { return !x })) != 1 {
		return 0, base.Invalid("category_id")
	}
	err = s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		changed = 0
		var to names.Category
		if f.Category.Value != nil {
			if to, err = names.CategoryTx(ctx, tx, *f.Category.Value); errors.Is(err, terms.ErrNotFound) {
				return base.Invalid("category_id")
			} else if err != nil {
				return err
			}
		}
		var guess func(*Operation) (*names.Category, error)
		if f.Known {
			if guess, err = guesser(ctx, tx, f.Operations); err != nil {
				return err
			}
		}
		list, err := s.OperationsTx(ctx, tx, f.Operations)
		if err != nil {
			return err
		}
		seen := map[uuid.UUID]bool{}
		for i := range list {
			seen[list[i].ID] = true
		}
		for _, id := range f.Operations {
			if !seen[id] {
				return terms.ErrNotFound
			}
		}
		allowed := map[uuid.UUID]bool{}
		var chosen []*Operation
		for i := range list {
			cur := &list[i]
			if !allowed[cur.Account] {
				if err := s.db.Require(ctx, tx, cur.Account, terms.LevelEdit); err != nil {
					return err
				}
				allowed[cur.Account] = true
			}
			next := *cur
			next.Version++
			if f.Project.Present {
				next.Project = f.Project.Value
				if err := checkProject(ctx, tx, &next); err != nil {
					return err
				}
			} else {
				one := len(cur.Splits) == 1 && cur.Splits[0].Kind == "category"
				category := f.Category.Value
				if f.Known {
					if !one || cur.Splits[0].Category != nil {
						continue
					}
					c, err := guess(cur)
					if err != nil {
						return err
					}
					if c == nil {
						continue
					}
					to, category = *c, &c.ID
				}
				if !one {
					return base.Invalid("operation_ids")
				}
				next.Splits = refiled(cur, category, to)
			}
			if Unchanged(cur, &next) {
				continue
			}
			if err := s.ApplyTx(ctx, tx, seq, "update", cur, &next, 0); err != nil {
				return err
			}
			changed++
			// What the known names filed teaches them nothing.
			if f.Category.Present && recategorised(cur, &next) {
				chosen = append(chosen, &next)
			}
		}
		return TeachTx(ctx, tx, chosen...)
	})
	return changed, err
}
