package reconcile

import (
	"cmp"
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/fjacquet/go-bankfiles/statement"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// Proposals lists the transfers that may be tied, among the open accounts that who may edit.
func (s *Service) Proposals(ctx context.Context, who store.Who) (out []Proposal, err error) {
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		out, err = s.ProposalsTx(ctx, tx)
		return err
	})
	return out, err
}

// ProposalsTx is Proposals in a transaction. It checks no right: the reading keeps to what the caller edits.
func (s *Service) ProposalsTx(ctx context.Context, tx pgx.Tx) ([]Proposal, error) {
	list, err := sidesTx(ctx, tx, nil)
	if err != nil {
		return nil, err
	}
	refused, err := refusedTx(ctx, tx)
	if err != nil {
		return nil, err
	}
	trades, err := unpaidTx(ctx, tx, nil)
	if err != nil {
		return nil, err
	}
	paid, taken := proposeTrades(trades, list, refused)
	// What paid a trade is no side of another transfer. A closed pocket may have, and takes nothing else.
	list = slices.DeleteFunc(list, func(f *found) bool { return taken[f.ID] || f.closed })
	out := append(propose(list, refused), paid...)
	slices.SortStableFunc(out, func(a, b Proposal) int { return cmp.Compare(b.Left.Date, a.Left.Date) })
	return out, nil
}

// sidesTx reads the operations that may be a side: those that await the other, and the plain ones of one line.
// The money of a movement, an expense that is to be refunded and what a project holds are something else. Of
// only when it is not nil. The level is what is asked for, not a check: it stands without the Go checks too.
func sidesTx(ctx context.Context, tx pgx.Tx, only []uuid.UUID) ([]*found, error) {
	rows, err := tx.Query(ctx, `SELECT o.id, o.version, o.account_id, a.type = 'invest', o.op_date::text, o.currency, o.amount::text,
		  coalesce(p.name, ''), s.transfer, coalesce(s.transferred, o.amount)::text, s.category, o.statement_id IS NOT NULL,
		  a.closed_at IS NOT NULL,
		  coalesce(b.seconds, '{}'), coalesce(b.sources, '{}'), coalesce(b.texts, '{}')
		FROM operation o
		JOIN account a ON a.space_id = o.space_id AND a.id = o.account_id AND a.type <> 'loan'
		JOIN account_access x ON x.space_id = o.space_id AND x.account_id = o.account_id AND x.user_id = `+base.CurUser+` AND x.level >= $1
		LEFT JOIN payee p ON p.space_id = o.space_id AND p.id = o.payee_id
		CROSS JOIN LATERAL (SELECT count(*) AS lines, count(*) FILTER (WHERE kind = 'category') AS plain,
		    (array_agg(category_id))[1] AS category,
		    (array_agg(transfer_id) FILTER (WHERE kind = 'transfer'))[1] AS transfer,
		    (array_agg(amount) FILTER (WHERE kind = 'transfer'))[1] AS transferred
		  FROM split WHERE space_id = o.space_id AND operation_id = o.id) s
		LEFT JOIN LATERAL (SELECT array_agg(to_char(l.at, 'YYYY-MM-DD"T"HH24:MI:SS')) FILTER (WHERE l.at IS NOT NULL) AS seconds,
		    array_agg(l.source) AS sources, array_agg(l.text) AS texts
		  FROM allocation c JOIN bank_line l ON (l.space_id, l.id) = (c.space_id, c.line_id)
		  WHERE c.space_id = o.space_id AND c.operation_id = o.id) b ON true
		WHERE o.space_id = `+base.CurSpace+` AND o.state = 'posted' AND ($2::uuid[] IS NULL OR o.id = ANY($2))
		  AND CASE WHEN s.transfer IS NULL THEN s.lines = 1 AND s.plain = 1 AND o.project_id IS NULL AND a.closed_at IS NULL
		    AND NOT EXISTS (SELECT FROM claim c WHERE c.space_id = o.space_id AND c.operation_id = o.id)
		    AND NOT EXISTS (SELECT FROM claim_part c WHERE c.space_id = o.space_id AND o.id IN (c.operation_id, c.refund_id))
		    ELSE transfer_state(s.transfer) = 'awaiting' END
		  AND NOT EXISTS (SELECT FROM trade t WHERE t.space_id = o.space_id AND t.operation_id = o.id)
		ORDER BY o.op_date, o.id`, terms.LevelEdit, only)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (*found, error) {
		f := &found{}
		var date, currency, amount, moved string
		var texts []string
		if err := row.Scan(&f.ID, &f.version, &f.Account, &f.Invest, &date, &currency, &amount, &f.payee, &f.transfer, &moved, &f.category,
			&f.locked, &f.closed, &f.Seconds, &f.Sources, &texts); err != nil {
			return nil, err
		}
		f.own = slices.ContainsFunc(texts, func(text string) bool { return statement.OwnMove(text, currency) })
		f.Awaiting = f.transfer != nil || f.own
		return f, f.on(date, currency, amount, moved)
	})
}

// on gives f its day and its money.
func (f *found) on(date, currency, amount, moved string) error {
	day, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return err
	}
	f.Day, f.date = int(day.Unix()/86400), terms.Date(date)
	if f.amount, err = money.Parse(amount, currency); err != nil {
		return err
	}
	f.Moved, err = money.Parse(moved, currency)
	return err
}

// refusedTx reads the pairs that the caller said are no transfer.
func refusedTx(ctx context.Context, tx pgx.Tx) (map[[2]uuid.UUID]bool, error) {
	rows, err := tx.Query(ctx, "SELECT one, two FROM transfer_refused WHERE space_id = "+base.CurSpace+" AND user_id = "+base.CurUser)
	if err != nil {
		return nil, err
	}
	out := map[[2]uuid.UUID]bool{}
	var pair [2]uuid.UUID
	_, err = pgx.ForEachRow(rows, []any{&pair[0], &pair[1]}, func() error {
		out[pair] = true
		return nil
	})
	return out, err
}

// Refuse keeps two operations from being proposed to who again, or takes that back.
func (s *Service) Refuse(ctx context.Context, who store.Who, a, b uuid.UUID, refused bool) error {
	if a == b {
		return base.Invalid("operation_ids")
	}
	// What one said is one's own to take back, whatever became of the right.
	level := terms.LevelRead
	if refused {
		level = terms.LevelEdit
	}
	return s.db.Write(ctx, who, func(tx pgx.Tx, _ int64) error {
		for _, id := range []uuid.UUID{a, b} {
			if _, err := s.entries.VisibleTx(ctx, tx, id, level); err != nil {
				return err
			}
		}
		pair := pairOf(a, b)
		sql := `INSERT INTO transfer_refused (space_id, user_id, one, two)
			VALUES (` + base.CurSpace + `, ` + base.CurUser + `, $1, $2) ON CONFLICT DO NOTHING`
		if !refused {
			sql = "DELETE FROM transfer_refused WHERE space_id = " + base.CurSpace + " AND user_id = " + base.CurUser + " AND one = $1 AND two = $2"
		}
		_, err := tx.Exec(ctx, sql, pair[0], pair[1])
		return err
	})
}
