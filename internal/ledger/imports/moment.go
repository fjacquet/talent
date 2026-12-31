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

// moment is how a row and a bank line say their time.
const moment = "2006-01-02T15:04:05"

// around are the seconds that count as the moment at: two at most on either side.
func around(at string) (out []string) {
	t, err := time.Parse(moment, at)
	if err != nil {
		return nil
	}
	for by := -2; by <= 2; by++ {
		out = append(out, t.Add(time.Duration(by)*time.Second).Format(moment))
	}
	return out
}

// sameMoment reports that one of seconds is the moment at.
func sameMoment(at string, seconds []string) bool {
	return slices.ContainsFunc(around(at), func(second string) bool { return slices.Contains(seconds, second) })
}

// anotherMoment reports that c, from the same kind of file as r, says another second: moves of one amount, day
// after day, are not one another's.
func (d *importDraft) anotherMoment(r *importRow, c *candidate) bool {
	return r.data.Row.At != "" && len(c.seconds) > 0 && slices.Contains(c.sources, d.source) && !sameMoment(r.data.Row.At, c.seconds)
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
				sameMoment(r.data.Row.At, c.seconds) && fits(c) {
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
	o := newOperation(r, who, at, nil)
	o.Amount = r.amount.Neg()
	o.Splits = []entries.Split{{ID: uuid.NewV7(), Kind: "transfer", Amount: o.Amount, Transfer: &transfer}}
	o.Status = o.Label()
	return o
}
