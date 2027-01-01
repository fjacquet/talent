package names

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// Categories are common to the space: every member reads and changes them, and reads their history.

var senses = []string{"expense", "income", "both"}

// Icons and Colors are the closed lists of api/openapi.yaml; the first is the default.
var (
	Icons = []string{"tag", "shopping-basket", "utensils", "house", "key-round", "zap", "train-front", "car", "heart-pulse",
		"shield", "clapperboard", "plane", "landmark", "receipt", "gift", "briefcase", "coins", "piggy-bank", "shirt", "baby",
		"book-open", "paw-print", "dumbbell", "wrench", "phone"}
	Colors = []string{"slate", "green", "blue", "amber", "indigo", "red", "purple", "pink", "teal", "orange"}
)

// Category is one category; Parent is absent at the top level.
type Category struct {
	ID     uuid.UUID  `json:"id"`
	Name   string     `json:"name"`
	Sense  string     `json:"sense"`
	Parent *uuid.UUID `json:"parent_id,omitempty"`
	Icon   string     `json:"icon"`
	Color  string     `json:"color"`
	// Tax is the heading of the tax file as chosen, "none" refusing the proposed one; TaxHeading is the
	// one that applies, computed in Categories.
	Tax        string `json:"tax,omitempty"`
	TaxHeading string `json:"tax_heading,omitempty" db:"-"`
	// Fixed is whether it is hard to change, as chosen; IsFixed is what applies, computed like TaxHeading.
	Fixed   *bool `json:"fixed,omitempty"`
	IsFixed bool  `json:"is_fixed,omitempty" db:"-"`
	// Names are those of a starting category in each language, as long as it still bears one of them.
	Names map[string]string `json:"names,omitempty" db:"-"`
}

// CategoryInput creates a category.
type CategoryInput struct {
	Name   string     `json:"name"`
	Sense  string     `json:"sense"`
	Parent *uuid.UUID `json:"parent_id"`
	Icon   string     `json:"icon"`  // the default when absent
	Color  string     `json:"color"` // the default when absent
	Tax    string     `json:"tax"`   // what is proposed when absent
	Fixed  *bool      `json:"fixed"` // likewise
}

// CategoryPatch changes what it names. Parent counts only when Move is set: nil means the top level.
type CategoryPatch struct {
	Name, Sense *string
	Icon, Color *string
	// Tax "" goes back to what is proposed; on a renaming, UpdateCategory may write what the old name proposed.
	Tax    *string
	Fixed  *bool
	Move   bool
	Parent *uuid.UUID
}

// SelectCategories reads every category of the space, in the order of the fields of Category; a caller
// may add a condition or an order.
const SelectCategories = "SELECT id, name, sense, parent_id, icon, color, coalesce(tax, ''), fixed FROM category WHERE space_id = " + base.CurSpace

// checkLook refuses an icon or a color that is not of the lists; nil is one that is not given.
func checkLook(icon, color *string) error {
	if icon != nil && !slices.Contains(Icons, *icon) {
		return base.Invalid("icon")
	}
	if color != nil && !slices.Contains(Colors, *color) {
		return base.Invalid("color")
	}
	return nil
}

// Categories lists the categories of the space.
func (s *Service) Categories(ctx context.Context, who store.Who) (list []Category, err error) {
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		list, err = categoriesTx(ctx, tx)
		return err
	})
	s.Translate(list)
	return list, err
}

// categoriesTx reads every category of the space, without what Translate computes.
func categoriesTx(ctx context.Context, tx pgx.Tx) ([]Category, error) {
	rows, err := tx.Query(ctx, SelectCategories+" ORDER BY name, id")
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Category])
}

// CategoryTx reads one category, without what Translate computes; terms.ErrNotFound when the space has
// none of this id. Categories are the family's: there is no right to check.
func CategoryTx(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Category, error) {
	rows, err := tx.Query(ctx, SelectCategories+" AND id = $1", id)
	if err != nil {
		return Category{}, err
	}
	c, err := pgx.CollectExactlyOneRow(rows, pgx.RowToStructByPos[Category])
	if errors.Is(err, pgx.ErrNoRows) {
		err = terms.ErrNotFound
	}
	return c, err
}

// AddCategoryTx writes c and its history as it is, checking nothing: the caller gives the transaction and
// seq of a Write, and a category whose name and other fields it has already cleaned or checked.
func AddCategoryTx(ctx context.Context, tx pgx.Tx, seq int64, c Category) error {
	_, err := tx.Exec(ctx, "INSERT INTO category (space_id, id, name, sense, parent_id, icon, color, tax, fixed) VALUES ("+base.CurSpace+
		", $1, $2, $3, $4, $5, $6, nullif($7, ''), $8)", c.ID, c.Name, c.Sense, c.Parent, c.Icon, c.Color, c.Tax, c.Fixed)
	if err != nil {
		return err
	}
	return base.Record(ctx, tx, seq, base.Change{Object: "category", ID: c.ID, Action: "create", After: c})
}

