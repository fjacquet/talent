package ledger

import (
	"context"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
	"uuid"

	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
	"go.yaml.in/yaml/v3"
	"golang.org/x/text/unicode/norm"
)

// KnownFiles are the three files of camt-csv, as they are; each may be absent. Creditors name who
// pays the family, debtors whom it pays.
type KnownFiles struct {
	Categories string `json:"categories"`
	Creditors  string `json:"creditors"`
	Debtors    string `json:"debtors"`
}

// UnknownLabel is a name left out, because the family has no such category.
type UnknownLabel struct {
	Label    string `json:"label"`
	Category string `json:"category"`
}

// KnownResult says what the files gave.
type KnownResult struct {
	Categories int            `json:"categories"` // those the family did not have, now made
	Names      int            `json:"names"`
	Words      int            `json:"words"`
	Unknown    []UnknownLabel `json:"unknown"`
}

const maxLabel = 200

// labelKey writes a text of a bank for comparison: words in lower case, without accents or signs.
func labelKey(text string) string {
	var b strings.Builder
	for _, r := range norm.NFKD.String(text) {
		switch {
		case unicode.Is(unicode.Mn, r):
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(unicode.ToLower(r))
		default:
			b.WriteByte(' ')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

type knownLabel struct {
	kind, sense, label string
	category           uuid.UUID
}

// ImportKnown takes in what camt-csv has learnt. The categories the family lacks are made. A label
// already known takes the category of the file.
func (s *Service) ImportKnown(ctx context.Context, who store.Who, files KnownFiles) (out KnownResult, err error) {
	out.Unknown = []UnknownLabel{}
	var listed []startingCategory
	if files.Categories != "" {
		if listed, err = completeCategories([]byte(files.Categories)); err != nil {
			return out, invalid("categories")
		}
	}
	names := map[string]map[string]string{}
	for _, f := range []struct{ field, sense, text string }{
		{"creditors", "income", files.Creditors}, {"debtors", "expense", files.Debtors}} {
		m := map[string]string{}
		if yaml.Unmarshal([]byte(f.text), &m) != nil {
			return out, invalid(f.field)
		}
		names[f.sense] = m
	}
	if len(listed) == 0 && len(names["income"]) == 0 && len(names["expense"]) == 0 {
		return out, invalid("")
	}

	err = s.write(ctx, who, func(tx pgx.Tx, seq int64) error {
		rows, err := tx.Query(ctx, selectCategories+" ORDER BY id")
		if err != nil {
			return err
		}
		have, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Category])
		if err != nil {
			return err
		}
		ids := map[string]uuid.UUID{}
		know := func(name string, id uuid.UUID) {
			if _, there := ids[labelKey(name)]; !there {
				ids[labelKey(name)] = id
			}
		}
		for _, c := range have {
			know(c.Name, c.ID)
		}
		// A family created in English has the same categories under other names.
		translate := func(list []startingCategory) {
			for _, c := range list {
				if id, there := ids[labelKey(c.EN)]; there {
					know(c.Name, id)
				}
			}
		}
		translate(s.starting)
		translate(listed)
		for _, x := range listed {
			if _, there := ids[labelKey(x.Name)]; there {
				continue
			}
			c := Category{ID: uuid.NewV7(), Name: x.Name, Sense: x.Sense, Icon: x.Icon, Color: x.Color}
			if err := addCategory(ctx, tx, seq, c); err != nil {
				return err
			}
			know(c.Name, c.ID)
			out.Categories++
		}

		var labels []knownLabel
		seen := map[knownLabel]bool{}
		add := func(kind, sense, text string, category uuid.UUID) bool {
			key := knownLabel{kind: kind, sense: sense, label: labelKey(text)}
			// The first of two wins, as in camt-csv.
			if n := utf8.RuneCountInString(key.label); n == 0 || n > maxLabel || seen[key] {
				return false
			}
			seen[key] = true
			key.category = category
			labels = append(labels, key)
			return true
		}
		for _, c := range listed {
			for _, word := range c.Keywords {
				if add("word", "both", word, ids[labelKey(c.Name)]) {
					out.Words++
				}
			}
		}
		for _, sense := range []string{"expense", "income"} {
			for _, name := range slices.Sorted(maps.Keys(names[sense])) {
				category := names[sense][name]
				if category == uncategorized {
					continue
				}
				id, there := ids[labelKey(category)]
				if !there {
					out.Unknown = append(out.Unknown, UnknownLabel{name, category})
				} else if add("name", sense, name, id) {
					out.Names++
				}
			}
		}
		var kinds, sides, texts []string
		var categories []uuid.UUID
		for _, l := range labels {
			kinds, sides, texts, categories = append(kinds, l.kind), append(sides, l.sense), append(texts, l.label), append(categories, l.category)
		}
		_, err = tx.Exec(ctx, `INSERT INTO known_label (space_id, kind, sense, label, category_id, position)
			SELECT `+curSpace+`, k, s, l, c, n FROM unnest($1::text[], $2::text[], $3::text[], $4::uuid[]) WITH ORDINALITY AS x(k, s, l, c, n)
			ON CONFLICT (space_id, kind, sense, label) DO UPDATE SET category_id = excluded.category_id, position = excluded.position`,
			kinds, sides, texts, categories)
		return err
	})
	return out, err
}

// Guess is the category that a text calls for, in each direction.
type Guess struct {
	Expense *uuid.UUID `json:"expense,omitempty"`
	Income  *uuid.UUID `json:"income,omitempty"`
}

// GuessCategory looks for the whole text among the known names, then for a known word in it.
func (s *Service) GuessCategory(ctx context.Context, who store.Who, text string) (g Guess, err error) {
	if !searchable(text) {
		return g, invalid("prefix")
	}
	find := func(sense string) string {
		return `(SELECT k.category_id FROM known_label k JOIN category c ON c.space_id = k.space_id AND c.id = k.category_id
			WHERE k.space_id = ` + curSpace + ` AND (k.kind = 'name' AND k.sense = '` + sense + `' AND k.label = $1
				OR k.kind = 'word' AND c.sense IN ('` + sense + `', 'both') AND strpos(' ' || $1 || ' ', ' ' || k.label || ' ') > 0)
			ORDER BY k.kind, k.position LIMIT 1)`
	}
	err = s.read(ctx, who, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT "+find("expense")+", "+find("income"), labelKey(text)).Scan(&g.Expense, &g.Income)
	})
	return g, err
}
