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

// dutyImport is an import without the database: what is new is added to lines.
func dutyImport(t *testing.T, account uuid.UUID, rows []string, lines []heldLine) ([]heldLine, []string) {
	t.Helper()
	res, err := statement.Parse(context.Background(), "selma", strings.NewReader(dutyHead+strings.Join(rows, "\n")+"\n"), nil)
	if err != nil {
		t.Fatal(err)
	}
	_, stored := readImport(res)
	data, err := rowData(stored)
	if err != nil {
		t.Fatal(err)
	}
	acct := &importAccount{currency: "CHF", account: &account}
	d := &importDraft{format: "selma", source: "selma"}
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
				linked: true, source: "selma"})
		}
		for _, c := range r.owed {
			add(c.print, c)
		}
		if r.owed == nil {
			add(r.fingerprint, owedCharge{amount: *r.amount})
		}
	}
	return lines, said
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
	lines, _ := dutyImport(t, account, []string{a, duty}, nil) // joined to A, alone in its file
	lines, _ = dutyImport(t, account, []string{b}, lines)
	for range 2 {
		var said []string
		lines, said = dutyImport(t, account, []string{a, b, duty + "20"}, lines)
		if want := []string{"known ", "rejected other_amount"}; !slices.Equal(said, want) || dutySum(lines).String() != "-3003" {
			t.Fatalf("said %q, books %s", said, dutySum(lines))
		}
	}

	// A movement that is new keeps out of the books with the duty they hold already.
	account = uuid.NewV7()
	lines, _ = dutyImport(t, account, []string{a, duty}, nil)
	lines, said := dutyImport(t, account, []string{a, b, duty + "20"}, lines)
	if want := []string{"known ", "rejected other_amount"}; !slices.Equal(said, want) || dutySum(lines).String() != "-1003" {
		t.Fatalf("said %q, books %s", said, dutySum(lines))
	}
}

// Made-up days, cut in two in any order, then the whole file again: the books hold what the file says,
// or a line is refused. No duty is ever written twice.
func TestDutyOfADayCutInTwo(t *testing.T) {
	rng := rand.New(rand.NewPCG(1, 2))
	twice, silent, refused := 0, 0, 0
	const days = 3000
	for range days {
		var rows []string
		var total, duties decimal.Decimal
		quantities := make([]int, 1+rng.IntN(3))
		for i := range quantities {
			quantities[i] = 1 + rng.IntN(4)
		}
		for _, q := range quantities {
			amount := decimal.NewFromInt(int64(100 * (1 + rng.IntN(20))))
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
			total, duties = total.Add(duty), duties.Add(duty)
		}
		rng.Shuffle(len(rows), func(a, b int) { rows[a], rows[b] = rows[b], rows[a] })
		cut := rng.IntN(len(rows) + 1)
		account := uuid.NewV7()
		var lines []heldLine
		for _, part := range [][]string{rows[:cut], rows[cut:]} {
			if len(part) > 0 {
				lines, _ = dutyImport(t, account, part, lines)
			}
		}
		lines, said := dutyImport(t, account, rows, lines)
		got, says := dutySum(lines), slices.Contains(said, "rejected other_amount")
		switch {
		case says:
			refused++
		case !got.Equal(total):
			silent++
			// More paid than every duty of the day once.
			if got.LessThan(total) {
				twice++
				if twice == 1 {
					t.Logf("%q cut at %d: want %s, got %s", rows, cut, total, got)
				}
			}
		}
	}
	t.Logf("of %d days: %d with a refused line, %d silently wrong, %d of them charged twice", days, refused, silent, twice)
	if twice > 0 {
		t.Errorf("%d days charged twice without a word", twice)
	}
	if silent > 0 {
		t.Errorf("%d days silently wrong", silent)
	}
}
