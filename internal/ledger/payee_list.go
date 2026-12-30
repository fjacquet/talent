package ledger

import (
	"context"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/store"
	"github.com/fjacquet/talent/statement"
	"github.com/jackc/pgx/v5"
)

// PayeeSummary is a payee as the screen of payees lists it. Uses and Category are of the operations the
// caller reads. Key is the same for names that look alike.
type PayeeSummary struct {
	ID       uuid.UUID  `json:"id"`
	Name     string     `json:"name"`
	Shared   bool       `json:"shared"`
	Uses     int        `json:"uses"`
	Category *uuid.UUID `json:"category_id,omitempty"`
	Logo     *uuid.UUID `json:"logo,omitempty"`
	Key      string     `json:"key"`
	Alias    *uuid.UUID `json:"alias_id,omitempty"`
}

// PayeeList gives, by name, the payees that the caller made or meets in an operation they read.
func (s *Service) PayeeList(ctx context.Context, who store.Who) (list []PayeeSummary, err error) {
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		seen := ""
		if !s.db.SkipAccessChecks() {
			seen = " AND p.id IN (" + SeenPayee + ")"
		}
		// As the suggestions: the name of a common payee used out of sight alone is not listed.
		seen += " AND (p.owner_id = " + base.CurUser + " OR EXISTS (SELECT FROM operation o WHERE o.space_id = p.space_id" +
			" AND o.payee_id = p.id" + s.db.Readable("o") + "))"
		// shortcut: all of them at once; page them when a family has thousands.
		rows, err := tx.Query(ctx, `SELECT p.id, p.name, p.shared,
			(SELECT count(*) FROM operation o WHERE o.space_id = p.space_id AND o.payee_id = p.id`+s.db.Readable("o")+`),
			(SELECT x.category_id FROM operation o JOIN split x ON x.space_id = o.space_id AND x.operation_id = o.id
			  WHERE o.space_id = p.space_id AND o.payee_id = p.id AND x.category_id IS NOT NULL`+s.db.Readable("o")+`
			  GROUP BY x.category_id ORDER BY count(*) DESC, x.category_id LIMIT 1),
			g.id, '', NULL::uuid
			FROM payee p LEFT JOIN logo g ON g.space_id = p.space_id AND g.payee_id = p.id
			WHERE p.space_id = `+base.CurSpace+` AND p.merged_into IS NULL`+seen+` ORDER BY lower(p.name), p.id`)
		if err != nil {
			return err
		}
		if list, err = pgx.CollectRows(rows, pgx.RowToStructByPos[PayeeSummary]); err != nil {
			return err
		}
		all, err := LoadAliasesTx(ctx, tx)
		if err != nil {
			return err
		}
		index := ByStart(all)
		for i := range list {
			if a := index.Of(list[i].Name); a != nil {
				list[i].Alias = &a.ID
			}
			list[i].Key = base.LabelKey(statement.Alike(list[i].Name))
		}
		return nil
	})
	return list, err
}
