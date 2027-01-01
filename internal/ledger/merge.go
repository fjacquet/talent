package ledger

import (
	"context"
	"errors"
	"slices"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// Merging categories and payees (CNF-2). The database does the work: it reaches what the caller does
// not see, and says nothing of it.

// MergePreview says what a merge would touch. Operations are those the caller reads; there may always
// be others. BecomesShared: a private payee goes into a common one.
type MergePreview struct {
	Operations    int  `json:"operations"`
	BecomesShared bool `json:"becomes_shared"`
	// BudgetLines: the lines of budgets the caller sees that the merge would not keep as two.
	BudgetLines []MergedLine `json:"budget_lines,omitempty"`
}

// MergedLine is a budget that has a line for both categories on one side: that of the merged one goes,
// and Added says that its amounts go onto the other.
type MergedLine struct {
	Budget string `json:"budget"`
	Side   string `json:"side"`
	Added  bool   `json:"added"`
}

// merged is what the history of a merge keeps, for its author: names, and no operation.
type merged struct {
	Kind string `json:"kind"`
	From string `json:"from"`
	Into string `json:"into"`
	id   uuid.UUID
	ref  uuid.UUID
	// owner is the author: the history of a merge is theirs alone.
	owner uuid.UUID
}

func payeeName(ctx context.Context, tx pgx.Tx, id uuid.UUID) (name string, shared bool, err error) {
	err = tx.QueryRow(ctx, "SELECT name, shared FROM payee WHERE space_id = "+base.CurSpace+" AND id = $1 AND merged_into IS NULL"+
		" AND (shared OR owner_id = "+base.CurUser+")", id).Scan(&name, &shared)
	if errors.Is(err, pgx.ErrNoRows) {
		err = terms.ErrNotFound
	}
	return name, shared, err
}

// RenamePayee changes the name of a payee, for who sees it.
func (s *Service) RenamePayee(ctx context.Context, who store.Who, id uuid.UUID, name string) error {
	name, err := base.CleanName(name, "name")
	if err != nil {
		return err
	}
	return s.db.Write(ctx, who, func(tx pgx.Tx, _ int64) error {
		if _, _, err := payeeName(ctx, tx, id); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, "UPDATE payee SET name = $2 WHERE space_id = "+base.CurSpace+" AND id = $1", id, name)
		if err == nil && tag.RowsAffected() != 1 {
			return terms.ErrNotFound
		}
		return err
	})
}

func (s *Service) payeeMerge(ctx context.Context, tx pgx.Tx, from, into uuid.UUID) (m merged, p MergePreview, err error) {
	var fromShared, intoShared bool
	m.Kind, m.id = "payee", from
	if m.From, fromShared, err = payeeName(ctx, tx, from); err != nil {
		return m, p, err
	}
	if m.Into, intoShared, err = payeeName(ctx, tx, into); err != nil {
		return m, p, err
	}
	switch {
	case from == into:
		return m, p, base.Invalid("into")
	case fromShared && !intoShared:
		return m, p, &terms.ErrRule{Code: "merge_private"}
	}
	p.BecomesShared = !fromShared && intoShared
	err = tx.QueryRow(ctx, "SELECT count(*) FROM operation o WHERE o.space_id = "+base.CurSpace+" AND o.payee_id = $1"+
		s.db.Readable("o"), from).Scan(&p.Operations)
	return m, p, err
}

