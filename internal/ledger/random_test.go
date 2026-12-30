package ledger_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"strconv"
	"strings"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
)

// Two people with different rights act at random, transfers, exchanges, links and undo included. The
// test keeps its own books (model_test.go): after each step the operations and the balances are what
// its own actions make of them, and after an undo what it recorded before the undone one. No transfer
// has more than two live sides, Bruno holds nothing of a side out of his sight and has changed nothing
// there, and the history replayed from the start gives the present state.
func TestRandomActions(t *testing.T) {
	seed := rand.Uint64()
	if s, err := strconv.ParseUint(os.Getenv("TALENT_SEED"), 10, 64); err == nil {
		seed = s
	}
	t.Logf("TALENT_SEED=%d", seed)
	t.Run("any", func(t *testing.T) { randomActions(t, seed) })
	// An undo there passes over the last action, which the books would refuse to take back.
	t.Run("passed over", func(t *testing.T) { randomActions(t, 18434933105113418198) })
}

func randomActions(t *testing.T, seed uint64) {
	r := rand.New(rand.NewPCG(seed, 0))
	b := ledgertest.New(t)
	people := []store.Who{b.Alice, b.Bruno}
	b.Exec(b.Alice, "UPDATE account_access SET level = 3 WHERE account_id = $1 AND user_id = $2", b.Savings, b.Bruno.User)
	accounts := [][]uuid.UUID{{b.Joint, b.Private, b.Savings, b.Euros}, {b.Joint, b.Savings}}
	currency := map[uuid.UUID]string{b.Joint: "CHF", b.Private: "CHF", b.Savings: "CHF", b.Euros: "EUR"}
	payees := []string{"", "Alpha", "Beta", "alpha "}
	days := []terms.Date{"2026-01-15", "2026-02-01", "2150-01-01"}
	var ids []uuid.UUID
	// state is every operation as the history says it is.
	state, seen := map[uuid.UUID]string{}, int64(0)
	done := map[string]int{}
	// hidden is what sits on the accounts that Bruno does not read.
	hidden := func() (rows string) {
		b.Must(b.DB.Super.QueryRow(ctx, `SELECT coalesce((SELECT string_agg(o::text, ';' ORDER BY o.id) FROM talent.operation o
			WHERE o.account_id = ANY($1)), '') || coalesce((SELECT string_agg(s::text, ';' ORDER BY s.id) FROM talent.split s
			WHERE s.account_id = ANY($1)), '')`, []uuid.UUID{b.Private, b.Euros}).Scan(&rows))
		return rows
	}
	// shared are the operations that were ever where Bruno reads.
	shared := map[uuid.UUID]bool{}
	m := newModel(t, b, accounts)
	// forced makes a person undo right away, so that enough transfers and changes of state are undone.
	forced, transfers, below := -1, 0, 0
	var target uuid.UUID // of the side that the next step changes with its partner

	for step := range 250 {
		p := r.IntN(2)
		who := people[p]
		// One of the operations that who still sees: gone ones would make most steps empty.
		pick := func() (entries.Operation, bool) {
			for _, i := range r.Perm(len(ids)) {
				if op, err := b.Entries.GetOperation(ctx, who, ids[i]); err == nil {
					return op, true
				}
			}
			return entries.Operation{}, false
		}
		// Most of what goes wrong with transfers goes wrong on their sides: pick those on purpose.
		pickSide := func() (entries.Operation, bool) {
			if target != uuid.Nil() {
				op, err := b.Entries.GetOperation(ctx, who, target)
				target = uuid.Nil()
				return op, err == nil && op.Transfer != nil
			}
			for _, i := range r.Perm(len(ids)) {
				if op, err := b.Entries.GetOperation(ctx, who, ids[i]); err == nil && op.Transfer != nil {
					return op, true
				}
			}
			return entries.Operation{}, false
		}
		// answers are what Bruno is told in this step.
		var answers []any
		told := func(v any) {
			if p == 1 {
				answers = append(answers, v)
			}
		}
		var err error
		before := hidden()
		// Created and changed more often than removed or undone.
		kind := []int{0, 0, 0, 1, 1, 2, 3, 3, 4, 4, 5, 5, 5, 7, 8, 8, 9, 9, 10, 10, 11, 11, 5, 5}[r.IntN(24)]
		if forced >= 0 {
			p, who, kind, forced = forced, people[forced], 4, -1
		}
		aimed := target != uuid.Nil()
		if aimed {
			p, who, kind = 0, people[0], 8
		}
		var undid uuid.UUID // the action that the step undid
		switch kind {
		case 0:
			account := accounts[p][r.IntN(len(accounts[p]))]
			a := ledgertest.Amount(currency[account], strconv.Itoa(r.IntN(200)-100)+".25")
			in := entries.OperationInput{ID: uuid.NewV7(), Account: account, Amount: a, OperatedOn: &days[r.IntN(len(days))],
				Payee: payees[r.IntN(len(payees))]}
			ids = append(ids, in.ID)
			if _, err = b.Entries.CreateOperation(ctx, who, in); err == nil {
				m.enter(in.ID, account, cents(a), *in.OperatedOn, in.Payee, uuid.Nil())
			}
		case 1:
			op, ok := pick()
			if !ok {
				continue
			}
			patch := entries.OperationPatch{Payee: &payees[r.IntN(len(payees))]}
			version := op.Version
			if r.IntN(8) == 0 {
				version++ // a conflict, whose body shows the operation
			}
			if r.IntN(2) == 0 {
				account := accounts[p][r.IntN(len(accounts[p]))]
				patch.Account = &account
			}
			if r.IntN(2) == 0 {
				m := ledgertest.Amount(op.Amount.Currency, strconv.Itoa(r.IntN(200)-100)+".50")
				patch.Amount = &m
			}
			if r.IntN(3) == 0 {
				patch.OperatedOn = entries.Set(&days[r.IntN(len(days))])
			}
			var changed entries.Operation
			if changed, err = b.Entries.UpdateOperation(ctx, who, op.ID, version, patch); err == nil {
				told(changed)
				m.patch(step, p, op.ID, patch)
			}
		case 2:
			op, ok := pick()
			if !ok {
				continue
			}
			var gone []uuid.UUID
			if gone, err = b.Entries.DeleteOperation(ctx, who, op.ID, op.Version); err == nil {
				m.remove(op.ID, gone)
			}
		case 3:
			op, ok := pick()
			if !ok {
				continue
			}
			actions := []string{"confirm", "clear", "unclear", "cancel", "restore"}
			action := actions[r.IntN(len(actions))]
			// Mostly one that the state allows, so that enough of them happen.
			if fit := map[string][]string{"planned": {"confirm", "cancel"}, "entered": {"clear", "cancel"},
				"cleared": {"unclear"}, "cancelled": {"restore"}}[op.Status]; len(fit) > 0 && r.IntN(4) > 0 {
				action = fit[r.IntN(len(fit))]
			}
			var changed entries.Operation
			if changed, err = b.Entries.Transition(ctx, who, op.ID, op.Version, action); err == nil {
				told(changed)
				m.transition(p, op.ID, action)
				if action != "clear" && action != "unclear" {
					forced = p
				}
			}
		case 4:
			preview := b.Next(who)
			if !preview.Possible {
				// Nothing is left to undo for who has done nothing that stands.
				if len(m.done[p]) == 0 && preview.ActionRef != uuid.Nil() {
					t.Fatalf("step %d: %+v to undo, and nothing done", step, preview)
				}
				continue
			}
			told(preview)
			var undone ledger.UndoResult
			if undone, err = b.Undo(ctx, who, preview.ActionRef); err == nil {
				undid = undone.ActionRef
				told(undone)
			}
			// What the preview allowed works.
			b.Must(err)
		case 5:
			from, to := accounts[p][r.IntN(len(accounts[p]))], accounts[p][r.IntN(len(accounts[p]))]
			value := strconv.Itoa(r.IntN(50)+2) + ".00"
			in := entries.TransferInput{ID: uuid.NewV7(), OutID: uuid.NewV7(), InID: uuid.NewV7(), From: from, To: to,
				Sent: ledgertest.Amount(currency[from], value), Received: ledgertest.Amount(currency[to], value), Date: days[r.IntN(len(days))]}
			if r.IntN(2) == 0 {
				in.Fee = ledgertest.Money2(currency[from], "1.00")
				in.Received = ledgertest.Amount(currency[to], strconv.Itoa(r.IntN(50)+1)+".00")
				if currency[from] == currency[to] {
					n, _ := strconv.Atoi(value[:len(value)-3])
					in.Received = ledgertest.Amount(currency[to], strconv.Itoa(n-1)+".00")
				}
			}
			// Either side may have the smaller id.
			if r.IntN(2) == 0 {
				in.OutID, in.InID = in.InID, in.OutID
			}
			ids = append(ids, in.OutID, in.InID)
			var made entries.Transfer
			if made, err = b.Entries.CreateTransfer(ctx, who, in); err == nil {
				told(made)
				m.enterTransfer(in)
				if transfers++; transfers%2 == 0 {
					forced = p
				}
			}
		case 7:
			op, ok := pickSide()
			if !ok {
				continue
			}
			var alone entries.Operation
			if alone, err = b.Entries.UnlinkTransfer(ctx, who, op.ID, op.Version); err == nil {
				told(alone)
				m.unlink(op.ID)
			}
		case 9: // a fee on a side, larger than its transfer line: an arrival goes below zero
			op, ok := pickSide()
			// Mostly on the arrival of a complete transfer, which can then be changed as a whole.
			for _, i := range r.Perm(len(ids)) {
				if x, err := b.Entries.GetOperation(ctx, who, ids[i]); err == nil && r.IntN(4) > 0 && x.Transfer != nil &&
					x.Transfer.State == "complete" && m.ops[x.ID].moved > 0 {
					op, ok = x, true
					break
				}
			}
			if !ok {
				continue
			}
			var line int64
			var given money.Money
			for _, l := range op.Splits {
				if l.Kind == "transfer" {
					line, given = cents(l.Amount), l.Amount
				}
			}
			fee := max(line, -line) + int64(r.IntN(50)+1)*100
			total := ledgertest.Amount(op.Amount.Currency, decimal(line-fee))
			patch := entries.OperationPatch{Amount: &total, Splits: []entries.SplitInput{{Kind: "transfer", Amount: given},
				{Amount: ledgertest.Amount(op.Amount.Currency, decimal(-fee))}}}
			var changed entries.Operation
			if changed, err = b.Entries.UpdateOperation(ctx, who, op.ID, op.Version, patch); err == nil {
				told(changed)
				m.patch(step, p, op.ID, patch)
				if line > 0 {
					// Change both at once while the arrival is negative: the two must not be swapped.
					below++
					target = op.ID
				}
			}
		case 10: // cancel a side, or bring it back
			op, ok := pickSide()
			if !ok {
				continue
			}
			action := "cancel"
			if op.State == "cancelled" {
				action = "restore"
			}
			var changed entries.Operation
			if changed, err = b.Entries.Transition(ctx, who, op.ID, op.Version, action); err == nil {
				told(changed)
				m.transition(p, op.ID, action)
			}
		case 11: // take a side to another account
			op, ok := pickSide()
			if !ok {
				continue
			}
			account := accounts[p][r.IntN(len(accounts[p]))]
			patch := entries.OperationPatch{Account: &account}
			var changed entries.Operation
			if changed, err = b.Entries.UpdateOperation(ctx, who, op.ID, op.Version, patch); err == nil {
				told(changed)
				m.patch(step, p, op.ID, patch)
			}
		default:
			op, ok := pickSide()
			if !ok {
				continue
			}
			versions := [2]int{op.Version, op.Version}
			if other, e := b.Entries.GetOperation(ctx, who, partnerOf(t, b, op)); e == nil {
				if m.ops[op.ID].moved < 0 {
					versions[1] = other.Version
				} else {
					versions[0] = other.Version
				}
			}
			value := strconv.Itoa(r.IntN(50)+2) + ".00"
			patch := []entries.TransferPatch{
				{Sent: ledgertest.Money2(op.Amount.Currency, value), Received: ledgertest.Money2(op.Amount.Currency, value)},
				{Date: &days[r.IntN(2)]},
				{Fee: entries.Set(ledgertest.Money2(op.Amount.Currency, "1.00"))},
				{Fee: entries.Set[money.Money](nil)},
			}[r.IntN(4)]
			if aimed { // amounts, which show a swap
				patch = entries.TransferPatch{Sent: ledgertest.Money2(op.Amount.Currency, value), Received: ledgertest.Money2(op.Amount.Currency, value)}
			}
			var made entries.Transfer
			made, err = b.Entries.UpdateTransfer(ctx, who, op.Transfer.ID, versions, patch)
			// The versions are those of the departure then of the arrival, as the test knows them.
			var stale *terms.ErrConflict
			if errors.As(err, &stale) && stale.Code == "version_conflict" {
				t.Fatalf("step %d: version conflict, departure and arrival taken for one another?", step)
			}
			if err == nil {
				told(made)
				m.both(op.Transfer.ID, patch, currency)
			}
		}
		var rule *terms.ErrRule
		var conflict *terms.ErrConflict
		switch {
		case err == nil:
			done[strconv.Itoa(kind)]++
		case errors.As(err, &rule), errors.As(err, &conflict), errors.Is(err, terms.ErrNotFound):
		default:
			t.Fatalf("step %d: %v", step, err)
		}

		if err != nil {
			undid = uuid.Nil()
		}
		if conflict != nil && conflict.Current != nil {
			told(conflict.Current)
		}
		m.check(step, p, undid)
		if p == 1 && hidden() != before {
			t.Fatalf("step %d: Bruno changed what he does not see (kind %d, err %v)", step, kind, err)
		}
		var crowded int
		b.Must(b.DB.Super.QueryRow(ctx, `SELECT count(*) FROM (SELECT s.transfer_id FROM talent.split s
			JOIN talent.operation o ON o.id = s.operation_id WHERE s.transfer_id IS NOT NULL AND o.state <> 'cancelled'
			GROUP BY s.transfer_id HAVING count(*) > 2) x`).Scan(&crowded))
		if crowded != 0 {
			t.Fatalf("step %d: %d transfers with more than two sides", step, crowded)
		}
		answers = append(answers, b.Next(b.Bruno))
		brunoSees(t, b, step, step%5 == 4, ids, shared, answers)

		var bad int
		b.Must(b.DB.Super.QueryRow(ctx, `SELECT count(*) FROM talent.account a JOIN talent.account_private p
			ON (p.space_id, p.account_id) = (a.space_id, a.id)
			WHERE p.opening_balance + coalesce((SELECT sum(o.amount) FROM talent.operation o
			  WHERE o.space_id = a.space_id AND o.account_id = a.id AND o.state = 'posted'), 0)
			  <> p.opening_balance + coalesce((SELECT -sum(x.amount) FROM talent.posting x
			  WHERE x.space_id = a.space_id AND x.carrier_id = a.id AND x.state = 'posted' AND x.ledger <> 'account'), 0)`).Scan(&bad))
		if bad != 0 {
			t.Fatalf("step %d: %d accounts do not balance", step, bad)
		}
		rows, err := b.DB.Super.Query(ctx, `SELECT seq, object_id, after FROM talent.change_log
			WHERE object = 'operation' AND seq > $1 ORDER BY seq, after IS NOT NULL`, seen)
		b.Must(err)
		for rows.Next() {
			var id uuid.UUID
			var after *entries.Operation
			b.Must(rows.Scan(&seen, &id, &after))
			// The rows of a move come together: the side that holds a state is read last.
			if after == nil {
				delete(state, id)
			} else {
				state[id] = ledgertest.Facts(t, *after)
			}
		}
		b.Must(rows.Err())
		if step%20 != 19 && step != 249 {
			continue
		}
		present := 0
		for _, id := range ids {
			op, err := b.Entries.GetOperation(ctx, b.Alice, id)
			if err != nil {
				if state[id] != "" {
					t.Fatalf("step %d: history holds %s, which is gone", step, id)
				}
				continue
			}
			present++
			got := ledgertest.Facts(t, op)
			var replayed entries.Operation
			b.Must(json.Unmarshal([]byte(state[id]), &replayed))
			if ledgertest.Facts(t, replayed) != got {
				t.Fatalf("step %d: history gives %s, the books %s", step, state[id], got)
			}
		}
		if present != len(state) {
			t.Fatalf("step %d: %d operations, history gives %d", step, present, len(state))
		}
	}
	t.Logf("done by kind (create, update, delete, transition, undo, transfer, link, unlink, change both, "+
		"fee, cancel or restore, move): %v; %d arrivals below zero", done, below)
	t.Logf("undone %d, of which transfers %d and states %d; transfers %d", m.undone, m.undoneTransfers, m.undoneStates, transfers)
	// Fewer would leave the undo, or the transfers, hardly tried.
	if m.undone < minUndone || m.undoneTransfers < minUndoneTransfers || m.undoneStates < minUndoneStates || transfers < minTransfers {
		t.Fatalf("too few: %d undone, %d undone transfers, %d undone states, %d transfers", m.undone, m.undoneTransfers,
			m.undoneStates, transfers)
	}
}

