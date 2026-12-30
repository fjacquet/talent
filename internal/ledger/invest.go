package ledger

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"math/big"
	"regexp"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/invest"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
	"github.com/jackc/pgx/v5"
)

// The holdings of an account and their movements. A movement and its money operation are written,
// changed and removed together, here and in the undo, and nowhere else.

// Holding is one security or crypto of one account.
type Holding struct {
	ID       uuid.UUID `json:"id"`
	Account  uuid.UUID `json:"account_id"`
	Name     string    `json:"name"`
	Symbol   string    `json:"symbol"`
	ISIN     string    `json:"isin,omitempty"`
	Nature   string    `json:"nature"`
	Currency string    `json:"currency"`
	// QuoteSymbol is that of the source of quotes, once confirmed; "-" for no quotes for this one.
	QuoteSymbol string `json:"quote_symbol,omitempty"`
}

// HoldingPatch changes what it names; an empty ISIN removes it.
type HoldingPatch struct {
	Name   *string `json:"name"`
	Symbol *string `json:"symbol"`
	ISIN   *string `json:"isin"`
	// QuoteSymbol confirms or changes the symbol of the quotes; empty forgets the choice.
	QuoteSymbol *string `json:"quote_symbol"`
	// DismissSplit hides for good the split that the source announces for that day.
	DismissSplit *Date `json:"dismiss_split"`
	// asRead, set by the server's own choice of a listing: nothing is written if the holding is no longer so.
	asRead *Holding
}

// Trade is one movement. It is what the history keeps of it.
type Trade struct {
	ID      uuid.UUID `json:"id"`
	Holding uuid.UUID `json:"holding_id"`
	Account uuid.UUID `json:"account_id"`
	Day     Date      `json:"day"`
	Kind    string    `json:"kind"`
	// Quantity; for a split, Per old units become Quantity new ones.
	Quantity string      `json:"quantity"`
	Per      string      `json:"per,omitempty"`
	Amount   money.Money `json:"amount"`
	Fee      money.Money `json:"fee"`
	// Operation carries the money; Swap is shared by the two sides of a swap.
	Operation *uuid.UUID `json:"operation_id,omitempty"`
	Swap      *uuid.UUID `json:"swap_id,omitempty"`
	Cancelled bool       `json:"cancelled"`
	Version   int        `json:"version"`
	Entered   time.Time  `json:"entered"`
	// Money is what the account paid or received, computed for who asks; the history does not keep it.
	Money *money.Money `json:"money,omitempty"`
}

// TradeInput is one movement as a person gives it; kind "swap" makes a sale of holding_id and a buy of
// to_holding_id for the same amount.
type TradeInput struct {
	ID       uuid.UUID    `json:"id"`
	Holding  uuid.UUID    `json:"holding_id"`
	Day      Date         `json:"day"`
	Kind     string       `json:"kind"`
	Quantity string       `json:"quantity"`
	Per      string       `json:"per"`
	Amount   *money.Money `json:"amount"`
	Fee      *money.Money `json:"fee"`
	// Money is what the account paid or received, when its currency is not that of the holding.
	Money      *money.Money `json:"money"`
	To         *uuid.UUID   `json:"to_holding_id"`
	ToQuantity string       `json:"to_quantity"`
	// Opening moves the account back in the same write; for a new movement alone.
	Opening *OpeningChange `json:"opening"`
}

var isinPattern = regexp.MustCompile(`^[A-Z]{2}[A-Z0-9]{9}[0-9]$`)

func cleanISIN(s string) (string, error) {
	s = strings.ToUpper(strings.ReplaceAll(s, " ", ""))
	if s != "" && !isinPattern.MatchString(s) {
		return "", invalid("isin")
	}
	return s, nil
}

func cleanSymbol(s string) (string, error) {
	s, err := cleanName(s, "symbol")
	if err == nil && len([]rune(s)) > 40 {
		err = invalid("symbol")
	}
	return strings.ToUpper(s), err
}

const holdingColumns = "h.id, h.account_id, h.name, h.symbol, coalesce(h.isin, ''), h.nature, h.currency, coalesce(h.quote_symbol, '')"

// holdings reads those the caller reads that match condition.
func (s *Service) holdings(ctx context.Context, tx pgx.Tx, condition string, args ...any) ([]Holding, error) {
	rows, err := tx.Query(ctx, "SELECT "+holdingColumns+" FROM holding h WHERE h.space_id = "+curSpace+s.readable("h")+
		" AND "+condition+" ORDER BY h.name, h.id", args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[Holding])
}

// holding is one of them, at the level min of its account.
func (s *Service) holding(ctx context.Context, tx pgx.Tx, id uuid.UUID, min int) (Holding, error) {
	list, err := s.holdings(ctx, tx, "h.id = $1", id)
	if err != nil {
		return Holding{}, err
	}
	if len(list) == 0 {
		return Holding{}, ErrNotFound
	}
	return list[0], s.require(ctx, tx, list[0].Account, min)
}

