package ledger_test

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/imports"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/jackc/pgx/v5"
)

// Either the books hold the movements of the bank, their number and their sum, or a question was asked:
// repeated amounts, a bank that books up to three days later, movements the history does not know,
// files and rows in any order, the history before, between or after the statements. Every question is
// then answered from what the screen shows, to the last file: how many runs still end wrong is bounded.
func TestHistoryRandomNeverCountsTwiceUnasked(t *testing.T) {
	var b ledgertest.Book
	const runs = 100
	silent, unasked, wrong := 0, 0, 0
	for run := range runs {
		// Fresh books now and then: what every past run left there makes each look slower.
		if run%10 == 0 {
			b = ledgertest.New(t)
		}
		asked, right := playRun(b, run, rand.New(rand.NewPCG(uint64(run), 24)))
		if !asked {
			silent++
		}
		if !right {
			wrong++
			if !asked {
				unasked++
				t.Logf("run %d: wrong without a question", run)
			}
		}
	}
	t.Logf("%d runs without a question of %d, %d wrong after truthful answers", silent, runs, wrong)
	if unasked > 0 {
		t.Errorf("%d runs counted wrong without a question", unasked)
	}
	// A test where everything is asked proves nothing.
	if silent < runs/10 {
		t.Errorf("only %d runs without a question", silent)
	}
	if wrong > maxWrongEnds {
		t.Errorf("%d runs end wrong after truthful answers", wrong)
	}
}

// What truthful answers to the questions do not repair: an entry that the lots linked, without a word,
// to another purchase of the same amount, when the row it stood for is then asked without seeing it.
const maxWrongEnds = 14

// playRun plays one run, on an account and days of its own. It answers each question from what the
// screen shows. right says that the books end with the movements of the bank, their number and sum.
func playRun(b ledgertest.Book, run int, r *rand.Rand) (asked, right bool) {
	b.T.Helper()
	start := time.Date(1950, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, 40*run)
	account := b.BankAccount(fmt.Sprintf("Run %d", run), "", 100_000, start.AddDate(0, 0, -10).Format(time.DateOnly))
	var all []ledgertest.Movement
	var entries []ledgertest.Past
	sum := 100_000
	days, amounts := 6+r.IntN(14), 1+r.IntN(2)
	for i := range 2 + r.IntN(14) {
		m := ledgertest.Movement{ID: i, Cents: -500 * (1 + r.IntN(amounts)), Made: start.AddDate(0, 0, r.IntN(days))}
		m.Booked = m.Made.AddDate(0, 0, r.IntN(4))
		all, sum = append(all, m), sum+m.Cents
		if r.IntN(5) > 0 {
			entries = append(entries, ledgertest.Past{Date: m.Made.Format(time.DateOnly), Cents: m.Cents, Label: fmt.Sprint(i)})
		}
	}
	r.Shuffle(len(all), func(i, j int) { all[i], all[j] = all[j], all[i] })
	r.Shuffle(len(entries), func(i, j int) { entries[i], entries[j] = entries[j], entries[i] })
	var files [][]byte
	for from, size := 0, 2+r.IntN(8); from < days+4; from += size {
		first, last := start.AddDate(0, 0, from), start.AddDate(0, 0, from+size-1)
		var rows []ledgertest.Movement
		for _, m := range all {
			if !m.Booked.Before(first) && !m.Booked.After(last) {
				rows = append(rows, m)
			}
		}
		if len(rows) > 0 {
			files = append(files, ledgertest.StatementFile(first, last, rows))
		}
	}
	r.Shuffle(len(files), func(i, j int) { files[i], files[j] = files[j], files[i] })
	if len(entries) > 0 {
		at := 0
		if r.IntN(3) == 0 {
			at = r.IntN(len(files) + 1)
		}
		files = append(files[:at], append([][]byte{ledgertest.HistoryFile(entries)}, files[at:]...)...)
	}

	for _, data := range files {
		bank := data[0] == '<'
		var p imports.Preview
		if bank {
			p = b.PreviewFile(b.Alice, data)
		} else {
			p = b.HistoryPreview(b.Alice, data)
		}
		var in imports.ImportChoices
		for _, a := range p.Accounts {
			in.Accounts = append(in.Accounts, imports.AccountChoice{Key: a.Key, Currency: a.Currency, Account: &account})
		}
		var err error
		p, err = b.Imports.ChooseImport(ctx, b.Alice, in)
		b.Must(err)
		if p.Counts["rejected"] > 0 {
			b.T.Fatalf("run %d: %q", run, ledgertest.Decisions(p))
		}
		// Which movement an operation is: the person knows their own purchases.
		var movementOf map[uuid.UUID]string
		if p.Counts["check"] > 0 {
			movementOf = movements(b, account)
		}
		var answers []imports.RowChoice
		taken := map[uuid.UUID]bool{}
		for _, row := range p.Rows {
			if row.Decision != "check" {
				continue
			}
			asked = true
			own := row.Payee
			if bank {
				own = row.Text[len("BANK "):]
			}
			c := imports.Choice{New: true}
			for _, x := range row.Targets {
				switch {
				case x.Kind == "link" && movementOf[*x.Operation] == own && !taken[*x.Operation]:
					c, taken[*x.Operation] = imports.Choice{Link: x.Operation}, true
				case x.Kind == "same" && bank && x.LineDate != "":
					// Taken by another line: added.
				case x.Kind == "same" && movementOf[*x.Operation] == own:
					c = imports.Choice{Ignore: true}
				}
			}
			answers = append(answers, imports.RowChoice{Position: row.Position, Choice: c})
		}
		if len(answers) > 0 {
			p = b.Choose(b.Alice, answers...)
		}
		b.Commit(b.Alice, p)
	}
	return asked, len(b.OperationsOf(b.Alice, account)) == len(all) && b.Balance(b.Alice, account) == ledgertest.Francs(sum)
}

// movements names the movement of each operation of an account: that of the history entry it was made
// from, else that of its bank line.
func movements(b ledgertest.Book, account uuid.UUID) map[uuid.UUID]string {
	b.T.Helper()
	out := map[uuid.UUID]string{}
	rows, err := b.DB.Super.Query(ctx, `SELECT o.id, CASE WHEN h.operation_id IS NOT NULL THEN p.name ELSE substr(l.text, 6) END
		FROM talent.operation o
		LEFT JOIN talent.history_entry h ON h.operation_id = o.id
		LEFT JOIN talent.payee p ON p.id = o.payee_id
		LEFT JOIN talent.allocation a ON a.operation_id = o.id
		LEFT JOIN talent.bank_line l ON l.id = a.line_id
		WHERE o.account_id = $1`, account)
	b.Must(err)
	var id uuid.UUID
	var name *string
	_, err = pgx.ForEachRow(rows, []any{&id, &name}, func() error {
		if name != nil {
			out[id] = *name
		}
		return nil
	})
	b.Must(err)
	return out
}
