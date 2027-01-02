package names

import (
	"cmp"
	"context"
	_ "embed"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"uuid"

	"github.com/fjacquet/go-bankfiles/payee"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/logo"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
	"go.yaml.in/yaml/v3"
)

// The sites and logos of merchants. A name can be that of a person: it is turned into an address here
// only, and never sent anywhere but to the site so found.

//go:embed merchants.csv
var defaultMerchants []byte

type merchant struct{ name, site string }

// UseMerchants replaces the list of brands by that of a file of "name;site" lines.
func (s *Service) UseMerchants(file []byte) error {
	var list []merchant
	seen := map[string]bool{}
	for i, line := range strings.Split(string(file), "\n") {
		if line = strings.TrimSpace(line); line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, site, _ := strings.Cut(line, ";")
		key := payee.Key(name)
		clean, err := logo.Site(site)
		if key == "" || err != nil || seen[key] {
			return fmt.Errorf("line %d: want a name, once, and a site: \"name;www.example.org\"", i+1)
		}
		seen[key] = true
		list = append(list, merchant{key, clean})
	}
	if len(list) == 0 {
		return fmt.Errorf("no brand in the list")
	}
	// The longest name wins: "migros bank" before "migros".
	slices.SortStableFunc(list, func(a, b merchant) int { return len(b.name) - len(a.name) })
	s.merchants = list
	return nil
}

// seenIn is what the marks say of a category that a name was seen in; no category has none.
type seenIn struct{ shops, people bool }

// Titles, before a name, say that a person follows: no guess.
var Titles = map[string]bool{"m": true, "mr": true, "mrs": true, "ms": true, "mme": true, "mlle": true, "monsieur": true,
	"madame": true, "mademoiselle": true, "dr": true, "docteur": true, "doctor": true, "me": true, "maitre": true, "famille": true, "family": true}

// TradeWords are words of a trade or of a company: with one, a name is not taken for that of a person.
var TradeWords = WordSet("chez the au aux boulangerie boucherie pharmacie restaurant cafe bar hotel garage station parking " +
	"cabinet centre center kiosque kiosk coiffure librairie epicerie marche market shop store boutique magasin societe " +
	"association club atelier institut salon brasserie pizzeria kebab sushi auberge bistro tabac presse fleurs optique " +
	"cinema theatre musee piscine camping bio sport auto fils cie co sa sarl sas ag gmbh inc ltd llc")

// Particles stand between the words of a name, in capitals or not.
var Particles = WordSet("de du des d le la les l van von der den da di del y et und")

// Alone, these name no one in particular: a guess from one would be another's site.
var generic = WordSet("commune ville paiement achat twint paypal rue avenue route place facture loyer")

// WordSet makes a set of the words of a text.
func WordSet(words string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(words) {
		out[w] = true
	}
	return out
}

// personLike says whether a text may be a given name and family names: two or three words with a
// capital, no digit and no word of trade. A text without any capital says nothing: it counts too.
func personLike(name string) bool {
	if strings.ContainsFunc(name, unicode.IsDigit) {
		return false
	}
	capitals := strings.ContainsFunc(name, unicode.IsUpper)
	n := 0
	for _, w := range strings.FieldsFunc(name, func(r rune) bool { return unicode.IsSpace(r) || r == ',' }) {
		parts := strings.Fields(payee.Key(w))
		switch {
		case slices.ContainsFunc(parts, func(p string) bool { return TradeWords[p] }):
			return false
		case len(parts) == 0 || len(parts) == 1 && Particles[parts[0]]:
		case capitals && !unicode.IsUpper([]rune(w)[0]):
			return false
		default:
			n++
		}
	}
	return n == 2 || n == 3
}

// An address written in a text: after "www.", or with an ending that no name of a person has.
var address = regexp.MustCompile(`(?i)(^|[^\p{L}\p{N}@._-])((?:www\.[a-z0-9-]+(?:\.[a-z0-9-]+)+)|(?:(?:[a-z0-9-]{2,}\.)+(?:com|ch|fr|net|org|io|de|eu|uk|li|app|ai|shop)))($|[^\p{L}\p{N}@_-])`)

