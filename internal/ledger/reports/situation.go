package reports

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"slices"
	"time"
	"uuid"

	"github.com/cockroachdb/apd/v3"
	"github.com/fjacquet/talent/internal/invest"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/securities"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// The change of the total of each currency since a month: the net worth today less what it was. An
// account opened or a holding left aside is no gain; an account closed since counts for nothing today.

// Situation is that change, over the accounts of the net worth.
type Situation struct {
	Since      terms.Date      `json:"since"`
	Currencies []SituationLine `json:"currencies"`
	// LeftOut counts the accounts of the total seen at the balance level only.
	LeftOut int `json:"left_out"`
}

// SituationLine is the change of one currency.
type SituationLine struct {
	Currency string `json:"currency"`
	// Change is absent when nothing of the currency was there on both days, or no amount can hold it.
	Change *money.Money `json:"change,omitempty"`
	// AddedAccounts counts the accounts opened since, AddedHoldings the holdings of the others that had
	// securities entered or taken out by hand, Unpriced the holdings without a price on one of the two days. A
	// holding counted in one of the last two is on neither side, and so is the money of its buys and
	// sales since.
	AddedAccounts int `json:"added_accounts"`
	AddedHoldings int `json:"added_holdings"`
	Unpriced      int `json:"unpriced"`
	// was and is are the two sums that Change compares, nil when nothing was there: a conversion needs each.
	was, is *apd.Decimal
}

// partKey is the money of an account, holding 0, or one of its holdings.
type partKey struct {
	account uuid.UUID
	holding int
}

// part is what one of them is worth on a day, in currency; amount nil is unknown.
type part struct {
	of       partKey
	currency string
	amount   *apd.Decimal
	// opening is the opening balance of an account.
	opening *apd.Decimal
	// entered marks a holding with securities entered or taken out by hand since.
	entered bool
	// money is what the buys and sales of a holding moved since, fees included, in paidIn, the currency
	// of its account.
	money  *apd.Decimal
	paidIn string
	// swaps are those made since with this holding on one side.
	swaps []string
}

// changes compares what there was with what there is now, per currency. What there was has its own
// currency: a holding priced in another one since leaves the first and joins the second.
func changes(then, now []part) []SituationLine {
	before := map[partKey]part{}
	for _, p := range then {
		before[p.of] = p
	}
	opened := map[uuid.UUID]bool{}
	for _, p := range now {
		if _, there := before[p.of]; !there && p.opening != nil {
			opened[p.of.account] = true
		}
	}
	// was and is are nil while nothing of the currency was compared on that side.
	type line struct {
		accounts, holdings, unpriced int
		was, is                      *apd.Decimal
	}
	lines := map[string]*line{}
	of := func(currency string) *line {
		if lines[currency] == nil {
			lines[currency] = &line{}
		}
		return lines[currency]
	}
	put := func(into **apd.Decimal, amount *apd.Decimal, sign func(d, x, y *apd.Decimal) (apd.Condition, error)) {
		if *into == nil {
			*into = new(apd.Decimal)
		}
		_, _ = sign(*into, *into, amount)
	}
	// A holding left aside takes the money it moved with it.
	leave := func(p part) {
		if p.money != nil {
			put(&of(p.paidIn).is, p.money, base.Sum.Sub)
		}
	}
	// why says what left a holding aside: an entry by hand, or the want of a price. A swap passes value
	// from one holding to another, so the other side goes with it.
	const entered, unpriced = 1, 2
	why, swapped := map[partKey]int{}, map[string]int{}
	for again := true; again; {
		again = false
		for _, p := range now {
			if why[p.of] != 0 {
				continue
			}
			old, there := before[p.of]
			reason := 0
			switch {
			case p.entered:
				reason = entered
			case p.amount == nil || there && old.amount == nil:
				reason = unpriced
			}
			for _, swap := range p.swaps {
				reason = cmp.Or(reason, swapped[swap])
			}
			if reason != 0 {
				why[p.of], again = reason, true
				for _, swap := range p.swaps {
					swapped[swap] = reason
				}
			}
		}
	}
	for _, p := range now {
		old, there := before[p.of]
		switch why[p.of] {
		case entered:
			leave(p)
			// A holding of an account opened since counts as that account only.
			if l := of(p.currency); !opened[p.of.account] {
				l.holdings++
			}
		case unpriced:
			leave(p)
			of(p.currency).unpriced++
		default:
			put(&of(p.currency).is, p.amount, base.Sum.Add)
			if there {
				put(&of(old.currency).was, old.amount, base.Sum.Add)
			} else if p.opening != nil {
				// An account opened since: its opening balance is no gain.
				put(&of(p.currency).is, p.opening, base.Sum.Sub)
				of(p.currency).accounts++
			}
		}
	}
	var out []SituationLine
	for _, currency := range slices.Sorted(maps.Keys(lines)) {
		l := lines[currency]
		row := SituationLine{Currency: currency, AddedAccounts: l.accounts, AddedHoldings: l.holdings, Unpriced: l.unpriced, was: l.was, is: l.is}
		if l.was != nil || l.is != nil {
			var total apd.Decimal
			if l.is != nil {
				total.Set(l.is)
			}
			if l.was != nil {
				_, _ = base.Sum.Sub(&total, &total, l.was)
			}
			if m, err := money.Parse(total.Text('f'), currency); err == nil {
				row.Change = &m
			}
		}
		out = append(out, row)
	}
	return out
}