// CreateCategory adds a category.
func (s *Service) CreateCategory(ctx context.Context, who store.Who, in CategoryInput) (out Category, err error) {
	out = Category{ID: uuid.NewV7(), Sense: in.Sense, Parent: in.Parent,
		Icon: cmp.Or(in.Icon, Icons[0]), Color: cmp.Or(in.Color, Colors[0]), Tax: in.Tax, Fixed: in.Fixed}
	if out.Name, err = base.CleanName(in.Name, "name"); err != nil {
		return out, err
	}
	if !slices.Contains(senses, in.Sense) {
		return out, base.Invalid("sense")
	}
	if !slices.Contains(TaxChoices, in.Tax) {
		return out, base.Invalid("tax")
	}
	if err := checkLook(&out.Icon, &out.Color); err != nil {
		return out, err
	}
	err = s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error { return AddCategoryTx(ctx, tx, seq, out) })
	return out, err
}

// UpdateCategory renames or moves a category. Renamed, it keeps the heading of the tax file that its name gave it.
func (s *Service) UpdateCategory(ctx context.Context, who store.Who, id uuid.UUID, p CategoryPatch) (out Category, err error) {
	if p.Name != nil {
		if *p.Name, err = base.CleanName(*p.Name, "name"); err != nil {
			return out, err
		}
	}
	if p.Sense != nil && !slices.Contains(senses, *p.Sense) {
		return out, base.Invalid("sense")
	}
	if p.Tax != nil && !slices.Contains(TaxChoices, *p.Tax) {
		return out, base.Invalid("tax")
	}
	if err := checkLook(p.Icon, p.Color); err != nil {
		return out, err
	}
	err = s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		before, err := CategoryTx(ctx, tx, id)
		if err != nil {
			return err
		}
		was, err := categoriesTx(ctx, tx)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `UPDATE category SET name = coalesce($2, name), sense = coalesce($3, sense),
			parent_id = CASE WHEN $4 THEN $5::uuid ELSE parent_id END,
			icon = coalesce($6, icon), color = coalesce($7, color),
			tax = CASE WHEN $8::text IS NULL THEN tax ELSE nullif($8, '') END,
			fixed = coalesce($9, fixed) WHERE space_id = `+base.CurSpace+` AND id = $1`,
			id, p.Name, p.Sense, p.Move, p.Parent, p.Icon, p.Color, p.Tax, p.Fixed)
		if err != nil {
			return err
		}
		is, err := categoriesTx(ctx, tx)
		if err != nil {
			return err
		}
		kept := keptHeadings(was, is, s.ProposedHeadings(was), s.ProposedHeadings(is), id)
		for _, c := range is {
			heading, keeps := kept[c.ID]
			if keeps {
				if _, err := tx.Exec(ctx, "UPDATE category SET tax = $2 WHERE space_id = "+base.CurSpace+" AND id = $1", c.ID, heading); err != nil {
					return err
				}
			}
			after := c
			after.Tax = cmp.Or(heading, c.Tax)
			switch {
			case c.ID == id:
				c, out = before, after
			case !keeps:
				continue
			}
			if err := base.Record(ctx, tx, seq, base.Change{Object: "category", ID: c.ID, Action: "update", Before: c, After: after}); err != nil {
				return err
			}
		}
		return nil
	})
	return out, err
}

// DeleteCategory moves every line to replacement, or to no category when it is nil, hidden accounts
// included, and answers the same whether there were any.
func (s *Service) DeleteCategory(ctx context.Context, who store.Who, id uuid.UUID, replacement *uuid.UUID) error {
	return s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		before, err := CategoryTx(ctx, tx, id)
		if err != nil {
			return err
		}
		// What names it goes on to the replacement; else it goes with the category.
		if _, err := tx.Exec(ctx, "UPDATE known_label SET category_id = $2 WHERE space_id = "+base.CurSpace+
			" AND category_id = $1 AND EXISTS (SELECT FROM category WHERE space_id = "+base.CurSpace+" AND id = $2)", id, replacement); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, MoveOnce, id, replacement); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, MoveAliases, id, replacement); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "SELECT move_rules($1, $2, $3)", id, replacement, seq); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "SELECT replace_schedule_category($1, $2)", id, replacement); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "SELECT replace_loan_category($1, $2)", id, replacement); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "SELECT delete_category($1, $2)", id, replacement); err != nil {
			return err
		}
		return base.Record(ctx, tx, seq, base.Change{Object: "category", ID: id, Action: "delete", Before: before,
			After: map[string]any{"replacement": replacement}})
	})
}