// partnerOf is the other live side of the transfer of op, seen or not.
func partnerOf(t *testing.T, b ledgertest.Book, op entries.Operation) (id uuid.UUID) {
	t.Helper()
	b.Must(b.DB.Super.QueryRow(ctx, `SELECT coalesce((SELECT s.operation_id FROM talent.split s JOIN talent.operation o
		ON o.id = s.operation_id WHERE s.transfer_id = $1 AND s.operation_id <> $2 AND o.state <> 'cancelled' LIMIT 1),
		$3)`, op.Transfer.ID, op.ID, uuid.Nil()).Scan(&id))
	return id
}

// decimal writes cents as an amount.
func decimal(c int64) string {
	sign := ""
	if c < 0 {
		sign, c = "-", -c
	}
	return fmt.Sprintf("%s%d.%02d", sign, c/100, c%100)
}

// noHiddenSide walks an answer: what it says of a transfer with a live side out of sight gives
// nothing of that side.
func noHiddenSide(t *testing.T, step int, v any, out map[string]bool) {
	t.Helper()
	switch v := v.(type) {
	case []any:
		for _, x := range v {
			noHiddenSide(t, step, x, out)
		}
	case map[string]any:
		if id, _ := v["id"].(string); out[id] && v["rate"] != nil {
			t.Fatalf("step %d: Bruno holds a rate: %v", step, v)
		}
		if ref, ok := v["transfer"].(map[string]any); ok && out[ref["id"].(string)] {
			other := ref["counterpart"]
			if ref["counterpart_amount"] != nil || ref["rate"] != nil || other != "not_shared" && other != "awaited" {
				t.Fatalf("step %d: Bruno holds %v of a hidden side", step, ref)
			}
		}
		for _, x := range v {
			noHiddenSide(t, step, x, out)
		}
	}
}

