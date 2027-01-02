package imports

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"time"
	"uuid"

	"github.com/fjacquet/go-bankfiles/statement"
	"github.com/fjacquet/talent/internal/invest"
	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/securities"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/jackc/pgx/v5"
)

// Files of securities and crypto go the way of every bank file: each row with money is an operation and
// a bank line, told apart by its fingerprint and taken back with the import. A row that moves a position
// writes its movement besides. This file holds what is theirs alone.

// securitiesFormats are the formats whose accounts are accounts of securities.
var securitiesFormats = map[string]string{"selma": "Selma", "revolut-invest": "Revolut Invest", revolutCrypto: "Revolut Crypto"}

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
	securities.Holding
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
func (r *importRow) trade(currency string) (t securities.Trade, err error) {
	m, row := r.movement(), r.data.Row
	q, err := invest.Decimal(m.Quantity.String(), invest.QuantityDecimals)
	if err != nil {
		return t, err
	}
	zero, err := money.Parse("0", currency)
	if err != nil {
		return t, err
	}
	t = securities.Trade{Day: terms.Date(row.OperatedOn), Kind: m.Kind, Quantity: invest.Text(q), Amount: zero, Fee: zero, Version: 1}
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
	held, err := s.securities.HoldingsTx(ctx, tx, "h.account_id = ANY($1)", accounts)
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
				same := func(match func(securities.Holding) bool) int {
					return slices.IndexFunc(held, func(h securities.Holding) bool {
						return h.Account == r.account && h.Currency == r.acct.currency && match(h)
					})
				}
				i = same(func(h securities.Holding) bool { return m.ISIN != "" && h.ISIN == m.ISIN })
				if i < 0 {
					i = same(func(h securities.Holding) bool { return h.Symbol == m.Symbol && (h.ISIN == "" || m.ISIN == "") })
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
				p.Holding = securities.Holding{ID: uuid.NewV7(), Account: r.account, Name: name, Symbol: m.Symbol, ISIN: m.ISIN,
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
	trades, err := s.securities.TradesTx(ctx, tx, "t.account_id = ANY($1) AND NOT t.cancelled", accounts)
	if err != nil {
		return err
	}
	rows, err := tx.Query(ctx, "SELECT operation_id FROM allocation WHERE space_id = "+base.CurSpace+" AND account_id = ANY($1)", accounts)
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
	rows, err = tx.Query(ctx, `SELECT c.object_id FROM change_log c JOIN import i ON i.space_id = c.space_id AND i.seq = c.seq
		WHERE c.space_id = `+base.CurSpace+` AND c.object = 'trade' AND c.action = 'create' AND i.author = `+base.CurUser+`
		AND i.state = 'done' AND c.account_id = ANY($1)`, accounts)
	if err != nil {
		return err
	}
	written, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return err
	}
	imported := map[uuid.UUID]bool{}
	for _, id := range written {
		imported[id] = true
	}
	taken := map[uuid.UUID]bool{}
	// same reports the movements of the books that r may be.
	same := func(r *importRow) (out []securities.Trade) {
		t, err := r.trade(r.acct.currency)
		if err != nil || r.holding == nil {
			return nil
		}
		for _, x := range trades {
			if x.Holding == r.holding.ID && !taken[x.ID] && x.Kind == t.Kind && x.Quantity == t.Quantity &&
				(x.Operation == nil || !told[*x.Operation]) && base.Apart(dayNumber(string(x.Day)), r.day) <= entries.NearDays &&
				// Rewards come regularly: one that a file wrote for another day is another one.
				!(x.Kind == "reward" && imported[x.ID] && string(x.Day) != r.data.Row.OperatedOn) {
				out = append(out, x)
			}
		}
		return out
	}
	exact := func(r *importRow, x securities.Trade) bool {
		return string(x.Day) == r.data.Row.OperatedOn && (x.Money == nil && r.amount.Amount.IsZero() || x.Money != nil && base.SameMoney(x.Money, r.amount))
	}
	// The certain ones first: a doubt takes nothing from them.
	var doubts []*importRow
	for _, r := range d.rows {
		reward := r.movement() != nil && r.movement().Kind == "reward"
		if r.movement() == nil || r.account == uuid.Nil() || r.decision != "new" {
			continue
		}
		var sure []securities.Trade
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
				if base.SameMoney(x.Money, r.amount) {
					kind = "link"
				}
				targets = append(targets, tradeTarget(kind, x, r))
			}
		}
		asked := len(same(r)) > 0
		// The money alone may have been entered by hand.
		for _, c := range list {
			// The side of a whole transfer is the money of what it was written for.
			if !c.trade && (c.transfer == nil || c.awaiting) && c.account == r.account && !r.amount.Amount.IsZero() && base.SameMoney(&c.amount, r.amount) &&
				len(c.fingerprints) == 0 && base.Apart(c.day, r.day) <= entries.NearDays {
				targets, asked = append(targets, c.target("same")), true
			}
		}
		if asked {
			r.decision, r.reason, r.targets = "check", "in_books", targets
		}
	}
	return nil
}

