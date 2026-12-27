package ledger_test

// The books of the random test, kept from what it asks for and never read back.

import (
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/money"
)

// Well under what forty seeds gave at the least (34, 17, 4 and 15), so that none fails by chance.
const minUndone, minUndoneTransfers, minUndoneStates, minTransfers = 20, 7, 2, 12

// The accounts of the family and what they open with, in cents.
func openings(b book) map[uuid.UUID]int64 {
	return map[uuid.UUID]int64{b.Private: 100000, b.Joint: 50000, b.Savings: 200000, b.Euros: 300000, b.Dollars: 0}
}

func cents(m money.Money) int64 {
	n, err := strconv.ParseInt(strings.Replace(m.String(), ".", "", 1), 10, 64)
	if err != nil {
		panic(err)
	}
	return n
}

// entry is an operation as the test expects it.
type entry struct {
	account  uuid.UUID
	cents    int64
	state    string
	cleared  bool
	day      ledger.Date
	payee    string
	transfer uuid.UUID
	// moved is the transfer line, signed: negative where the money leaves.
	moved int64
}

type model struct {
	t        *testing.T
	b        book
	accounts [][]uuid.UUID // that each of the two people edits and reads
	ops      map[uuid.UUID]entry
	// knows is the state that a restore by each person gives back to a cancelled operation.
	knows [2]map[uuid.UUID]string

	// before is ops and the facts as they were after the last checked action.
	before      map[uuid.UUID]entry
	beforeFacts map[uuid.UUID]string
	// done is, for each person, what was there before each of their actions that stand.
	done                                  [2][]step
	undone, undoneTransfers, undoneStates int
}

// step holds, for the operations that an action changed, what was there; nil when it was not.
type step struct {
	entries map[uuid.UUID]*entry
	facts   map[uuid.UUID]string
}

func newModel(t *testing.T, b book, accounts [][]uuid.UUID) *model {
	return &model{t: t, b: b, accounts: accounts, ops: map[uuid.UUID]entry{}, before: map[uuid.UUID]entry{},
		beforeFacts: map[uuid.UUID]string{}, knows: [2]map[uuid.UUID]string{{}, {}}}
}

func (m *model) reads(p int, account uuid.UUID) bool { return slices.Contains(m.accounts[p], account) }

// set changes an operation and keeps what a restore will find.
func (m *model) set(id uuid.UUID, e entry) {
	old, was := m.ops[id]
	for p := range m.knows {
		switch {
		case was && !m.reads(p, old.account) && m.reads(p, e.account):
			// It comes back from out of sight, where anything may have happened.
			m.knows[p][id] = "planned"
		case was && old.state != "cancelled" && e.state == "cancelled" && m.reads(p, e.account):
			m.knows[p][id] = old.state
		}
	}
	m.ops[id] = e
}

// The days of the test are past, or 2150.
func future(d ledger.Date) bool { return d >= "2150" }

func (m *model) enter(id, account uuid.UUID, amount int64, day ledger.Date, payee string, transfer uuid.UUID) {
	state := "posted"
	if future(day) {
		state = "planned"
	}
	m.set(id, entry{account: account, cents: amount, state: state, day: day,
		payee: strings.ToLower(strings.TrimSpace(payee)), transfer: transfer})
}

// enterTransfer adds both sides, as asked.
func (m *model) enterTransfer(in ledger.TransferInput) {
	var fee int64
	if in.Fee != nil {
		fee = cents(*in.Fee)
	}
	for _, x := range []struct {
		id, account  uuid.UUID
		cents, moved int64
	}{{in.OutID, in.From, -cents(in.Sent), fee - cents(in.Sent)}, {in.InID, in.To, cents(in.Received), cents(in.Received)}} {
		m.enter(x.id, x.account, x.cents, in.Date, "", in.ID)
		e := m.ops[x.id]
		e.moved = x.moved
		m.set(x.id, e)
	}
}

// hasOther reports that person p reads another side of the transfer of id.
func (m *model) hasOther(p int, id uuid.UUID) bool {
	for other, x := range m.ops {
		if other != id && x.transfer == m.ops[id].transfer && m.reads(p, x.account) {
			return true
		}
	}
	return false
}

