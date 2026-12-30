package ledger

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
		key := labelKey(name)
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

// Before a name, these say that a person follows: no guess.
var titles = map[string]bool{"m": true, "mr": true, "mrs": true, "ms": true, "mme": true, "mlle": true, "monsieur": true,
	"madame": true, "mademoiselle": true, "dr": true, "docteur": true, "doctor": true, "me": true, "maitre": true, "famille": true, "family": true}

// Words of a trade or of a company: with one, a name is not taken for that of a person.
var trade = set("chez the au aux boulangerie boucherie pharmacie restaurant cafe bar hotel garage station parking " +
	"cabinet centre center kiosque kiosk coiffure librairie epicerie marche market shop store boutique magasin societe " +
	"association club atelier institut salon brasserie pizzeria kebab sushi auberge bistro tabac presse fleurs optique " +
	"cinema theatre musee piscine camping bio sport auto fils cie co sa sarl sas ag gmbh inc ltd llc")

// Words that stand between those of a name, in capitals or not.
var particles = set("de du des d le la les l van von der den da di del y et und")

// Alone, these name no one in particular: a guess from one would be another's site.
var generic = set("commune ville paiement achat twint paypal rue avenue route place facture loyer")

func set(words string) map[string]bool {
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
		parts := strings.Fields(labelKey(w))
		switch {
		case slices.ContainsFunc(parts, func(p string) bool { return trade[p] }):
			return false
		case len(parts) == 0 || len(parts) == 1 && particles[parts[0]]:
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

func (s *Service) lookup(name string, seen []seenIn, transfer bool) (l lookup) {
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
	key := labelKey(name)
	for _, m := range s.merchants {
		if strings.Contains(" "+key+" ", " "+m.name+" ") {
			add(m.site)
			break
		}
	}
	// Guesses only where nothing sure is known, every category says shops and the text is not like the
	// name of a person.
	words := strings.Fields(key)
	if len(l.sure) > 0 || mail || len(seen) == 0 || slices.ContainsFunc(seen, func(c seenIn) bool { return !c.shops }) ||
		slices.ContainsFunc(words, func(w string) bool { return titles[w] }) || personLike(name) {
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
	if !generic[words[0]] && !trade[words[0]] && !particles[words[0]] {
		try(words[0])
	}
	return l
}

// Titled says whether the titles of a page hold all the words.
func Titled(titles, words []string) bool {
	all := " " + labelKey(strings.Join(titles, " ")) + " "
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

// LogoWanted lists the names that a search would look up: the payees the caller sees that are used and
// have no logo, and the known names, grouped by cleaned name. It asks nothing of the network.
func (s *Service) LogoWanted(ctx context.Context, who store.Who) (out []Wanted, err error) {
	type name struct {
		w                Wanted
		seen             []seenIn
		transfer, known  bool
		income, refused  bool
		stored           string
		image, lacksLogo bool
	}
	names := map[string]*name{}
	at := func(text string) *name {
		key := labelKey(text)
		if names[key] == nil {
			names[key] = &name{w: Wanted{Key: key, Name: text}}
		}
		return names[key]
	}
	err = s.read(ctx, who, func(tx pgx.Tx) error {
		var member bool
		if err := tx.QueryRow(ctx, "SELECT is_member()").Scan(&member); err != nil {
			return err
		}
		if !member {
			return ErrNotFound
		}
		rows, err := tx.Query(ctx, "SELECT id, parent_id, shops, people FROM category WHERE space_id = "+curSpace)
		if err != nil {
			return err
		}
		type marked struct {
			parent        *uuid.UUID
			shops, people bool
		}
		categories := map[uuid.UUID]marked{}
		var cid uuid.UUID
		var c marked
		if _, err := pgx.ForEachRow(rows, []any{&cid, &c.parent, &c.shops, &c.people}, func() error {
			categories[cid] = c
			return nil
		}); err != nil {
			return err
		}
		see := func(n *name, id uuid.UUID) {
			c, there := categories[id]
			// A subcategory is of persons if its mother is.
			if there && c.parent != nil {
				c.people = c.people || categories[*c.parent].people
			}
			if there {
				n.seen = append(n.seen, seenIn{c.shops, c.people})
			}
		}

		// Every payee that the caller sees counts for the exclusions, with a logo or not.
		rows, err = tx.Query(ctx, `SELECT p.id, p.name, p.shared, p.site_refused,
			  EXISTS (SELECT FROM logo g WHERE g.space_id = p.space_id AND g.payee_id = p.id),
			  count(DISTINCT o.id),
			  coalesce(array_agg(DISTINCT l.category_id) FILTER (WHERE l.category_id IS NOT NULL), '{}'),
			  coalesce(bool_or(l.kind = 'transfer'), false),
			  coalesce(bool_or(l.kind = 'category' AND l.category_id IS NULL), false)
			FROM payee p
			JOIN operation o ON o.space_id = p.space_id AND o.payee_id = p.id AND o.state <> 'cancelled' `+s.readable("o")+`
			LEFT JOIN split l ON l.space_id = o.space_id AND l.operation_id = o.id
			WHERE p.space_id = `+curSpace+` AND (p.shared OR p.owner_id = `+curUser+`)
			GROUP BY p.space_id, p.id ORDER BY count(DISTINCT o.id) DESC, p.name, p.id`)
		if err != nil {
			return err
		}
		var id uuid.UUID
		var text string
		var shared, refused, has, transfer, unfiled bool
		var count int
		var used []uuid.UUID
		if _, err := pgx.ForEachRow(rows, []any{&id, &text, &shared, &refused, &has, &count, &used, &transfer, &unfiled}, func() error {
			n := at(text)
			n.transfer = n.transfer || transfer
			if unfiled {
				n.seen = append(n.seen, seenIn{})
			}
			for _, c := range used {
				see(n, c)
			}
			n.w.Family = n.w.Family || shared
			if !has && !refused {
				n.w.Payees = append(n.w.Payees, id)
				n.w.Operations += count
				n.lacksLogo = true
			}
			return nil
		}); err != nil {
			return err
		}

		rows, err = tx.Query(ctx, "SELECT label, written, sense, category_id FROM known_label WHERE space_id = "+curSpace+
			" AND kind = 'name' ORDER BY position, label")
		if err != nil {
			return err
		}
		var key, written, sense string
		var category uuid.UUID
		if _, err := pgx.ForEachRow(rows, []any{&key, &written, &sense, &category}, func() error {
			n := names[key]
			if n == nil {
				n = &name{w: Wanted{Key: key, Name: written}}
				names[key] = n
			}
			n.known, n.w.Family = true, true
			n.income = n.income || sense == "income"
			see(n, category)
			return nil
		}); err != nil {
			return err
		}

		rows, err = tx.Query(ctx, "SELECT label, coalesce(site, ''), image IS NOT NULL FROM known_site WHERE space_id = "+curSpace)
		if err != nil {
			return err
		}
		type keptSite struct {
			site  string
			image bool
		}
		sites := map[string]keptSite{}
		var k keptSite
		if _, err := pgx.ForEachRow(rows, []any{&key, &k.site, &k.image}, func() error {
			sites[key] = k
			return nil
		}); err != nil {
			return err
		}
		for key, n := range names {
			k, there := sites[key]
			if !there {
				// What is kept for the chain holds for a shop without a site of its own.
				k, there = sites[cleanKey(n.w.Name)]
			}
			if there {
				n.stored, n.image, n.refused = k.site, k.image, k.site == ""
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, key := range slices.Sorted(maps.Keys(names)) {
		n := names[key]
		// A known name that has its logo asks nothing more.
		if key == "" || n.refused || !n.lacksLogo && !(n.known && !n.image) {
			continue
		}
		// Who pays the family may well be a person: no guess.
		seen := n.seen
		if n.income {
			seen = append(seen, seenIn{})
		}
		l := s.lookup(n.w.Name, seen, n.transfer)
		if n.stored != "" && !n.transfer && !slices.ContainsFunc(seen, func(c seenIn) bool { return c.people }) {
			l.sure = []string{n.stored}
		}
		n.w.Sure = l.sure
		n.w.Guess = l.guess
		if len(n.w.Sure) > 0 || len(n.w.Guess) > 0 {
			out = append(out, n.w)
		}
	}
	// The sure ones first, the most used first: they are the first to get the visits of a run.
	slices.SortStableFunc(out, func(a, b Wanted) int {
		return cmp.Or(cmp.Compare(min(len(b.Sure), 1), min(len(a.Sure), 1)), cmp.Compare(b.Operations, a.Operations))
	})
	return out, nil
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
	return translate(s.db.Write(ctx, who, func(tx pgx.Tx) error {
		var member bool
		if err := tx.QueryRow(ctx, "SELECT is_member()").Scan(&member); err != nil {
			return err
		}
		if !member {
			return ErrNotFound
		}
		batch := &pgx.Batch{}
		for _, c := range choices {
			if c.Site == "" {
				batch.Queue("UPDATE payee SET site_refused = true WHERE space_id = "+curSpace+" AND id IN ("+seenPayee+ownName+
					" AND id = ANY($1))", c.Payees)
			} else {
				batch.Queue("INSERT INTO logo (space_id, id, payee_id, site, image) SELECT "+curSpace+", uuidv7(), id, $2, $3 FROM ("+
					seenPayee+ownName+" AND id = ANY($1)) p ON CONFLICT (space_id, payee_id) DO NOTHING", c.Payees, c.Site, c.Image)
			}
			if c.Family {
				batch.Queue("INSERT INTO known_site (space_id, label, site, image) VALUES ("+curSpace+
					", $1, nullif($2, ''), $3) ON CONFLICT (space_id, label) DO UPDATE SET site = excluded.site, image = excluded.image",
					c.Key, c.Site, c.Image)
			}
		}
		return tx.SendBatch(ctx, batch).Close()
	}))
}

// takeKnownLogos gives new payees the logo that the family keeps for their name, else for that of their chain.
func takeKnownLogos(ctx context.Context, tx pgx.Tx, ids []uuid.UUID, names []string) error {
	keys, chains := make([]string, len(names)), make([]string, len(names))
	for i, name := range names {
		keys[i], chains[i] = labelKey(name), cleanKey(name)
	}
	_, err := tx.Exec(ctx, `INSERT INTO logo (space_id, id, payee_id, site, image)
		SELECT k.space_id, uuidv7(), x.id, k.site, k.image FROM unnest($1::uuid[], $2::text[], $3::text[]) x(id, label, chain)
		JOIN LATERAL (SELECT * FROM known_site WHERE space_id = `+curSpace+` AND label IN (x.label, x.chain)
		  ORDER BY label <> x.label LIMIT 1) k ON k.image IS NOT NULL`, ids, keys, chains)
	return err
}

// The fourth file: "name: site".
const sitesFile = "sites.yaml"

func (s *Service) exportSites(ctx context.Context, who store.Who) (text []byte, err error) {
	sites := map[string]string{}
	err = s.read(ctx, who, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, "SELECT label, site FROM known_site WHERE space_id = "+curSpace+" AND site IS NOT NULL")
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
		return nil, nil, invalid("sites")
	}
	seen := map[string]bool{}
	for _, name := range slices.Sorted(maps.Keys(m)) {
		key, site := labelKey(name), ""
		if site, err = logo.Site(m[name]); err != nil || key == "" || len([]rune(key)) > maxLabel {
			return nil, nil, invalid("sites")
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
		SELECT `+curSpace+`, l, s FROM unnest($1::text[], $2::text[]) x(l, s)
		ON CONFLICT (space_id, label) DO UPDATE SET site = excluded.site,
		  image = CASE WHEN known_site.site = excluded.site THEN known_site.image END`, labels, sites)
	return err
}