// trades reads those the caller reads that match condition, in the order of entry.
func (s *Service) trades(ctx context.Context, tx pgx.Tx, condition string, args ...any) ([]Trade, error) {
	rows, err := tx.Query(ctx, `SELECT t.id, t.holding_id, t.account_id, t.day::text, t.kind, t.quantity::text, t.per::text,
		t.amount::text, t.fee::text, t.currency, t.operation_id, t.swap_id, t.cancelled, t.version, t.entered,
		o.amount::text, o.currency
		FROM trade t LEFT JOIN operation o ON o.space_id = t.space_id AND o.id = t.operation_id
		WHERE t.space_id = `+curSpace+s.readable("t")+" AND "+condition+" ORDER BY t.day, t.entered, t.id", args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (t Trade, err error) {
		var quantity, per, amount, fee, currency string
		var paid, paidIn *string
		if err := row.Scan(&t.ID, &t.Holding, &t.Account, &t.Day, &t.Kind, &quantity, &per, &amount, &fee, &currency,
			&t.Operation, &t.Swap, &t.Cancelled, &t.Version, &t.Entered, &paid, &paidIn); err != nil {
			return t, err
		}
		t.Entered = t.Entered.UTC()
		q, ok1 := new(big.Rat).SetString(quantity)
		p, ok2 := new(big.Rat).SetString(per)
		if !ok1 || !ok2 {
			return t, errors.New("trade: quantity")
		}
		t.Quantity = invest.Text(q)
		if t.Kind == "split" {
			t.Per = invest.Text(p)
		}
		// Stored without the decimals of the currency: rounding adds them and changes nothing.
		for _, x := range []struct {
			text string
			to   *money.Money
		}{{amount, &t.Amount}, {fee, &t.Fee}} {
			r, ok := new(big.Rat).SetString(x.text)
			if !ok {
				return t, errors.New("trade: amount")
			}
			if *x.to, err = invest.Round(r, currency); err != nil {
				return t, err
			}
		}
		if paid != nil {
			m, err := money.Parse(*paid, *paidIn)
			if err != nil {
				return t, err
			}
			t.Money = &m
		}
		return t, nil
	})
}

// movement is t for the computation.
func (t Trade) movement() invest.Trade {
	parse := func(s string) *big.Rat {
		r, ok := new(big.Rat).SetString(s)
		if !ok {
			return new(big.Rat)
		}
		return r
	}
	per := parse(t.Per)
	if per.Sign() == 0 {
		per.SetInt64(1)
	}
	return invest.Trade{ID: t.ID.String(), Day: string(t.Day), Kind: t.Kind, Quantity: parse(t.Quantity), Per: per,
		Amount: parse(t.Amount.String()), Fee: parse(t.Fee.String()), Entered: t.Entered}
}

func movements(trades []Trade) (out []invest.Trade) {
	for _, t := range trades {
		if !t.Cancelled {
			out = append(out, t.movement())
		}
	}
	return out
}

// checkHeld refuses a history that takes, at any date, more than what is held. write holds the lock of
// the space: nothing is added meanwhile.
func (s *Service) checkHeld(ctx context.Context, tx pgx.Tx, holdings ...uuid.UUID) error {
	for _, id := range holdings {
		list, err := s.trades(ctx, tx, "t.holding_id = $1", id)
		if err != nil {
			return err
		}
		if _, err := invest.Compute(movements(list), nil); errors.Is(err, invest.ErrOversold) {
			return &ErrRule{Code: "oversold"}
		} else if err != nil {
			return err
		}
	}
	return nil
}

// draftTrade is what an input asks for: the movements, and the signed amounts of the money operation,
// in the currency of the account and, when it differs, in that of the holding.
type draftTrade struct {
	rows           []Trade
	paid, original *money.Money
	account        uuid.UUID
}

// build checks in against the holding h it moves; to is the other side of a swap.
func build(in TradeInput, h Holding, to *Holding, accountCurrency string) (d draftTrade, err error) {
	if err := checkDate(string(in.Day), "day"); err != nil {
		return d, err
	}
	d.account = h.Account
	zero, err := money.Parse("0", h.Currency)
	if err != nil {
		return d, err
	}
	row := Trade{ID: in.ID, Holding: h.ID, Account: h.Account, Day: in.Day, Kind: in.Kind, Quantity: "0", Amount: zero,
		Fee: zero, Version: 1}
	quantity := func(text, field string) (string, error) {
		r, err := invest.Decimal(text, invest.QuantityDecimals)
		if err != nil || r.Sign() == 0 {
			return "", invalid(field)
		}
		return invest.Text(r), nil
	}
	// given reads an amount of the holding's currency, when the kind takes one.
	given := func(m *money.Money, field string, takes, needs bool) (money.Money, error) {
		switch {
		case m == nil && !needs:
			return zero, nil
		case m == nil || !takes || m.Currency != h.Currency || m.Amount.Sign() < 0:
			return zero, invalid(field)
		}
		return *m, nil
	}
	cash := in.Kind == "buy" || in.Kind == "sell" || in.Kind == "dividend"
	switch in.Kind {
	case "buy", "sell", "in", "out", "reward", "fee", "split", "swap":
		if row.Quantity, err = quantity(in.Quantity, "quantity"); err != nil {
			return d, err
		}
	case "dividend":
		if in.Quantity != "" && in.Quantity != "0" {
			return d, invalid("quantity")
		}
	default:
		return d, invalid("kind")
	}
	if in.Per != "" && in.Kind != "split" {
		return d, invalid("per")
	}
	if in.Kind == "split" {
		if row.Per = "1"; in.Per != "" {
			if row.Per, err = quantity(in.Per, "per"); err != nil {
				return d, err
			}
		}
	}
	priced := cash || in.Kind == "in" || in.Kind == "swap"
	if row.Amount, err = given(in.Amount, "amount", priced, priced); err != nil {
		return d, err
	}
	if row.Fee, err = given(in.Fee, "fee", cash, false); err != nil {
		return d, err
	}
	if in.Kind != "swap" && (in.To != nil || in.ToQuantity != "") {
		return d, invalid("to_holding_id")
	}
	if !cash && in.Money != nil {
		return d, invalid("money")
	}
	switch {
	case in.Kind == "swap":
		if to == nil || to.ID == h.ID || to.Account != h.Account || to.Currency != h.Currency {
			return d, invalid("to_holding_id")
		}
		if row.Amount.IsZero() {
			return d, invalid("amount")
		}
		got, err := quantity(in.ToQuantity, "to_quantity")
		if err != nil {
			return d, err
		}
		swap := uuid.NewV7()
		row.Kind, row.Swap = "sell", &swap
		buy := row
		buy.ID, buy.Holding, buy.Kind, buy.Quantity = uuid.NewV7(), to.ID, "buy", got
		d.rows = []Trade{row, buy}
		return d, nil
	case cash:
		// What moves in the currency of the holding: the price and the fee of a buy, the proceeds or the
		// dividend less the fee.
		net, err := row.Amount.Add(row.Fee)
		if in.Kind != "buy" {
			net, err = row.Amount.Add(row.Fee.Neg())
		}
		if err != nil || net.Amount.Sign() <= 0 {
			return d, invalid("amount")
		}
		paid := net
		if h.Currency != accountCurrency {
			if in.Money == nil || in.Money.Currency != accountCurrency || in.Money.Amount.Sign() <= 0 {
				return d, invalid("money")
			}
			paid = *in.Money
		} else if in.Money != nil {
			return d, invalid("money")
		}
		if in.Kind == "buy" {
			paid, net = paid.Neg(), net.Neg()
		}
		d.paid = &paid
		if h.Currency != accountCurrency {
			d.original = &net
		}
	}
	d.rows = []Trade{row}
	return d, nil
}