func (s *Service) categoryMerge(ctx context.Context, tx pgx.Tx, from, into uuid.UUID) (m merged, p MergePreview, err error) {
	f, err := names.CategoryTx(ctx, tx, from)
	if err != nil {
		return m, p, err
	}
	t, err := names.CategoryTx(ctx, tx, into)
	if err != nil {
		return m, p, err
	}
	var children bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM category WHERE space_id = "+base.CurSpace+" AND parent_id = $1 AND id <> $2)",
		from, into).Scan(&children); err != nil {
		return m, p, err
	}
	switch {
	case from == into:
		return m, p, base.Invalid("into")
	case t.Sense != f.Sense && t.Sense != "both":
		return m, p, &terms.ErrRule{Code: "category_replacement"}
	case children && t.Parent != nil && *t.Parent != from:
		return m, p, &terms.ErrRule{Code: "category_depth"}
	}
	m = merged{Kind: "category", From: f.Name, Into: t.Name, id: from}
	err = tx.QueryRow(ctx, "SELECT count(*) FROM operation o WHERE o.space_id = "+base.CurSpace+
		" AND EXISTS (SELECT FROM split x WHERE x.space_id = o.space_id AND x.operation_id = o.id AND x.category_id = $1)"+
		s.db.Readable("o"), from).Scan(&p.Operations)
	return m, p, err
}

type mergeOfKind func(*Service, context.Context, pgx.Tx, uuid.UUID, uuid.UUID) (merged, MergePreview, error)

func (s *Service) previewMerge(ctx context.Context, who store.Who, from, into uuid.UUID, of mergeOfKind) (p MergePreview, err error) {
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		_, p, err = of(s, ctx, tx, from, into)
		return err
	})
	return p, err
}

func (s *Service) merge(ctx context.Context, who store.Who, from, into uuid.UUID, of mergeOfKind, sql string) error {
	return s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		m, _, err := of(s, ctx, tx, from, into)
		if err != nil {
			return err
		}
		// Before the merge: the rules would go with the category that it removes.
		if m.Kind == "category" {
			// shortcut: undoing the merge leaves the aliases and the loans on the category that stays; their owner
			// sets them back.
			if _, err := tx.Exec(ctx, names.MoveOnce, from, into); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, names.MoveAliases, from, into); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, "SELECT move_rules($1, $2, $3)", from, into, seq); err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, "SELECT replace_loan_category($1, $2)", from, into); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, sql, from, into); err != nil {
			return err
		}
		return base.Record(ctx, tx, seq, base.Change{Object: m.Kind, ID: from, Owner: who.User, Action: "merge", After: m})
	})
}

// lineInSight is a line that the caller sees, with its amounts as one text to compare.
type lineInSight struct {
	ID, Budget uuid.UUID
	Name, Side string
	Category   uuid.UUID
	Amounts    string
}

func (s *Service) linesInSight(ctx context.Context, tx pgx.Tx, from, into uuid.UUID) ([]lineInSight, error) {
	rows, err := tx.Query(ctx, `SELECT l.id, b.id, b.name, l.side, l.category_id,
		coalesce((SELECT string_agg(a.from_on || ' ' || a.amount, ',' ORDER BY a.from_on) FROM budget_amount a
		  WHERE a.space_id = l.space_id AND a.line_id = l.id), '')
		FROM budget_line l JOIN budget b ON b.space_id = l.space_id AND b.id = l.budget_id
		WHERE l.space_id = `+base.CurSpace+` AND l.category_id IN ($1, $2)`+s.Budgets.Seen("b")+`
		ORDER BY b.name, b.id, l.side`, from, into)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[lineInSight])
}

// mergedLines compares the lines of before a merge with those after it: it tells what the merge of the
// database did, and states no rule of its own.
func mergedLines(before, after []lineInSight, from, into uuid.UUID) (out []MergedLine) {
	for _, gone := range before {
		if gone.Category != from || slices.ContainsFunc(after, func(l lineInSight) bool { return l.ID == gone.ID }) {
			continue
		}
		same := func(l lineInSight) bool { return l.Budget == gone.Budget && l.Side == gone.Side && l.Category == into }
		was, is := slices.IndexFunc(before, same), slices.IndexFunc(after, same)
		if was >= 0 && is >= 0 {
			out = append(out, MergedLine{Budget: gone.Name, Side: gone.Side, Added: before[was].Amounts != after[is].Amounts})
		}
	}
	return out
}

// errTried rolls back a merge that was only tried.
var errTried = errors.New("tried")

