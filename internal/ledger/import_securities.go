package ledger

import (
	"context"
	"encoding/json"
	"errors"
	"math/big"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/invest"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/statement"
	"github.com/jackc/pgx/v5"
)

// Files of securities and crypto go the way of every bank file: each row with money is an operation and
// a bank line, told apart by its fingerprint and taken back with the import. A row that moves a position
// writes its movement besides. This file holds what is theirs alone.

// securitiesFormats are the formats whose accounts are accounts of securities.
var securitiesFormats = map[string]string{"selma": "Selma", "revolut-invest": "Revolut Invest", "revolut-crypto": "Revolut Crypto"}

// PreviewPosition is a position that the import would create.
type PreviewPosition struct {
	Account string `json:"account_key"`
	Name    string `json:"name"`
	// Currency the position is quoted in, that of the account.
	Currency string `json:"currency"`
}

// PreviewTrade is the movement that a row makes.
type PreviewTrade struct {
	Kind     string `json:"kind"`
	Name     string `json:"name"`
	Quantity string `json:"quantity"`
}

// importPosition is the position of rows of the file: one of the books, or one to create.
type importPosition struct {
	Holding
	acct *importAccount
	new  bool
	// what the file calls it, "" when it says no name
	named string
}

func (r *importRow) movement() *statement.Movement {
	if r.data.Row == nil || r.data.Row.Security == nil || r.data.Row.Security.Kind == "" {
		return nil
	}
	return r.data.Row.Security
}

// trading reports a movement that will be written: not one left out, joined to what is there, or still
// asked about.
func (r *importRow) trading() bool {
	c := r.choice
	return r.movement() != nil && r.writes() && (r.decision != "check" || c != nil && c.New)
}

// trade is the movement of r, without its ids.
func (r *importRow) trade(currency string) (t Trade, err error) {
	m, row := r.movement(), r.data.Row
	q, err := invest.Decimal(m.Quantity.String(), invest.QuantityDecimals)
	if err != nil {
		return t, err
	}
	zero, err := money.Parse("0", currency)
	if err != nil {
		return t, err
	}
	t = Trade{Day: Date(row.OperatedOn), Kind: m.Kind, Quantity: invest.Text(q), Amount: zero, Fee: zero, Version: 1}
	if m.Kind != "reward" {
		// The money before its fee or tax: the price of a buy or a sale, the gross of a dividend.
		t.Amount = *r.moved
		t.Amount.Amount.Abs(&t.Amount.Amount)
		if r.fee != nil {
			t.Fee = *r.fee
		}
	}
	return t, nil
}

// positions finds the position of each row that names one, by ISIN, else by symbol, in its own account
// and currency, and plans those that are missing.
func (s *Service) positions(ctx context.Context, tx pgx.Tx, d *importDraft) error {
	var accounts []uuid.UUID
	for _, a := range d.accounts {
		if a.account != nil {
			accounts = append(accounts, *a.account)
		}
	}
	held, err := s.holdings(ctx, tx, "h.account_id = ANY($1)", accounts)
	if err != nil {
		return err
	}
	// The name of the file, for every row of the position: a French row may name what others do not.
	names := map[string]string{}
	for _, r := range d.rows {
		if r.data.Row != nil && r.data.Row.Security != nil && r.data.Row.Security.Name != "" {
			names[r.data.Row.Security.ISIN] = plainText(r.data.Row.Security.Name, 100)
		}
	}
	type of struct {
		acct         *importAccount
		isin, symbol string
	}
	found := map[of]*importPosition{}
	for _, r := range d.rows {
		if r.data.Row == nil || r.data.Row.Security == nil || r.acct == nil || r.decision == "rejected" {
			continue
		}
		m := r.data.Row.Security
		if m.ISIN == "" && m.Symbol == "" {
			continue
		}
		k := of{r.acct, m.ISIN, m.Symbol}
		p := found[k]
		if p == nil {
			p = &importPosition{acct: r.acct, named: names[m.ISIN]}
			i := -1
			if r.account != uuid.Nil() {
				same := func(match func(Holding) bool) int {
					return slices.IndexFunc(held, func(h Holding) bool {
						return h.Account == r.account && h.Currency == r.acct.currency && match(h)
					})
				}
				i = same(func(h Holding) bool { return m.ISIN != "" && h.ISIN == m.ISIN })
				if i < 0 {
					i = same(func(h Holding) bool { return h.Symbol == m.Symbol && (h.ISIN == "" || m.ISIN == "") })
				}
			}
			switch {
			case i >= 0:
				p.Holding = held[i]
			case r.movement() == nil:
				// A charge alone creates nothing.
				continue
			default:
				name := p.named
				if name == "" {
					name = m.Symbol
				}
				nature := "security"
				if m.Crypto {
					nature = "crypto"
				}
				p.new = true
				p.Holding = Holding{ID: uuid.NewV7(), Account: r.account, Name: name, Symbol: m.Symbol, ISIN: m.ISIN,
					Nature: nature, Currency: r.acct.currency}
			}
			found[k] = p
			d.positions = append(d.positions, p)
		}
		r.holding = p
	}
	return nil
}