// draft reads the holdings of in and builds it. The caller edits the account.
func (s *Service) draft(ctx context.Context, tx pgx.Tx, in TradeInput) (d draftTrade, err error) {
	h, err := s.holding(ctx, tx, in.Holding, LevelEdit)
	if err != nil {
		return d, err
	}
	var to *Holding
	if in.To != nil {
		other, err := s.holding(ctx, tx, *in.To, LevelEdit)
		if err != nil {
			return d, err
		}
		to = &other
	}
	currency, err := accountCurrency(ctx, tx, h.Account)
	if err != nil {
		return d, err
	}
	return build(in, h, to, currency)
}

// openFor refuses a movement on a closed account, after tomorrow, or before the account opened.
func (s *Service) openFor(ctx context.Context, tx pgx.Tx, account uuid.UUID, day Date) error {
	var closed, early bool
	err := tx.QueryRow(ctx, `SELECT a.closed_at IS NOT NULL, coalesce($2::text::date < p.opening_date, false)
		FROM account a LEFT JOIN account_private p ON p.space_id = a.space_id AND p.account_id = a.id
		WHERE a.space_id = `+curSpace+" AND a.id = $1", account, string(day)).Scan(&closed, &early)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	latest, err := s.latest(ctx, tx)
	switch {
	case err != nil:
		return err
	case closed:
		return conflict("account_closed")
	case early:
		return &ErrRule{Code: "before_opening"}
	case day > latest:
		return &ErrRule{Code: "date_in_future"}
	}
	return nil
}

func (s *Service) insertTrade(ctx context.Context, tx pgx.Tx, t Trade) error {
	per := cmp.Or(t.Per, "1")
	_, err := tx.Exec(ctx, `INSERT INTO trade (space_id, id, holding_id, account_id, currency, day, kind, quantity, per,
		amount, fee, operation_id, swap_id, cancelled, version, entered) VALUES (`+curSpace+`, $1, $2, $3, $4,
		$5::text::date, $6, $7::text::numeric, $8::text::numeric, $9::text::numeric, $10::text::numeric, $11, $12, $13, $14, $15)`,
		t.ID, t.Holding, t.Account, t.Amount.Currency, string(t.Day), t.Kind, t.Quantity, per, t.Amount.String(),
		t.Fee.String(), t.Operation, t.Swap, t.Cancelled, t.Version, t.Entered)
	return err
}

func (s *Service) updateTrade(ctx context.Context, tx pgx.Tx, t Trade) error {
	tag, err := tx.Exec(ctx, `UPDATE trade SET day = $2::text::date, quantity = $3::text::numeric, per = $4::text::numeric,
		amount = $5::text::numeric, fee = $6::text::numeric, cancelled = $7, version = $8
		WHERE space_id = `+curSpace+" AND id = $1", t.ID, string(t.Day), t.Quantity, cmp.Or(t.Per, "1"), t.Amount.String(),
		t.Fee.String(), t.Cancelled, t.Version)
	if err == nil && tag.RowsAffected() != 1 {
		return ErrNotFound
	}
	return err
}

func deleteTrade(ctx context.Context, tx pgx.Tx, id uuid.UUID) error {
	tag, err := tx.Exec(ctx, "DELETE FROM trade WHERE space_id = "+curSpace+" AND id = $1", id)
	if err == nil && tag.RowsAffected() != 1 {
		return ErrNotFound
	}
	return err
}

// recordTrade writes the history of one movement; nil old enters it, nil next removes it.
func recordTrade(ctx context.Context, tx pgx.Tx, seq int64, action string, old, next *Trade, undoes int64) error {
	c := Change{Object: "trade", Action: action, Undoes: undoes}
	if old != nil {
		o := *old
		o.Money = nil
		c.ID, c.Account, c.Before, c.Version = o.ID, o.Account, o, o.Version+1
	}
	if next != nil {
		n := *next
		n.Money = nil
		c.ID, c.Account, c.After, c.Version = n.ID, n.Account, n, n.Version
	}
	return record(ctx, tx, seq, c)
}

