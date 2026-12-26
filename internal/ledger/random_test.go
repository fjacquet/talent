package ledger_test

import (
	"encoding/json"
	"errors"
	"math/rand/v2"
	"os"
	"strconv"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/store"
)

// Two people act at random, undo included. After each step the balances are the openings plus the
// posted operations, and the history replayed from the start gives the present state.
func TestRandomActions(t *testing.T) {
	seed := rand.Uint64()
	if s, err := strconv.ParseUint(os.Getenv("TALENT_SEED"), 10, 64); err == nil {
		seed = s
	}
	t.Logf("TALENT_SEED=%d", seed)
	r := rand.New(rand.NewPCG(seed, 0))
	b := newBook(t)
	people := []store.Who{b.Alice, b.Bruno}
	accounts := [][]uuid.UUID{{b.Joint, b.Private, b.Savings, b.Euros}, {b.Joint}}
	currency := map[uuid.UUID]string{b.Joint: "CHF", b.Private: "CHF", b.Savings: "CHF", b.Euros: "EUR"}
	payees := []string{"", "Alpha", "Beta", "alpha "}
	days := []ledger.Date{"2026-01-15", "2026-02-01", "2150-01-01"}
	var ids []uuid.UUID
	// state is every operation as the history says it is.
	state, seen := map[uuid.UUID]string{}, int64(0)
	done := map[string]int{}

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
		// Created and changed more often than removed or undone.
		kind := []int{0, 0, 0, 1, 1, 2, 3, 3, 4}[r.IntN(9)]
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
			err = b.DeleteOperation(ctx, who, op.ID, op.Version)
		case 3:
			op, ok := pick()
			if !ok {
				continue
			}
			actions := []string{"confirm", "clear", "unclear", "cancel", "restore"}
			_, err = b.Transition(ctx, who, op.ID, op.Version, actions[r.IntN(len(actions))])
		default:
			preview := b.next(who)
			if !preview.Possible {
				continue
			}
			_, err = b.Undo(ctx, who, preview.Seq)
			// What the preview allowed must work.
			b.must(err)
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
	t.Logf("done by kind (create, update, delete, transition, undo): %v", done)
}
