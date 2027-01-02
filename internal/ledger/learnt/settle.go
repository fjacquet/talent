package learnt

import (
	"context"
	"errors"
	"uuid"

	"github.com/fjacquet/go-bankfiles/payee"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// maxSettled is how many decisions one call takes.
const maxSettled = 1000

// Decision settles a payee in one direction. Once leaves the known name as it is, and so does Back, which
// returns to it the operations filed under Category; else the name takes the category, and Past also the
// operations that are still in the one it had. Known is what the person was shown that the name says.
type Decision struct {
	Payee    uuid.UUID `json:"payee_id"`
	Sense    string    `json:"sense"`
	Category uuid.UUID `json:"category_id"`
	Known    uuid.UUID `json:"known_category_id"`
	Once     bool      `json:"once"`
	Back     bool      `json:"back"`
	Past     bool      `json:"past"`
}

// Settle takes all the decisions, or none, and counts the operations it changed: one action, undone as one.
// The names are not in the history. An operation that the caller may not edit is left as it is without a word;
// one that a statement holds may change its category.
func (s *Service) Settle(ctx context.Context, who store.Who, list []Decision) (changed int, err error) {
	if len(list) == 0 || len(list) > maxSettled {
		return 0, base.Invalid("decisions")
	}
	err = s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		changed = 0
		b, err := s.loadTx(ctx, tx)
		if err != nil {
			return err
		}
		done := map[*group]bool{}
		for _, d := range list {
			if d.Sense != "expense" && d.Sense != "income" {
				return base.Invalid("sense")
			}
			if d.Once && d.Back {
				return base.Invalid("back")
			}
			// A payee out of sight answers like one that is not there.
			g := b.of[payeeKey(d.Sense, d.Payee)]
			if g == nil || g.payee == uuid.Nil() {
				return terms.ErrNotFound
			}
			if done[g] {
				return base.Invalid("decisions")
			}
			done[g] = true
			c, err := names.CategoryTx(ctx, tx, d.Category)
			if errors.Is(err, terms.ErrNotFound) || err == nil && c.Sense != d.Sense && c.Sense != "both" {
				return base.Invalid("category_id")
			} else if err != nil {
				return err
			}
			old := b.known.Exact(d.Sense, g.name)
			if old == nil || *old != d.Known {
				return base.Conflict("version_conflict")
			}
			if d.Back {
				n, err := s.backTx(ctx, tx, seq, g, c.ID, *old)
				if err != nil {
					return err
				}
				changed += n
				continue
			}
			if d.Once {
				if err := names.KeepOnceTx(ctx, tx, d.Sense, g.name, c.ID); err != nil {
					return err
				}
				continue
			}
			if err := names.SetKnownTx(ctx, tx, names.KnownLabel{Kind: "name", Sense: d.Sense, Label: g.name, Category: c.ID}); err != nil {
				return err
			}
			if !d.Past {
				continue
			}
			n, err := s.refileTx(ctx, tx, seq, g, *old, c)
			if err != nil {
				return err
			}
			changed += n
		}
		return nil
	})
	return changed, err
}

// backTx returns to known, what the name says, the operations of g that are under chosen, and counts them.
func (s *Service) backTx(ctx context.Context, tx pgx.Tx, seq int64, g *group, chosen, known uuid.UUID) (int, error) {
	to, err := names.CategoryTx(ctx, tx, known)
	if err != nil {
		return 0, err
	}
	return s.refileTx(ctx, tx, seq, g, chosen, to)
}

// refileTx puts under to the operations of g that the caller may edit and that are still in old, and counts them.
func (s *Service) refileTx(ctx context.Context, tx pgx.Tx, seq int64, g *group, old uuid.UUID, to names.Category) (int, error) {
	var ids []uuid.UUID
	for _, l := range g.lines {
		if old != to.ID && l.editable && l.category != nil && *l.category == old {
			ids = append(ids, l.id)
		}
	}
	if len(ids) == 0 {
		return 0, nil
	}
	return len(ids), s.entries.RefileTx(ctx, tx, seq, ids, to)
}

// SetNames changes many known labels at once, or forgets them without a category, and counts them. With past,
// the operations of the payees of those names that are still where each name said follow, as with Settle: one
// action, undone as one, the names apart. Words only change.
func (s *Service) SetNames(ctx context.Context, who store.Who, list []names.KnownLabel, category *uuid.UUID, past bool) (changed, operations int, err error) {
	if past && category == nil {
		return 0, 0, base.Invalid("past")
	}
	err = s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		operations = 0
		var b books
		if past {
			// What the names say is read before they change.
			if b, err = s.loadTx(ctx, tx); err != nil {
				return err
			}
		}
		if changed, err = names.SetKnownLabelsTx(ctx, tx, list, category); err != nil || !past {
			return err
		}
		to, err := names.CategoryTx(ctx, tx, *category)
		if err != nil {
			return err
		}
		done := map[*group]bool{}
		for _, l := range list {
			g := b.groups[groupKey{l.Sense, payee.Key(l.Label)}]
			old := b.known.Exact(l.Sense, l.Label)
			// A category of the other sense files nothing, as when settling.
			if l.Kind != "name" || g == nil || done[g] || old == nil || to.Sense != l.Sense && to.Sense != "both" {
				continue
			}
			done[g] = true
			n, err := s.refileTx(ctx, tx, seq, g, *old, to)
			if err != nil {
				return err
			}
			operations += n
		}
		return nil
	})
	if err != nil {
		return 0, 0, err
	}
	return changed, operations, nil
}

// AddMissing adds to the list the names that it lacks, and counts them.
func (s *Service) AddMissing(ctx context.Context, who store.Who) (added int, err error) {
	err = s.db.Write(ctx, who, func(tx pgx.Tx, _ int64) error {
		b, err := s.loadTx(ctx, tx)
		if err != nil {
			return err
		}
		_, missing := b.open()
		added = len(missing)
		return names.LearnTx(ctx, tx, missing)
	})
	return added, err
}
