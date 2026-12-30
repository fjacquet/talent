package ledger

import (
	"cmp"
	"uuid"
)

// taxChoices are what a category may say; "" takes what is proposed, "none" refuses it.
var taxChoices = []string{"", "interest", "health", "insurance", "donation", "training", "childcare", "none"}

// taxHeadings gives the heading that applies to each category that has one: its own choice, else that
// of its mother, else what the starting list proposes for it, else for its mother.
func taxHeadings(categories []Category, starting map[uuid.UUID]string) map[uuid.UUID]string {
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

// proposedHeadings are those of the categories that still bear a name of the starting list.
func (s *Service) proposedHeadings(categories []Category) map[uuid.UUID]string {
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
