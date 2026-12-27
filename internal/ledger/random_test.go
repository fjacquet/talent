package ledger_test

import (
	"encoding/json"
	"errors"
	"math/rand/v2"
	"os"
	"strconv"
	"strings"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/store"
)

// Two people with different rights act at random, transfers, exchanges, links and undo included. After
// each step the balances are the openings plus the posted operations, no transfer has more than two
// live sides, Bruno holds nothing of a side out of his sight and has changed nothing there, and the
// history replayed from the start gives the present state.
func TestRandomActions(t *testing.T) {
	seed := rand.Uint64()
	if s, err := strconv.ParseUint(os.Getenv("TALENT_SEED"), 10, 64); err == nil {
		seed = s
	}
	t.Logf("TALENT_SEED=%d", seed)
	r := rand.New(rand.NewPCG(seed, 0))
	b := newBook(t)
	people := []store.Who{b.Alice, b.Bruno}
	b.exec(b.Alice, "UPDATE account_access SET level = 3 WHERE account_id = $1 AND user_id = $2", b.Savings, b.Bruno.User)
	accounts := [][]uuid.UUID{{b.Joint, b.Private, b.Savings, b.Euros}, {b.Joint, b.Savings}}
	currency := map[uuid.UUID]string{b.Joint: "CHF", b.Private: "CHF", b.Savings: "CHF", b.Euros: "EUR"}
	payees := []string{"", "Alpha", "Beta", "alpha "}
	days := []ledger.Date{"2026-01-15", "2026-02-01", "2150-01-01"}
	var ids []uuid.UUID
	// state is every operation as the history says it is.
	state, seen := map[uuid.UUID]string{}, int64(0)
	done := map[string]int{}
	// hidden is what sits on the accounts that Bruno does not read.
	hidden := func() (rows string) {
		b.must(b.db.Super.QueryRow(ctx, `SELECT coalesce((SELECT string_agg(o::text, ';' ORDER BY o.id) FROM talent.operation o
			WHERE o.account_id = ANY($1)), '') || coalesce((SELECT string_agg(s::text, ';' ORDER BY s.id) FROM talent.split s
			WHERE s.account_id = ANY($1)), '')`, []uuid.UUID{b.Private, b.Euros}).Scan(&rows))
		return rows
	}
	// shared are the operations that were ever where Bruno reads.
	shared := map[uuid.UUID]bool{}

	for step := range 300 {
		p := r.IntN(2)
		who := people[p]
		// One of the operations that who still sees: gone ones would make most steps empty.
		pick := func() (ledger.Operation, bool) {
			for _, i := range r.Perm(len(ids)) {
				if op, err := b.GetOperation(ctx, who, ids[i]); err == nil {
					return op, true
				}
			}
			return ledger.Operation{}, false
		}
		var err error
		before := hidden()
		// Created and changed more often than removed or undone.
		kind := []int{0, 0, 0, 1, 1, 2, 3, 3, 4, 4, 5, 5, 5, 6, 6, 7, 8}[r.IntN(17)]
		switch kind {
		case 0:
			account := accounts[p][r.IntN(len(accounts[p]))]
			a := amount(currency[account], strconv.Itoa(r.IntN(200)-100)+".25")
			in := ledger.OperationInput{ID: uuid.NewV7(), Account: account, Amount: a, OperatedOn: &days[r.IntN(len(days))],
				Payee: payees[r.IntN(len(payees))]}
			ids = append(ids, in.ID)
			_, err = b.CreateOperation(ctx, who, in)
		case 1:
			op, ok := pick()
			if !ok {
				continue
			}
			patch := ledger.OperationPatch{Payee: &payees[r.IntN(len(payees))]}
			if r.IntN(2) == 0 {
				account := accounts[p][r.IntN(len(accounts[p]))]
				patch.Account = &account
			}
			if r.IntN(2) == 0 {
				m := amount(op.Amount.Currency, strconv.Itoa(r.IntN(200)-100)+".50")
				patch.Amount = &m
			}
			if r.IntN(3) == 0 {
				patch.OperatedOn = ledger.Set(&days[r.IntN(len(days))])
			}
			_, err = b.UpdateOperation(ctx, who, op.ID, op.Version, patch)
		case 2:
			op, ok := pick()
			if !ok {
				continue
			}
			_, err = b.DeleteOperation(ctx, who, op.ID, op.Version)
		case 3:
			op, ok := pick()
			if !ok {
				continue
			}
			actions := []string{"confirm", "clear", "unclear", "cancel", "restore"}
			_, err = b.Transition(ctx, who, op.ID, op.Version, actions[r.IntN(len(actions))])
		case 4:
			preview := b.next(who)
			if !preview.Possible {
				continue
			}
			_, err = b.Undo(ctx, who, preview.Seq)
			// What the preview allowed must work, except where the other side of a transfer, which the
			// preview does not look at, no longer fits.
			var transfers bool
			b.must(b.db.Super.QueryRow(ctx, `SELECT EXISTS (SELECT FROM talent.change_log
				WHERE seq = $1 AND (before::text || coalesce(after::text, '') LIKE '%transfer_id%'
				OR after::text LIKE '%transfer_id%'))`, preview.Seq).Scan(&transfers))
			var blocked *ledger.ErrConflict
			if !(transfers && errors.As(err, &blocked) && blocked.Code == "undo_blocked") {
				b.must(err)
			}
		case 5:
			from, to := accounts[p][r.IntN(len(accounts[p]))], accounts[p][r.IntN(len(accounts[p]))]
			value := strconv.Itoa(r.IntN(50)+2) + ".00"
			in := ledger.TransferInput{ID: uuid.NewV7(), OutID: uuid.NewV7(), InID: uuid.NewV7(), From: from, To: to,
				Sent: amount(currency[from], value), Received: amount(currency[to], value), Date: days[r.IntN(len(days))]}
			if r.IntN(2) == 0 {
				in.Fee = money2(currency[from], "1.00")
				in.Received = amount(currency[to], strconv.Itoa(r.IntN(50)+1)+".00")
				if currency[from] == currency[to] {
					n, _ := strconv.Atoi(value[:len(value)-3])
					in.Received = amount(currency[to], strconv.Itoa(n-1)+".00")
				}
			}
			ids = append(ids, in.OutID, in.InID)
			_, err = b.CreateTransfer(ctx, who, in)
		case 6:
			op, ok := pick()
			if !ok {
				continue
			}
			// An opposite to link it with, most of the time.
			account := accounts[p][r.IntN(len(accounts[p]))]
			opposite := ledger.OperationInput{ID: uuid.NewV7(), Account: account,
				Amount: amount(currency[account], op.Amount.Neg().String()), OperatedOn: &days[0]}
			if _, err := b.CreateOperation(ctx, who, opposite); err != nil {
				continue
			}
			ids = append(ids, opposite.ID)
			_, err = b.LinkTransfer(ctx, who, op.ID, opposite.ID)
		case 7:
			op, ok := pick()
			if !ok {
				continue
			}
			_, err = b.UnlinkTransfer(ctx, who, op.ID, op.Version)
		default:
			op, ok := pick()
			if !ok || op.Transfer == nil {
				continue
			}
			versions := [2]int{op.Version, op.Version}
			if other, e := b.GetOperation(ctx, who, partnerOf(t, b, op)); e == nil {
				if op.Amount.Amount.Sign() < 0 {
					versions[1] = other.Version
				} else {
					versions[0] = other.Version
				}
			}
			value := strconv.Itoa(r.IntN(50)+2) + ".00"
			patch := ledger.TransferPatch{Sent: money2(op.Amount.Currency, value), Received: money2(op.Amount.Currency, value)}
			if r.IntN(2) == 0 {
				patch = ledger.TransferPatch{Date: &days[r.IntN(2)]}
			}
			_, err = b.UpdateTransfer(ctx, who, op.Transfer.ID, versions, patch)
		}
		var rule *ledger.ErrRule
		var conflict *ledger.ErrConflict
		switch {
		case err == nil:
			done[strconv.Itoa(kind)]++
		case errors.As(err, &rule), errors.As(err, &conflict), errors.Is(err, ledger.ErrNotFound):
		default:
			t.Fatalf("step %d: %v", step, err)
		}

		if p == 1 && hidden() != before {
			t.Fatalf("step %d: Bruno changed what he does not see (kind %d, err %v)", step, kind, err)
		}
		var crowded int
		b.must(b.db.Super.QueryRow(ctx, `SELECT count(*) FROM (SELECT s.transfer_id FROM talent.split s
			JOIN talent.operation o ON o.id = s.operation_id WHERE s.transfer_id IS NOT NULL AND o.state <> 'cancelled'
			GROUP BY s.transfer_id HAVING count(*) > 2) x`).Scan(&crowded))
		if crowded != 0 {
			t.Fatalf("step %d: %d transfers with more than two sides", step, crowded)
		}
		brunoSees(t, b, step, step%20 == 19, ids, shared)

		var bad int
		b.must(b.db.Super.QueryRow(ctx, `SELECT count(*) FROM talent.account a JOIN talent.account_private p
			ON (p.space_id, p.account_id) = (a.space_id, a.id)
			WHERE p.opening_balance + coalesce((SELECT sum(o.amount) FROM talent.operation o
			  WHERE o.space_id = a.space_id AND o.account_id = a.id AND o.state = 'posted'), 0)
			  <> p.opening_balance + coalesce((SELECT -sum(x.amount) FROM talent.posting x
			  WHERE x.space_id = a.space_id AND x.carrier_id = a.id AND x.state = 'posted' AND x.ledger <> 'account'), 0)`).Scan(&bad))
		if bad != 0 {
			t.Fatalf("step %d: %d accounts do not balance", step, bad)
		}
		for _, list := range b.accounts(b.Alice).Accounts {
			var want string
			b.must(b.db.Super.QueryRow(ctx, `SELECT (p.opening_balance + coalesce(sum(o.amount) FILTER (WHERE o.state = 'posted'), 0))
				::numeric(20,2)::text FROM talent.account_private p LEFT JOIN talent.operation o USING (space_id, account_id)
				WHERE p.account_id = $1 GROUP BY p.opening_balance`, list.ID).Scan(&want))
			if list.Balance.String() != want {
				t.Fatalf("step %d: balance %s, want %s", step, list.Balance, want)
			}
		}

		rows, err := b.db.Super.Query(ctx, `SELECT seq, object_id, after FROM talent.change_log
			WHERE object = 'operation' AND seq > $1 ORDER BY seq, after IS NOT NULL`, seen)
		b.must(err)
		for rows.Next() {
			var id uuid.UUID
			var after *ledger.Operation
			b.must(rows.Scan(&seen, &id, &after))
			// The rows of a move come together: the side that holds a state is read last.
			if after == nil {
				delete(state, id)
			} else {
				state[id] = facts(t, *after)
			}
		}
		b.must(rows.Err())
		if step%20 != 19 && step != 299 {
			continue
		}
		present := 0
		for _, id := range ids {
			op, err := b.GetOperation(ctx, b.Alice, id)
			if err != nil {
				if state[id] != "" {
					t.Fatalf("step %d: history holds %s, which is gone", step, id)
				}
				continue
			}
			present++
			got := facts(t, op)
			var replayed ledger.Operation
			b.must(json.Unmarshal([]byte(state[id]), &replayed))
			if facts(t, replayed) != got {
				t.Fatalf("step %d: history gives %s, the books %s", step, state[id], got)
			}
		}
		if present != len(state) {
			t.Fatalf("step %d: %d operations, history gives %d", step, present, len(state))
		}
	}
	t.Logf("done by kind (create, update, delete, transition, undo, transfer, link, unlink, change both): %v", done)
}

