package ledger

import (
	"cmp"
	"context"
	"slices"
	"strings"
	"unicode/utf8"
	"uuid"

	"github.com/fjacquet/talent/internal/store"
	"github.com/fjacquet/talent/statement"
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

// AliasProposal is an alias that the names in sight suggest; Payees are some of them.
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
	familyPercent  = 90
)

// moveAliases gives the aliases of a category $1 that goes the one $2 that replaces it, or none.
const moveAliases = "UPDATE payee_alias SET category_id = $2 WHERE space_id = " + curSpace + " AND category_id = $1" +
	" AND ($2::uuid IS NULL OR EXISTS (SELECT FROM category WHERE space_id = " + curSpace + " AND id = $2))"

// aliases finds the alias by its starts.
type aliases map[string]*PayeeAlias

// of is the alias that takes a name, the longest start deciding, or nil.
func (a aliases) of(name string) *PayeeAlias {
	words := strings.Fields(labelKey(name))
	for n := len(words); n > 0; n-- {
		if x := a[strings.Join(words[:n], " ")]; x != nil {
			return x
		}
	}
	return nil
}

func byStart(list []PayeeAlias) aliases {
	out := aliases{}
	for i := range list {
		for _, start := range list[i].Starts {
			out[start] = &list[i]
		}
	}
	return out
}