// brunoSees checks what Bruno is answered against what he may not hold: the list, the answers of
// this step, and the histories when full.
func brunoSees(t *testing.T, b ledgertest.Book, step int, full bool, ids []uuid.UUID, shared map[uuid.UUID]bool, answers []any) {
	t.Helper()
	var now []uuid.UUID
	var out map[string]bool // the transfers with a live side out of his sight
	b.Must(b.DB.Super.QueryRow(ctx, `SELECT coalesce(array_agg(id), '{}') FROM talent.operation WHERE account_id = ANY($1)`,
		[]uuid.UUID{b.Joint, b.Savings}).Scan(&now))
	b.Must(b.DB.Super.QueryRow(ctx, `SELECT coalesce(jsonb_object_agg(s.transfer_id, true), '{}') FROM talent.split s
		JOIN talent.operation o ON o.id = s.operation_id
		WHERE s.transfer_id IS NOT NULL AND o.state <> 'cancelled' AND s.account_id = ANY($1)`,
		[]uuid.UUID{b.Private, b.Euros}).Scan(&out))
	for _, id := range now {
		shared[id] = true
	}
	page, err := b.Entries.ListOperations(ctx, b.Bruno, entries.ListFilter{Limit: 500})
	b.Must(err)
	answers = append(answers, page)
	for _, op := range page.Operations {
		if full {
			history, err := b.History(ctx, b.Bruno, op.ID)
			b.Must(err)
			answers = append(answers, history)
		}
	}
	raw, err := json.Marshal(answers)
	b.Must(err)
	var walked any
	b.Must(json.Unmarshal(raw, &walked))
	noHiddenSide(t, step, walked, out)
	text := string(raw)
	hidden := []string{b.Private.String(), b.Euros.String(), "EUR"}
	for _, id := range ids {
		if !shared[id] {
			hidden = append(hidden, id.String())
		}
	}
	for _, h := range hidden {
		if strings.Contains(text, h) {
			t.Fatalf("step %d: Bruno reads %s", step, h)
		}
	}
}