// partnerOf is the other live side of the transfer of op, seen or not.
func partnerOf(t *testing.T, b book, op ledger.Operation) (id uuid.UUID) {
	t.Helper()
	b.must(b.db.Super.QueryRow(ctx, `SELECT coalesce((SELECT s.operation_id FROM talent.split s JOIN talent.operation o
		ON o.id = s.operation_id WHERE s.transfer_id = $1 AND s.operation_id <> $2 AND o.state <> 'cancelled' LIMIT 1),
		$3)`, op.Transfer.ID, op.ID, uuid.Nil()).Scan(&id))
	return id
}

// brunoSees checks what Bruno is answered against what he may not hold: the list after every step,
// the histories too when full.
func brunoSees(t *testing.T, b book, step int, full bool, ids []uuid.UUID, shared map[uuid.UUID]bool) {
	t.Helper()
	var now []uuid.UUID
	var out map[string]bool // the transfers with a live side out of his sight
	b.must(b.db.Super.QueryRow(ctx, `SELECT coalesce(array_agg(id), '{}') FROM talent.operation WHERE account_id = ANY($1)`,
		[]uuid.UUID{b.Joint, b.Savings}).Scan(&now))
	b.must(b.db.Super.QueryRow(ctx, `SELECT coalesce(jsonb_object_agg(s.transfer_id, true), '{}') FROM talent.split s
		JOIN talent.operation o ON o.id = s.operation_id
		WHERE s.transfer_id IS NOT NULL AND o.state <> 'cancelled' AND s.account_id = ANY($1)`,
		[]uuid.UUID{b.Private, b.Euros}).Scan(&out))
	for _, id := range now {
		shared[id] = true
	}
	page, err := b.ListOperations(ctx, b.Bruno, ledger.ListFilter{Limit: 500})
	b.must(err)
	answers := []any{page}
	for _, op := range page.Operations {
		ref := op.Transfer
		if ref != nil && out[ref.ID.String()] &&
			(ref.CounterpartAmount != nil || ref.Rate != "" || ref.Counterpart != "not_shared" && ref.Counterpart != "awaited") {
			t.Fatalf("step %d: Bruno holds %+v of a hidden side", step, ref)
		}
		if full {
			history, err := b.History(ctx, b.Bruno, op.ID)
			b.must(err)
			answers = append(answers, history)
		}
	}
	raw, err := json.Marshal(answers)
	b.must(err)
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
