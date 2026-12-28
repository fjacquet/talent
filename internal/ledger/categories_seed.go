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

type startingCategory struct {
	Name               string
	EN                 string
	Sense, Icon, Color string
	Keywords           []string
	Shops, People      *bool // the marks of the search for logos; absent: those of the program
	// The category a dividend, and the tax withheld from it, are filed under.
	Dividends, Withholding *bool
	// The heading of the tax file it is proposed for.
	Tax string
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
		c.Sense = cmp.Or(c.Sense, d.Sense, "expense")
		c.Icon = cmp.Or(c.Icon, d.Icon, Icons[0])
		c.Color = cmp.Or(c.Color, d.Color, Colors[0])
		c.Tax = cmp.Or(c.Tax, d.Tax)
		c.Shops, c.People = cmp.Or(c.Shops, d.Shops), cmp.Or(c.People, d.People)
		if !ownDividends {
			c.Dividends = d.Dividends
		}
		if !ownWithholding {
			c.Withholding = d.Withholding
		}
		for _, name := range []*string{&c.Name, &c.EN} {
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
	for _, fr := range []bool{true, false} {
		for _, x := range s.starting {
			if fr && x.Name == name || !fr && x.EN == name {
				return map[string]string{"fr": x.Name, "en": x.EN}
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
	for i := range list {
		list[i].TaxHeading = headings[list[i].ID]
	}
}

// marked are the names, in both languages and in small letters, of the categories that have a mark.
func (s *Service) marked(mark func(startingCategory) *bool) (names []string) {
	for _, c := range s.starting {
		if m := mark(c); m != nil && *m {
			names = append(names, strings.ToLower(c.Name), strings.ToLower(c.EN))
		}
	}
	return names
}

// SeedCategories gives a space without any category the starting ones, in "fr" or "en".
func (s *Service) SeedCategories(ctx context.Context, who store.Who, language string) error {
	if language != "fr" && language != "en" {
		return invalid("language")
	}
	return s.write(ctx, who, func(tx pgx.Tx, seq int64) error {
		var some bool
		err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM category WHERE space_id = "+curSpace+")").Scan(&some)
		if err != nil || some {
			return err
		}
		for _, x := range s.starting {
			c := Category{ID: uuid.NewV7(), Name: x.EN, Sense: x.Sense, Icon: x.Icon, Color: x.Color}
			if language == "fr" {
				c.Name = x.Name
			}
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
