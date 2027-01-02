package imports

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/fjacquet/go-bankfiles/statement"
	"github.com/shopspring/decimal"
)

// Invented data only.

const dutyHead = "Date,Description,Bookkeeping No.,Fund,Amount,Currency,Number of Shares\n"

// dutyFile is the rows of a file as the library reads them.
func dutyFile(t *testing.T, rows ...string) statement.Result {
	t.Helper()
	res, err := statement.Parse(context.Background(), "selma", strings.NewReader(dutyHead+strings.Join(rows, "\n")+"\n"), nil)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

// dutyImport is an import without the database: what is new is added to lines.
func dutyImport(t *testing.T, account uuid.UUID, res statement.Result, lines []heldLine) ([]heldLine, []string, decimal.Decimal) {
	t.Helper()
	_, stored := readImport(res)
	data, err := rowData(stored)
	if err != nil {
		t.Fatal(err)
	}
	acct := &importAccount{currency: res.Statements[0].Currency, account: &account}
	d := &importDraft{format: res.Format, source: res.Format}
	for _, s := range data {
		r := &importRow{acct: acct, account: account}
		if err := json.Unmarshal([]byte(s), &r.data); err != nil {
			t.Fatal(err)
		}
		r.read()
		d.rows = append(d.rows, r)
	}
	if _, err := d.identify(lines); err != nil {
		t.Fatal(err)
	}
	var said []string
	for _, r := range d.rows {
		said = append(said, r.decision+" "+r.reason)
		if r.decision != "new" {
			continue
		}
		add := func(f string, c owedCharge) {
			lines = append(lines, heldLine{account: account, fingerprint: f, amount: c.amount, date: r.data.Row.OperatedOn,
				linked: true, source: res.Format})
		}
		for _, c := range r.owed {
			add(c.print, c)
		}
		if r.owed == nil {
			add(r.fingerprint, owedCharge{amount: *r.amount})
		}
	}
	// The money of the movements that are refused whole, without their duties.
	var left decimal.Decimal
	for _, r := range d.rows {
		if r.decision == "rejected" && r.movement() != nil &&
			!slices.ContainsFunc(lines, func(l heldLine) bool { return l.fingerprint == r.fingerprint }) {
			left = left.Add(decimal.RequireFromString(r.moved.String()))
		}
	}
	return lines, said, left
}

func dutySum(lines []heldLine) (sum decimal.Decimal) {
	for _, l := range lines {
		sum = sum.Add(decimal.RequireFromString(l.amount.String()))
	}
	return sum
}

// A duty that the books hold on one trade, and that a file joins to another, is not written again.
func TestDutyJoinedToAnotherTrade(t *testing.T) {
	const (
		a    = "2026-01-06,trade,1,XX0000000001,-1000,CHF,10"
		b    = "2026-01-06,trade,2,XX0000000001,-2000,CHF,20"
		duty = "2026-01-06,stamp_duty,3,XX0000000001,-3.00,CHF,"
	)
	account := uuid.NewV7()
	lines, _, _ := dutyImport(t, account, dutyFile(t, a, duty), nil) // joined to A, alone in its file
	lines, _, _ = dutyImport(t, account, dutyFile(t, b), lines)
	for range 2 {
		var said []string
		lines, said, _ = dutyImport(t, account, dutyFile(t, a, b, duty+"20"), lines)
		if want := []string{"known ", "rejected duty_held"}; !slices.Equal(said, want) || dutySum(lines).String() != "-3003" {
			t.Fatalf("said %q, books %s", said, dutySum(lines))
		}
	}

	// A movement that is new keeps out of the books with the duty they hold already.
	account = uuid.NewV7()
	lines, _, _ = dutyImport(t, account, dutyFile(t, a, duty), nil)
	lines, said, _ := dutyImport(t, account, dutyFile(t, a, b, duty+"20"), lines)
	if want := []string{"known ", "rejected duty_held"}; !slices.Equal(said, want) || dutySum(lines).String() != "-1003" {
		t.Fatalf("said %q, books %s", said, dutySum(lines))
	}
}

// joinedByHand reads rows as if the library joined their duties anyhow: each alone, or on any movement.
func joinedByHand(t *testing.T, rng *rand.Rand, rows []string) statement.Result {
	t.Helper()
	var trades, duties []string
	for _, r := range rows {
		if strings.Contains(r, ",trade,") {
			trades = append(trades, r)
		} else {
			duties = append(duties, r)
		}
	}
	res := statement.Result{Format: "selma", Statements: []statement.Statement{{Currency: "CHF"}}}
	st := &res.Statements[0]
	for _, r := range trades {
		st.Rows = append(st.Rows, dutyFile(t, r).Statements[0].Rows[0])
	}
	for _, duty := range duties {
		i := rng.IntN(len(trades) + 1)
		if i == len(trades) {
			row := dutyFile(t, duty).Statements[0].Rows[0]
			row.Line = 100 + len(st.Rows)
			st.Rows = append(st.Rows, row)
			continue
		}
		// A movement alone in its file takes the duty that names no shares: its charge is that of the library.
		alone := strings.Split(duty, ",")
		alone[len(alone)-1] = ""
		charge := dutyFile(t, trades[i], strings.Join(alone, ",")).Statements[0].Rows[0].Security.Attached
		if len(charge) != 1 {
			t.Fatalf("%q does not join %q", duty, trades[i])
		}
		row, sec := &st.Rows[i], *st.Rows[i].Security
		sec.Attached = append(slices.Clone(sec.Attached), charge[0])
		row.Security = &sec
		row.Amount, row.Fee = row.Amount.Add(charge[0].Amount), row.Fee.Sub(charge[0].Amount)
	}
	return res
}

// Made-up days, cut in two in any order, then the whole file twice: the books hold what the file says,
// or a line is refused. No duty is ever written twice. The duties are joined by the library, then by
// hand, anyhow and otherwise in each file.
func TestDutyOfADayCutInTwo(t *testing.T) {
	for _, hand := range []bool{false, true} {
		for seed := range uint64(5) {
			cutDays(t, seed, hand, 300)
		}
	}
}

func cutDays(t *testing.T, seed uint64, hand bool, days int) {
	t.Helper()
	rng := rand.New(rand.NewPCG(seed, 2))
	read := func(rows []string) statement.Result {
		if hand {
			return joinedByHand(t, rng, rows)
		}
		return dutyFile(t, rows...)
	}
	silent, twice, spare, short := 0, 0, 0, 0
	for range days {
		var rows []string
		var total decimal.Decimal
		quantities := make([]int, 1+rng.IntN(3))
		for i := range quantities {
			quantities[i] = 1 + rng.IntN(4)
		}
		// Few sizes: duties of one amount are common.
		for _, q := range quantities {
			amount := decimal.NewFromInt(int64(100 * (1 + rng.IntN(20))))
			if seed%2 == 1 {
				amount = decimal.NewFromInt(int64(1000 * (1 + rng.IntN(2))))
			}
			if rng.IntN(3) > 0 {
				amount = amount.Neg()
			}
			rows = append(rows, fmt.Sprintf("2026-01-06,trade,1,XX0000000001,%s,CHF,%d", amount, q))
			total = total.Add(amount)
			if rng.IntN(5) == 0 {
				continue
			}
			// Most name the shares of their trade, some those of another, or of none.
			switch rng.IntN(8) {
			case 0, 1:
				q = quantities[rng.IntN(len(quantities))]
			case 2:
				q = 77
			}
			duty := amount.Abs().Mul(decimal.New(15, -4)).Round(2).Neg()
			rows = append(rows, fmt.Sprintf("2026-01-06,stamp_duty,1,XX0000000001,%s,CHF,%d", duty, q))
			total = total.Add(duty)
		}
		rng.Shuffle(len(rows), func(a, b int) { rows[a], rows[b] = rows[b], rows[a] })
		// A file joined by hand needs a movement to join to, or none at all.
		cut := rng.IntN(len(rows) + 1)
		account := uuid.NewV7()
		var lines []heldLine
		var said []string
		var left decimal.Decimal
		for _, part := range [][]string{rows[:cut], rows[cut:], rows, rows} {
			if len(part) > 0 {
				lines, said, left = dutyImport(t, account, read(part), lines)
			}
		}
		got := dutySum(lines)
		refused := slices.Contains(said, "rejected duty_held") || slices.Contains(said, "rejected other_amount")
		switch {
		// Below the whole day even with the trades that are left out: a duty was paid twice.
		case refused && got.Add(left).LessThan(total):
			if twice++; twice == 1 {
				t.Logf("paid twice, a line refused: %q cut at %d: want %s, got %s", rows, cut, total, got)
			}
		case refused && got.Equal(total):
			spare++
		case refused:
			short++
		case !got.Equal(total):
			if silent++; silent == 1 {
				t.Logf("%q cut at %d: want %s, got %s", rows, cut, total, got)
			}
		}
	}
	t.Logf("hand=%t seed %d, %d days: %d silently wrong; refused: %d with the books right, %d lacking a duty, %d with one paid twice",
		hand, seed, days, silent, spare, short, twice)
	if silent+twice > 0 {
		t.Errorf("hand=%t seed %d: %d days silently wrong, %d paid twice", hand, seed, silent, twice)
	}
}