// dividendLines are the lines of the money of a dividend: the gross as income and the tax withheld as
// an expense. With no tax, or with money in another currency than the holding's, where neither would be
// known without converting, one line of what was received. was are the lines to keep the categories of.
func (s *Service) dividendLines(ctx context.Context, tx pgx.Tx, d draftTrade, was []Split) (out []Split, err error) {
	dividend := s.marked(func(c startingCategory) *bool { return c.Dividends })
	tax := s.marked(func(c startingCategory) *bool { return c.Withholding })
	line := func(amount money.Money, names []string, never string) error {
		l := Split{ID: uuid.NewV7(), Kind: "category", Amount: amount}
		i := slices.IndexFunc(was, func(x Split) bool { return x.Amount.Amount.Sign() == amount.Amount.Sign() })
		if i >= 0 {
			l.Category, l.Excluded, l.BudgetShift = was[i].Category, was[i].Excluded, was[i].BudgetShift
		} else {
			var category uuid.UUID
			err := tx.QueryRow(ctx, "SELECT id FROM category WHERE space_id = "+curSpace+
				" AND lower(name) = ANY($1) AND sense <> $2 ORDER BY parent_id IS NOT NULL, id LIMIT 1", names, never).Scan(&category)
			// A family whose categories have other names: that of the last dividend of the account.
			if errors.Is(err, pgx.ErrNoRows) {
				err = tx.QueryRow(ctx, `SELECT c.id FROM trade t
					JOIN split x ON x.space_id = t.space_id AND x.operation_id = t.operation_id
					JOIN category c ON c.space_id = x.space_id AND c.id = x.category_id
					WHERE t.space_id = `+curSpace+s.readable("t")+` AND t.account_id = $1 AND t.kind = 'dividend' AND NOT t.cancelled
					AND sign(x.amount) = $2 AND c.sense <> $3 ORDER BY t.day DESC, t.entered DESC, t.id DESC LIMIT 1`,
					d.account, amount.Amount.Sign(), never).Scan(&category)
			}
			switch {
			case err == nil:
				l.Category = &category
			case !errors.Is(err, pgx.ErrNoRows):
				return err
			}
		}
		out = append(out, l)
		return nil
	}
	t := d.rows[0]
	if t.Fee.IsZero() || d.original != nil {
		return out, line(*d.paid, dividend, "expense")
	}
	if err := line(t.Amount, dividend, "expense"); err != nil {
		return nil, err
	}
	return out, line(t.Fee.Neg(), tax, "income")
}

// moneyLines are those of the operation of a movement.
func (s *Service) moneyLines(ctx context.Context, tx pgx.Tx, d draftTrade, was []Split) ([]Split, error) {
	if d.rows[0].Kind == "dividend" {
		return s.dividendLines(ctx, tx, d, was)
	}
	l := Split{ID: uuid.NewV7(), Kind: "trade", Amount: *d.paid}
	if len(was) == 1 {
		l.ID = was[0].ID
	}
	return []Split{l}, nil
}

// tradeOperation is the money of a movement that has some.
func (s *Service) tradeOperation(ctx context.Context, tx pgx.Tx, who store.Who, d draftTrade) (o Operation, err error) {
	day := d.rows[0].Day
	o = Operation{ID: uuid.NewV7(), Account: d.account, Amount: *d.paid, OperatedOn: &day, Original: d.original,
		State: "posted", CreatedBy: who.User, Version: 1}
	o.Splits, err = s.moneyLines(ctx, tx, d, nil)
	return o, err
}

// Trades answers the movements that a write made or left, the one asked for first.
type Trades struct {
	Trades []Trade `json:"trades"`

	replayed bool
}

// Replayed reports that a creation was already done and nothing was written.
func (t Trades) Replayed() bool { return t.replayed }

// swapSides are the movement id and, for a swap, its other side; the sale first.
func (s *Service) swapSides(ctx context.Context, tx pgx.Tx, id uuid.UUID) ([]Trade, error) {
	list, err := s.trades(ctx, tx, `(t.id = $1 OR t.swap_id = (SELECT x.swap_id FROM trade x
		WHERE x.space_id = t.space_id AND x.id = $1))`, id)
	slices.SortFunc(list, func(a, b Trade) int { return strings.Compare(b.Kind, a.Kind) })
	return list, err
}

// sameTrade compares what two movements say.
func sameTrade(a, b Trade) bool {
	return a.Holding == b.Holding && a.Day == b.Day && a.Kind == b.Kind && a.Quantity == b.Quantity && a.Per == b.Per &&
		sameMoney(&a.Amount, &b.Amount) && sameMoney(&a.Fee, &b.Fee)
}

// CreateTrade enters one movement, or the two of a swap, with its money. Sent again it answers what is there.
func (s *Service) CreateTrade(ctx context.Context, who store.Who, in TradeInput) (out Trades, err error) {
	if in.ID == uuid.Nil() {
		return out, invalid("id")
	}
	err = s.write(ctx, who, func(tx pgx.Tx, seq int64) error {
		d, err := s.draft(ctx, tx, in)
		if err != nil {
			return err
		}
		there, err := s.swapSides(ctx, tx, in.ID)
		if err != nil {
			return err
		}
		if len(there) > 0 {
			if len(there) != len(d.rows) || !slices.EqualFunc(there, d.rows, sameTrade) || d.paid != nil && !sameMoney(there[0].Money, d.paid) {
				return conflict("id_reused")
			}
			out = Trades{there, true}
			return nil
		}
		var used bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM change_log WHERE space_id = "+curSpace+
			" AND object = 'trade' AND object_id = $1)", in.ID).Scan(&used); err != nil {
			return err
		}
		if used {
			return ErrGone
		}
		// First the account: the day of the movement is then one of its days.
		if in.Opening != nil {
			if err := s.moveFor(ctx, tx, seq, d.account, *in.Opening); err != nil {
				return err
			}
		}
		if err := s.openFor(ctx, tx, d.account, in.Day); err != nil {
			return err
		}
		if d.paid != nil {
			o, err := s.tradeOperation(ctx, tx, who, d)
			if err != nil {
				return err
			}
			if locked, err := bookingLocked(ctx, tx, nil, &o); err != nil {
				return err
			} else if locked {
				return conflict("operation_locked")
			}
			if err := s.applyOwned(ctx, tx, seq, "create", nil, &o, 0); err != nil {
				return err
			}
			d.rows[0].Operation, d.rows[0].Money = &o.ID, &o.Amount
		}
		at := s.now().UTC().Truncate(time.Microsecond)
		var holdings []uuid.UUID
		for i := range d.rows {
			d.rows[i].Entered = at
			if err := s.insertTrade(ctx, tx, d.rows[i]); err != nil {
				return err
			}
			if err := recordTrade(ctx, tx, seq, "create", nil, &d.rows[i], 0); err != nil {
				return err
			}
			holdings = append(holdings, d.rows[i].Holding)
		}
		out.Trades = d.rows
		return s.checkHeld(ctx, tx, holdings...)
	})
	return out, err
}