// apartFromTrades asks about, or joins, the movements that are in the books already without a line that
// says so: entered by hand, or rewards, which have no line.
func (s *Service) apartFromTrades(ctx context.Context, tx pgx.Tx, d *importDraft, list []*candidate) error {
	var accounts []uuid.UUID
	for _, r := range d.rows {
		if r.movement() != nil && r.account != uuid.Nil() && !slices.Contains(accounts, r.account) {
			accounts = append(accounts, r.account)
		}
	}
	trades, err := s.trades(ctx, tx, "t.account_id = ANY($1) AND NOT t.cancelled", accounts)
	if err != nil {
		return err
	}
	rows, err := tx.Query(ctx, "SELECT operation_id FROM allocation WHERE space_id = "+curSpace+" AND account_id = ANY($1)", accounts)
	if err != nil {
		return err
	}
	linked, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return err
	}
	told := map[uuid.UUID]bool{}
	for _, id := range linked {
		told[id] = true
	}
	taken := map[uuid.UUID]bool{}
	// same reports the movements of the books that r may be.
	same := func(r *importRow) (out []Trade) {
		t, err := r.trade(r.acct.currency)
		if err != nil || r.holding == nil {
			return nil
		}
		for _, x := range trades {
			if x.Holding == r.holding.ID && !taken[x.ID] && x.Kind == t.Kind && x.Quantity == t.Quantity &&
				(x.Operation == nil || !told[*x.Operation]) && apart(dayNumber(string(x.Day)), r.day) <= 3 {
				out = append(out, x)
			}
		}
		return out
	}
	exact := func(r *importRow, x Trade) bool {
		return string(x.Day) == r.data.Row.OperatedOn && (x.Money == nil && r.amount.Amount.IsZero() || x.Money != nil && sameMoney(x.Money, r.amount))
	}
	// The certain ones first: a doubt takes nothing from them.
	var doubts []*importRow
	for _, r := range d.rows {
		reward := r.movement() != nil && r.movement().Kind == "reward"
		if r.movement() == nil || r.account == uuid.Nil() || r.decision != "new" {
			continue
		}
		var sure []Trade
		for _, x := range same(r) {
			if exact(r, x) {
				sure = append(sure, x)
			}
		}
		// Identical rows of one day and identical movements pair off, one each.
		switch {
		case len(sure) == 0:
			doubts = append(doubts, r)
		case reward:
			taken[sure[0].ID] = true
			r.decision, r.reason = "known", ""
		default:
			taken[sure[0].ID] = true
			r.decision, r.reason = "link", "match"
			r.targets = []ImportTarget{tradeTarget("link", sure[0], r)}
		}
	}
	for _, r := range doubts {
		var targets []ImportTarget
		for _, x := range same(r) {
			if x.Money != nil {
				kind := "same"
				if sameMoney(x.Money, r.amount) {
					kind = "link"
				}
				targets = append(targets, tradeTarget(kind, x, r))
			}
		}
		asked := len(same(r)) > 0
		// The money alone may have been entered by hand.
		for _, c := range list {
			if !c.trade && c.account == r.account && !r.amount.Amount.IsZero() && sameMoney(&c.amount, r.amount) &&
				len(c.fingerprints) == 0 && apart(c.day, r.day) <= 3 {
				targets, asked = append(targets, c.target("same")), true
			}
		}
		if asked {
			r.decision, r.reason, r.targets = "check", "in_books", targets
		}
	}
	return nil
}