// entered says that securities of h were entered or taken out by hand after since, up to upTo: what
// that changes is neither gain nor loss, and nothing is estimated.
func entered(h *securities.Held, since, upTo string) bool {
	return slices.ContainsFunc(h.Trades, func(t invest.Trade) bool {
		return t.Day > since && t.Day <= upTo && (t.Kind == "in" || t.Kind == "out")
	})
}

// movement is what one movement did beside its holding: the money it moved, and the swap it is a side of.
type movement struct {
	money *apd.Decimal
	swap  string
}

// situationSince is the same day of the month before today, or first, the day the first account was open,
// when that is later, and today at most.
func situationSince(today, first time.Time) time.Time {
	since := base.AddMonths(today, -1)
	if first.After(since) {
		since = first
	}
	if since.After(today) {
		since = today
	}
	return since
}

// paid reads, by movement, the money that the buys and sales of these accounts moved within what the
// change compares, after since or all of it in an account opened since, and the swaps. Dividends and the
// tax withheld stay: they are money whatever the price.
func (s *Service) paid(ctx context.Context, tx pgx.Tx, open map[uuid.UUID][2]string, since, upTo string) (map[string]movement, error) {
	var all, added []uuid.UUID
	for account, days := range open {
		all = append(all, account)
		if days[0] > since {
			added = append(added, account)
		}
	}
	rows, err := tx.Query(ctx, `SELECT t.id::text, coalesce(t.swap_id::text, ''), o.amount::text FROM trade t
		LEFT JOIN operation o ON o.space_id = t.space_id AND o.id = t.operation_id AND t.kind IN ('buy', 'sell')
		  AND o.state = 'posted' AND o.op_date <= $2::date AND (o.op_date > $3::date OR t.account_id = ANY($4))
		WHERE t.space_id = `+base.CurSpace+s.db.Readable("t")+` AND t.account_id = ANY($1) AND NOT t.cancelled
		AND (o.id IS NOT NULL OR t.swap_id IS NOT NULL)`, all, upTo, since, added)
	if err != nil {
		return nil, err
	}
	out := map[string]movement{}
	var id, swap string
	var amount *string
	_, err = pgx.ForEachRow(rows, []any{&id, &swap, &amount}, func() error {
		m := movement{swap: swap}
		var err error
		if amount != nil {
			m.money, _, err = apd.NewFromString(*amount)
		}
		out[id] = m
		return err
	})
	return out, err
}