// tradesToChange are the sides of the movement id, for a change of version version.
func (s *Service) tradesToChange(ctx context.Context, tx pgx.Tx, id uuid.UUID, version int) ([]Trade, error) {
	list, err := s.swapSides(ctx, tx, id)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(list, func(t Trade) bool { return t.ID == id })
	if i < 0 {
		return nil, ErrNotFound
	}
	if err := s.require(ctx, tx, list[i].Account, LevelEdit); err != nil {
		return nil, err
	}
	if list[i].Version != version {
		return nil, &ErrConflict{Code: "version_conflict", Current: list[i]}
	}
	return list, nil
}

// UpdateTrade replaces what a movement says; its kind and its holdings stay.
func (s *Service) UpdateTrade(ctx context.Context, who store.Who, id uuid.UUID, version int, in TradeInput) (out Trades, err error) {
	if in.Opening != nil {
		return out, invalid("opening")
	}
	err = s.write(ctx, who, func(tx pgx.Tx, seq int64) error {
		cur, err := s.tradesToChange(ctx, tx, id, version)
		if err != nil {
			return err
		}
		in.ID = cur[0].ID
		d, err := s.draft(ctx, tx, in)
		if err != nil {
			return err
		}
		if len(d.rows) != len(cur) || cur[0].Cancelled {
			return conflict("invalid_state")
		}
		for i, t := range d.rows {
			if t.Kind != cur[i].Kind || t.Holding != cur[i].Holding {
				return invalid("kind")
			}
			t.ID, t.Swap, t.Operation, t.Entered, t.Version = cur[i].ID, cur[i].Swap, cur[i].Operation, cur[i].Entered, cur[i].Version+1
			t.Money = cur[i].Money
			d.rows[i] = t
		}
		if err := s.openFor(ctx, tx, d.account, in.Day); err != nil {
			return err
		}
		changed := false
		if op := cur[0].Operation; op != nil {
			was, err := s.operation(ctx, tx, *op)
			if err != nil {
				return err
			}
			if was == nil {
				return ErrNotFound
			}
			next := *was
			next.Version++
			next.OperatedOn, next.Amount, next.Original = &d.rows[0].Day, *d.paid, d.original
			if !sameMoney(&was.Amount, d.paid) || !sameMoney(&cur[0].Amount, &d.rows[0].Amount) ||
				!sameMoney(&cur[0].Fee, &d.rows[0].Fee) {
				if next.Splits, err = s.moneyLines(ctx, tx, d, was.Splits); err != nil {
					return err
				}
			}
			if !unchanged(was, &next) {
				if err := s.applyOwned(ctx, tx, seq, "update", was, &next, 0); err != nil {
					return err
				}
				changed = true
			}
			d.rows[0].Money = d.paid
		}
		if !changed && slices.EqualFunc(cur, d.rows, sameTrade) {
			out.Trades = cur
			return nil
		}
		var holdings []uuid.UUID
		for i := range d.rows {
			if err := s.updateTrade(ctx, tx, d.rows[i]); err != nil {
				return err
			}
			if err := recordTrade(ctx, tx, seq, "update", &cur[i], &d.rows[i], 0); err != nil {
				return err
			}
			holdings = append(holdings, d.rows[i].Holding)
		}
		out.Trades = d.rows
		return s.checkHeld(ctx, tx, holdings...)
	})
	return out, err
}

// DeleteTrade removes a movement, its other side and its operation.
func (s *Service) DeleteTrade(ctx context.Context, who store.Who, id uuid.UUID, version int) error {
	return s.write(ctx, who, func(tx pgx.Tx, seq int64) error {
		cur, err := s.tradesToChange(ctx, tx, id, version)
		if err != nil {
			return err
		}
		if err := s.openFor(ctx, tx, cur[0].Account, cur[0].Day); err != nil {
			return err
		}
		var holdings []uuid.UUID
		for i := range cur {
			if err := deleteTrade(ctx, tx, cur[i].ID); err != nil {
				return err
			}
			if err := recordTrade(ctx, tx, seq, "delete", &cur[i], nil, 0); err != nil {
				return err
			}
			holdings = append(holdings, cur[i].Holding)
		}
		if op := cur[0].Operation; op != nil {
			was, err := s.operation(ctx, tx, *op)
			if err != nil {
				return err
			}
			if was == nil {
				return ErrNotFound
			}
			links, err := linksOf(ctx, tx, *op)
			if err != nil {
				return err
			}
			// The bank's evidence stays: detach first.
			if len(links) > 0 {
				return &ErrRule{Code: "operation_linked"}
			}
			if err := s.applyOwned(ctx, tx, seq, "delete", was, nil, 0); err != nil {
				return err
			}
		}
		return s.checkHeld(ctx, tx, holdings...)
	})
}

// TransitionTrade cancels a movement, or restores a cancelled one, with its operation.
func (s *Service) TransitionTrade(ctx context.Context, who store.Who, id uuid.UUID, version int, action string) (out Trades, err error) {
	if action != "cancel" && action != "restore" {
		return out, ErrNotFound
	}
	cancel := action == "cancel"
	err = s.write(ctx, who, func(tx pgx.Tx, seq int64) error {
		cur, err := s.tradesToChange(ctx, tx, id, version)
		if err != nil {
			return err
		}
		if cur[0].Cancelled == cancel {
			return conflict("invalid_state")
		}
		if err := s.openFor(ctx, tx, cur[0].Account, cur[0].Day); err != nil {
			return err
		}
		if op := cur[0].Operation; op != nil {
			was, err := s.operation(ctx, tx, *op)
			if err != nil {
				return err
			}
			if was == nil {
				return ErrNotFound
			}
			if was.StatementID != nil {
				return conflict("operation_locked")
			}
			if cancel && was.ClearedBy != nil {
				return conflict("invalid_state")
			}
			next := *was
			next.Version++
			if next.State = "posted"; cancel {
				next.State = "cancelled"
			}
			if locked, err := bookingLocked(ctx, tx, was, &next); err != nil {
				return err
			} else if locked {
				return conflict("operation_locked")
			}
			if err := s.applyOwned(ctx, tx, seq, action, was, &next, 0); err != nil {
				return err
			}
		}
		var holdings []uuid.UUID
		for i := range cur {
			next := cur[i]
			next.Cancelled, next.Version = cancel, next.Version+1
			if err := s.updateTrade(ctx, tx, next); err != nil {
				return err
			}
			if err := recordTrade(ctx, tx, seq, action, &cur[i], &next, 0); err != nil {
				return err
			}
			out.Trades = append(out.Trades, next)
			holdings = append(holdings, next.Holding)
		}
		return s.checkHeld(ctx, tx, holdings...)
	})
	return out, err
}

