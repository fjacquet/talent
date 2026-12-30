package names

import (
	"cmp"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"slices"
	"strings"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
	"go.yaml.in/yaml/v3"
)

// DefaultCategories is the starting list that comes with the program.
//
//go:embed categories.yaml
var DefaultCategories []byte

// The name camt-csv gives to what has no category.
const uncategorized = "Non Classé"

// StartingCategory is a category of a starting list: its name in each language and what is proposed for it.
type StartingCategory struct {
	Name               string
	EN, DE, IT         string
	Sense, Icon, Color string
	Keywords           []string
	Shops, People      *bool // the marks of the search for logos; absent: those of the program
	// The category a dividend, and the tax withheld from it, are filed under.
	Dividends, Withholding *bool
	// The heading of the tax file it is proposed for.
	Tax string
	// Hard to change, as a rent is.
	Fixed *bool
}

// In is the name of the category in one of Languages.
func (c StartingCategory) In(language string) string {
	switch language {
	case "en":
		return c.EN
	case "de":
		return c.DE
	case "it":
		return c.IT
	}
	return c.Name
}

// called tells whether name is that of the category, in any language.
func (c StartingCategory) called(name string) bool {
	return slices.ContainsFunc(terms.Languages, func(l string) bool { return c.In(l) == name })
}

// UseCategories replaces the starting categories by those of a file.
func (s *Service) UseCategories(file []byte) error {
	list, err := CompleteCategories(file)
	if err == nil {
		s.starting = list
	}
	return err
}

// CompleteCategories reads a file in the format of categories.yaml. What it leaves out about a
// category known to the program is taken from there, so that the file of camt-csv, which has only
// names and keywords, gets icons.
func CompleteCategories(file []byte) ([]StartingCategory, error) {
	known, err := ReadCategories(DefaultCategories)
	if err != nil {
		return nil, err
	}
	list, err := ReadCategories(file)
	if err != nil {
		return nil, err
	}
	// A file that marks its own category of dividends or of their tax keeps the program's marks off.
	marked := func(mark func(StartingCategory) *bool) bool {
		return slices.ContainsFunc(list, func(c StartingCategory) bool { return mark(c) != nil })
	}
	ownDividends := marked(func(c StartingCategory) *bool { return c.Dividends })
	ownWithholding := marked(func(c StartingCategory) *bool { return c.Withholding })
	names := map[string]bool{}
	for i, c := range list {
		var d StartingCategory
		if at := slices.IndexFunc(known, func(k StartingCategory) bool { return k.Name == c.Name }); at >= 0 {
			d = known[at]
		}
		c.EN = cmp.Or(c.EN, d.EN, c.Name)
		c.DE = cmp.Or(c.DE, d.DE, c.Name)
		c.IT = cmp.Or(c.IT, d.IT, c.Name)
		c.Sense = cmp.Or(c.Sense, d.Sense, "expense")
		c.Icon = cmp.Or(c.Icon, d.Icon, Icons[0])
		c.Color = cmp.Or(c.Color, d.Color, Colors[0])
		c.Tax = cmp.Or(c.Tax, d.Tax)
		c.Shops, c.People = cmp.Or(c.Shops, d.Shops), cmp.Or(c.People, d.People)
		c.Fixed = cmp.Or(c.Fixed, d.Fixed)
		if !ownDividends {
			c.Dividends = d.Dividends
		}
		if !ownWithholding {
			c.Withholding = d.Withholding
		}
		for _, name := range []*string{&c.Name, &c.EN, &c.DE, &c.IT} {
			if *name, err = base.CleanName(*name, "name"); err != nil {
				return nil, fmt.Errorf("category %d: name: %w", i+1, err)
			}
		}
		if names[c.Name] {
			return nil, fmt.Errorf("category %q is there twice", c.Name)
		}
		names[c.Name] = true
		if !slices.Contains(senses, c.Sense) {
			return nil, fmt.Errorf("category %q: unknown sense %q", c.Name, c.Sense)
		}
		if !slices.Contains(TaxChoices, c.Tax) {
			return nil, fmt.Errorf("category %q: unknown tax heading %q", c.Name, c.Tax)
		}
		if checkLook(&c.Icon, &c.Color) != nil {
			return nil, fmt.Errorf("category %q: unknown icon %q or color %q", c.Name, c.Icon, c.Color)
		}
		list[i] = c
	}
	return list, nil
}