func tradeTarget(kind string, x securities.Trade, r *importRow) ImportTarget {
	return ImportTarget{Kind: kind, Operation: x.Operation, Account: &r.account, Amount: *x.Money, Date: string(x.Day)}
}

// sellWhatIsHeld rejects the sales that would take, at any date, more than what is held.
func (s *Service) sellWhatIsHeld(ctx context.Context, tx pgx.Tx, d *importDraft) error {
	of := map[*importPosition][]*importRow{}
	for _, r := range d.rows {
		if r.holding != nil && r.trading() {
			of[r.holding] = append(of[r.holding], r)
		}
	}
	for _, p := range d.positions {
		var held, asked []invest.Trade
		if !p.new {
			list, err := s.securities.TradesTx(ctx, tx, "t.holding_id = $1", p.ID)
			if err != nil {
				return err
			}
			held = securities.Movements(list)
		}
		for _, r := range of[p] {
			t, err := r.trade(p.Currency)
			if err != nil {
				return err
			}
			asked = append(asked, t.Movement())
		}
		for _, i := range invest.Oversold(held, asked) {
			of[p][i].refuse("oversold")
		}
	}
	return nil
}

// refuseAhead rejects the movements after tomorrow, which no account takes.
func (s *Service) refuseAhead(ctx context.Context, tx pgx.Tx, d *importDraft) error {
	latest, err := s.entries.LatestTx(ctx, tx)
	if err != nil {
		return err
	}
	for _, r := range d.rows {
		if r.movement() == nil || !r.open() {
			continue
		}
		switch day := r.data.Row.OperatedOn; {
		case terms.Date(day) > latest:
			r.refuse("date")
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
		VALUES (`+base.CurSpace+`, $1, $2, $3, $4, nullif($5, ''), $6, $7)`,
		p.ID, p.Account, p.Name, p.Symbol, p.ISIN, p.Nature, p.Currency); err != nil {
		return err
	}
	return base.Record(ctx, tx, seq, base.Change{Object: "holding", ID: p.ID, Account: p.Account, Action: "create", After: p.Holding})
}

// nameHolding changes a name, with its history.
func nameHolding(ctx context.Context, tx pgx.Tx, h securities.Holding, name, action string, seq, undoes int64) error {
	next := h
	next.Name = name
	tag, err := tx.Exec(ctx, "UPDATE holding SET name = $2 WHERE space_id = "+base.CurSpace+" AND id = $1", h.ID, name)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return terms.ErrNotFound
	}
	return base.Record(ctx, tx, seq, base.Change{Object: "holding", ID: h.ID, Account: h.Account, Action: action, Before: h, After: next,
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
func (s *Service) writeMovement(ctx context.Context, tx pgx.Tx, seq int64, r *importRow, o *entries.Operation, at time.Time) (uuid.UUID, error) {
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
	if err := s.securities.InsertTradeTx(ctx, tx, t); err != nil {
		return uuid.Nil(), err
	}
	return p.ID, securities.RecordTradeTx(ctx, tx, seq, "create", nil, &t, 0)
}

// movementLines are the lines of the money of a movement that the import writes.
func (s *Service) movementLines(ctx context.Context, tx pgx.Tx, r *importRow) ([]entries.Split, error) {
	t, err := r.trade(r.acct.currency)
	if err != nil {
		return nil, err
	}
	return s.securities.MoneyLinesTx(ctx, tx, securities.DraftTrade{Rows: []securities.Trade{t}, Paid: r.amount, Account: r.account}, nil)
}

// chargeCategory is that of money alone of a file of securities.
func (s *Service) chargeCategory(d *importDraft, charge string) *uuid.UUID {
	var marked []string
	switch charge {
	case "tax":
		marked = s.names.Marked(func(c names.StartingCategory) *bool { return c.Withholding })
	case "income":
		marked = s.names.Marked(func(c names.StartingCategory) *bool { return c.Dividends })
	case "fee":
		if d.fees != uuid.Nil() {
			return &d.fees
		}
		return nil
	}
	for _, c := range d.ordered {
		if slices.Contains(marked, strings.ToLower(c.Name)) {
			return &c.ID
		}
	}
	return nil
}

// importedTrades are the movements and the positions that an import wrote, to take back with it.
type importedTrades struct {
	trades  []securities.Trade
	created []uuid.UUID
	renamed []securities.Holding // as they were
	renames []string             // what the import called them
}

// checkImportedTrades reads them and reports whether they can go: none changed since, and no later
// sale rests on what they brought.
func (s *Service) checkImportedTrades(ctx context.Context, tx pgx.Tx, seq int64) (u importedTrades, ok bool, err error) {
	rows, err := tx.Query(ctx, `SELECT object, object_id, action, coalesce(version, 0), coalesce(before::text, ''), coalesce(after::text, '')
		FROM change_log WHERE space_id = `+base.CurSpace+" AND seq = $1 AND author = "+base.CurUser+` AND object IN ('trade', 'holding')
		ORDER BY object_id`, seq)
	if err != nil {
		return u, false, err
	}
	var object, action, before, after string
	var id uuid.UUID
	var version int
	versions := map[uuid.UUID]int{}
	var ids []uuid.UUID
	var was, is securities.Holding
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
	if u.trades, err = s.securities.TradesTx(ctx, tx, "t.id = ANY($1)", ids); err != nil {
		return u, false, err
	}
	if len(u.trades) != len(ids) {
		return u, false, nil
	}
	var holdings []uuid.UUID
	for _, t := range u.trades {
		if same, err := entries.UnchangedSinceTx(ctx, tx, "trade", t.ID, t.Version, versions[t.ID]); err != nil || !same {
			return u, false, err
		}
		var closed bool
		if err := securities.NotClosedTx(ctx, tx, t.Account); errors.As(err, new(*terms.ErrConflict)) {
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
		list, err := s.securities.TradesTx(ctx, tx, "t.holding_id = $1", h)
		if err != nil {
			return u, false, err
		}
		list = slices.DeleteFunc(list, func(t securities.Trade) bool { return versions[t.ID] != 0 })
		if _, err := invest.Compute(securities.Movements(list), nil); errors.Is(err, invest.ErrOversold) {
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
		return base.Conflict("undo_changed")
	}
	for i := range u.trades {
		if err := securities.DeleteTradeTx(ctx, tx, u.trades[i].ID); err != nil {
			return err
		}
		if err := securities.RecordTradeTx(ctx, tx, next, "undo", &u.trades[i], nil, seq); err != nil {
			return err
		}
	}
	for _, id := range u.created {
		list, err := s.securities.HoldingsTx(ctx, tx, `h.id = $1
			AND NOT EXISTS (SELECT FROM trade t WHERE t.space_id = h.space_id AND t.holding_id = h.id)
			AND NOT EXISTS (SELECT FROM price p WHERE p.space_id = h.space_id AND p.holding_id = h.id)`, id)
		if err != nil || len(list) == 0 {
			if err != nil {
				return err
			}
			continue
		}
		tag, err := tx.Exec(ctx, "DELETE FROM holding WHERE space_id = "+base.CurSpace+" AND id = $1", id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return terms.ErrNotFound
		}
		if err := base.Record(ctx, tx, next, base.Change{Object: "holding", ID: id, Account: list[0].Account, Action: "undo", Before: list[0],
			Undoes: seq}); err != nil {
			return err
		}
	}
	for i, was := range u.renamed {
		list, err := s.securities.HoldingsTx(ctx, tx, "h.id = $1 AND h.name = $2", was.ID, u.renames[i])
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

// pairByAmount orders the held lines so that each row meets one of its own amount first, where there
// is one: rows that only their fee tells apart share their fingerprint.
func pairByAmount(list []*importRow, have []string, amount func(string) money.Money) []string {
	out, left := make([]string, min(len(list), len(have))), slices.Clone(have)
	for i := range out {
		j := slices.IndexFunc(left, func(f string) bool { held := amount(f); return base.SameMoney(&held, list[i].amount) })
		if j >= 0 {
			out[i] = left[j]
			left = slices.Delete(left, j, j+1)
		}
	}
	for i := range out {
		if out[i] == "" {
			out[i], left = left[0], left[1:]
		}
	}
	return append(out, left...)
}

// reconcile compares what the books hold with what a file says of the same movements. A file may be cut
// in the middle of a day, and a duty or a tax is then alone there, or on its movement here:
//   - a charge that the books hold by itself leaves the new movement of this file;
//   - a charge that a movement of the books holds is not written again by itself;
//   - a charge that the books do not have at all is written by itself, under what identifies it, so that
//     a later file finds it;
//   - while the movements of a day hold money that this file does not explain, no charge of that day is
//     written: it may be that money. The line says so;
//   - any other difference is said, never taken as known.
func (d *importDraft) reconcile(amount func(uuid.UUID, string) money.Money, held func(uuid.UUID, string) []string) error {
	type print struct {
		account uuid.UUID
		key     string
	}
	// The lines of the books that no row of the file is, by what identifies them.
	free, used := map[print]int{}, map[print]bool{}
	for _, r := range d.rows {
		if r.account == uuid.Nil() || r.fingerprint == "" {
			continue
		}
		used[print{r.account, r.fingerprint}] = true
		if r.data.Row.Security != nil && r.movement() == nil {
			free[print{r.account, r.data.Row.Key}]--
		}
	}
	take := func(account uuid.UUID, c statement.Charge) bool {
		p := print{account, c.Key}
		if free[p]+len(held(account, "row:1:"+c.Key)) <= 0 {
			return false
		}
		free[p]--
		return true
	}
	// next is a fingerprint of a charge that neither the books nor the file hold.
	next := func(account uuid.UUID, key string) string {
		base := "row:1:" + key
		for _, f := range held(account, base) {
			used[print{account, f}] = true
		}
		f := base
		for n := 2; used[print{account, f}]; n++ {
			f = base + ":" + strconv.Itoa(n)
		}
		used[print{account, f}] = true
		return f
	}
	found, err := d.compareKnown(amount, take)
	if err != nil {
		return err
	}
	return d.decideRows(found, take, next)
}

// dayOf is a day of an account, for one security.
type dayOf struct {
	account   uuid.UUID
	day, isin string
}

// booksGaps is how the books differ from what a file says of the movements they hold already.
type booksGaps struct {
	gaps    map[*importRow]money.Money        // what a row says more than the books: negative for what they lack
	lacking map[*importRow][]statement.Charge // its charges that the books hold nowhere by themselves
	beyond  map[dayOf]money.Money             // what the books hold of a day that the file does not explain
}

// compareKnown finds the gaps and the surplus of the known movements. take counts a charge that the
// books hold by itself.
func (d *importDraft) compareKnown(amount func(uuid.UUID, string) money.Money,
	take func(uuid.UUID, statement.Charge) bool) (booksGaps, error) {
	// The known movements first: gap is what each says more than the books, negative for charges they
	// lack, once those that the books hold by themselves are counted.
	var known []*importRow
	gaps, lacking := map[*importRow]money.Money{}, map[*importRow][]statement.Charge{}
	for _, r := range d.rows {
		m := r.movement()
		if m == nil || r.account == uuid.Nil() || r.decision != "known" {
			continue
		}
		// The bank took the value alone, its fee within: written so by paidByBank.
		if held := amount(r.account, r.fingerprint); m.Crypto && r.fee != nil && base.SameMoney(&held, r.moved) {
			continue
		}
		gap, err := entries.Minus(*r.amount, amount(r.account, r.fingerprint))
		if err != nil {
			return booksGaps{}, err
		}
		known, gaps[r], lacking[r] = append(known, r), gap, m.Attached
	}
	// Those that lack money are served before the others, which may hold their charge already. The two
	// turns only save refusals: in one turn, a charge taken by a movement that does not lack it leaves
	// the one that does with a difference, which is said.
	for _, short := range []bool{true, false} {
		for _, r := range known {
			var rest []statement.Charge
			for _, c := range lacking[r] {
				gap := gaps[r]
				if short && gap.Amount.Sign() >= 0 || !take(r.account, c) {
					rest = append(rest, c)
					continue
				}
				left, err := entries.Minus(gap, *amountOf(c.Amount, gap.Currency))
				if err != nil {
					return booksGaps{}, err
				}
				gaps[r] = left
			}
			lacking[r] = rest
		}
	}
	// What the books hold of a day and security beyond what this file says of its movements: another
	// export, or another part of the day, joined charges there.
	beyond := map[dayOf]money.Money{}
	for _, r := range known {
		gap := gaps[r]
		if gap.Amount.Sign() <= 0 {
			continue
		}
		k := dayOf{r.account, r.data.Row.OperatedOn, r.movement().ISIN}
		if sum, ok := beyond[k]; ok {
			var err error
			if gap, err = gap.Add(sum); err != nil {
				return booksGaps{}, err
			}
		}
		beyond[k] = gap
	}
	return booksGaps{gaps, lacking, beyond}, nil
}

// lacks says what is missing of a row that is not written.
func (r *importRow) lacks(short money.Money) {
	r.decision, r.reason, r.spare, r.short = "rejected", "other_amount", "", &short
}

// holdBack refuses a row whose duty or tax the books may count already.
func (r *importRow) holdBack(short money.Money) {
	r.lacks(short)
	r.reason = "duty_held"
}

// doubt holds back a row that the books may hold whole: nothing is said to be missing from them.
func (r *importRow) doubt() { r.holdBack(money.Money{Currency: r.amount.Currency}) }

func dayOfRow(r *importRow, isin string) dayOf { return dayOf{r.account, r.data.Row.OperatedOn, isin} }

// unsure reports money of the day of r that the books hold and nothing here explains: any charge of it
// may be that money, whatever its size.
func (b booksGaps) unsure(r *importRow, isin string) bool {
	held, ok := b.beyond[dayOfRow(r, isin)]
	return ok && held.Amount.Sign() > 0
}

// decideAlone takes from the surplus the charges that stand alone here: those that it covers are in the
// books already.
func (d *importDraft) decideAlone(found booksGaps) error {
	var alone []*importRow
	for _, x := range d.rows {
		if row := x.data.Row; x.movement() == nil && x.decision == "new" && row != nil && row.Security != nil &&
			row.Security.Charge == "tax" && x.amount.Amount.Sign() < 0 {
			alone = append(alone, x)
		}
	}
	var over []*importRow
	for _, x := range alone {
		k := dayOfRow(x, x.data.Row.Security.ISIN)
		held, ok := found.beyond[k]
		if !ok {
			continue
		}
		left, err := held.Add(*x.amount)
		if err != nil {
			return err
		}
		if left.Amount.Sign() >= 0 {
			x.decision, x.reason, found.beyond[k] = "known", "", left
		} else {
			over = append(over, x)
		}
	}
	for _, x := range over {
		if found.unsure(x, x.data.Row.Security.ISIN) {
			x.doubt()
		}
	}
	return nil
}

// decideRows says what becomes of each movement, once the charges that stand alone are decided. next
// identifies a charge to write by itself.
func (d *importDraft) decideRows(found booksGaps, take func(uuid.UUID, statement.Charge) bool,
	next func(uuid.UUID, string) string) error {
	if err := d.decideAlone(found); err != nil {
		return err
	}
	gaps, lacking := found.gaps, found.lacking
	for _, r := range d.rows {
		m := r.movement()
		if m == nil || r.account == uuid.Nil() || r.decision != "new" && r.decision != "known" {
			continue
		}
		if r.decision == "new" {
			var joined []statement.Charge
			for _, c := range m.Attached {
				if !take(r.account, c) {
					joined = append(joined, c)
					continue
				}
				charge := amountOf(c.Amount, r.amount.Currency)
				rest, err := entries.Minus(*r.amount, *charge)
				if err != nil {
					return err
				}
				fee, err := r.fee.Add(*charge)
				if err != nil {
					return err
				}
				r.amount, r.fee = &rest, &fee
			}
			if len(joined) > 0 && found.unsure(r, m.ISIN) {
				rest := *r.amount
				for _, c := range joined {
					var err error
					if rest, err = entries.Minus(rest, *amountOf(c.Amount, rest.Currency)); err != nil {
						return err
					}
				}
				r.holdBack(rest)
			}
			continue
		}
		gap, ok := gaps[r]
		if !ok {
			continue
		}
		// Above zero, the books hold a charge that this file does not reach: nothing to say.
		if gap.Amount.Sign() >= 0 {
			continue
		}
		owed := chargesOf(lacking[r], gap)
		if owed != nil && found.unsure(r, m.ISIN) {
			r.doubt()
			continue
		}
		if owed != nil {
			for _, c := range owed {
				r.owed = append(r.owed, owedCharge{next(r.account, c.Key), *amountOf(c.Amount, gap.Currency)})
			}
			r.charge(gap)
			continue
		}
		r.lacks(gap)
	}
	return nil
}

// owedCharge is a charge of a movement that the books lack, to be written by itself.
type owedCharge struct {
	print  string
	amount money.Money
}

// chargesOf are those of list that add up to sum, nil when none do.
// shortcut: every choice is tried, so a day with more than twelve charges on one trade is refused.
func chargesOf(list []statement.Charge, sum money.Money) []statement.Charge {
	if len(list) > 12 {
		return nil
	}
	for mask := 1; mask < 1<<len(list); mask++ {
		var out []statement.Charge
		total := money.Money{Currency: sum.Currency}
		for i, c := range list {
			if mask&(1<<i) != 0 {
				out = append(out, c)
				m, err := total.Add(*amountOf(c.Amount, sum.Currency))
				if err != nil {
					return nil
				}
				total = m
			}
		}
		if base.SameMoney(&total, &sum) {
			return out
		}
	}
	return nil
}

// charge turns the row of a movement that the books hold into that of the money they lack of it.
func (r *importRow) charge(sum money.Money) {
	sec, word, label := r.data.Row.Security, "stamp_duty", "duty"
	if sec.Kind == "dividend" {
		word, label = "withholding_tax", "withholding"
	}
	r.data.Row.Security = &statement.Movement{Charge: "tax", Label: label, ISIN: sec.ISIN, Symbol: sec.Symbol, Name: sec.Name}
	r.data.Row.Text = word + " " + sec.ISIN
	r.amount, r.moved, r.fee = &sum, &sum, nil
	r.decision, r.reason, r.spare, r.fingerprint = "new", "", "", r.owed[0].print
}

// moveBack offers to move the start of the account of a to the first day of its file, and does it when
// the person said so. Nothing may forbid it: a holder, and no statement checked with the bank.
func (d *importDraft) moveBack(first, a *importAccount, id uuid.UUID, before []*importRow) bool {
	acct := d.editable[id]
	if !acct.holder || acct.lockedFrom != "" || a.from == "" || a.from >= acct.openingDate {
		return false
	}
	// A balance that was stated stays true from its day on; an account opened on nothing stays so.
	proposed := acct.opening
	if !proposed.Amount.IsZero() {
		for _, r := range before {
			// One that the bank paid leaves the balance as it is.
			if r.writes() && !r.joinsBank() {
				m, err := entries.Minus(proposed, *r.amount)
				if err != nil {
					return false
				}
				proposed = m
			}
		}
	}
	first.earlier = &EarlierStart{Date: a.from, OpeningDate: acct.openingDate, Balance: proposed}
	said, ok := d.earlier[id.String()]
	if !ok {
		return false
	}
	balance, err := money.Parse(said, a.currency)
	if err != nil {
		return false
	}
	first.earlier.Balance, first.earlier.Taken = balance, true
	d.moves = append(d.moves, openingMove{id, balance, a.from, acct.openingDate})
	return true
}

// sayOpenings keeps the answers about the start of accounts.
func (d *importDraft) sayOpenings(ctx context.Context, tx pgx.Tx, choices []OpeningChoice) error {
	said := map[string]string{}
	maps.Copy(said, d.earlier)
	for _, c := range choices {
		i := slices.IndexFunc(d.accounts, func(a *importAccount) bool { return a.masked == c.Key && a.currency == c.Currency })
		if i < 0 || d.accounts[i].earlier == nil {
			return base.Invalid("openings")
		}
		// The answer is that of the account, not of its place in the file.
		account := d.accounts[i].account.String()
		switch {
		case c.Balance == nil:
			delete(said, account)
		case c.Balance.Currency != c.Currency:
			return base.Invalid("openings")
		default:
			said[account] = c.Balance.String()
		}
	}
	_, err := tx.Exec(ctx, "UPDATE import SET mapping = $2 WHERE space_id = "+base.CurSpace+" AND id = $1", d.id, savedMapping{Openings: said})
	return err
}

// missing is the money of the refused rows of a file of securities, per currency: the balance lacks it.
func (d *importDraft) missing() (out []money.Money) {
	if securitiesFormats[d.format] == "" {
		return nil
	}
	for _, r := range d.rows {
		// Rows before the start of an account that states a balance are in it already.
		if r.decision != "rejected" || r.reason == "before_opening" && r.account != uuid.Nil() && !d.editable[r.account].opening.IsZero() {
			continue
		}
		m := r.short
		if m == nil {
			m = r.amount
		}
		if m == nil && r.data.Amount != "" {
			if x, err := money.Parse(r.data.Amount, r.data.Currency); err == nil {
				m = &x
			}
		}
		if m == nil {
			continue
		}
		i := slices.IndexFunc(out, func(x money.Money) bool { return x.Currency == m.Currency })
		if i < 0 {
			out = append(out, *m)
		} else if sum, err := out[i].Add(*m); err == nil {
			out[i] = sum
		}
	}
	return slices.DeleteFunc(out, func(x money.Money) bool { return x.Amount.IsZero() })
}

// startStands reports that no movement but those of the action seq is before the starts it would give
// back: editing the account refuses that too.
func (s *Service) startStands(ctx context.Context, tx pgx.Tx, seq int64, moved []accounts.MovedOpening) (bool, error) {
	for _, m := range moved {
		var early bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM trade WHERE space_id = "+base.CurSpace+` AND account_id = $1
			AND day < $2::text::date AND id NOT IN (SELECT object_id FROM change_log WHERE space_id = `+base.CurSpace+`
			AND seq = $3 AND object = 'trade'))`, m.Account, m.Before.Date, seq).Scan(&early); err != nil || early {
			return false, err
		}
	}
	return true, nil
}