// SiteGuess is a site made from a name: kept only when the titles of its page hold the words.
type SiteGuess struct {
	Site  string
	Words []string
}

// lookup is what may be visited for a name: the sure sites in turn, then the guesses.
type lookup struct {
	sure  []string
	guess []SiteGuess
}

func sitesFor(merchants []merchant, name string, seen []seenIn, transfer bool) (l lookup) {
	if transfer || slices.ContainsFunc(seen, func(c seenIn) bool { return c.people }) {
		return l
	}
	add := func(site string) {
		if clean, err := logo.Site(site); err == nil && !slices.Contains(l.sure, clean) {
			l.sure = append(l.sure, clean)
		}
	}
	// An address of mail holds the name of its owner.
	mail := strings.Contains(name, "@")
	if m := address.FindStringSubmatch(name); m != nil && !mail {
		add(strings.TrimRight(m[2], "."))
	}
	key := payee.Key(name)
	for _, m := range merchants {
		if strings.Contains(" "+key+" ", " "+m.name+" ") {
			add(m.site)
			break
		}
	}
	// Guesses only where nothing sure is known, every category says shops and the text is not like the
	// name of a person.
	words := strings.Fields(key)
	if len(l.sure) > 0 || mail || len(seen) == 0 || slices.ContainsFunc(seen, func(c seenIn) bool { return !c.shops }) ||
		slices.ContainsFunc(words, func(w string) bool { return Titles[w] }) || personLike(name) {
		return l
	}
	word := func(w string, least int) bool { return len(w) >= least && strings.ContainsFunc(w, unicode.IsLetter) }
	try := func(used ...string) {
		for _, end := range []string{".ch", ".com", ".fr"} {
			if site, err := logo.Site(strings.Join(used, "") + end); err == nil {
				l.guess = append(l.guess, SiteGuess{site, used})
			}
		}
	}
	if len(words) == 0 || !word(words[0], 3) {
		return l
	}
	two := len(words) > 1 && word(words[1], 2)
	if two {
		try(words[0], words[1])
	}
	if !generic[words[0]] && !TradeWords[words[0]] && !Particles[words[0]] {
		try(words[0])
	}
	return l
}

// Titled says whether the titles of a page hold all the words.
func Titled(titles, words []string) bool {
	all := " " + payee.Key(strings.Join(titles, " ")) + " "
	return !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(all, " "+w+" ") })
}

// Wanted is a name without a logo, and where one may be found.
type Wanted struct {
	Key, Name string
	// Payees are those of this name that the caller sees and that have no logo.
	Payees []uuid.UUID
	// Family: a known name, or a payee that all see: what is found for it may be kept for the family.
	Family     bool
	Operations int
	Sure       []string
	Guess      []SiteGuess
}

// markedCategory is what LogoWanted reads of a category.
type markedCategory struct {
	parent        *uuid.UUID
	shops, people bool
}

// payeeUse is a payee that the caller sees, and what its operations say.
type payeeUse struct {
	id                      uuid.UUID
	name                    string
	shared, refused, logo   bool
	operations              int
	categories              []uuid.UUID
	transfer, uncategorized bool
}

// knownName is a known label that is a whole name.
type knownName struct {
	key, written, sense string
	category            uuid.UUID
}

type keptSite struct {
	site  string
	image bool
}

// logoName is what the books and the known names say of one cleaned name.
type logoName struct {
	w                                  Wanted
	seen                               []seenIn
	transfer, known, income, lacksLogo bool
}

// seenAs says what the marks of the category id say; false for one that is not there.
func seenAs(categories map[uuid.UUID]markedCategory, id uuid.UUID) (seenIn, bool) {
	c, there := categories[id]
	// A subcategory is of persons if its mother is.
	if there && c.parent != nil {
		c.people = c.people || categories[*c.parent].people
	}
	return seenIn{c.shops, c.people}, there
}