func loadAliases(ctx context.Context, tx pgx.Tx) ([]PayeeAlias, error) {
	rows, err := tx.Query(ctx, `SELECT a.id, a.name, a.starts, a.category_id, coalesce(c.sense, '')
		FROM payee_alias a LEFT JOIN category c ON c.space_id = a.space_id AND c.id = a.category_id
		WHERE a.space_id = `+curSpace+` ORDER BY lower(a.name), a.id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (a PayeeAlias, err error) {
		err = row.Scan(&a.ID, &a.Name, &a.Starts, &a.Category, &a.sense)
		return a, err
	})
}

// payeesOf are the payees in sight that the alias takes.
func payeesOf(ctx context.Context, tx pgx.Tx, id uuid.UUID) ([]uuid.UUID, error) {
	list, err := loadAliases(ctx, tx)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, "SELECT id, name FROM payee WHERE space_id = "+curSpace)
	if err != nil {
		return nil, err
	}
	index, out := byStart(list), []uuid.UUID{}
	var payee uuid.UUID
	var name string
	_, err = pgx.ForEachRow(rows, []any{&payee, &name}, func() error {
		if a := index.of(name); a != nil && a.ID == id {
			out = append(out, payee)
		}
		return nil
	})
	return out, err
}

// check cleans what a person gives, the starts being compared as names are.
func (in *AliasInput) check() (err error) {
	if in.Name, err = cleanName(in.Name, "name"); err != nil {
		return err
	}
	starts := []string{}
	for _, s := range in.Starts {
		key := labelKey(s)
		if !searchable(s) || key == "" || utf8.RuneCountInString(key) > maxLabel {
			return invalid("starts")
		}
		if !slices.Contains(starts, key) {
			starts = append(starts, key)
		}
	}
	if len(starts) == 0 || len(starts) > maxStarts {
		return invalid("starts")
	}
	in.Starts = starts
	return nil
}

// free refuses a start that another alias has, and a category that is not there.
func (in *AliasInput) free(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	list, err := loadAliases(ctx, tx)
	if err != nil {
		return err
	}
	index := byStart(list)
	for _, s := range in.Starts {
		if a := index[s]; a != nil && a.ID != id {
			return &ErrRule{Code: "alias_start_taken", Field: "starts"}
		}
	}
	if in.Category != nil {
		_, err = category(ctx, tx, *in.Category)
	}
	return err
}

// CreateAlias adds an alias.
func (s *Service) CreateAlias(ctx context.Context, who store.Who, in AliasInput) (id uuid.UUID, err error) {
	if err := in.check(); err != nil {
		return id, err
	}
	id = uuid.NewV7()
	return id, s.write(ctx, who, func(tx pgx.Tx, seq int64) error {
		if err := in.free(ctx, tx, id); err != nil {
			return err
		}
		if err := insertAlias(ctx, tx, id, in); err != nil {
			return err
		}
		return record(ctx, tx, seq, Change{Object: "payee_alias", ID: id, Action: "create", After: in})
	})
}

func insertAlias(ctx context.Context, tx pgx.Tx, id uuid.UUID, in AliasInput) error {
	_, err := tx.Exec(ctx, "INSERT INTO payee_alias (space_id, id, name, starts, category_id) VALUES ("+curSpace+", $1, $2, $3, $4)",
		id, in.Name, in.Starts, in.Category)
	return err
}

func aliasBefore(ctx context.Context, tx pgx.Tx, id uuid.UUID) (AliasInput, error) {
	list, err := loadAliases(ctx, tx)
	if err != nil {
		return AliasInput{}, err
	}
	for _, a := range list {
		if a.ID == id {
			return AliasInput{a.Name, a.Starts, a.Category}, nil
		}
	}
	return AliasInput{}, ErrNotFound
}

// UpdateAlias replaces what an alias says.
func (s *Service) UpdateAlias(ctx context.Context, who store.Who, id uuid.UUID, in AliasInput) error {
	if err := in.check(); err != nil {
		return err
	}
	return s.write(ctx, who, func(tx pgx.Tx, seq int64) error {
		before, err := aliasBefore(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := in.free(ctx, tx, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "UPDATE payee_alias SET name = $2, starts = $3, category_id = $4 WHERE space_id = "+curSpace+" AND id = $1",
			id, in.Name, in.Starts, in.Category); err != nil {
			return err
		}
		return record(ctx, tx, seq, Change{Object: "payee_alias", ID: id, Action: "update", Before: before, After: in})
	})
}

// DeleteAlias forgets an alias. The payees and their operations are as they were before it.
func (s *Service) DeleteAlias(ctx context.Context, who store.Who, id uuid.UUID) error {
	return s.write(ctx, who, func(tx pgx.Tx, seq int64) error {
		before, err := aliasBefore(ctx, tx, id)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "DELETE FROM payee_alias WHERE space_id = "+curSpace+" AND id = $1", id); err != nil {
			return err
		}
		return record(ctx, tx, seq, Change{Object: "payee_alias", ID: id, Action: "delete", Before: before})
	})
}

// RefuseAlias keeps a start from being proposed to the caller again.
func (s *Service) RefuseAlias(ctx context.Context, who store.Who, start string) error {
	key := labelKey(start)
	if !searchable(start) || key == "" || utf8.RuneCountInString(key) > maxLabel {
		return invalid("start")
	}
	return s.write(ctx, who, func(tx pgx.Tx, _ int64) error {
		_, err := tx.Exec(ctx, "INSERT INTO payee_alias_refused (space_id, owner_id, start) VALUES ("+curSpace+", "+curUser+
			", $1) ON CONFLICT DO NOTHING", key)
		return err
	})
}

// Aliases lists those of the family, and proposes others from the payees in sight and the known names.
func (s *Service) Aliases(ctx context.Context, who store.Who) (list []PayeeAlias, proposals []AliasProposal, err error) {
	payees, err := s.PayeeList(ctx, who)
	if err != nil {
		return nil, nil, err
	}
	err = s.read(ctx, who, func(tx pgx.Tx) error {
		if list, err = loadAliases(ctx, tx); err != nil {
			return err
		}
		names := []namedCategory{}
		for _, p := range payees {
			names = append(names, namedCategory{p.Name, p.Category})
		}
		rows, err := tx.Query(ctx, "SELECT written, category_id FROM known_label WHERE space_id = "+curSpace+" AND kind = 'name'")
		if err != nil {
			return err
		}
		known, err := pgx.CollectRows(rows, pgx.RowToStructByPos[namedCategory])
		if err != nil {
			return err
		}
		rows, err = tx.Query(ctx, "SELECT start FROM payee_alias_refused WHERE space_id = "+curSpace)
		if err != nil {
			return err
		}
		refused, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		proposals = proposeAliases(append(names, known...), byStart(list), refused, s.brand)
		return nil
	})
	if list == nil {
		list = []PayeeAlias{}
	}
	return list, proposals, err
}

// brand says whether a text is exactly one of the brands we know.
func (s *Service) brand(key string) bool {
	return slices.ContainsFunc(s.merchants, func(m merchant) bool { return m.name == key })
}

type namedCategory struct {
	Name     string
	Category *uuid.UUID
}

// proposeAliases puts together the names that begin with the same word, when they are enough and the word
// is that of a brand: not one of trade ("hotel"), nor the given name of several people.
func proposeAliases(names []namedCategory, have aliases, refused []string, brand func(string) bool) []AliasProposal {
	type family struct {
		names []string
		keys  map[string]bool
		votes votes
		start []string // the words that all begin with
	}
	families := map[string]*family{}
	for _, n := range names {
		n.Name = statement.CleanPayee(n.Name) // as guess reads it
		if have.of(n.Name) != nil {
			continue
		}
		words := strings.Fields(cleanKey(n.Name))
		if len(words) == 0 || utf8.RuneCountInString(words[0]) < 3 || trade[words[0]] || generic[words[0]] || moves[words[0]] || particles[words[0]] || titles[words[0]] {
			continue
		}
		f := families[words[0]]
		if f == nil {
			f = &family{keys: map[string]bool{}, votes: votes{}, start: words}
			families[words[0]] = f
		}
		if key := labelKey(n.Name); !f.keys[key] {
			f.keys[key] = true
			f.names = append(f.names, n.Name)
			if n.Category != nil {
				f.votes[*n.Category]++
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
		slices.Sort(f.names)
		out = append(out, AliasProposal{cases.Title(language.Und).String(start), start, f.votes.winner(leastForFamily, familyPercent),
			f.names[:min(shownProposed, len(f.names))], len(f.names)})
	}
	slices.SortFunc(out, func(a, b AliasProposal) int { return cmp.Or(b.Count-a.Count, cmp.Compare(a.Start, b.Start)) })
	return out[:min(maxProposals, len(out))]
}

// underAliases puts the rows of payees that one alias takes under a row of their own, a single one too: two
// periods are then compared alike. bad gets the currencies of the sums that no amount can hold.
func underAliases(rows map[spendingKey]ReportRow, index aliases, bad map[string]bool) (map[spendingKey]ReportRow, map[spendingKey][]ReportRow) {
	out, children, names := map[spendingKey]ReportRow{}, map[spendingKey][]ReportRow{}, map[uuid.UUID]string{}
	for k, row := range rows {
		if a := index.of(row.Name); row.ID != nil && a != nil {
			group := spendingKey{k.currency, k.spent, a.ID}
			children[group], names[a.ID] = append(children[group], row), a.Name
		} else {
			out[k] = row
		}
	}
	for k, list := range children {
		var total apdSum
		count := 0
		for _, row := range list {
			total.add(row.Total)
			count += row.Count // an operation has one payee
		}
		sum, fits := total.money(k.currency)
		if !fits {
			bad[k.currency] = true
			continue
		}
		out[k] = ReportRow{ID: &k.top, Name: names[k.top], Total: sum, Count: count, Alias: true}
	}
	return out, children
}
