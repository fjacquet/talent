package names

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"unicode/utf8"
	"uuid"

	"github.com/fjacquet/go-bankfiles/payee"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

// An alias is a name above payees: it takes those whose name begins with one of its starts, in whole
// words. Nothing is written on a payee or an operation; two people may see different payees in it.

// PayeeAlias is one of them. Its category is proposed for what it takes.
type PayeeAlias struct {
	ID       uuid.UUID  `json:"id"`
	Name     string     `json:"name"`
	Starts   []string   `json:"starts"`
	Category *uuid.UUID `json:"category_id,omitempty"`
	sense    string     // of the category
}

// AliasInput is what a person gives of an alias.
type AliasInput struct {
	Name     string     `json:"name"`
	Starts   []string   `json:"starts"`
	Category *uuid.UUID `json:"category_id"`
}

// AliasProposal is an alias that the payees in sight suggest; Payees are some of the Count that it would take.
type AliasProposal struct {
	Name     string     `json:"name"`
	Start    string     `json:"start"`
	Category *uuid.UUID `json:"category_id,omitempty"`
	Payees   []string   `json:"payees"`
	Count    int        `json:"count"`
}

const (
	maxStarts      = 20
	maxProposals   = 30
	shownProposed  = 5
	leastForFamily = 3
)

// MoveAliases gives the aliases of a category $1 that goes the one $2 that replaces it, or none.
const MoveAliases = "UPDATE payee_alias SET category_id = $2 WHERE space_id = " + base.CurSpace + " AND category_id = $1" +
	" AND ($2::uuid IS NULL OR EXISTS (SELECT FROM category WHERE space_id = " + base.CurSpace + " AND id = $2))"

// AliasIndex finds the alias by its starts.
type AliasIndex map[string]*PayeeAlias

// Of is the alias that takes a name, the longest start deciding, or nil.
func (a AliasIndex) Of(name string) *PayeeAlias {
	words := strings.Fields(payee.Key(name))
	for n := len(words); n > 0; n-- {
		if x := a[strings.Join(words[:n], " ")]; x != nil {
			return x
		}
	}
	return nil
}

// ByStart indexes the aliases of list by each of their starts.
func ByStart(list []PayeeAlias) AliasIndex {
	out := AliasIndex{}
	for i := range list {
		for _, start := range list[i].Starts {
			out[start] = &list[i]
		}
	}
	return out
}

