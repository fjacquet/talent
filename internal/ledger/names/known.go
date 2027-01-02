package names

import (
	"context"
	"maps"
	"slices"
	"strings"
	"unicode/utf8"
	"uuid"

	"github.com/fjacquet/go-bankfiles/payee"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
	"go.yaml.in/yaml/v3"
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
	maxWritten = 400
	shownKnown = 50
	// maxKnown is how many labels one call gives or changes at once.
	maxKnown = 1000
)

type knownKey struct{ kind, sense, label string }

// learnt is what the files of camt-csv and sites.yaml say.
type learnt struct {
	categories      []StartingCategory
	names           map[string]map[string]string // by sense, then by name: the category
	labelled, sites []string
}

func readKnown(files KnownFiles) (in learnt, err error) {
	if files.Categories != "" {
		if in.categories, err = CompleteCategories([]byte(files.Categories)); err != nil {
			return in, base.Invalid("categories")
		}
	}
	in.names = map[string]map[string]string{}
	for _, f := range []struct{ field, sense, text string }{
		{"creditors", "income", files.Creditors}, {"debtors", "expense", files.Debtors}} {
		m := map[string]string{}
		if yaml.Unmarshal([]byte(f.text), &m) != nil {
			return in, base.Invalid(f.field)
		}
		in.names[f.sense] = m
	}
	if in.labelled, in.sites, err = readSites(files.Sites); err != nil {
		return in, err
	}
	if len(in.categories) == 0 && len(in.names["income"]) == 0 && len(in.names["expense"]) == 0 && len(in.labelled) == 0 {
		return in, base.Invalid("")
	}
	return in, nil
}

// categoryNames finds a category of the family by a name, written for comparison. The first of a name
// keeps it.
type categoryNames map[string]uuid.UUID

func (ids categoryNames) know(name string, id uuid.UUID) {
	if _, there := ids[payee.Key(name)]; !there {
		ids[payee.Key(name)] = id
	}
}

// translate adds the names of list under which the family knows none yet, where it has the category
// under another language: a family created in another language has the same categories under other names.
func (ids categoryNames) translate(list []StartingCategory) {
	for _, c := range list {
		for _, l := range terms.Languages {
			if id, there := ids[payee.Key(c.In(l))]; there {
				ids.know(c.Name, id)
			}
		}
	}
}

// knownColumns are the labels to store, one column each.
type knownColumns struct {
	kinds, senses, labels, written []string
	categories                     []uuid.UUID
}

// knownLabels makes the labels of the words of the categories, then of the names, and counts both.
// ids holds every category of listed; a name of another is given back as unknown.
func knownLabels(listed []StartingCategory, names map[string]map[string]string, ids categoryNames) (
	out knownColumns, words, named int, unknown []UnknownLabel) {
	seen := map[knownKey]bool{}
	add := func(kind, sense, text string, category uuid.UUID) bool {
		key := knownKey{kind, sense, payee.Key(text)}
		// The first of two wins, as in camt-csv.
		if n := utf8.RuneCountInString(key.label); n == 0 || n > base.MaxLabel || utf8.RuneCountInString(text) > maxWritten || seen[key] {
			return false
		}
		seen[key] = true
		out.kinds, out.senses, out.labels = append(out.kinds, kind), append(out.senses, sense), append(out.labels, key.label)
		out.written, out.categories = append(out.written, text), append(out.categories, category)
		return true
	}
	for _, c := range listed {
		for _, word := range c.Keywords {
			if add("word", "both", word, ids[payee.Key(c.Name)]) {
				words++
			}
		}
	}
	for _, sense := range []string{"expense", "income"} {
		for _, name := range slices.Sorted(maps.Keys(names[sense])) {
			category := names[sense][name]
			if category == uncategorized {
				continue
			}
			id, there := ids[payee.Key(category)]
			if !there {
				unknown = append(unknown, UnknownLabel{name, category})
			} else if add("name", sense, name, id) {
				named++
			}
		}
	}
	return out, words, named, unknown
}

