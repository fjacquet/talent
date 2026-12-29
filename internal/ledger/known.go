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

// KnownFiles are the three files of camt-csv and sites.yaml, as they are; each may be absent. Creditors name who
// pays the family, debtors whom it pays.
type KnownFiles struct {
	Categories string `json:"categories"`
	Creditors  string `json:"creditors"`
	Debtors    string `json:"debtors"`
	Sites      string `json:"sites"`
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
	Sites      int            `json:"sites"`
	Unknown    []UnknownLabel `json:"unknown"`
}

const (
	maxLabel   = 200
	maxWritten = 400
	shownKnown = 50
)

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

type knownKey struct{ kind, sense, label string }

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
	labelled, sites, err := readSites(files.Sites)
	if err != nil {
		return out, err
	}
	if len(listed) == 0 && len(names["income"]) == 0 && len(names["expense"]) == 0 && len(labelled) == 0 {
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
		// A family created in another language has the same categories under other names.
		translate := func(list []startingCategory) {
			for _, c := range list {
				for _, l := range Languages {
					if id, there := ids[labelKey(c.in(l))]; there {
						know(c.Name, id)
					}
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
			if err := markCategory(ctx, tx, c.ID, x); err != nil {
				return err
			}
			know(c.Name, c.ID)
			out.Categories++
		}

		var kinds, sides, labels, written []string
		var categories []uuid.UUID
		seen := map[knownKey]bool{}
		add := func(kind, sense, text string, category uuid.UUID) bool {
			key := knownKey{kind, sense, labelKey(text)}
			// The first of two wins, as in camt-csv.
			if n := utf8.RuneCountInString(key.label); n == 0 || n > maxLabel || utf8.RuneCountInString(text) > maxWritten || seen[key] {
				return false
			}
			seen[key] = true
			kinds, sides, labels = append(kinds, kind), append(sides, sense), append(labels, key.label)
			written, categories = append(written, text), append(categories, category)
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
		out.Sites = len(labelled)
		if err := importSites(ctx, tx, labelled, sites); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO known_label (space_id, kind, sense, label, written, category_id, position)
			SELECT `+curSpace+`, k, s, l, w, c, n
			FROM unnest($1::text[], $2::text[], $3::text[], $4::text[], $5::uuid[]) WITH ORDINALITY AS x(k, s, l, w, c, n)
			ON CONFLICT (space_id, kind, sense, label) DO UPDATE
			SET written = excluded.written, category_id = excluded.category_id, position = excluded.position`,
			kinds, sides, labels, written, categories)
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

// KnownLabel is a whole name in one direction, or a word, for which Sense is "both".
type KnownLabel struct {
	Kind     string    `json:"kind"`
	Sense    string    `json:"sense"`
	Label    string    `json:"label"`
	Category uuid.UUID `json:"category_id"`
}

func (l KnownLabel) key() (knownKey, error) {
	key := knownKey{l.Kind, l.Sense, labelKey(l.Label)}
	switch n := utf8.RuneCountInString(key.label); {
	case !searchable(l.Label) || n == 0 || n > maxLabel || utf8.RuneCountInString(l.Label) > maxWritten:
		return key, invalid("label")
	case l.Kind == "name" && (l.Sense == "expense" || l.Sense == "income"), l.Kind == "word" && l.Sense == "both":
		return key, nil
	}
	return key, invalid("sense")
}

// KnownLabels gives the first of those that contain search, and how many do.
func (s *Service) KnownLabels(ctx context.Context, who store.Who, search string) (list []KnownLabel, count int, err error) {
	if !searchable(search) {
		return nil, 0, invalid("search")
	}
	const from = " FROM known_label WHERE space_id = " + curSpace + " AND strpos(label, $1) > 0"
	err = s.read(ctx, who, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, "SELECT count(*)"+from, labelKey(search)).Scan(&count); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, "SELECT kind, sense, written, category_id"+from+" ORDER BY label, kind, sense LIMIT $2", labelKey(search), shownKnown)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, pgx.RowToStructByPos[KnownLabel])
		return err
	})
	return list, count, err
}

// SetKnownLabel adds a label or changes its category. A new word comes after the others.
func (s *Service) SetKnownLabel(ctx context.Context, who store.Who, l KnownLabel) error {
	key, err := l.key()
	if err != nil {
		return err
	}
	return s.write(ctx, who, func(tx pgx.Tx, _ int64) error {
		if _, err := category(ctx, tx, l.Category); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO known_label (space_id, kind, sense, label, written, category_id, position)
			SELECT `+curSpace+`, $1, $2, $3, $4, $5, coalesce(max(position), 0) + 1 FROM known_label WHERE space_id = `+curSpace+`
			ON CONFLICT (space_id, kind, sense, label) DO UPDATE SET written = excluded.written, category_id = excluded.category_id`,
			key.kind, key.sense, key.label, strings.TrimSpace(l.Label), l.Category)
		return err
	})
}

// DeleteKnownLabel forgets a label; one that is not there is no error.
func (s *Service) DeleteKnownLabel(ctx context.Context, who store.Who, l KnownLabel) error {
	key, err := l.key()
	if err != nil {
		return err
	}
	return s.write(ctx, who, func(tx pgx.Tx, _ int64) error {
		_, err := tx.Exec(ctx, "DELETE FROM known_label WHERE space_id = "+curSpace+" AND kind = $1 AND sense = $2 AND label = $3",
			key.kind, key.sense, key.label)
		return err
	})
}

// ExportKnown writes one of the files again, in the format that camt-csv and ImportKnown read.
func (s *Service) ExportKnown(ctx context.Context, who store.Who, file string) (text []byte, err error) {
	if file == sitesFile {
		return s.exportSites(ctx, who)
	}
	sense := map[string]string{"creditors.yaml": "income", "debtors.yaml": "expense", "categories.yaml": "both"}[file]
	if sense == "" {
		return nil, ErrNotFound
	}
	var out any
	err = s.read(ctx, who, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, selectCategories+" ORDER BY name, id")
		if err != nil {
			return err
		}
		categories, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Category])
		if err != nil {
			return err
		}
		rows, err = tx.Query(ctx, "SELECT kind, sense, written, category_id FROM known_label WHERE space_id = "+curSpace+
			" AND sense = $1 ORDER BY position, label", sense)
		if err != nil {
			return err
		}
		labels, err := pgx.CollectRows(rows, pgx.RowToStructByPos[KnownLabel])
		if err != nil {
			return err
		}
		names, words := map[uuid.UUID]string{}, map[uuid.UUID][]string{}
		for _, c := range categories {
			names[c.ID] = c.Name
		}
		mapping := map[string]string{}
		for _, l := range labels {
			words[l.Category] = append(words[l.Category], l.Label)
			mapping[l.Label] = names[l.Category]
		}
		out = mapping
		if file == "categories.yaml" {
			type entry struct {
				Name, Sense, Icon, Color string
				Keywords                 []string
			}
			list := struct{ Categories []entry }{[]entry{}}
			for _, c := range categories {
				list.Categories = append(list.Categories, entry{c.Name, c.Sense, c.Icon, c.Color, words[c.ID]})
			}
			// The first word found counts: the categories keep the order of their words.
			first := map[string]int{}
			for i, l := range slices.Backward(labels) {
				first[names[l.Category]] = i - len(labels)
			}
			slices.SortStableFunc(list.Categories, func(a, b entry) int { return first[a.Name] - first[b.Name] })
			out = list
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return yaml.Marshal(out)
}