// PreviewCategoryMerge says what merging the category from into another would touch. What becomes of
// budget lines is read from the merge itself, made and rolled back, as « undo » tries its own.
func (s *Service) PreviewCategoryMerge(ctx context.Context, who store.Who, from, into uuid.UUID) (p MergePreview, err error) {
	p, err = s.previewMerge(ctx, who, from, into, (*Service).categoryMerge)
	if err != nil {
		return p, err
	}
	var before []lineInSight
	if err := s.db.Read(ctx, who, func(tx pgx.Tx) error {
		before, err = s.linesInSight(ctx, tx, from, into)
		return err
	}); err != nil {
		return p, err
	}
	// No line in sight would go: nothing to say, and nothing to try.
	if !slices.ContainsFunc(before, func(l lineInSight) bool { return l.Category == from }) {
		return p, nil
	}
	err = s.db.Write(ctx, who, func(tx pgx.Tx, _ int64) error {
		// Read again under the lock of the space, so that both sides are of one moment.
		before, err := s.linesInSight(ctx, tx, from, into)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "SELECT merge_category($1, $2)", from, into); err != nil {
			return err
		}
		after, err := s.linesInSight(ctx, tx, from, into)
		if err != nil {
			return err
		}
		p.BudgetLines = mergedLines(before, after, from, into)
		return errTried
	})
	if errors.Is(err, errTried) {
		err = nil
	}
	return p, err
}

// MergeCategory puts what is in the category from, everywhere, into another, and removes it.
func (s *Service) MergeCategory(ctx context.Context, who store.Who, from, into uuid.UUID) error {
	return s.merge(ctx, who, from, into, (*Service).categoryMerge, "SELECT merge_category($1, $2)")
}

// PreviewPayeeMerge says what merging the payee from into another would touch.
func (s *Service) PreviewPayeeMerge(ctx context.Context, who store.Who, from, into uuid.UUID) (MergePreview, error) {
	return s.previewMerge(ctx, who, from, into, (*Service).payeeMerge)
}

// MergePayee puts the payee from, everywhere, into another; its name stays as another name of it.
func (s *Service) MergePayee(ctx context.Context, who store.Who, from, into uuid.UUID) error {
	return s.merge(ctx, who, from, into, (*Service).payeeMerge, "SELECT merge_payee($1, $2)")
}

// mergeOf is the merge that the action seq of the caller was, or nil.
func mergeOf(ctx context.Context, tx pgx.Tx, seq int64) (*merged, error) {
	var m merged
	err := tx.QueryRow(ctx, "SELECT after, object_id, action_ref, author FROM change_log WHERE space_id = "+base.CurSpace+
		" AND seq = $1 AND author = "+base.CurUser+" AND action = 'merge'", seq).Scan(&m, &m.id, &m.ref, &m.owner)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return &m, err
}

func checkMerge(ctx context.Context, tx pgx.Tx, seq int64, m merged) (p entries.UndoPreview, err error) {
	p = entries.UndoPreview{ActionRef: m.ref, Action: "merge", Merge: &entries.UndoneMerge{Kind: m.Kind, From: m.From, Into: m.Into}}
	if err := tx.QueryRow(ctx, "SELECT unmerge($1, false)", seq).Scan(&p.Possible); err != nil {
		return p, err
	}
	if !p.Possible {
		p.Reason = "changed"
	}
	return p, nil
}

func (s *Service) takeBackMerge(ctx context.Context, tx pgx.Tx, next, seq int64, m merged) error {
	var done bool
	if err := tx.QueryRow(ctx, "SELECT unmerge($1, true)", seq).Scan(&done); err != nil {
		return err
	}
	if !done {
		return base.Conflict("undo_blocked")
	}
	if _, err := tx.Exec(ctx, "SELECT return_rules($1)", seq); err != nil {
		return err
	}
	return base.Record(ctx, tx, next, base.Change{Object: m.Kind, ID: m.id, Owner: m.owner, Action: "undo", Undoes: seq})
}
