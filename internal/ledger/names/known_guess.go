package names

import (
	"context"
	"uuid"

	"github.com/fjacquet/go-bankfiles/payee"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// The category that a bank's text calls for, from the known names and words of the family (ADR-012).

type knownRule struct {
	kind, sense, label, written, categorySense string
	category                                   uuid.UUID
}

type inSense struct{ sense, name string }

// KnownNames is what the family knows to say the category of a text: known names, words and aliases.
type KnownNames struct {
	exact    map[inSense]uuid.UUID
	families map[string]payee.Families[uuid.UUID] // by sense
	words    []knownRule                          // the first one found counts
	aliases  AliasIndex
}

func cleanKey(text string) string { return payee.Key(payee.Alike(text)) }

func newKnownNames(rules []knownRule) *KnownNames {
	k := &KnownNames{exact: map[inSense]uuid.UUID{}, families: map[string]payee.Families[uuid.UUID]{}}
	named := map[string][]payee.Known[uuid.UUID]{}
	for _, r := range rules {
		if r.kind == "word" {
			k.words = append(k.words, r)
			continue
		}
		k.exact[inSense{r.sense, r.label}] = r.category
		named[r.sense] = append(named[r.sense], payee.Known[uuid.UUID]{Name: r.written, Category: r.category})
	}
	for sense, known := range named {
		k.families[sense] = payee.NewFamilies(known)
	}
	return k
}

// Exact is the category of the first text that is a known name, nil when none is.
func (k *KnownNames) Exact(sense string, texts ...string) *uuid.UUID {
	for _, text := range texts {
		if id, ok := k.exact[inSense{sense, payee.Key(text)}]; ok {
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
		if a := k.aliases.Of(payee.Clean(text)); a != nil && a.Category != nil && (a.sense == sense || a.sense == "both") {
			return a.Category
		}
	}
	if id, ok := k.families[sense].Category(texts...); ok {
		return &id
	}
	for _, text := range texts {
		// Without the town: Zurich is an insurance too.
		words := payee.WordsOf(text)
		for _, w := range k.words {
			if (w.categorySense == sense || w.categorySense == "both") && words.Has(w.label) {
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