// CreateHolding adds a position, empty, to an account of securities.
func (s *Service) CreateHolding(ctx context.Context, who store.Who, in Holding) (out Holding, err error) {
	if in.ID == uuid.Nil() {
		return out, invalid("id")
	}
	if in.Name, err = cleanName(in.Name, "name"); err != nil {
		return out, err
	}
	if in.Symbol, err = cleanSymbol(in.Symbol); err != nil {
		return out, err
	}
	if in.ISIN, err = cleanISIN(in.ISIN); err != nil {
		return out, err
	}
	if in.Nature != "security" && in.Nature != "crypto" {
		return out, invalid("nature")
	}
	if _, err := money.Parse("0", in.Currency); err != nil {
		return out, invalid("currency")
	}
	// Confirmed afterwards, never at creation.
	in.QuoteSymbol = ""
	err = s.write(ctx, who, func(tx pgx.Tx, seq int64) error {
		if err := s.require(ctx, tx, in.Account, LevelEdit); err != nil {
			return err
		}
		var kind string
		var closed bool
		err := tx.QueryRow(ctx, "SELECT type, closed_at IS NOT NULL FROM account WHERE space_id = "+curSpace+" AND id = $1",
			in.Account).Scan(&kind, &closed)
		switch {
		case errors.Is(err, pgx.ErrNoRows):
			return ErrNotFound
		case err != nil:
			return err
		case closed:
			return conflict("account_closed")
		case kind != "invest":
			return &ErrRule{Code: "not_invest"}
		}
		there, err := s.holdings(ctx, tx, "h.id = $1", in.ID)
		if err != nil {
			return err
		}
		if len(there) > 0 {
			out = there[0]
			there[0].QuoteSymbol = ""
			if there[0] != in {
				return conflict("id_reused")
			}
			return nil
		}
		if _, err := tx.Exec(ctx, `INSERT INTO holding (space_id, id, account_id, name, symbol, isin, nature, currency)
			VALUES (`+curSpace+`, $1, $2, $3, $4, nullif($5, ''), $6, $7)`,
			in.ID, in.Account, in.Name, in.Symbol, in.ISIN, in.Nature, in.Currency); err != nil {
			return err
		}
		out = in
		return record(ctx, tx, seq, Change{Object: "holding", ID: in.ID, Account: in.Account, Action: "create", After: in})
	})
	return out, err
}

// UpdateHolding changes the name, the symbol, the ISIN and the symbol of the quotes, whose change drops
// the quotes of the former one.
func (s *Service) UpdateHolding(ctx context.Context, who store.Who, id uuid.UUID, p HoldingPatch) (out Holding, err error) {
	for _, x := range []struct {
		value *string
		clean func(string) (string, error)
	}{{p.Name, func(v string) (string, error) { return cleanName(v, "name") }}, {p.Symbol, cleanSymbol}, {p.ISIN, cleanISIN}, {p.QuoteSymbol, cleanQuoteSymbol}} {
		if x.value != nil {
			if *x.value, err = x.clean(*x.value); err != nil {
				return out, err
			}
		}
	}
	err = s.write(ctx, who, func(tx pgx.Tx, seq int64) error {
		cur, err := s.holding(ctx, tx, id, LevelEdit)
		if err != nil {
			return err
		}
		if err := notClosed(ctx, tx, cur.Account); err != nil {
			return err
		}
		next := cur
		// Under the number of the write: nobody changes the holding until this commits.
		if p.asRead != nil && cur != *p.asRead {
			out = cur
			return nil
		}
		if p.Name != nil {
			next.Name = *p.Name
		}
		if p.Symbol != nil {
			next.Symbol = *p.Symbol
		}
		if p.ISIN != nil {
			next.ISIN = *p.ISIN
		}
		if p.QuoteSymbol != nil {
			next.QuoteSymbol = *p.QuoteSymbol
		}
		out = next
		if p.DismissSplit != nil {
			if err := dismissSplit(ctx, tx, seq, cur, *p.DismissSplit); err != nil {
				return err
			}
		}
		if next == cur {
			return nil
		}
		tag, err := tx.Exec(ctx, "UPDATE holding SET name = $2, symbol = $3, isin = nullif($4, ''), quote_symbol = nullif($5, '')"+
			" WHERE space_id = "+curSpace+" AND id = $1", id, next.Name, next.Symbol, next.ISIN, next.QuoteSymbol)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrNotFound
		}
		if next.QuoteSymbol != cur.QuoteSymbol {
			if err := changeQuotes(ctx, tx, id); err != nil {
				return err
			}
		}
		return record(ctx, tx, seq, Change{Object: "holding", ID: id, Account: cur.Account, Action: "update", Before: cur, After: next})
	})
	return out, err
}

