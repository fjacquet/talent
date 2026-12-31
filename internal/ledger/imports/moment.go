package imports

import (
	"slices"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/internal/base"
	"github.com/fjacquet/talent/internal/store"
)

// What the files of Revolut say of one another: nothing names a movement in two of them but its moment
// (ADR-032).

// anotherMoment reports that c, from the same kind of file as r, says another second: moves of one amount, day
// after day, are not one another's.
func (d *importDraft) anotherMoment(r *importRow, c *candidate) bool {
	return r.data.Row.At != "" && len(c.seconds) > 0 && slices.Contains(c.sources, d.source) && !entries.SameMoment(r.data.Row.At, c.seconds, entries.NearSeconds)
}

// twins pairs the two rows of the file that say one second and opposite amounts, on two accounts, before the
// books are searched: a payment of the same amount a few days away is no better answer.
func twins(d *importDraft) {
	type moment struct{ at, currency, amount string }
	groups := map[moment][]*importRow{}
	for _, r := range d.rows {
		if r.decision == "new" && r.account != uuid.Nil() && r.transfers() && r.data.Row.Kind != "exchange" && r.data.Row.At != "" {
			size := *r.moved
			if size.Amount.Sign() < 0 {
				size = size.Neg()
			}
			k := moment{r.data.Row.At, size.Currency, size.String()}
			groups[k] = append(groups[k], r)
		}
	}
	for _, g := range groups {
		if len(g) == 2 && g[0].account != g[1].account && g[0].moved.Amount.Sign() != g[1].moved.Amount.Sign() {
			g[0].joins(g[1])
			g[1].joins(g[0])
		}
	}
}

// moneyOfTrade reports that c is the money that an import of crypto wrote for the line of the bank r, taken back
// since and given again.
func (d *importDraft) moneyOfTrade(r *importRow, c *candidate) bool {
	return d.editable[c.account].invest && len(c.fingerprints) == 0 && base.Apart(c.day, r.day) <= 1
}

// revolutCrypto is the one file of trades that says nothing of the money that paid them.
const revolutCrypto = "revolut-crypto"

// paidByBank ties the trades of crypto to the incomplete transfers of the bank of their moment: the account of
// crypto holds no money, each trade is paid from a pocket. What the bank took is the truth: the fee of a buy
// is within its value or on top of it, and the file does not say which.
func paidByBank(d *importDraft, list []*candidate) {
	taken := map[uuid.UUID]bool{}
	// find is the free side of the bank of the moment of r, the same way as r, that fits. Joining it changes
	// nothing of it: a validated statement or a closed pocket may hold it.
	find := func(r *importRow, fits func(*candidate) bool) *candidate {
		for _, c := range list {
			if c.awaiting && c.state == "posted" && !taken[c.id] && !d.editable[c.account].invest &&
				c.transferred.Currency == r.amount.Currency && c.transferred.Amount.Sign() == r.amount.Amount.Sign() &&
				entries.SameMoment(r.data.Row.At, c.seconds, entries.NearSeconds) && fits(c) {
				return c
			}
		}
		return nil
	}
	// each asks every trade that nothing has settled yet.
	each := func(settle func(*importRow)) {
		for _, r := range d.rows {
			if r.awaitsBank() {
				settle(r)
			}
		}
	}
	pay := func(r *importRow, c *candidate) {
		taken[c.id], r.paid = true, &c.id
		r.reason = "other_half"
		r.targets = []ImportTarget{c.target("transfer")}
	}
	// The lines of the full amount first: a fee within the value then takes none of them.
	each(func(r *importRow) {
		if c := find(r, func(c *candidate) bool { return base.SameMoney(&c.transferred, r.amount) }); c != nil {
			pay(r, c)
		}
	})
	each(func(r *importRow) {
		if r.movement().Kind != "buy" || r.fee == nil {
			return
		}
		price, err := r.moved.Add(*r.fee)
		c := find(r, func(c *candidate) bool { return base.SameMoney(&c.transferred, r.moved) })
		if c != nil && err == nil && price.Amount.Sign() < 0 {
			r.amount, r.moved = r.moved, &price
			pay(r, c)
		}
	})
	each(func(r *importRow) {
		if c := find(r, func(*candidate) bool { return true }); c != nil {
			taken[c.id] = true
			r.decision, r.reason = "check", "bank_amount"
			r.targets = []ImportTarget{c.target("same")}
		}
	})
}

// awaitsBank reports a new trade that the money of a pocket must have paid, or got.
func (r *importRow) awaitsBank() bool {
	m := r.movement()
	return m != nil && r.decision == "new" && r.paid == nil && (m.Kind == "buy" || m.Kind == "sell")
}

// joinsBank reports that writing r also writes the other side of the transfer that paid it: always when the
// bank paid it, unless the person says that this is no transfer.
func (r *importRow) joinsBank() bool {
	return r.paid != nil && !(r.saysNew() && r.reason == "other_half")
}

// waitForBank leaves out the trades whose bank line is not there yet: written alone, their money would be
// counted twice once it comes. The same file given again takes them, and so does the person who says so.
func waitForBank(d *importDraft) {
	for _, r := range d.rows {
		if r.awaitsBank() {
			r.decision, r.reason, r.spare = "ignored", "no_bank_line", r.fingerprint
		}
	}
}

// moneyOf is the other side of the transfer of the bank that paid the trade of r, or got its money: the
// account of the trade is left as it was. No line of a bank says it, so it has none.
func moneyOf(r *importRow, transfer uuid.UUID, who store.Who, at time.Time) *entries.Operation {
	o := entries.Funding(*newOperation(r, who, at, nil), transfer)
	return &o
}
