package names

import (
	"cmp"
	"slices"
	"uuid"
)

// TaxChoices are what a category may say; "" takes what is proposed, "none" refuses it.
var TaxChoices = []string{"", "interest", "health", "insurance", "donation", "training", "childcare", "none"}

// TaxHeadings gives the heading that applies to each category that has one: its own choice, else that
// of its mother, else what the starting list proposes for it, else for its mother.
func TaxHeadings(categories []Category, starting map[uuid.UUID]string) map[uuid.UUID]string {
	byID := map[uuid.UUID]Category{}
	for _, c := range categories {
		byID[c.ID] = c
	}
	out := map[uuid.UUID]string{}
	for _, c := range categories {
		var mother Category
		if c.Parent != nil {
			mother = byID[*c.Parent]
		}
		if h := cmp.Or(c.Tax, mother.Tax, starting[c.ID], starting[mother.ID]); h != "" && h != "none" {
			out[c.ID] = h
		}
	}
	return out
}

// ProposedHeadings are those of the categories that still bear a name of the starting list.
func (s *Service) ProposedHeadings(categories []Category) map[uuid.UUID]string {
	out := map[uuid.UUID]string{}
	for _, c := range categories {
		for _, x := range s.starting {
			if x.Tax != "" && x.called(c.Name) {
				out[c.ID] = x.Tax
			}
		}
	}
	return out
}

// keptHeadings are the choices to write when the category id was renamed, so that it keeps the heading that its
// old name proposed: was and is are what the names propose before and after. None when somebody chose, for it or
// for its mother, or when the new name proposes one. Its daughters with a proposal of their own keep it too: the
// choice of their mother would go before.
func keptHeadings(before, after []Category, was, is map[uuid.UUID]string, id uuid.UUID) map[uuid.UUID]string {
	choice := func(list []Category, id uuid.UUID) string {
		i := slices.IndexFunc(list, func(c Category) bool { return c.ID == id })
		if i < 0 {
			return ""
		}
		return list[i].Tax
	}
	if was[id] == "" || is[id] != "" || choice(before, id) != "" {
		return nil
	}
	kept := map[uuid.UUID]string{id: was[id]}
	for _, c := range after {
		switch {
		case c.ID == id && (c.Tax != "" || c.Parent != nil && choice(after, *c.Parent) != ""):
			return nil
		case c.Parent != nil && *c.Parent == id && c.Tax == "" && is[c.ID] != "":
			kept[c.ID] = is[c.ID]
		}
	}
	return kept
}
