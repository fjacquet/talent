package export

import (
	"context"
	"strconv"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// What a device keeps to read the books without network: replaced as a whole, never merged.

const (
	copyMonths = 13
	copyLimit  = 20_000
	// copyPayees is how many of the most used payees the entry can propose without network.
	copyPayees = 500
)

// Copy is what one person sees of a space: the accounts with their balances, the categories, the
// payees and the operations of the last 13 months, newest first.
type Copy struct {
	User uuid.UUID `json:"user"`
	accounts.Accounts
	Categories []names.Category        `json:"categories"`
	Payees     []names.PayeeSuggestion `json:"payees"`
	Operations []entries.Operation     `json:"operations"`
	// An account of which the person sees the balance alone brings no operation. From is the day from
	// which every operation the person reads is there.
	From terms.Date `json:"from"`
}

// Copy reads it on one snapshot.
func (s *Service) Copy(ctx context.Context, who store.Who) (out Copy, err error) {
	limit := s.CopyLimit
	if limit == 0 {
		limit = copyLimit
	}
	out = Copy{User: who.User, Operations: []entries.Operation{},
		From: terms.Date(s.db.Now().UTC().AddDate(0, -copyMonths, 0).Format(time.DateOnly))}
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		if out.Accounts.Accounts, err = s.accounts.AccountsTx(ctx, tx, uuid.Nil()); err != nil {
			return err
		}
		if err = out.Accounts.Sum(); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, names.SelectCategories+" ORDER BY name, id")
		if err != nil {
			return err
		}
		if out.Categories, err = pgx.CollectRows(rows, pgx.RowToStructByPos[names.Category]); err != nil {
			return err
		}
		s.names.Translate(out.Categories)
		if out.Payees, err = s.names.SuggestTx(ctx, tx, "", copyPayees); err != nil {
			return err
		}
		// One more than the limit tells whether some are left out.
		rows, err = tx.Query(ctx, "SELECT o.id, o.op_date::text FROM operation o WHERE o.space_id = "+base.CurSpace+
			" AND o.op_date >= $1::text::date"+s.db.Readable("o")+
			" ORDER BY o.op_date DESC, o.id DESC LIMIT "+strconv.Itoa(limit+1), string(out.From))
		if err != nil {
			return err
		}
		var ids []uuid.UUID
		var id uuid.UUID
		var day string
		if _, err := pgx.ForEachRow(rows, []any{&id, &day}, func() error {
			ids = append(ids, id)
			return nil
		}); err != nil {
			return err
		}
		if len(ids) > limit {
			ids = ids[:limit]
			// The day of the first left out is not whole.
			first, err := time.Parse(time.DateOnly, day)
			if err != nil {
				return err
			}
			out.From = terms.Date(first.AddDate(0, 0, 1).Format(time.DateOnly))
		}
		if len(ids) == 0 {
			return nil
		}
		out.Operations, err = s.entries.OperationsTx(ctx, tx, ids)
		return err
	})
	return out, err
}