// LoadAliasesTx reads the aliases of the space, by name. They are the family's: there is no right to check.
func LoadAliasesTx(ctx context.Context, tx pgx.Tx) ([]PayeeAlias, error) {
	rows, err := tx.Query(ctx, `SELECT a.id, a.name, a.starts, a.category_id, coalesce(c.sense, '')
		FROM payee_alias a LEFT JOIN category c ON c.space_id = a.space_id AND c.id = a.category_id
		WHERE a.space_id = `+base.CurSpace+` ORDER BY lower(a.name), a.id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (a PayeeAlias, err error) {
		err = row.Scan(&a.ID, &a.Name, &a.Starts, &a.Category, &a.sense)
		return a, err
	})
}

// PayeesOfTx are the payees in sight that the alias takes.
func PayeesOfTx(ctx context.Context, tx pgx.Tx, id uuid.UUID) ([]uuid.UUID, error) {
	list, err := LoadAliasesTx(ctx, tx)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, "SELECT id, name FROM payee WHERE space_id = "+base.CurSpace)
	if err != nil {
		return nil, err
	}
	index, out := ByStart(list), []uuid.UUID{}
	var found uuid.UUID
	var name string
	_, err = pgx.ForEachRow(rows, []any{&found, &name}, func() error {
		if a := index.Of(name); a != nil && a.ID == id {
			out = append(out, found)
		}
		return nil
	})
	return out, err
}

// Check cleans what a person gives, the starts being compared as names are.
func (in *AliasInput) Check() (err error) {
	if in.Name, err = base.CleanName(in.Name, "name"); err != nil {
		return err
	}
	starts := []string{}
	for _, s := range in.Starts {
		key := payee.Key(s)
		if !base.Searchable(s) || key == "" || utf8.RuneCountInString(key) > base.MaxLabel {
			return base.Invalid("starts")
		}
		if !slices.Contains(starts, key) {
			starts = append(starts, key)
		}
	}
	if len(starts) == 0 || len(starts) > maxStarts {
		return base.Invalid("starts")
	}
	in.Starts = starts
	return nil
}

// free refuses a start that another alias has, and a category that is not there.
func (in *AliasInput) free(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	list, err := LoadAliasesTx(ctx, tx)
	if err != nil {
		return err
	}
	index := ByStart(list)
	for _, s := range in.Starts {
		if a := index[s]; a != nil && a.ID != id {
			return &terms.ErrRule{Code: "alias_start_taken", Field: "starts"}
		}
	}
	if in.Category != nil {
		_, err = CategoryTx(ctx, tx, *in.Category)
	}
	return err
}

// CreateAlias adds an alias.
func (s *Service) CreateAlias(ctx context.Context, who store.Who, in AliasInput) (id uuid.UUID, err error) {
	if err := in.Check(); err != nil {
		return id, err
	}
	id = uuid.NewV7()
	return id, s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		if err := in.free(ctx, tx, id); err != nil {
			return err
		}
		if err := insertAlias(ctx, tx, id, in); err != nil {
			return err
		}
		return base.Record(ctx, tx, seq, base.Change{Object: "payee_alias", ID: id, Action: "create", After: in})
	})
}

func insertAlias(ctx context.Context, tx pgx.Tx, id uuid.UUID, in AliasInput) error {
	_, err := tx.Exec(ctx, "INSERT INTO payee_alias (space_id, id, name, starts, category_id) VALUES ("+base.CurSpace+", $1, $2, $3, $4)",
		id, in.Name, in.Starts, in.Category)
	return err
}

func aliasBefore(ctx context.Context, tx pgx.Tx, id uuid.UUID) (AliasInput, error) {
	list, err := LoadAliasesTx(ctx, tx)
	if err != nil {
		return AliasInput{}, err
	}
	for _, a := range list {
		if a.ID == id {
			return AliasInput{a.Name, a.Starts, a.Category}, nil
		}
	}
	return AliasInput{}, terms.ErrNotFound
}

// UpdateAlias replaces what an alias says.
func (s *Service) UpdateAlias(ctx context.Context, who store.Who, id uuid.UUID, in AliasInput) error {
	if err := in.Check(); err != nil {
		return err
	}
	return s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		before, err := aliasBefore(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := in.free(ctx, tx, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "UPDATE payee_alias SET name = $2, starts = $3, category_id = $4 WHERE space_id = "+base.CurSpace+" AND id = $1",
			id, in.Name, in.Starts, in.Category); err != nil {
			return err
		}
		return base.Record(ctx, tx, seq, base.Change{Object: "payee_alias", ID: id, Action: "update", Before: before, After: in})
	})
}

// DeleteAlias forgets an alias. The payees and their operations are as they were before it.
func (s *Service) DeleteAlias(ctx context.Context, who store.Who, id uuid.UUID) error {
	return s.db.Write(ctx, who, func(tx pgx.Tx, seq int64) error {
		before, err := aliasBefore(ctx, tx, id)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "DELETE FROM payee_alias WHERE space_id = "+base.CurSpace+" AND id = $1", id); err != nil {
			return err
		}
		return base.Record(ctx, tx, seq, base.Change{Object: "payee_alias", ID: id, Action: "delete", Before: before})
	})
}

// RefuseAlias keeps a start from being proposed to the caller again.
func (s *Service) RefuseAlias(ctx context.Context, who store.Who, start string) error {
	key := payee.Key(start)
	if !base.Searchable(start) || key == "" || utf8.RuneCountInString(key) > base.MaxLabel {
		return base.Invalid("start")
	}
	return s.db.Write(ctx, who, func(tx pgx.Tx, _ int64) error {
		_, err := tx.Exec(ctx, "INSERT INTO payee_alias_refused (space_id, owner_id, start) VALUES ("+base.CurSpace+", "+base.CurUser+
			", $1) ON CONFLICT DO NOTHING", key)
		return err
	})
}

// Aliases lists those of the family, and proposes others from the payees in sight.
func (s *Service) Aliases(ctx context.Context, who store.Who) (list []PayeeAlias, proposals []AliasProposal, err error) {
	payees, err := s.PayeeList(ctx, who)
	if err != nil {
		return nil, nil, err
	}
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		if list, err = LoadAliasesTx(ctx, tx); err != nil {
			return err
		}
		names := []namedCategory{}
		for _, p := range payees {
			names = append(names, namedCategory{p.Name, p.Category})
		}
		rows, err := tx.Query(ctx, "SELECT start FROM payee_alias_refused WHERE space_id = "+base.CurSpace)
		if err != nil {
			return err
		}
		refused, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		proposals = proposeAliases(names, ByStart(list), refused, s.Brand)
		return nil
	})
	if list == nil {
		list = []PayeeAlias{}
	}
	return list, proposals, err
}

// Brand says whether a text is exactly one of the brands we know.
func (s *Service) Brand(key string) bool {
	return slices.ContainsFunc(s.merchants, func(m merchant) bool { return m.name == key })
}

type namedCategory struct {
	Name     string
	Category *uuid.UUID
}

// proposeAliases puts together the names that begin with the same word, when they are enough and the word
// is that of a brand: not one of trade ("hotel"), nor the given name of several people. Those that the alias
// would not take as they are written do not count.
func proposeAliases(names []namedCategory, have AliasIndex, refused []string, brand func(string) bool) []AliasProposal {
	type family struct {
		names      []string // cleaned, each once
		all        []string // as written
		keys       map[string]bool
		categories []uuid.UUID
		start      []string // the words that all begin with
	}
	families := map[string]*family{}
	for _, n := range names {
		written := n.Name
		n.Name = payee.Clean(n.Name) // as Guess reads it
		if have.Of(n.Name) != nil {
			continue
		}
		words := strings.Fields(cleanKey(n.Name))
		if len(words) == 0 || utf8.RuneCountInString(words[0]) < 3 || TradeWords[words[0]] || generic[words[0]] || Moves[words[0]] || Particles[words[0]] || Titles[words[0]] {
			continue
		}
		f := families[words[0]]
		if f == nil {
			f = &family{keys: map[string]bool{}, start: words}
			families[words[0]] = f
		}
		f.all = append(f.all, written)
		if key := payee.Key(n.Name); !f.keys[key] {
			f.keys[key] = true
			f.names = append(f.names, n.Name)
			if n.Category != nil {
				f.categories = append(f.categories, *n.Category)
			}
			for i := range f.start {
				if i >= len(words) || words[i] != f.start[i] {
					f.start = f.start[:i]
					break
				}
			}
		}
	}
	out := []AliasProposal{}
	for _, f := range families {
		start := strings.Join(f.start, " ")
		if len(f.names) < leastForFamily || slices.Contains(refused, start) ||
			!brand(start) && slices.ContainsFunc(f.names, personLike) {
			continue
		}
		alone := AliasIndex{start: &PayeeAlias{}}
		taken := slices.DeleteFunc(f.all, func(name string) bool { return alone.Of(name) == nil })
		if len(taken) < leastForFamily {
			continue
		}
		slices.Sort(taken)
		var category *uuid.UUID
		if id, ok := payee.Agreed(f.categories); ok {
			category = &id
		}
		out = append(out, AliasProposal{cases.Title(language.Und).String(start), start, category,
			taken[:min(shownProposed, len(taken))], len(taken)})
	}
	slices.SortFunc(out, func(a, b AliasProposal) int { return cmp.Or(b.Count-a.Count, cmp.Compare(a.Start, b.Start)) })
	return out[:min(maxProposals, len(out))]
}

// Moves are words that say money went to or came from somebody rather than a shop.
var Moves = WordSet("virement virt vir twint paypal transfer transfert ueberweisung überweisung uberweisung bonifico revolut to from")
