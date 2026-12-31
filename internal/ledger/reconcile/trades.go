package reconcile

import (
	"context"
	"slices"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// The trades of crypto imported before 0.21, or added without their bank line: their money left the account of
// crypto and, a second time, the pocket that paid it. No file kept their hour: the day and the amount speak.

// unpaid is the money of such a trade. Its amount has its fee on top, as the file was read.
type unpaid struct {
	found
	kind string // "buy" or "sell"
	fee  money.Money
	// mine: the caller imported it, and so may correct its fee.
	mine bool
}

// within is what a buy cost when its fee was within the value, nil when that says nothing else.
func (u *unpaid) within() *money.Money {
	if u.kind != "buy" || u.fee.IsZero() {
		return nil
	}
	m, err := u.Moved.Add(u.fee)
	if err != nil || m.Amount.Sign() >= 0 {
		return nil
	}
	return &m
}

// paidBy reports that the side f of the bank may have paid u, or got its money, and whether the fee was within.
func (u *unpaid) paidBy(f *found) (ok, within bool) {
	if f.transfer == nil || f.Invest || f.Day != u.Day {
		return false, false
	}
	if base.SameMoney(&f.Moved, &u.Moved) {
		return true, false
	}
	m := u.within()
	return m != nil && base.SameMoney(&f.Moved, m), true
}

// alike reports two trades that nothing tells apart for the money: either may take the line of the other.
func (u *unpaid) alike(v *unpaid) bool {
	return u.Account == v.Account && u.Day == v.Day && u.kind == v.kind && base.SameMoney(&u.Moved, &v.Moved) && base.SameMoney(&u.fee, &v.fee)
}

// withoutPaid leaves out the trades whose money is there: moneys are the whole transfers of accounts of
// securities that no bank line says.
func withoutPaid(trades []*unpaid, moneys []*found) []*unpaid {
	left := slices.Clone(moneys)
	return slices.DeleteFunc(slices.Clone(trades), func(u *unpaid) bool {
		i := slices.IndexFunc(left, func(f *found) bool {
			opposite := f.Moved.Neg()
			return f.Account == u.Account && f.Day == u.Day && base.SameMoney(&opposite, &u.Moved)
		})
		if i >= 0 {
			left = slices.Delete(left, i, i+1)
		}
		return i >= 0
	})
}

// proposeTrades gives what may have paid each trade, and the sides of the bank that surely did.
func proposeTrades(trades []*unpaid, sides []*found, refused map[[2]uuid.UUID]bool) (out []Proposal, taken map[uuid.UUID]bool) {
	// A side whose other one is there, by its second, paid no trade. One that another account waits for may not have.
	elsewhere, wanted := map[uuid.UUID]bool{}, map[uuid.UUID]bool{}
	for _, e := range edges(sides, refused) {
		if e.out.Awaiting && e.in.Awaiting {
			for _, id := range []uuid.UUID{e.out.ID, e.in.ID} {
				wanted[id] = true
				elsewhere[id] = elsewhere[id] || e.fit == entries.FitMoment
			}
		}
	}
	payers := map[*unpaid][]*found{}
	for _, u := range trades {
		for _, f := range sides {
			if ok, _ := u.paidBy(f); ok && !elsewhere[f.ID] && !refused[pairOf(u.ID, f.ID)] {
				payers[u] = append(payers[u], f)
			}
		}
	}
	// sure: the lines are alike and wanted by nobody else, and there are no more of them than of trades like u.
	sure := func(u *unpaid) bool {
		list, alike := payers[u], 0
		for _, v := range trades {
			if u.alike(v) {
				alike++
			} else if slices.ContainsFunc(payers[v], func(f *found) bool { return slices.Contains(list, f) }) {
				return false
			}
		}
		return len(list) <= alike && !slices.ContainsFunc(list, func(f *found) bool {
			return wanted[f.ID] || f.Account != list[0].Account || !base.SameMoney(&f.Moved, &list[0].Moved)
		})
	}
	taken = map[uuid.UUID]bool{}
	for _, u := range trades {
		list, one := payers[u], sure(u)
		if one {
			// Trades that nothing tells apart take the lines in turn.
			list = slices.DeleteFunc(slices.Clone(list), func(f *found) bool { return taken[f.ID] })
			list = list[:min(len(list), 1)]
		}
		if len(list) == 0 {
			continue
		}
		p := Proposal{Kind: "trade", Sure: one, Left: u.shown()}
		p.Left.Trade = u.kind
		for _, f := range list {
			payer := f.shown()
			if _, within := u.paidBy(f); within {
				payer.Fee, payer.NotMine = &u.fee, !u.mine
			}
			p.Sure = p.Sure && !payer.NotMine
			taken[f.ID] = one
			p.Right = append(p.Right, payer)
		}
		out = append(out, p)
	}
	return out, taken
}

// unpaidTx reads the trades of crypto that a file brought and whose money no transfer brought. Of only when it is
// not nil.
func unpaidTx(ctx context.Context, tx pgx.Tx, only []uuid.UUID) ([]*unpaid, error) {
	const from = ` FROM operation o
		JOIN account a ON a.space_id = o.space_id AND a.id = o.account_id AND a.closed_at IS NULL AND a.type = 'invest'
		JOIN account_access x ON x.space_id = o.space_id AND x.account_id = o.account_id AND x.user_id = ` + base.CurUser + ` AND x.level >= $1 `
	rows, err := tx.Query(ctx, `SELECT o.id, o.version, o.account_id, o.op_date::text, o.currency, o.amount::text, h.name, t.kind, t.fee::text,
		  EXISTS (SELECT FROM import i WHERE i.space_id = l.space_id AND i.id = l.import_id AND i.author = `+base.CurUser+`)`+from+`
		JOIN trade t ON t.space_id = o.space_id AND t.operation_id = o.id AND t.kind IN ('buy', 'sell') AND NOT t.cancelled
		JOIN holding h ON h.space_id = t.space_id AND h.id = t.holding_id AND h.nature = 'crypto' AND h.currency = o.currency
		JOIN allocation c ON c.space_id = o.space_id AND c.operation_id = o.id
		JOIN bank_line l ON l.space_id = c.space_id AND l.id = c.line_id AND l.source = 'revolut-crypto'
		WHERE o.space_id = `+base.CurSpace+` AND o.state = 'posted' AND o.statement_id IS NULL ORDER BY o.op_date, o.id`, terms.LevelEdit)
	if err != nil {
		return nil, err
	}
	trades, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*unpaid, error) {
		u := &unpaid{}
		var date, currency, amount, fee string
		if err := row.Scan(&u.ID, &u.version, &u.Account, &date, &currency, &amount, &u.payee, &u.kind, &fee, &u.mine); err != nil {
			return nil, err
		}
		if err := u.on(date, currency, amount, amount); err != nil {
			return nil, err
		}
		u.Invest = true
		var err error
		u.fee, err = money.Parse(fee, currency)
		return u, err
	})
	if err != nil || len(trades) == 0 {
		return nil, err
	}
	rows, err = tx.Query(ctx, `SELECT o.account_id, o.op_date::text, o.currency, o.amount::text`+from+`
		JOIN split s ON s.space_id = o.space_id AND s.operation_id = o.id AND s.kind = 'transfer'
		WHERE o.space_id = `+base.CurSpace+` AND o.state = 'posted'
		  AND NOT EXISTS (SELECT FROM allocation c WHERE c.space_id = o.space_id AND c.operation_id = o.id)`, terms.LevelEdit)
	if err != nil {
		return nil, err
	}
	moneys, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*found, error) {
		f := &found{}
		var date, currency, amount string
		if err := row.Scan(&f.Account, &date, &currency, &amount); err != nil {
			return nil, err
		}
		return f, f.on(date, currency, amount, amount)
	})
	if err != nil {
		return nil, err
	}
	trades = withoutPaid(trades, moneys)
	if only != nil {
		trades = slices.DeleteFunc(trades, func(u *unpaid) bool { return !slices.Contains(only, u.ID) })
	}
	return trades, nil
}

// pay ties the trade u, whose money is cur, to the side f of the bank: the money comes into its account, and the
// trade costs what the bank took.
func (s *Service) pay(ctx context.Context, tx pgx.Tx, seq int64, who store.Who, u *unpaid, cur *entries.Operation, f *found) error {
	ok, within := u.paidBy(f)
	if !ok {
		return base.Conflict("reconcile_changed")
	}
	if within && !u.mine {
		return base.Conflict("import_of_another")
	}
	if err := s.securities.PaidTx(ctx, tx, seq, cur, f.Moved); err != nil {
		return err
	}
	paid := entries.Funding(*cur, *f.transfer)
	at := s.db.Now().UTC().Truncate(time.Microsecond)
	paid.CreatedBy, paid.ClearedBy, paid.ClearedAt = who.User, &who.User, &at
	paid.Amount = f.Moved.Neg()
	paid.Splits[0].Amount = paid.Amount
	return s.entries.ApplyTx(ctx, tx, seq, "link", nil, &paid, 0)
}