// ReadCategories reads the entries of a file in the format of categories.yaml, as they are written; the one
// for what has no category is left out.
func ReadCategories(file []byte) ([]StartingCategory, error) {
	var f struct{ Categories []StartingCategory }
	if err := yaml.Unmarshal(file, &f); err != nil {
		return nil, err
	}
	list := slices.DeleteFunc(f.Categories, func(c StartingCategory) bool { return c.Name == uncategorized })
	if len(list) == 0 {
		return nil, errors.New("no category in the file")
	}
	return list, nil
}

// NamesOf gives the names of the starting category called name, by language; nil for any other name.
func (s *Service) NamesOf(name string) map[string]string {
	// One language after the other: a French name wins over the same word elsewhere.
	for _, language := range terms.Languages {
		for _, x := range s.starting {
			if x.In(language) == name {
				names := map[string]string{}
				for _, l := range terms.Languages {
					names[l] = x.In(l)
				}
				return names
			}
		}
	}
	return nil
}

// Translate sets on each category what is computed on reading: its names in each language, its tax heading
// and whether it is hard to change. list must hold every category, for a mother counts for her children.
func (s *Service) Translate(list []Category) {
	for i := range list {
		list[i].Names = s.NamesOf(list[i].Name)
	}
	headings := TaxHeadings(list, s.ProposedHeadings(list))
	fixed := s.Fixed(list)
	for i := range list {
		list[i].TaxHeading, list[i].IsFixed = headings[list[i].ID], fixed[list[i].ID]
	}
}

// Fixed tells which categories are hard to change: by their own choice, else that of their mother, else
// what the starting list says of them, else of their mother.
func (s *Service) Fixed(categories []Category) map[uuid.UUID]bool {
	byID := map[uuid.UUID]Category{}
	for _, c := range categories {
		byID[c.ID] = c
	}
	proposed := func(c Category) *bool {
		if i := slices.IndexFunc(s.starting, func(x StartingCategory) bool { return x.called(c.Name) }); i >= 0 {
			return s.starting[i].Fixed
		}
		return nil
	}
	out := map[uuid.UUID]bool{}
	for _, c := range categories {
		var mother Category
		if c.Parent != nil {
			mother = byID[*c.Parent]
		}
		mark := cmp.Or(c.Fixed, mother.Fixed, proposed(c), proposed(mother))
		out[c.ID] = mark != nil && *mark
	}
	return out
}

// Marked are the names, in every language and in small letters, of the categories that have a mark.
func (s *Service) Marked(mark func(StartingCategory) *bool) (names []string) {
	for _, c := range s.starting {
		if m := mark(c); m != nil && *m {
			for _, l := range terms.Languages {
				names = append(names, strings.ToLower(c.In(l)))
			}
		}
	}
	return names
}

// SeedCategories gives a space without any category the starting ones, in one of Languages.
func (s *Service) SeedCategories(ctx context.Context, who store.Who, language string) error {
	if !slices.Contains(terms.Languages, language) {
		return base.Invalid("language")
	}
	return s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		var some bool
		err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM category WHERE space_id = "+base.CurSpace+")").Scan(&some)
		if err != nil || some {
			return err
		}
		for _, x := range s.starting {
			c := Category{ID: uuid.NewV7(), Name: x.In(language), Sense: x.Sense, Icon: x.Icon, Color: x.Color}
			if err := AddCategoryTx(ctx, tx, seq, c); err != nil {
				return err
			}
			if err := markCategory(ctx, tx, c.ID, x); err != nil {
				return err
			}
		}
		return nil
	})
}

// markCategory sets on a category made from a file what the search for logos asks of it. The marks stay
// with the category when it is renamed; one that a person makes has none.
func markCategory(ctx context.Context, tx pgx.Tx, id uuid.UUID, from StartingCategory) error {
	_, err := tx.Exec(ctx, "UPDATE category SET shops = $2, people = $3 WHERE space_id = "+base.CurSpace+" AND id = $1",
		id, from.Shops != nil && *from.Shops, from.People != nil && *from.People)
	return err
}