func tradeTarget(kind string, x Trade, r *importRow) ImportTarget {
	return ImportTarget{Kind: kind, Operation: x.Operation, Account: &r.account, Amount: *x.Money, Date: string(x.Day)}
}

// sellWhatIsHeld rejects the sales that would take, at any date, more than what is held.
func (s *Service) sellWhatIsHeld(ctx context.Context, tx pgx.Tx, d *importDraft) error {
	for _, p := range d.positions {
		var base []invest.Trade
		if !p.new {
			list, err := s.trades(ctx, tx, "t.holding_id = $1", p.ID)
			if err != nil {
				return err
			}
			base = movements(list)
		}
		var sales []*importRow
		var sold []invest.Trade
		for _, r := range d.rows {
			if r.holding != p || !r.trading() {
				continue
			}
			t, err := r.trade(p.Currency)
			if err != nil {
				return err
			}
			m := t.movement()
			m.Entered = s.now()
			if t.Kind == "sell" {
				sales, sold = append(sales, r), append(sold, m)
			} else {
				base = append(base, m)
			}
		}
		if _, err := invest.Compute(append(slices.Clone(base), sold...), nil); !errors.Is(err, invest.ErrOversold) {
			if err != nil {
				return err
			}
			continue
		}
		order := make([]int, len(sales))
		for i := range order {
			order[i] = i
		}
		slices.SortStableFunc(order, func(a, b int) int { return strings.Compare(sold[a].Day, sold[b].Day) })
		for _, i := range order {
			switch _, err := invest.Compute(append(slices.Clone(base), sold[i]), nil); {
			case errors.Is(err, invest.ErrOversold):
				sales[i].refuse("oversold")
			case err != nil:
				return err
			default:
				base = append(base, sold[i])
			}
		}
	}
	return nil
}

// refuseAhead rejects the movements that no account takes: after tomorrow, or a reward before the
// opening, which no balance would tell.
func (s *Service) refuseAhead(ctx context.Context, tx pgx.Tx, d *importDraft) error {
	latest, err := s.latest(ctx, tx)
	if err != nil {
		return err
	}
	for _, r := range d.rows {
		if r.movement() == nil || !r.open() {
			continue
		}
		switch day := r.data.Row.OperatedOn; {
		case Date(day) > latest:
			r.refuse("date")
		case r.account != uuid.Nil() && r.amount.Amount.IsZero() && day < d.editable[r.account].openingDate:
			r.refuse("before_opening")
		}
	}
	return nil
}

// newPositions are those that the rows of the preview would create.
func (d *importDraft) newPositions() (out []PreviewPosition) {
	for _, p := range d.positions {
		if p.new && slices.ContainsFunc(d.rows, func(r *importRow) bool { return r.holding == p && r.open() && r.writes() }) {
			out = append(out, PreviewPosition{Account: p.acct.masked, Name: p.Name, Currency: p.Currency})
		}
	}
	return out
}

// addPosition writes a position the first time a movement needs it.
func addPosition(ctx context.Context, tx pgx.Tx, seq int64, p *importPosition) error {
	if !p.new {
		return nil
	}
	p.new = false
	if _, err := tx.Exec(ctx, `INSERT INTO holding (space_id, id, account_id, name, symbol, isin, nature, currency)
		VALUES (`+curSpace+`, $1, $2, $3, $4, nullif($5, ''), $6, $7)`,
		p.ID, p.Account, p.Name, p.Symbol, p.ISIN, p.Nature, p.Currency); err != nil {
		return err
	}
	return record(ctx, tx, seq, Change{Object: "holding", ID: p.ID, Account: p.Account, Action: "create", After: p.Holding})
}