// DeleteHolding removes a position without movement, and its prices.
func (s *Service) DeleteHolding(ctx context.Context, who store.Who, id uuid.UUID) error {
	return s.write(ctx, who, func(tx pgx.Tx, seq int64) error {
		cur, err := s.holding(ctx, tx, id, LevelEdit)
		if err != nil {
			return err
		}
		if err := notClosed(ctx, tx, cur.Account); err != nil {
			return err
		}
		list, err := s.trades(ctx, tx, "t.holding_id = $1", id)
		if err != nil {
			return err
		}
		if len(list) > 0 {
			return conflict("holding_in_use")
		}
		tag, err := tx.Exec(ctx, "DELETE FROM holding WHERE space_id = "+curSpace+" AND id = $1", id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrNotFound
		}
		return record(ctx, tx, seq, Change{Object: "holding", ID: id, Account: cur.Account, Action: "delete", Before: cur})
	})
}

// quote is one price to write, or to remove.
type quote struct {
	Day   Date   `json:"day"`
	Price string `json:"price,omitempty"`
}

// writePrice gives the day and price of q, typed by hand, to each holding of list, or removes that of the day.
func (s *Service) writePrice(ctx context.Context, tx pgx.Tx, seq int64, list []Holding, q quote) error {
	for _, h := range list {
		action := "update"
		if q.Price == "" {
			action = "delete"
			tag, err := tx.Exec(ctx, "DELETE FROM price WHERE space_id = "+curSpace+" AND holding_id = $1 AND day = $2::text::date",
				h.ID, string(q.Day))
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				// The first is the holding asked for: with no price of that day, or none that may go,
				// nothing is written.
				if h.ID == list[0].ID {
					return ErrNotFound
				}
				continue
			}
		} else if _, err := tx.Exec(ctx, `INSERT INTO price (space_id, holding_id, account_id, currency, day, price, source)
			VALUES (`+curSpace+`, $1, $2, $3, $4::text::date, $5::text::numeric, 'manual')
			ON CONFLICT (space_id, holding_id, account_id, day) DO UPDATE SET price = excluded.price, source = excluded.source`,
			h.ID, h.Account, h.Currency, string(q.Day), q.Price); err != nil {
			return err
		}
		if err := record(ctx, tx, seq, Change{Object: "price", ID: h.ID, Account: h.Account, Action: action, After: q}); err != nil {
			return err
		}
	}
	return nil
}

// writeImported writes the prices of a file at once, and one line of history per holding, with its days.
func writeImported(ctx context.Context, tx pgx.Tx, seq int64, holdings []Holding, prices map[uuid.UUID]map[Date]string) error {
	var ids, accounts []uuid.UUID
	var currencies, days, values []string
	for _, h := range holdings {
		var history []quote
		for _, day := range slices.Sorted(maps.Keys(prices[h.ID])) {
			ids, accounts, currencies = append(ids, h.ID), append(accounts, h.Account), append(currencies, h.Currency)
			days, values = append(days, string(day)), append(values, prices[h.ID][day])
			history = append(history, quote{day, prices[h.ID][day]})
		}
		if err := record(ctx, tx, seq, Change{Object: "price", ID: h.ID, Account: h.Account, Action: "update", After: history}); err != nil {
			return err
		}
	}
	_, err := tx.Exec(ctx, `INSERT INTO price (space_id, holding_id, account_id, currency, day, price, source)
		SELECT `+curSpace+`, x.holding, x.account, x.currency, x.day::date, x.price::numeric, 'file'
		FROM unnest($1::uuid[], $2::uuid[], $3::text[], $4::text[], $5::text[]) x (holding, account, currency, day, price)
		ON CONFLICT (space_id, holding_id, account_id, day) DO UPDATE SET price = excluded.price, source = excluded.source`,
		ids, accounts, currencies, days, values)
	return err
}

// editableHoldings are those the caller may price.
func (s *Service) editableHoldings(ctx context.Context, tx pgx.Tx) ([]Holding, error) {
	mine := "true"
	if !s.SkipAccessChecks {
		mine = "h.account_id IN (SELECT account_id FROM account_access WHERE space_id = " + curSpace + " AND user_id = " +
			curUser + " AND level >= 3)"
	}
	return s.holdings(ctx, tx, mine+" AND EXISTS (SELECT FROM account a WHERE a.space_id = h.space_id AND a.id = h.account_id AND a.closed_at IS NULL)")
}

// alike are the holdings that a price of h is one of: the same ISIN, else the same symbol, in the same
// currency.
func alike(h Holding, isin, symbol, currency string) bool {
	if h.Currency != currency {
		return false
	}
	if isin != "" && h.ISIN != "" {
		return h.ISIN == isin
	}
	return symbol != "" && h.Symbol == symbol
}

func checkPriceDay(day Date) error { return checkDate(string(day), "day") }

// notClosed refuses a change on a closed account.
func notClosed(ctx context.Context, tx pgx.Tx, account uuid.UUID) error {
	var closed bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM account WHERE space_id = "+curSpace+
		" AND id = $1 AND closed_at IS NOT NULL)", account).Scan(&closed); err != nil {
		return err
	}
	if closed {
		return conflict("account_closed")
	}
	return nil
}

// SetPrice gives the price of a day to the holding and to every one like it that the caller edits; an
// empty price removes it.
func (s *Service) SetPrice(ctx context.Context, who store.Who, id uuid.UUID, day Date, price string) error {
	if err := checkPriceDay(day); err != nil {
		return err
	}
	if price != "" {
		r, err := invest.Decimal(price, invest.PriceDecimals)
		if err != nil || r.Sign() == 0 {
			return invalid("price")
		}
		price = invest.Text(r)
	}
	return s.write(ctx, who, func(tx pgx.Tx, seq int64) error {
		h, err := s.holding(ctx, tx, id, LevelEdit)
		if err != nil {
			return err
		}
		if err := notClosed(ctx, tx, h.Account); err != nil {
			return err
		}
		if price != "" {
			if latest, err := s.latest(ctx, tx); err != nil {
				return err
			} else if day > latest {
				return &ErrRule{Code: "date_in_future"}
			}
		}
		all, err := s.editableHoldings(ctx, tx)
		if err != nil {
			return err
		}
		list := []Holding{h}
		for _, x := range all {
			if x.ID != h.ID && alike(x, h.ISIN, h.Symbol, h.Currency) {
				list = append(list, x)
			}
		}
		return s.writePrice(ctx, tx, seq, list, quote{day, price})
	})
}

