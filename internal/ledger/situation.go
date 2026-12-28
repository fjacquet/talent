package ledger

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"
	"uuid"

	"github.com/cockroachdb/apd/v3"
	"github.com/fjacquet/talent/internal/invest"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// The change of the total of each currency since a month: the net worth today less what it was, of what
// was there on both days only.

// Situation is that change, over the accounts of the net worth.
type Situation struct {
	Since      Date            `json:"since"`
	Currencies []SituationLine `json:"currencies"`
	// LeftOut counts the accounts of the total seen at the balance level only.
	LeftOut int `json:"left_out"`
}

// SituationLine is the change of one currency.
type SituationLine struct {
	Currency string `json:"currency"`
	// Change is absent when nothing of the currency was there on both days, or no amount can hold it.
	Change *money.Money `json:"change,omitempty"`
	// AddedAccounts counts the accounts opened since, AddedHoldings the holdings of the others that came
	// in by an entry of securities, Unpriced the holdings without a price on one of the two days. A
	// holding counted in one of the last two is on neither side.
	AddedAccounts int `json:"added_accounts"`
	AddedHoldings int `json:"added_holdings"`
	Unpriced      int `json:"unpriced"`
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
	// added marks a holding that came in since by an entry of securities.
	added bool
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
	// total is nil while nothing of the currency was compared.
	type line struct {
		accounts, holdings, unpriced int
		total                        *apd.Decimal
	}
	lines := map[string]*line{}
	of := func(currency string) *line {
		if lines[currency] == nil {
			lines[currency] = &line{}
		}
		return lines[currency]
	}
	// Sums of bounded amounts stay far within the precision.
	exact := apd.BaseContext.WithPrecision(38)
	add := func(currency string, amount *apd.Decimal, sign func(d, x, y *apd.Decimal) (apd.Condition, error)) {
		l := of(currency)
		if l.total == nil {
			l.total = new(apd.Decimal)
		}
		_, _ = sign(l.total, l.total, amount)
	}
	for _, p := range now {
		old, there := before[p.of]
		switch {
		case p.added:
			// A holding of an account opened since counts as that account only.
			if l := of(p.currency); !opened[p.of.account] {
				l.holdings++
			}
		case p.amount == nil || there && old.amount == nil:
			of(p.currency).unpriced++
		default:
			add(p.currency, p.amount, exact.Add)
			if there {
				add(old.currency, old.amount, exact.Sub)
			} else if p.opening != nil {
				// An account opened since: its opening balance is no gain.
				add(p.currency, p.opening, exact.Sub)
				of(p.currency).accounts++
			}
		}
	}
	var out []SituationLine
	for _, currency := range slices.Sorted(maps.Keys(lines)) {
		l := lines[currency]
		row := SituationLine{Currency: currency, AddedAccounts: l.accounts, AddedHoldings: l.holdings, Unpriced: l.unpriced}
		if l.total != nil {
			if m, err := money.Parse(l.total.Text('f'), currency); err == nil {
				row.Change = &m
			}
		}
		out = append(out, row)
	}
	return out
}

// entered says that h came in by an entry of securities between since and upTo: nothing was held at the
// end of since, and its first movement after is one.
func (h *held) entered(since, upTo string) bool {
	if invest.Quantities(h.trades, []string{since})[0].Sign() != 0 {
		return false
	}
	// The movements are in the order of their days.
	i := slices.IndexFunc(h.trades, func(t invest.Trade) bool { return t.Day > since && t.Day <= upTo && t.Kind != "split" })
	return i >= 0 && h.trades[i].Kind == "in"
}

// Situation gives, per currency, the change of the total since the same day of the month before, or
// since the first day any account was open when that is later. The accounts and their values are those
// of the net worth; a closed account is on neither side.
func (s *Service) Situation(ctx context.Context, who store.Who) (out Situation, err error) {
	out.Currencies = []SituationLine{}
	err = s.read(ctx, who, func(tx pgx.Tx) error {
		today, err := s.today(ctx, tx)
		if err != nil {
			return err
		}
		var first time.Time
		err = tx.QueryRow(ctx, "SELECT coalesce(min(p.opening_date), $1::date)"+counted+
			" JOIN account_private p ON p.space_id = a.space_id AND p.account_id = a.id"+scope(2)+s.atRead()+
			" AND a.closed_at IS NULL", today, nil).Scan(&first)
		if err != nil {
			return err
		}
		since := addMonths(today, -1)
		if first.After(since) {
			since = first
		}
		if since.After(today) {
			since = today
		}
		out.Since = Date(since.Format(time.DateOnly))
		// A closed account was closed today at the latest.
		if out.LeftOut, err = leftOut(ctx, tx, today, nil); err != nil {
			return err
		}
		latest, err := s.latest(ctx, tx)
		if err != nil {
			return err
		}
		upTo := string(latest)

		var then, now []part
		rows, err := tx.Query(ctx, s.balances()+"SELECT id, k, currency, balance::text, opening_balance::text FROM o WHERE closed_on IS NULL",
			[]time.Time{since, today}, upTo, nil)
		if err != nil {
			return err
		}
		var id uuid.UUID
		var k int
		var currency, balance, opening string
		_, err = pgx.ForEachRow(rows, []any{&id, &k, &currency, &balance, &opening}, func() error {
			p := part{of: partKey{account: id}, currency: currency}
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

		open, of, err := s.securities(ctx, tx, nil)
		if err != nil {
			return err
		}
		days := []string{string(out.Since), upTo}
		for account, holdings := range of {
			if opened, closed := open[account][0], open[account][1]; closed != "" || opened > upTo {
				continue
			}
			for i, h := range holdings {
				values, known := h.worth(days)
				if !known[1] {
					continue
				}
				// The part of a value that is unknown is in the currency of the holding.
				value := func(v *money.Money) part {
					p := part{of: partKey{account, i + 1}, currency: h.currency}
					if v != nil {
						p.currency, p.amount = v.Currency, &v.Amount
					}
					return p
				}
				p := value(values[1])
				p.added = h.entered(days[0], upTo)
				now = append(now, p)
				if known[0] {
					then = append(then, value(values[0]))
				}
			}
		}
		if lines := changes(then, now); lines != nil {
			out.Currencies = lines
		}
		return nil
	})
	return out, err
}