// nameHolding changes a name, with its history.
func nameHolding(ctx context.Context, tx pgx.Tx, h Holding, name, action string, seq, undoes int64) error {
	next := h
	next.Name = name
	tag, err := tx.Exec(ctx, "UPDATE holding SET name = $2 WHERE space_id = "+curSpace+" AND id = $1", h.ID, name)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return ErrNotFound
	}
	return record(ctx, tx, seq, Change{Object: "holding", ID: h.ID, Account: h.Account, Action: action, Before: h, After: next,
		Undoes: undoes})
}

// namePositions gives its name to a position that is still known by its ISIN. A name typed is never
// replaced.
func namePositions(ctx context.Context, tx pgx.Tx, seq int64, d *importDraft, wrote func(uuid.UUID)) error {
	for _, p := range d.positions {
		if !p.new && p.named != "" && p.ISIN != "" && p.Name == p.ISIN {
			if err := nameHolding(ctx, tx, p.Holding, p.named, "update", seq, 0); err != nil {
				return err
			}
			p.Name = p.named
			wrote(p.Account)
		}
	}
	return nil
}

// writeMovement writes the movement of r, whose money is o, nil for a reward.
func (s *Service) writeMovement(ctx context.Context, tx pgx.Tx, seq int64, r *importRow, o *Operation, at time.Time) (uuid.UUID, error) {
	p := r.holding
	if err := addPosition(ctx, tx, seq, p); err != nil {
		return uuid.Nil(), err
	}
	t, err := r.trade(p.Currency)
	if err != nil {
		return uuid.Nil(), err
	}
	t.ID, t.Holding, t.Account, t.Entered = uuid.NewV7(), p.ID, p.Account, at
	if o != nil {
		t.Operation = &o.ID
	}
	if err := s.insertTrade(ctx, tx, t); err != nil {
		return uuid.Nil(), err
	}
	return p.ID, recordTrade(ctx, tx, seq, "create", nil, &t, 0)
}

// movementLines are the lines of the money of a movement that the import writes.
func (s *Service) movementLines(ctx context.Context, tx pgx.Tx, r *importRow) ([]Split, error) {
	t, err := r.trade(r.acct.currency)
	if err != nil {
		return nil, err
	}
	return s.moneyLines(ctx, tx, draftTrade{rows: []Trade{t}, paid: r.amount, account: r.account}, nil)
}

// chargeCategory is that of money alone of a file of securities.
func (s *Service) chargeCategory(d *importDraft, charge string) *uuid.UUID {
	var names []string
	switch charge {
	case "tax":
		names = s.marked(func(c startingCategory) *bool { return c.Withholding })
	case "income":
		names = s.marked(func(c startingCategory) *bool { return c.Dividends })
	case "fee":
		if d.fees != uuid.Nil() {
			return &d.fees
		}
		return nil
	}
	for _, c := range d.ordered {
		if slices.Contains(names, strings.ToLower(c.Name)) {
			return &c.ID
		}
	}
	return nil
}

// importedTrades are the movements and the positions that an import wrote, to take back with it.
type importedTrades struct {
	trades  []Trade
	created []uuid.UUID
	renamed []Holding // as they were
	renames []string  // what the import called them
}