// merchantNames groups the payees, then the known names, by cleaned name.
func merchantNames(categories map[uuid.UUID]markedCategory, payees []payeeUse, known []knownName) map[string]logoName {
	names := map[string]logoName{}
	for _, p := range payees {
		key := payee.Key(p.name)
		n, there := names[key]
		if !there {
			n.w = Wanted{Key: key, Name: p.name}
		}
		n.transfer = n.transfer || p.transfer
		if p.uncategorized {
			n.seen = append(n.seen, seenIn{})
		}
		for _, id := range p.categories {
			if c, ok := seenAs(categories, id); ok {
				n.seen = append(n.seen, c)
			}
		}
		n.w.Family = n.w.Family || p.shared
		if !p.logo && !p.refused {
			n.w.Payees = append(n.w.Payees, p.id)
			n.w.Operations += p.operations
			n.lacksLogo = true
		}
		names[key] = n
	}
	for _, k := range known {
		n, there := names[k.key]
		if !there {
			n.w = Wanted{Key: k.key, Name: k.written}
		}
		n.known, n.w.Family = true, true
		n.income = n.income || k.sense == "income"
		if c, ok := seenAs(categories, k.category); ok {
			n.seen = append(n.seen, c)
		}
		names[k.key] = n
	}
	return names
}

// logoSearches keeps the names that a search would look up, each with where it may be found. kept are the
// sites that the family has, by label.
func logoSearches(merchants []merchant, names map[string]logoName, kept map[string]keptSite) (out []Wanted) {
	for _, key := range slices.Sorted(maps.Keys(names)) {
		n := names[key]
		k, there := kept[key]
		if !there {
			// What is kept for the chain holds for a shop without a site of its own.
			k, there = kept[cleanKey(n.w.Name)]
		}
		refused := there && k.site == ""
		// A known name that has its logo asks nothing more.
		if key == "" || refused || !n.lacksLogo && !(n.known && !k.image) {
			continue
		}
		// Who pays the family may well be a person: no guess.
		seen := n.seen
		if n.income {
			seen = append(slices.Clip(seen), seenIn{})
		}
		l := sitesFor(merchants, n.w.Name, seen, n.transfer)
		if k.site != "" && !n.transfer && !slices.ContainsFunc(seen, func(c seenIn) bool { return c.people }) {
			l.sure = []string{k.site}
		}
		w := n.w
		w.Sure, w.Guess = l.sure, l.guess
		if len(w.Sure) > 0 || len(w.Guess) > 0 {
			out = append(out, w)
		}
	}
	// The sure ones first, the most used first: they are the first to get the visits of a run.
	slices.SortStableFunc(out, func(a, b Wanted) int {
		return cmp.Or(cmp.Compare(min(len(b.Sure), 1), min(len(a.Sure), 1)), cmp.Compare(b.Operations, a.Operations))
	})
	return out
}

// LogoWanted lists the names that a search would look up: the payees the caller sees that are used and
// have no logo, and the known names, grouped by cleaned name. It asks nothing of the network.
func (s *Service) LogoWanted(ctx context.Context, who store.Who) (out []Wanted, err error) {
	var categories map[uuid.UUID]markedCategory
	var payees []payeeUse
	var known []knownName
	var kept map[string]keptSite
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		var member bool
		if err := tx.QueryRow(ctx, "SELECT is_member()").Scan(&member); err != nil {
			return err
		}
		if !member {
			return terms.ErrNotFound
		}
		var err error
		if categories, err = markedCategories(ctx, tx); err != nil {
			return err
		}
		if payees, err = s.payeeUses(ctx, tx); err != nil {
			return err
		}
		if known, err = knownNamesOf(ctx, tx); err != nil {
			return err
		}
		kept, err = keptSites(ctx, tx)
		return err
	})
	if err != nil {
		return nil, err
	}
	return logoSearches(s.merchants, merchantNames(categories, payees, known), kept), nil
}

