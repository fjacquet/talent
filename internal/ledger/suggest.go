package ledger

import (
	"context"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
	"uuid"

	"github.com/fjacquet/talent/internal/store"
	"github.com/fjacquet/talent/statement"
	"github.com/jackc/pgx/v5"
)

// What is asked of an AI service to suggest categories: the names of merchants and the names of
// categories, and nothing else. No amount, date, account, note or text of the bank is ever in it.

const (
	maxAsked    = 100
	maxMerchant = 60
)

// Words that say money went to or came from somebody rather than a shop.
var moves = set("virement virt vir twint paypal transfer transfert ueberweisung überweisung uberweisung bonifico revolut to from")

// The same in the text of the bank, which the name of the payee may have lost.
var movesInText = set("virement virt vir twint transfer transfert ueberweisung uberweisung bonifico")

// merchantName is the name of a shop as it may leave the server, or "" for one that may not. shop is
// statement.Row.Merchant, what the file itself says a card paid, and nothing else is ever given here.
// Words with a digit go (references, dates, numbers), and so does the place after a comma.
//
// On top of the mark, what reads like a person is left out: two words or more without a word of trade,
// counted as the file gives the name, unless what would leave is exactly a brand of our list. A shop
// named after its owner leaves, as it is the name of the shop.
func (s *Service) merchantName(shop, text string, members map[string]bool) string {
	if strings.Contains(shop, "@") {
		return ""
	}
	// The words that hold a letter, a digit in them or not.
	words := func(t string) []string {
		return slices.DeleteFunc(strings.Fields(strings.ReplaceAll(plainText(t, 200), "*", " ")), func(w string) bool {
			return !strings.ContainsFunc(w, unicode.IsLetter)
		})
	}
	clean := func(t string) string {
		return strings.Join(slices.DeleteFunc(words(t), func(w string) bool { return strings.ContainsFunc(w, unicode.IsDigit) }), " ")
	}
	whole := strings.Join(words(shop), " ")
	cut := statement.CleanPayee(shop)
	for _, sep := range []string{",", ";", " - "} {
		cut, _, _ = strings.Cut(cut, sep)
	}
	name := clean(cut)
	key := labelKey(name)
	all := strings.Fields(labelKey(whole))
	if utf8.RuneCountInString(key) < 2 || utf8.RuneCountInString(name) > maxMerchant || len(all) > 5 ||
		strings.ContainsFunc(whole, func(r rune) bool { return unicode.IsLetter(r) && !unicode.Is(unicode.Latin, r) }) {
		return ""
	}
	own, trades := 0, false
	for _, w := range all {
		if moves[w] || titles[w] || members[w] {
			return ""
		}
		trades = trades || trade[w]
		if !particles[w] {
			own++
		}
	}
	// Equality, never "contains": a brand may be a surname.
	brand := slices.ContainsFunc(s.merchants, func(m merchant) bool { return m.name == key })
	if !brand && !trades && own >= 2 || slices.ContainsFunc(strings.Fields(labelKey(text)), func(w string) bool { return movesInText[w] }) {
		return ""
	}
	return name
}

// asked is a row without category whose merchant may be named.
type asked struct {
	position        int
	payee, merchant string
}

// askable lists the rows of a preview that a suggestion could file: card payments in a shop that will be
// written without a category.
func (s *Service) askable(d *importDraft) (out []asked) {
	if d.history || securitiesFormats[d.format] != "" {
		return nil
	}
	var merchants []string
	for _, r := range d.rows {
		row := r.data.Row
		if !r.writes() || r.category != nil || r.amount.Amount.Sign() >= 0 || r.moved.Amount.IsZero() || row.Kind != "" ||
			r.parted() > 0 || len(r.targets) > 0 || r.choice != nil && r.choice.Category.Present {
			continue
		}
		if row.Merchant == "" {
			continue
		}
		name := s.merchantName(row.Merchant, row.Text, d.members)
		if name == "" {
			continue
		}
		if !slices.Contains(merchants, name) {
			if len(merchants) == maxAsked {
				continue
			}
			merchants = append(merchants, name)
		}
		out = append(out, asked{r.position, row.Payee, name})
	}
	return out
}

// Question is what goes out, Merchants and Categories, and what its answer is read against.
type Question struct {
	Merchants, Categories []string
	rows                  []asked
	ids                   map[string]uuid.UUID // by labelKey of the name of the category
}

// Suggestion is a category proposed for a payee of the preview, as the file writes it.
type Suggestion struct {
	Name     string    `json:"name"`
	Category uuid.UUID `json:"category_id"`
	Rows     []int     `json:"positions"`
}

// Question reads the preview of the caller. Without rows to ask about, Merchants is empty.
func (s *Service) Question(ctx context.Context, who store.Who) (q Question, err error) {
	err = s.read(ctx, who, func(tx pgx.Tx) error {
		d, err := s.decide(ctx, tx)
		if err != nil {
			return err
		}
		q.rows, q.ids = s.askable(d), map[string]uuid.UUID{}
		for _, r := range q.rows {
			if !slices.Contains(q.Merchants, r.merchant) {
				q.Merchants = append(q.Merchants, r.merchant)
			}
		}
		// The starting categories alone, as long as they bear a starting name: a name that the family typed
		// may be that of a person. Those marked for persons stay here too.
		rows, err := tx.Query(ctx, `SELECT c.id FROM category c WHERE c.space_id = `+curSpace+` AND c.sense <> 'income'
			AND NOT c.people AND NOT EXISTS (SELECT FROM category m WHERE m.space_id = c.space_id AND m.id = c.parent_id AND m.people)`)
		if err != nil {
			return err
		}
		offered, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
		if err != nil {
			return err
		}
		// Two of one name: the first counts.
		for _, c := range d.ordered {
			key := labelKey(c.Name)
			if _, there := q.ids[key]; !there && key != "" && c.Names != nil && slices.Contains(offered, c.ID) {
				q.Categories, q.ids[key] = append(q.Categories, c.Name), c.ID
			}
		}
		return nil
	})
	return q, err
}

// Answer reads what the service said, the category by the number of the merchant. The answer is
// untrusted: a name that is not of the list, or a number that was not asked, is dropped.
func (q Question) Answer(said map[int]string) []Suggestion {
	out := []Suggestion{}
	for _, r := range q.rows {
		id, ok := q.ids[labelKey(said[slices.Index(q.Merchants, r.merchant)])]
		if !ok {
			continue
		}
		if i := slices.IndexFunc(out, func(x Suggestion) bool { return x.Name == r.payee }); i >= 0 {
			out[i].Rows = append(out[i].Rows, r.position)
		} else {
			out = append(out, Suggestion{r.payee, id, []int{r.position}})
		}
	}
	return out
}

// memberWords are the words of the names of the family: none of them is sent as a merchant.
func memberWords(ctx context.Context, tx pgx.Tx) (map[string]bool, error) {
	rows, err := tx.Query(ctx, `SELECT u.name FROM membership m JOIN app_user u ON u.id = m.user_id WHERE m.space_id = `+curSpace)
	if err != nil {
		return nil, err
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	out := map[string]bool{}
	for _, name := range names {
		for _, w := range strings.Fields(labelKey(name)) {
			if len(w) >= 3 {
				out[w] = true
			}
		}
	}
	return out, err
}