// checkImportedTrades reads them and reports whether they can go: none changed since, and no later
// sale rests on what they brought.
func (s *Service) checkImportedTrades(ctx context.Context, tx pgx.Tx, seq int64) (u importedTrades, ok bool, err error) {
	rows, err := tx.Query(ctx, `SELECT object, object_id, action, coalesce(version, 0), coalesce(before::text, ''), coalesce(after::text, '')
		FROM change_log WHERE space_id = `+curSpace+" AND seq = $1 AND author = "+curUser+` AND object IN ('trade', 'holding')
		ORDER BY object_id`, seq)
	if err != nil {
		return u, false, err
	}
	var object, action, before, after string
	var id uuid.UUID
	var version int
	versions := map[uuid.UUID]int{}
	var ids []uuid.UUID
	var was, is Holding
	_, err = pgx.ForEachRow(rows, []any{&object, &id, &action, &version, &before, &after}, func() error {
		switch {
		case object == "trade":
			ids, versions[id] = append(ids, id), version
		case action == "create":
			u.created = append(u.created, id)
		default:
			if err := json.Unmarshal([]byte(before), &was); err != nil {
				return err
			}
			if err := json.Unmarshal([]byte(after), &is); err != nil {
				return err
			}
			u.renamed, u.renames = append(u.renamed, was), append(u.renames, is.Name)
		}
		return nil
	})
	if err != nil {
		return u, false, err
	}
	if len(ids) == 0 {
		return u, true, nil
	}
	if u.trades, err = s.trades(ctx, tx, "t.id = ANY($1)", ids); err != nil {
		return u, false, err
	}
	if len(u.trades) != len(ids) {
		return u, false, nil
	}
	var holdings []uuid.UUID
	for _, t := range u.trades {
		if t.Version != versions[t.ID] {
			now, err := effectiveVersion(ctx, tx, "trade", t.ID, t.Version)
			if err != nil || now != versions[t.ID] {
				return u, false, err
			}
		}
		var closed bool
		if err := notClosed(ctx, tx, t.Account); errors.As(err, new(*ErrConflict)) {
			closed = true
		} else if err != nil {
			return u, false, err
		}
		if closed {
			return u, false, nil
		}
		if !slices.Contains(holdings, t.Holding) {
			holdings = append(holdings, t.Holding)
		}
	}
	for _, h := range holdings {
		list, err := s.trades(ctx, tx, "t.holding_id = $1", h)
		if err != nil {
			return u, false, err
		}
		list = slices.DeleteFunc(list, func(t Trade) bool { return versions[t.ID] != 0 })
		if _, err := invest.Compute(movements(list), nil); errors.Is(err, invest.ErrOversold) {
			return u, false, nil
		} else if err != nil {
			return u, false, err
		}
	}
	return u, true, nil
}

// takeBackTrades removes the movements of an import, and the positions it created that nothing else
// uses: a later movement or a price keeps them.
func (s *Service) takeBackTrades(ctx context.Context, tx pgx.Tx, next, seq int64) error {
	u, ok, err := s.checkImportedTrades(ctx, tx, seq)
	if err != nil {
		return err
	}
	if !ok {
		return conflict("undo_changed")
	}
	for i := range u.trades {
		if err := deleteTrade(ctx, tx, u.trades[i].ID); err != nil {
			return err
		}
		if err := recordTrade(ctx, tx, next, "undo", &u.trades[i], nil, seq); err != nil {
			return err
		}
	}
	for _, id := range u.created {
		list, err := s.holdings(ctx, tx, `h.id = $1
			AND NOT EXISTS (SELECT FROM trade t WHERE t.space_id = h.space_id AND t.holding_id = h.id)
			AND NOT EXISTS (SELECT FROM price p WHERE p.space_id = h.space_id AND p.holding_id = h.id)`, id)
		if err != nil || len(list) == 0 {
			if err != nil {
				return err
			}
			continue
		}
		tag, err := tx.Exec(ctx, "DELETE FROM holding WHERE space_id = "+curSpace+" AND id = $1", id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return ErrNotFound
		}
		if err := record(ctx, tx, next, Change{Object: "holding", ID: id, Account: list[0].Account, Action: "undo", Before: list[0],
			Undoes: seq}); err != nil {
			return err
		}
	}
	for i, was := range u.renamed {
		list, err := s.holdings(ctx, tx, "h.id = $1 AND h.name = $2", was.ID, u.renames[i])
		if err != nil {
			return err
		}
		if len(list) == 1 {
			if err := nameHolding(ctx, tx, list[0], was.Name, "undo", next, seq); err != nil {
				return err
			}
		}
	}
	return nil
}

// previewTrade is what a preview row shows of its movement.
func (d *importDraft) previewTrade(r *importRow) *PreviewTrade {
	m := r.movement()
	if m == nil || r.holding == nil {
		return nil
	}
	q, _ := new(big.Rat).SetString(m.Quantity.String())
	return &PreviewTrade{Kind: m.Kind, Name: r.holding.Name, Quantity: invest.Text(q)}
}