func (m *model) patch(at, p int, id uuid.UUID, patch ledger.OperationPatch) {
	m.t.Helper()
	e := m.ops[id]
	if patch.Account != nil && *patch.Account != e.account {
		// Another account is another end of the transfer: only who reads both may say so.
		if e.transfer != uuid.Nil() && !m.hasOther(p, id) {
			m.t.Fatalf("step %d: person %d moved a side of a transfer without the other", at, p)
		}
		e.account = *patch.Account
	}
	if patch.Amount != nil {
		e.cents = cents(*patch.Amount)
		if e.transfer != uuid.Nil() && patch.Splits == nil {
			e.moved = e.cents
		}
	}
	if patch.Splits != nil {
		e.moved = 0
		for _, l := range patch.Splits {
			if l.Kind == "transfer" {
				e.moved = cents(l.Amount)
			}
		}
		if e.moved == 0 {
			e.transfer = uuid.Nil()
		}
	}
	p2 := patch
	if p2.OperatedOn.Present {
		e.day = *p2.OperatedOn.Value
	}
	if p2.Payee != nil {
		e.payee = strings.ToLower(strings.TrimSpace(*p2.Payee))
	}
	m.set(id, e)
}

// remove takes what a deletion said it deleted: the target, and at most its partner.
func (m *model) remove(target uuid.UUID, gone []uuid.UUID) {
	m.t.Helper()
	transfer := m.ops[target].transfer
	if !slices.Contains(gone, target) || len(gone) > 2 ||
		slices.ContainsFunc(gone, func(id uuid.UUID) bool {
			return id != target && (transfer == uuid.Nil() || m.ops[id].transfer != transfer)
		}) {
		m.t.Fatalf("deleting %s removed %v", target, gone)
	}
	for _, id := range gone {
		delete(m.ops, id)
	}
}

func (m *model) transition(p int, id uuid.UUID, action string) {
	e := m.ops[id]
	switch action {
	case "confirm":
		e.state = "posted"
		// The other side follows when the person may say so of both.
		for other, x := range m.ops {
			if other != id && e.transfer != uuid.Nil() && x.transfer == e.transfer && x.state == "planned" && !x.cleared &&
				!future(x.day) && m.reads(p, x.account) {
				x.state = "posted"
				m.set(other, x)
			}
		}
	case "clear", "unclear":
		e.cleared = action == "clear"
	case "cancel":
		e.state = "cancelled"
	case "restore":
		e.state = m.knows[p][id]
		if e.state == "" || future(e.day) {
			e.state = "planned"
		}
	}
	m.set(id, e)
}

func (m *model) link(transfer uuid.UUID, ids ...uuid.UUID) {
	for _, id := range ids {
		e := m.ops[id]
		e.transfer, e.moved = transfer, e.cents
		m.set(id, e)
	}
}

// unlink gives the side a transfer of its own, whose id the test does not know.
func (m *model) unlink(id uuid.UUID) {
	e := m.ops[id]
	e.transfer = uuid.NewV7()
	m.set(id, e)
}

// both changes the two sides: sent includes the fee and stays when the fee alone changes, and what
// arrives then follows in one currency. currency tells the currencies of the accounts apart.
func (m *model) both(transfer uuid.UUID, p ledger.TransferPatch, currency map[uuid.UUID]string) {
	var out, in uuid.UUID
	for id, e := range m.ops {
		switch {
		case e.transfer != transfer || e.state == "cancelled":
		case e.moved < 0:
			out = id
		default:
			in = id
		}
	}
	o, i := m.ops[out], m.ops[in]
	sent, fees := -o.cents, o.cents-o.moved
	if p.Fee.Present {
		fees = 0
		if p.Fee.Value != nil {
			fees = -cents(*p.Fee.Value)
		}
	}
	if p.Sent != nil {
		sent = cents(*p.Sent)
	}
	if p.Sent != nil || p.Fee.Present {
		o.cents, o.moved = -sent, -sent-fees
	}
	rest := i.cents - i.moved
	switch {
	case p.Received != nil:
		i.moved = cents(*p.Received)
	case p.Sent == nil && p.Fee.Present && currency[o.account] == currency[i.account]:
		i.moved = -o.moved
	}
	i.cents = i.moved + rest
	if p.Date != nil {
		o.day, i.day = *p.Date, *p.Date
	}
	m.set(out, o)
	m.set(in, i)
}