// holdingParts gives what each holding is worth on the two days, now and then; currencies are those of
// the accounts, in which their buys and sales were paid. An account closed by the first day, or opened
// after upTo, has none.
func holdingParts(open map[uuid.UUID][2]string, of map[uuid.UUID][]*securities.Held, currencies map[uuid.UUID]string,
	paid map[string]movement, days []string, upTo string) (now, then []part) {
	for account, holdings := range of {
		// The positions of an account closed since are empty today.
		if opened, closed := open[account][0], open[account][1]; closed != "" && closed <= days[0] || opened > upTo {
			continue
		}
		for i, h := range holdings {
			values, known := h.Worth(days)
			if !known[1] {
				continue
			}
			// The part of a value that is unknown is in the currency of the holding.
			value := func(v *money.Money) part {
				p := part{of: partKey{account, i + 1}, currency: h.Currency}
				if v != nil {
					p.currency, p.amount = v.Currency, &v.Amount
				}
				return p
			}
			p := value(values[1])
			p.entered = entered(h, days[0], upTo)
			p.paidIn = currencies[account]
			for _, t := range h.Trades {
				m := paid[t.ID]
				if m.swap != "" && t.Day > days[0] && t.Day <= upTo {
					p.swaps = append(p.swaps, m.swap)
				}
				if m.money != nil {
					if p.money == nil {
						p.money = new(apd.Decimal)
					}
					_, _ = base.Sum.Add(p.money, p.money, m.money)
				}
			}
			now = append(now, p)
			if known[0] {
				then = append(then, value(values[0]))
			}
		}
	}
	return now, then
}

// Situation gives, per currency, the change of the total since the same day of the month before, or
// since the first day any account was open when that is later. The accounts and their values are those
// of the net worth; an account closed before is on neither side.
func (s *Service) Situation(ctx context.Context, who store.Who) (out Situation, err error) {
	out.Currencies = []SituationLine{}
	err = s.db.Read(ctx, who, func(tx pgx.Tx) error {
		today, err := s.db.Today(ctx, tx)
		if err != nil {
			return err
		}
		var first time.Time
		err = tx.QueryRow(ctx, "SELECT coalesce(min(p.opening_date), $1::date)"+base.Counted+
			" JOIN account_private p ON p.space_id = a.space_id AND p.account_id = a.id"+scope(2)+s.db.AtRead()+
			" AND (a.closed_at IS NULL OR "+ClosedOn+" > $3::date)", today, nil, base.AddMonths(today, -1)).Scan(&first)
		if err != nil {
			return err
		}
		since := situationSince(today, first)
		out.Since = terms.Date(since.Format(time.DateOnly))
		if out.LeftOut, err = leftOut(ctx, tx, since, NetWorthQuery{}); err != nil {
			return err
		}
		latest, err := s.entries.LatestTx(ctx, tx)
		if err != nil {
			return err
		}
		upTo := string(latest)

		var then, now []part
		currencies := map[uuid.UUID]string{}
		// An account closed since is in what there was, and counts for nothing today.
		rows, err := tx.Query(ctx, s.balances()+`SELECT id, k, currency, balance::text, opening_balance::text FROM o
			UNION ALL SELECT id, k, currency, '0', opening_balance::text FROM b
			WHERE k = 2 AND closed_on > $4::date AND closed_on <= day AND opening_date <= $2::date`,
			[]time.Time{since, today}, upTo, nil, since)
		if err != nil {
			return err
		}
		var id uuid.UUID
		var k int
		var currency, balance, opening string
		_, err = pgx.ForEachRow(rows, []any{&id, &k, &currency, &balance, &opening}, func() error {
			p := part{of: partKey{account: id}, currency: currency}
			currencies[id] = currency
			var err1, err2 error
			p.amount, _, err1 = apd.NewFromString(balance)
			p.opening, _, err2 = apd.NewFromString(opening)
			if k == 1 {
				then = append(then, p)
			} else {
				now = append(now, p)
			}
			return errors.Join(err1, err2)
		})
		if err != nil {
			return err
		}

		open, of, err := s.securities(ctx, tx, NetWorthQuery{})
		if err != nil {
			return err
		}
		days := []string{string(out.Since), upTo}
		paid, err := s.paid(ctx, tx, open, days[0], upTo)
		if err != nil {
			return err
		}
		held, before := holdingParts(open, of, currencies, paid, days, upTo)
		then, now = append(then, before...), append(now, held...)
		if lines := changes(then, now); lines != nil {
			out.Currencies = lines
		}
		return nil
	})
	return out, err
}