func markedCategories(ctx context.Context, tx pgx.Tx) (map[uuid.UUID]markedCategory, error) {
	rows, err := tx.Query(ctx, "SELECT id, parent_id, shops, people FROM category WHERE space_id = "+base.CurSpace)
	if err != nil {
		return nil, err
	}
	out := map[uuid.UUID]markedCategory{}
	var id uuid.UUID
	var c markedCategory
	_, err = pgx.ForEachRow(rows, []any{&id, &c.parent, &c.shops, &c.people}, func() error {
		out[id] = c
		return nil
	})
	return out, err
}

// payeeUses are the used payees that the caller sees, the most used first. Every one counts for the
// exclusions, with a logo or not.
func (s *Service) payeeUses(ctx context.Context, tx pgx.Tx) ([]payeeUse, error) {
	rows, err := tx.Query(ctx, `SELECT p.id, p.name, p.shared, p.site_refused,
		  EXISTS (SELECT FROM logo g WHERE g.space_id = p.space_id AND g.payee_id = p.id),
		  count(DISTINCT o.id),
		  coalesce(array_agg(DISTINCT l.category_id) FILTER (WHERE l.category_id IS NOT NULL), '{}'),
		  coalesce(bool_or(l.kind = 'transfer'), false),
		  coalesce(bool_or(l.kind = 'category' AND l.category_id IS NULL), false)
		FROM payee p
		JOIN operation o ON o.space_id = p.space_id AND o.payee_id = p.id AND o.state <> 'cancelled' `+s.db.Readable("o")+`
		LEFT JOIN split l ON l.space_id = o.space_id AND l.operation_id = o.id
		WHERE p.space_id = `+base.CurSpace+` AND (p.shared OR p.owner_id = `+base.CurUser+`)
		GROUP BY p.space_id, p.id ORDER BY count(DISTINCT o.id) DESC, p.name, p.id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (p payeeUse, err error) {
		err = row.Scan(&p.id, &p.name, &p.shared, &p.refused, &p.logo, &p.operations, &p.categories, &p.transfer, &p.uncategorized)
		return p, err
	})
}

func knownNamesOf(ctx context.Context, tx pgx.Tx) ([]knownName, error) {
	rows, err := tx.Query(ctx, "SELECT label, written, sense, category_id FROM known_label WHERE space_id = "+base.CurSpace+
		" AND kind = 'name' ORDER BY position, label")
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (k knownName, err error) {
		err = row.Scan(&k.key, &k.written, &k.sense, &k.category)
		return k, err
	})
}

func keptSites(ctx context.Context, tx pgx.Tx) (map[string]keptSite, error) {
	rows, err := tx.Query(ctx, "SELECT label, coalesce(site, ''), image IS NOT NULL FROM known_site WHERE space_id = "+base.CurSpace)
	if err != nil {
		return nil, err
	}
	out := map[string]keptSite{}
	var key string
	var k keptSite
	_, err = pgx.ForEachRow(rows, []any{&key, &k.site, &k.image}, func() error {
		out[key] = k
		return nil
	})
	return out, err
}

// LogoChoice is what a person decided about a name: its site and picture, or, without a site, never again.
type LogoChoice struct {
	Key    string
	Payees []uuid.UUID
	Family bool
	Site   string
	Image  []byte
}

// ChooseLogos gives the payees their logo, and keeps for the family what is the family's: nothing of a
// payee that only the caller sees is written where others read.
func (s *Service) ChooseLogos(ctx context.Context, who store.Who, choices []LogoChoice) error {
	return base.Translate(s.db.WriteUnnumbered(ctx, who, func(tx pgx.Tx) error {
		var member bool
		if err := tx.QueryRow(ctx, "SELECT is_member()").Scan(&member); err != nil {
			return err
		}
		if !member {
			return terms.ErrNotFound
		}
		batch := &pgx.Batch{}
		for _, c := range choices {
			if c.Site == "" {
				batch.Queue("UPDATE payee SET site_refused = true WHERE space_id = "+base.CurSpace+" AND id IN ("+SeenPayee+OwnName+
					" AND id = ANY($1))", c.Payees)
			} else {
				batch.Queue("INSERT INTO logo (space_id, id, payee_id, site, image) SELECT "+base.CurSpace+", uuidv7(), id, $2, $3 FROM ("+
					SeenPayee+OwnName+" AND id = ANY($1)) p ON CONFLICT (space_id, payee_id) DO NOTHING", c.Payees, c.Site, c.Image)
			}
			if c.Family {
				batch.Queue("INSERT INTO known_site (space_id, label, site, image) VALUES ("+base.CurSpace+
					", $1, nullif($2, ''), $3) ON CONFLICT (space_id, label) DO UPDATE SET site = excluded.site, image = excluded.image",
					c.Key, c.Site, c.Image)
			}
		}
		return tx.SendBatch(ctx, batch).Close()
	}))
}

// TakeKnownLogosTx gives new payees the logo that the family keeps for their name, else for that of their chain. The caller
// gives the transaction of a Write and payees it has just created, without a logo, names[i] being that of
// ids[i].
func TakeKnownLogosTx(ctx context.Context, tx pgx.Tx, ids []uuid.UUID, names []string) error {
	keys, chains := make([]string, len(names)), make([]string, len(names))
	for i, name := range names {
		keys[i], chains[i] = payee.Key(name), cleanKey(name)
	}
	_, err := tx.Exec(ctx, `INSERT INTO logo (space_id, id, payee_id, site, image)
		SELECT k.space_id, uuidv7(), x.id, k.site, k.image FROM unnest($1::uuid[], $2::text[], $3::text[]) x(id, label, chain)
		JOIN LATERAL (SELECT * FROM known_site WHERE space_id = `+base.CurSpace+` AND label IN (x.label, x.chain)
		  ORDER BY label <> x.label LIMIT 1) k ON k.image IS NOT NULL`, ids, keys, chains)
	return err
}

// The fourth file: "name: site".
const sitesFile = "sites.yaml"

func (s *Service) exportSites(ctx context.Context, who store.Who) (text []byte, err error) {
	sites := map[string]string{}
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, "SELECT label, site FROM known_site WHERE space_id = "+base.CurSpace+" AND site IS NOT NULL")
		if err != nil {
			return err
		}
		var label, site string
		_, err = pgx.ForEachRow(rows, []any{&label, &site}, func() error {
			sites[label] = site
			return nil
		})
		return err
	})
	if err != nil {
		return nil, err
	}
	return yaml.Marshal(sites)
}

// readSites reads sites.yaml, as labels and sites.
func readSites(text string) (labels, sites []string, err error) {
	m := map[string]string{}
	if yaml.Unmarshal([]byte(text), &m) != nil {
		return nil, nil, base.Invalid("sites")
	}
	seen := map[string]bool{}
	for _, name := range slices.Sorted(maps.Keys(m)) {
		key, site := payee.Key(name), ""
		if site, err = logo.Site(m[name]); err != nil || key == "" || len([]rune(key)) > base.MaxLabel {
			return nil, nil, base.Invalid("sites")
		}
		if !seen[key] {
			seen[key] = true
			labels, sites = append(labels, key), append(sites, site)
		}
	}
	return labels, sites, nil
}

// importSites keeps the picture of a name whose site does not change; a search fetches the others.
func importSites(ctx context.Context, tx pgx.Tx, labels, sites []string) error {
	_, err := tx.Exec(ctx, `INSERT INTO known_site (space_id, label, site)
		SELECT `+base.CurSpace+`, l, s FROM unnest($1::text[], $2::text[]) x(l, s)
		ON CONFLICT (space_id, label) DO UPDATE SET site = excluded.site,
		  image = CASE WHEN known_site.site = excluded.site THEN known_site.image END`, labels, sites)
	return err
}