// check reads the books once and holds them against the model. seq is that of the action that person p
// just undid, 0 for any other step: what that action had changed must be as it was before it.
func (m *model) check(at, p int, seq int64) {
	t, b := m.t, m.b
	t.Helper()
	var last step
	if seq != 0 {
		if len(m.done[p]) == 0 {
			t.Fatalf("step %d: undone %d, and nothing was done", at, seq)
		}
		last = m.done[p][len(m.done[p])-1]
		m.done[p] = m.done[p][:len(m.done[p])-1]
		m.undone++
		transfer, state := false, false
		for id, e := range last.entries {
			state = state || e != nil && m.ops[id].state != "" && e.state != m.ops[id].state
			transfer = transfer || e != nil && e.transfer != uuid.Nil() || m.ops[id].transfer != uuid.Nil()
			if e == nil {
				delete(m.ops, id)
			} else {
				m.set(id, *e)
			}
		}
		if transfer {
			m.undoneTransfers++
		}
		if state {
			m.undoneStates++
		}
	}

	page, err := b.ListOperations(ctx, b.Alice, ledger.ListFilter{Limit: 500})
	b.must(err)
	if page.NextCursor != "" {
		t.Fatalf("step %d: more operations than one page", at)
	}
	now := map[uuid.UUID]string{}
	balances := openings(b)
	// The transfers of the model and of the books must group the same operations.
	ours, theirs := map[uuid.UUID]uuid.UUID{}, map[uuid.UUID]uuid.UUID{}
	for _, op := range page.Operations {
		e, ok := m.ops[op.ID]
		if !ok {
			t.Fatalf("step %d: the books hold %s, the test does not", at, facts(t, op))
		}
		got := entry{account: op.Account, cents: cents(op.Amount), state: op.State, cleared: op.ClearedBy != nil,
			day: *op.OperatedOn, payee: strings.ToLower(op.Payee), transfer: e.transfer}
		var transfer uuid.UUID
		for _, l := range op.Splits {
			if l.Transfer != nil {
				transfer, got.moved = *l.Transfer, cents(l.Amount)
			}
		}
		if (transfer == uuid.Nil()) != (e.transfer == uuid.Nil()) || got != e {
			t.Fatalf("step %d: %s is %+v of transfer %s, want %+v", at, op.ID, got, transfer, e)
		}
		if other, ok := ours[e.transfer]; e.transfer != uuid.Nil() && ok && other != transfer {
			t.Fatalf("step %d: transfer of %s", at, op.ID)
		}
		if other, ok := theirs[transfer]; transfer != uuid.Nil() && ok && other != e.transfer {
			t.Fatalf("step %d: transfer of %s", at, op.ID)
		}
		ours[e.transfer], theirs[transfer] = transfer, e.transfer
		if e.state == "posted" {
			balances[e.account] += e.cents
		}
		// What the other side says of the transfer is computed, and may change on its own.
		op.Transfer = nil
		now[op.ID] = facts(t, op) + " " + strconv.Itoa(op.Version)
	}
	if len(now) != len(m.ops) {
		t.Fatalf("step %d: %d operations, want %d", at, len(now), len(m.ops))
	}
	for _, a := range b.accounts(b.Alice).Accounts {
		if cents(*a.Balance) != balances[a.ID] {
			t.Fatalf("step %d: balance of %s is %s, want %d cents", at, a.Name, a.Balance, balances[a.ID])
		}
	}

	// Without the version, which only goes up.
	content := func(s string) string { return s[:max(strings.LastIndexByte(s, ' '), 0)] }
	// The whole operation, lines included, is what the test saw before the action that it undid.
	for id, was := range last.facts {
		if content(now[id]) != was {
			t.Fatalf("step %d: after the undo %s is %q, it was %q", at, id, content(now[id]), was)
		}
	}
	changed := step{map[uuid.UUID]*entry{}, map[uuid.UUID]string{}}
	ids := maps.Clone(m.beforeFacts)
	maps.Copy(ids, now)
	for id := range ids {
		was, is := m.beforeFacts[id], now[id]
		if was == is {
			continue
		}
		// A new version with nothing new in it is a write that should not have been.
		if content(was) == content(is) {
			t.Fatalf("step %d: %s was written without a change", at, id)
		}
		changed.facts[id] = content(was)
		if e, ok := m.before[id]; ok {
			changed.entries[id] = &e
		} else {
			changed.entries[id] = nil
		}
	}
	if seq == 0 && len(changed.facts) > 0 {
		m.done[p] = append(m.done[p], changed)
	}
	m.before, m.beforeFacts = maps.Clone(m.ops), now
}
