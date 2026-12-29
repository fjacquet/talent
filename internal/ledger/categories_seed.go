package ledger

import (
	"cmp"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"slices"
	"strings"
	"uuid"

	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
	"go.yaml.in/yaml/v3"
)

//go:embed categories.yaml
var defaultCategories []byte

// The name camt-csv gives to what has no category.
const uncategorized = "Non Classé"

// Languages are those in which the server writes: names of categories, tax file, exports. French first:
// it is that of the "name" of categories.yaml and the default.
var Languages = []string{"fr", "en", "de", "it"}

type startingCategory struct {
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

// in is the name of the category in one of Languages.
func (c startingCategory) in(language string) string {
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
func (c startingCategory) called(name string) bool {
	return slices.ContainsFunc(Languages, func(l string) bool { return c.in(l) == name })
}

// UseCategories replaces the starting categories by those of a file.
func (s *Service) UseCategories(file []byte) error {
	list, err := completeCategories(file)
	if err == nil {
		s.starting = list
	}
	return err
}

// completeCategories reads a file in the format of categories.yaml. What it leaves out about a
// category known to the program is taken from there, so that the file of camt-csv, which has only
// names and keywords, gets icons.
func completeCategories(file []byte) ([]startingCategory, error) {
	known, err := readCategories(defaultCategories)
	if err != nil {
		return nil, err
	}
	list, err := readCategories(file)
	if err != nil {
		return nil, err
	}
	// A file that marks its own category of dividends or of their tax keeps the program's marks off.
	marked := func(mark func(startingCategory) *bool) bool {
		return slices.ContainsFunc(list, func(c startingCategory) bool { return mark(c) != nil })
	}
	ownDividends := marked(func(c startingCategory) *bool { return c.Dividends })
	ownWithholding := marked(func(c startingCategory) *bool { return c.Withholding })
	names := map[string]bool{}
	for i, c := range list {
		var d startingCategory
		if at := slices.IndexFunc(known, func(k startingCategory) bool { return k.Name == c.Name }); at >= 0 {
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
			if *name, err = cleanName(*name, "name"); err != nil {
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
		if !slices.Contains(taxChoices, c.Tax) {
			return nil, fmt.Errorf("category %q: unknown tax heading %q", c.Name, c.Tax)
		}
		if checkLook(&c.Icon, &c.Color) != nil {
			return nil, fmt.Errorf("category %q: unknown icon %q or color %q", c.Name, c.Icon, c.Color)
		}
		list[i] = c
	}
	return list, nil
}

func readCategories(file []byte) ([]startingCategory, error) {
	var f struct{ Categories []startingCategory }
	if err := yaml.Unmarshal(file, &f); err != nil {
		return nil, err
	}
	list := slices.DeleteFunc(f.Categories, func(c startingCategory) bool { return c.Name == uncategorized })
	if len(list) == 0 {
		return nil, errors.New("no category in the file")
	}
	return list, nil
}

// namesOf gives the names of the starting category called name, by language; nil for any other name.
func (s *Service) namesOf(name string) map[string]string {
	// One language after the other: a French name wins over the same word elsewhere.
	for _, language := range Languages {
		for _, x := range s.starting {
			if x.in(language) == name {
				names := map[string]string{}
				for _, l := range Languages {
					names[l] = x.in(l)
				}
				return names
			}
		}
	}
	return nil
}

func (s *Service) translate(list []Category) {
	for i := range list {
		list[i].Names = s.namesOf(list[i].Name)
	}
	headings := taxHeadings(list, s.proposedHeadings(list))
	fixed := s.fixed(list)
	for i := range list {
		list[i].TaxHeading, list[i].IsFixed = headings[list[i].ID], fixed[list[i].ID]
	}
}

// fixed tells which categories are hard to change: by their own choice, else that of their mother, else
// what the starting list says of them, else of their mother.
func (s *Service) fixed(categories []Category) map[uuid.UUID]bool {
	byID := map[uuid.UUID]Category{}
	for _, c := range categories {
		byID[c.ID] = c
	}
	proposed := func(c Category) *bool {
		if i := slices.IndexFunc(s.starting, func(x startingCategory) bool { return x.called(c.Name) }); i >= 0 {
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

// marked are the names, in every language and in small letters, of the categories that have a mark.
func (s *Service) marked(mark func(startingCategory) *bool) (names []string) {
	for _, c := range s.starting {
		if m := mark(c); m != nil && *m {
			for _, l := range Languages {
				names = append(names, strings.ToLower(c.in(l)))
			}
		}
	}
	return names
}

// SeedCategories gives a space without any category the starting ones, in one of Languages.
func (s *Service) SeedCategories(ctx context.Context, who store.Who, language string) error {
	if !slices.Contains(Languages, language) {
		return invalid("language")
	}
	return s.write(ctx, who, func(tx pgx.Tx, seq int64) error {
		var some bool
		err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM category WHERE space_id = "+curSpace+")").Scan(&some)
		if err != nil || some {
			return err
		}
		for _, x := range s.starting {
			c := Category{ID: uuid.NewV7(), Name: x.in(language), Sense: x.Sense, Icon: x.Icon, Color: x.Color}
			if err := addCategory(ctx, tx, seq, c); err != nil {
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
func markCategory(ctx context.Context, tx pgx.Tx, id uuid.UUID, from startingCategory) error {
	_, err := tx.Exec(ctx, "UPDATE category SET shops = $2, people = $3 WHERE space_id = "+curSpace+" AND id = $1",
		id, from.Shops != nil && *from.Shops, from.People != nil && *from.People)
	return err
}