// ImportKnown takes in what camt-csv has learnt. The categories the family lacks are made. A label
// already known takes the category of the file.
func (s *Service) ImportKnown(ctx context.Context, who store.Who, files KnownFiles) (out KnownResult, err error) {
	out.Unknown = []UnknownLabel{}
	in, err := readKnown(files)
	if err != nil {
		return out, err
	}
	err = s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		ids, err := s.categoryNames(ctx, tx, in.categories)
		if err != nil {
			return err
		}
		if out.Categories, err = addListed(ctx, tx, seq, in.categories, ids); err != nil {
			return err
		}
		rows, words, named, unknown := knownLabels(in.categories, in.names, ids)
		out.Words, out.Names, out.Unknown = words, named, append(out.Unknown, unknown...)
		out.Sites = len(in.labelled)
		if err := importSites(ctx, tx, in.labelled, in.sites); err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO known_label (space_id, kind, sense, label, written, category_id, position)
			SELECT `+base.CurSpace+`, k, s, l, w, c, n
			FROM unnest($1::text[], $2::text[], $3::text[], $4::text[], $5::uuid[]) WITH ORDINALITY AS x(k, s, l, w, c, n)
			ON CONFLICT (space_id, kind, sense, label) DO UPDATE
			SET written = excluded.written, category_id = excluded.category_id, position = excluded.position`,
			rows.kinds, rows.senses, rows.labels, rows.written, rows.categories)
		return err
	})
	return out, err
}

// categoryNames are the categories of the family under their names, and under those of the starting
// categories and of listed.
func (s *Service) categoryNames(ctx context.Context, tx pgx.Tx, listed []StartingCategory) (categoryNames, error) {
	rows, err := tx.Query(ctx, SelectCategories+" ORDER BY id")
	if err != nil {
		return nil, err
	}
	have, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Category])
	if err != nil {
		return nil, err
	}
	ids := categoryNames{}
	for _, c := range have {
		ids.know(c.Name, c.ID)
	}
	ids.translate(s.starting)
	ids.translate(listed)
	return ids, nil
}

// addListed makes the categories of listed that the family lacks, adds them to ids and counts them.
func addListed(ctx context.Context, tx pgx.Tx, seq int64, listed []StartingCategory, ids categoryNames) (made int, err error) {
	for _, x := range listed {
		if _, there := ids[payee.Key(x.Name)]; there {
			continue
		}
		c := Category{ID: uuid.NewV7(), Name: x.Name, Sense: x.Sense, Icon: x.Icon, Color: x.Color}
		if err := AddCategoryTx(ctx, tx, seq, c); err != nil {
			return made, err
		}
		if err := markCategory(ctx, tx, c.ID, x); err != nil {
			return made, err
		}
		ids.know(c.Name, c.ID)
		made++
	}
	return made, nil
}

// KnownLabel is a whole name in one direction, or a word, for which Sense is "both".
type KnownLabel struct {
	Kind     string    `json:"kind"`
	Sense    string    `json:"sense"`
	Label    string    `json:"label"`
	Category uuid.UUID `json:"category_id"`
}

func (l KnownLabel) key() (knownKey, error) {
	key := knownKey{l.Kind, l.Sense, payee.Key(l.Label)}
	switch n := utf8.RuneCountInString(key.label); {
	// Not base.Searchable: a file may hold a name longer than what is searched for.
	case !utf8.ValidString(l.Label) || strings.ContainsRune(l.Label, 0) || n == 0 || n > base.MaxLabel || utf8.RuneCountInString(l.Label) > maxWritten:
		return key, base.Invalid("label")
	case l.Kind == "name" && (l.Sense == "expense" || l.Sense == "income"), l.Kind == "word" && l.Sense == "both":
		return key, nil
	}
	return key, base.Invalid("sense")
}

// KnownLabels gives the first of those that contain search, more of them with all, and how many do.
func (s *Service) KnownLabels(ctx context.Context, who store.Who, search string, all bool) (list []KnownLabel, count int, err error) {
	if !base.Searchable(search) {
		return nil, 0, base.Invalid("search")
	}
	const from = " FROM known_label WHERE space_id = " + base.CurSpace + " AND strpos(label, $1) > 0"
	shown := shownKnown
	if all {
		shown = maxKnown
	}
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, "SELECT count(*)"+from, payee.Key(search)).Scan(&count); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, "SELECT kind, sense, written, category_id"+from+" ORDER BY label, kind, sense LIMIT $2", payee.Key(search), shown)
		if err != nil {
			return err
		}
		list, err = pgx.CollectRows(rows, pgx.RowToStructByPos[KnownLabel])
		return err
	})
	return list, count, err
}

// insertKnown adds one label after the others; what to do when it is there already follows.
const insertKnown = `INSERT INTO known_label (space_id, kind, sense, label, written, category_id, position)
	SELECT ` + base.CurSpace + `, $1, $2, $3, $4, $5, coalesce(max(position), 0) + 1 FROM known_label WHERE space_id = ` + base.CurSpace + `
	ON CONFLICT (space_id, kind, sense, label) DO `

// SetKnownLabel adds a label or changes its category. A new word comes after the others.
func (s *Service) SetKnownLabel(ctx context.Context, who store.Who, l KnownLabel) error {
	if _, err := l.key(); err != nil {
		return err
	}
	return s.db.Write(ctx, who, func(tx pgx.Tx, _ int64) error {
		if _, err := CategoryTx(ctx, tx, l.Category); err != nil {
			return err
		}
		return SetKnownTx(ctx, tx, l)
	})
}

// SetKnownTx is SetKnownLabel for a category that the caller has read.
func SetKnownTx(ctx context.Context, tx pgx.Tx, l KnownLabel) error {
	key, err := l.key()
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, insertKnown+"UPDATE SET written = excluded.written, category_id = excluded.category_id",
		key.kind, key.sense, key.label, strings.TrimSpace(l.Label), l.Category)
	if err != nil {
		return err
	}
	// What the name now says is not "just this once".
	return ForgetOnceTx(ctx, tx, OncePair{key.sense, key.label, l.Category})
}

// DeleteKnownLabel forgets a label; one that is not there is no error.
func (s *Service) DeleteKnownLabel(ctx context.Context, who store.Who, l KnownLabel) error {
	key, err := l.key()
	if err != nil {
		return err
	}
	return s.db.Write(ctx, who, func(tx pgx.Tx, _ int64) error {
		_, err := tx.Exec(ctx, "DELETE FROM known_label WHERE space_id = "+base.CurSpace+" AND kind = $1 AND sense = $2 AND label = $3",
			key.kind, key.sense, key.label)
		if err != nil {
			return err
		}
		return forgetNamesOnceTx(ctx, tx, []string{key.sense}, []string{key.label})
	})
}

// SetKnownLabelsTx puts all the labels of list under category, or forgets them without one, and counts them.
// All or none: a label that is not there refuses the whole. The category of each label of list is not read.
func SetKnownLabelsTx(ctx context.Context, tx pgx.Tx, list []KnownLabel, category *uuid.UUID) (changed int, err error) {
	if len(list) == 0 || len(list) > maxKnown {
		return 0, base.Invalid("labels")
	}
	var kinds, senses, labels []string
	var pairs []OncePair
	seen := map[knownKey]bool{}
	for _, l := range list {
		key, err := l.key()
		if err != nil {
			return 0, err
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		kinds, senses, labels = append(kinds, key.kind), append(senses, key.sense), append(labels, key.label)
		if category != nil {
			pairs = append(pairs, OncePair{key.sense, key.label, *category})
		}
	}
	const these = " unnest($1::text[], $2::text[], $3::text[]) AS x(k, s, l) "
	const match = " WHERE n.space_id = " + base.CurSpace + " AND n.kind = x.k AND n.sense = x.s AND n.label = x.l"
	sql, args := "DELETE FROM known_label n USING"+these+match, []any{kinds, senses, labels}
	if category != nil {
		if _, err := CategoryTx(ctx, tx, *category); err != nil {
			return 0, err
		}
		sql, args = "UPDATE known_label n SET category_id = $4 FROM"+these+match, append(args, *category)
	}
	tag, err := tx.Exec(ctx, sql, args...)
	if err != nil {
		return 0, err
	}
	if changed = int(tag.RowsAffected()); changed != len(seen) {
		return 0, terms.ErrNotFound
	}
	if category == nil {
		return changed, forgetNamesOnceTx(ctx, tx, senses, labels)
	}
	return changed, ForgetOnceTx(ctx, tx, pairs...)
}

// ExportKnown writes one of the files again, in the format that camt-csv and ImportKnown read.
func (s *Service) ExportKnown(ctx context.Context, who store.Who, file string) (text []byte, err error) {
	if file == sitesFile {
		return s.exportSites(ctx, who)
	}
	sense := map[string]string{"creditors.yaml": "income", "debtors.yaml": "expense", "categories.yaml": "both"}[file]
	if sense == "" {
		return nil, terms.ErrNotFound
	}
	var out any
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, SelectCategories+" ORDER BY name, id")
		if err != nil {
			return err
		}
		categories, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Category])
		if err != nil {
			return err
		}
		rows, err = tx.Query(ctx, "SELECT kind, sense, written, category_id FROM known_label WHERE space_id = "+base.CurSpace+
			" AND sense = $1 ORDER BY position, label", sense)
		if err != nil {
			return err
		}
		labels, err := pgx.CollectRows(rows, pgx.RowToStructByPos[KnownLabel])
		if err != nil {
			return err
		}
		if file == "categories.yaml" {
			out = wordsFile(categories, labels)
		} else {
			out = namesFile(categories, labels)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return yaml.Marshal(out)
}

// namesFile is creditors.yaml or debtors.yaml: the category of each name.
func namesFile(categories []Category, labels []KnownLabel) map[string]string {
	names := map[uuid.UUID]string{}
	for _, c := range categories {
		names[c.ID] = c.Name
	}
	out := map[string]string{}
	for _, l := range labels {
		out[l.Label] = names[l.Category]
	}
	return out
}

type wordsEntry struct {
	Name, Sense, Icon, Color string
	Keywords                 []string
}

type wordsList struct{ Categories []wordsEntry }

// wordsFile is categories.yaml: every category with its words. labels are in the order of the words.
func wordsFile(categories []Category, labels []KnownLabel) wordsList {
	names, words := map[uuid.UUID]string{}, map[uuid.UUID][]string{}
	for _, c := range categories {
		names[c.ID] = c.Name
	}
	for _, l := range labels {
		words[l.Category] = append(words[l.Category], l.Label)
	}
	list := wordsList{[]wordsEntry{}}
	for _, c := range categories {
		list.Categories = append(list.Categories, wordsEntry{c.Name, c.Sense, c.Icon, c.Color, words[c.ID]})
	}
	// The first word found counts: the categories keep the order of their words.
	first := map[string]int{}
	for i, l := range slices.Backward(labels) {
		first[names[l.Category]] = i - len(labels)
	}
	slices.SortStableFunc(list.Categories, func(a, b wordsEntry) int { return first[a.Name] - first[b.Name] })
	return list
}
