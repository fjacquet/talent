package names

import (
	"context"
	"uuid"

	"github.com/fjacquet/go-bankfiles/payee"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/jackc/pgx/v5"
)

// OncePair is a name and a category that a person gave "just this once": the list keeps what it says, and the
// pair is not proposed again.
type OncePair struct {
	Sense string `json:"sense"`
	// Label is written for comparison, as the labels of the known names are.
	Label    string    `json:"label"`
	Category uuid.UUID `json:"category_id"`
}

// Once are the pairs of the family.
type Once map[OncePair]bool

// Has reports that the pair of payee and category was said to be for once.
func (o Once) Has(sense, name string, category uuid.UUID) bool {
	return o[OncePair{sense, payee.Key(name), category}]
}

// OnceTx reads them. They are the family's: there is no right to check.
func OnceTx(ctx context.Context, tx pgx.Tx) (Once, error) {
	rows, err := tx.Query(ctx, "SELECT sense, label, category_id FROM label_once WHERE space_id = "+base.CurSpace)
	if err != nil {
		return nil, err
	}
	once := Once{}
	var p OncePair
	_, err = pgx.ForEachRow(rows, []any{&p.Sense, &p.Label, &p.Category}, func() error {
		once[p] = true
		return nil
	})
	return once, err
}

// KeepOnceTx remembers one.
func KeepOnceTx(ctx context.Context, tx pgx.Tx, sense, name string, category uuid.UUID) error {
	_, err := tx.Exec(ctx, "INSERT INTO label_once (space_id, sense, label, category_id) VALUES ("+base.CurSpace+
		", $1, $2, $3) ON CONFLICT DO NOTHING", sense, payee.Key(name), category)
	return err
}

// ForgetOnceTx forgets those of the pairs, whose labels are written for comparison, that are there.
func ForgetOnceTx(ctx context.Context, tx pgx.Tx, pairs ...OncePair) error {
	var senses, labels []string
	var categories []uuid.UUID
	for _, p := range pairs {
		senses, labels, categories = append(senses, p.Sense), append(labels, p.Label), append(categories, p.Category)
	}
	_, err := tx.Exec(ctx, "DELETE FROM label_once o USING unnest($1::text[], $2::text[], $3::uuid[]) AS x(s, l, c)"+
		" WHERE o.space_id = "+base.CurSpace+" AND o.sense = x.s AND o.label = x.l AND o.category_id = x.c", senses, labels, categories)
	return err
}

// forgetNamesOnceTx forgets all that was said for once of names, so that nothing of a forgotten one stays.
func forgetNamesOnceTx(ctx context.Context, tx pgx.Tx, senses, labels []string) error {
	_, err := tx.Exec(ctx, "DELETE FROM label_once o USING unnest($1::text[], $2::text[]) AS x(s, l)"+
		" WHERE o.space_id = "+base.CurSpace+" AND o.sense = x.s AND o.label = x.l", senses, labels)
	return err
}

// MoveOnce gives the pairs of the category $1 to $2, when that one is there, before $1 is removed and takes
// its own along.
// shortcut: undoing a merge leaves them on the category that stays.
const MoveOnce = "INSERT INTO label_once (space_id, sense, label, category_id) " +
	"SELECT o.space_id, o.sense, o.label, c.id FROM label_once o JOIN category c ON c.space_id = o.space_id AND c.id = $2 " +
	"WHERE o.space_id = " + base.CurSpace + " AND o.category_id = $1 ON CONFLICT DO NOTHING"