// PriceImport says what a file of prices did: the lines taken, those of no holding, those not read.
type PriceImport struct {
	Prices    int                `json:"prices"`
	Unmatched []int              `json:"unmatched"`
	Rejected  []invest.Rejection `json:"rejected"`
}

// ImportPrices takes the prices of a CSV for the holdings the caller edits.
func (s *Service) ImportPrices(ctx context.Context, who store.Who, data string) (out PriceImport, err error) {
	rows, rejected := invest.ParsePrices(data)
	if len(rows) > 20_000 {
		return out, invalid("data")
	}
	out = PriceImport{Unmatched: []int{}, Rejected: append([]invest.Rejection{}, rejected...)}
	err = s.write(ctx, who, func(tx pgx.Tx, seq int64) error {
		all, err := s.editableHoldings(ctx, tx)
		if err != nil {
			return err
		}
		latest, err := s.latest(ctx, tx)
		if err != nil {
			return err
		}
		// The last line of a day wins.
		prices := map[uuid.UUID]map[Date]string{}
		var priced []Holding
		for _, r := range rows {
			if Date(r.Day) > latest {
				out.Rejected = append(out.Rejected, invest.Rejection{Line: r.Line, Reason: "day"})
				continue
			}
			var list []Holding
			for _, h := range all {
				if alike(h, r.ISIN, r.Symbol, r.Currency) {
					list = append(list, h)
				}
			}
			if len(list) == 0 {
				out.Unmatched = append(out.Unmatched, r.Line)
				continue
			}
			for _, h := range list {
				if prices[h.ID] == nil {
					prices[h.ID], priced = map[Date]string{}, append(priced, h)
				}
				prices[h.ID][Date(r.Day)] = r.Price
			}
			out.Prices++
		}
		return writeImported(ctx, tx, seq, priced, prices)
	})
	return out, err
}

// TradeRef is how an operation shows the movement it is the money of. Computed for who asks and never
// kept in the history.
type TradeRef struct {
	ID      uuid.UUID `json:"id"`
	Holding uuid.UUID `json:"holding_id"`
	Name    string    `json:"name"`
	Kind    string    `json:"kind"`
}

func (s *Service) decorateTrades(ctx context.Context, tx pgx.Tx, ops []*Operation) error {
	ids := make([]uuid.UUID, len(ops))
	for i, o := range ops {
		o.Trade, ids[i] = nil, o.ID
	}
	rows, err := tx.Query(ctx, `SELECT t.operation_id, t.id, t.holding_id, h.name, t.kind FROM trade t
		JOIN holding h ON h.space_id = t.space_id AND h.id = t.holding_id
		WHERE t.space_id = `+curSpace+" AND t.operation_id = ANY($1)"+s.readable("t"), ids)
	if err != nil {
		return err
	}
	of := map[uuid.UUID]*TradeRef{}
	var op uuid.UUID
	var r TradeRef
	if _, err := pgx.ForEachRow(rows, []any{&op, &r.ID, &r.Holding, &r.Name, &r.Kind}, func() error {
		ref := r
		of[op] = &ref
		return nil
	}); err != nil {
		return err
	}
	for _, o := range ops {
		o.Trade = of[o.ID]
	}
	return nil
}

// guardTrade refuses to change, outside its movement, what an operation of a movement says. A bank link,
// a clearing, a statement, a payee and a note act on it as on any other; a link keeps the day of the
// movement, the day of the bank being that of the booking.
func guardTrade(ctx context.Context, tx pgx.Tx, action string, old, next *Operation) error {
	var owned bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM trade WHERE space_id = "+curSpace+" AND operation_id = $1)",
		old.ID).Scan(&owned); err != nil || !owned {
		return err
	}
	if next != nil && action != "update" && action != "undo" {
		next.OperatedOn = old.OperatedOn
	}
	// What each line moves; the categories of a dividend are free.
	moved := func(o *Operation) (out []string) {
		for _, l := range o.Splits {
			out = append(out, l.Kind+" "+l.Amount.String())
		}
		slices.Sort(out)
		return out
	}
	if next == nil || next.Account != old.Account || !sameMoney(&next.Amount, &old.Amount) || !same(next.OperatedOn, old.OperatedOn) ||
		!sameMoney(next.Original, old.Original) || (next.State == "cancelled") != (old.State == "cancelled") ||
		!slices.Equal(moved(next), moved(old)) {
		return conflict("operation_of_trade")
	}
	return nil
}

// positionsAllow refuses a change of an account that its movements forbid: another type while it has
// holdings, an opening after one of them.
func positionsAllow(ctx context.Context, tx pgx.Tx, account uuid.UUID, p AccountPatch) error {
	var holdings, early bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM holding WHERE space_id = "+curSpace+" AND account_id = $1),"+
		" EXISTS (SELECT FROM trade WHERE space_id = "+curSpace+" AND account_id = $1 AND day < $2::text::date)",
		account, p.OpeningDate).Scan(&holdings, &early); err != nil {
		return err
	}
	switch {
	case holdings && p.Type != nil && *p.Type != "invest":
		return conflict("has_positions")
	case early:
		return &ErrRule{Code: "before_opening"}
	}
	return nil
}

// holdsPositions reports a quantity that is left in an account.
func (s *Service) holdsPositions(ctx context.Context, tx pgx.Tx, account uuid.UUID) (bool, error) {
	list, err := s.trades(ctx, tx, "t.account_id = $1", account)
	if err != nil {
		return false, err
	}
	of := map[uuid.UUID][]Trade{}
	for _, t := range list {
		of[t.Holding] = append(of[t.Holding], t)
	}
	for _, trades := range of {
		p, err := invest.Compute(movements(trades), nil)
		if err != nil {
			return false, err
		}
		if p.Quantity.Sign() != 0 {
			return true, nil
		}
	}
	return false, nil
}
