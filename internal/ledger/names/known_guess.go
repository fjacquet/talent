package names

import (
	"context"
	"slices"
	"strings"
	"unicode/utf8"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/store"
	"github.com/fjacquet/talent/statement"
	"github.com/jackc/pgx/v5"
)

// The category that a bank's text calls for, from the known names and words of the family (ADR-012).

type knownRule struct {
	kind, sense, label, written, categorySense string
	category                                   uuid.UUID
}

type inSense struct{ sense, name string }

// votes counts the known names by category.
type votes map[uuid.UUID]int

// winner is the category of at least percent of the names, when there are least of them.
func (v votes) winner(least, percent int) *uuid.UUID {
	all := 0
	for _, n := range v {
		all += n
	}
	for id, n := range v {
		if all >= least && n*100 >= percent*all {
			return &id
		}
	}
	return nil
}

// KnownNames is what the family knows to say the category of a text: known names, words and aliases.
type KnownNames struct {
	exact    map[inSense]uuid.UUID
	cleaned  map[inSense]votes
	families map[inSense]votes // by the words that names begin with
	words    []knownRule       // the first one found counts
	aliases  AliasIndex
}

// beginnings are the first words of a name, then one less each time. One that says nothing, an article or
// a letter, names no family.
func beginnings(name string) (list []string) {
	words := strings.Fields(name)
	for n := len(words); n > 0; n-- {
		if slices.ContainsFunc(words[:n], func(w string) bool { return utf8.RuneCountInString(w) > 2 && !Particles[w] }) {
			list = append(list, strings.Join(words[:n], " "))
		}
	}
	return list
}

func cleanKey(text string) string { return base.LabelKey(statement.Alike(text)) }

func newKnownNames(rules []knownRule) *KnownNames {
	k := &KnownNames{map[inSense]uuid.UUID{}, map[inSense]votes{}, map[inSense]votes{}, nil, nil}
	vote := func(in map[inSense]votes, key inSense, category uuid.UUID) {
		if in[key] == nil {
			in[key] = votes{}
		}
		in[key][category]++
	}
	for _, r := range rules {
		if r.kind == "word" {
			k.words = append(k.words, r)
			continue
		}
		k.exact[inSense{r.sense, r.label}] = r.category
		name := cleanKey(r.written)
		vote(k.cleaned, inSense{r.sense, name}, r.category)
		for _, b := range beginnings(name) {
			vote(k.families, inSense{r.sense, b}, r.category)
		}
	}
	return k
}

// Exact is the category of the first text that is a known name, nil when none is.
func (k *KnownNames) Exact(sense string, texts ...string) *uuid.UUID {
	for _, text := range texts {
		if id, ok := k.exact[inSense{sense, base.LabelKey(text)}]; ok {
			return &id
		}
	}
	return nil
}

// Guess looks for the whole text among the known names, then for the category of the alias that takes it,
// then for the names that read the same once cleaned, then for the family of names that begin alike, then for a known word. Of two texts, the first
// decides within a step.
func (k *KnownNames) Guess(sense string, texts ...string) *uuid.UUID {
	if id := k.Exact(sense, texts...); id != nil {
		return id
	}
	for _, text := range texts {
		if a := k.aliases.Of(statement.CleanPayee(text)); a != nil && a.Category != nil && (a.sense == sense || a.sense == "both") {
			return a.Category
		}
	}
	for _, text := range texts {
		if id := k.cleaned[inSense{sense, cleanKey(text)}].winner(1, 100); id != nil {
			return id
		}
	}
	for _, text := range texts {
		for _, b := range beginnings(cleanKey(text)) {
			if id := k.families[inSense{sense, b}].winner(leastForFamily, familyPercent); id != nil {
				return id
			}
		}
	}
	for _, text := range texts {
		// Zurich is an insurance, and a town.
		spaced := " " + base.LabelKey(statement.WithoutTown(strings.TrimSpace(text))) + " "
		for _, w := range k.words {
			if (w.categorySense == sense || w.categorySense == "both") && strings.Contains(spaced, " "+w.label+" ") {
				return &w.category
			}
		}
	}
	return nil
}

// LoadKnownTx reads the known names, words and aliases of the space, to guess many texts. They are the
// family's: there is no right to check.
func LoadKnownTx(ctx context.Context, tx pgx.Tx) (*KnownNames, error) {
	rows, err := tx.Query(ctx, `SELECT k.kind, k.sense, k.label, k.written, c.sense, k.category_id
		FROM known_label k JOIN category c ON c.space_id = k.space_id AND c.id = k.category_id
		WHERE k.space_id = `+base.CurSpace+` ORDER BY k.position, k.label`)
	if err != nil {
		return nil, err
	}
	rules, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (r knownRule, err error) {
		err = row.Scan(&r.kind, &r.sense, &r.label, &r.written, &r.categorySense, &r.category)
		return r, err
	})
	if err != nil {
		return nil, err
	}
	list, err := LoadAliasesTx(ctx, tx)
	known := newKnownNames(rules)
	known.aliases = ByStart(list)
	return known, err
}

// Guess is the category that a text calls for, in each direction.
type Guess struct {
	Expense *uuid.UUID `json:"expense,omitempty"`
	Income  *uuid.UUID `json:"income,omitempty"`
}

// GuessCategory says what the known names and words make of a text.
func (s *Service) GuessCategory(ctx context.Context, who store.Who, text string) (g Guess, err error) {
	if !base.Searchable(text) {
		return g, base.Invalid("prefix")
	}
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		known, err := LoadKnownTx(ctx, tx)
		if err == nil {
			g = Guess{known.Guess("expense", text), known.Guess("income", text)}
		}
		return err
	})
	return g, err
}
