package ledger_test

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/jackc/pgx/v5"
)

// statementFile writes the camt.053 statement of the days first to last, with rows in the order given.
func statementFile(first, last time.Time, rows []movement) []byte {
	body := ""
	for _, m := range rows {
		sign, cents := "CRDT", m.cents
		if cents < 0 {
			sign, cents = "DBIT", -cents
		}
		body += fmt.Sprintf(`<Ntry><Amt Ccy="CHF">%s</Amt><CdtDbtInd>%s</CdtDbtInd><Sts>BOOK</Sts><BookgDt><Dt>%s</Dt></BookgDt>`+
			`<AcctSvcrRef>M%d</AcctSvcrRef><AddtlNtryInf>BANK %d</AddtlNtryInf></Ntry>`, francs(cents), sign, m.booked.Format(time.DateOnly), m.id, m.id)
	}
	return []byte(fmt.Sprintf(`<?xml version="1.0"?><Document xmlns="urn:iso:std:iso:20022:tech:xsd:camt.053.001.04"><BkToCstmrStmt><Stmt>`+
		`<FrToDt><FrDtTm>%sT00:00:00</FrDtTm><ToDtTm>%sT23:59:59</ToDtTm></FrToDt>`+
		`<Acct><Id><IBAN>%s</IBAN></Id><Ccy>CHF</Ccy></Acct>%s</Stmt></BkToCstmrStmt></Document>`,
		first.Format(time.DateOnly), last.Format(time.DateOnly), ibanJoint, body))
}

type movement struct {
	id, cents    int
	made, booked time.Time
}

// Either the books hold the movements of the bank, their number and their sum, or a question was asked:
// repeated amounts, a bank that books up to three days later, movements the history does not know,
// files and rows in any order, the history before, between or after the statements. Every question is
// then answered from what the screen shows, to the last file: how many runs still end wrong is bounded.
func TestHistoryRandomNeverCountsTwiceUnasked(t *testing.T) {
	var b book
	const runs = 100
	silent, unasked, wrong := 0, 0, 0
	for run := range runs {
		// Fresh books now and then: what every past run left there makes each look slower.
		if run%10 == 0 {
			b = newBook(t)
		}
		asked, right := b.playRun(run, rand.New(rand.NewPCG(uint64(run), 24)))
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
func (b book) playRun(run int, r *rand.Rand) (asked, right bool) {
	b.t.Helper()
	start := time.Date(1950, 1, 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, 40*run)
	account := b.bankAccount(fmt.Sprintf("Run %d", run), "", 100_000, start.AddDate(0, 0, -10).Format(time.DateOnly))
	var all []movement
	var entries []past
	sum := 100_000
	days, amounts := 6+r.IntN(14), 1+r.IntN(2)
	for i := range 2 + r.IntN(14) {
		m := movement{id: i, cents: -500 * (1 + r.IntN(amounts)), made: start.AddDate(0, 0, r.IntN(days))}
		m.booked = m.made.AddDate(0, 0, r.IntN(4))
		all, sum = append(all, m), sum+m.cents
		if r.IntN(5) > 0 {
			entries = append(entries, past{date: m.made.Format(time.DateOnly), cents: m.cents, label: fmt.Sprint(i)})
		}
	}
	r.Shuffle(len(all), func(i, j int) { all[i], all[j] = all[j], all[i] })
	r.Shuffle(len(entries), func(i, j int) { entries[i], entries[j] = entries[j], entries[i] })
	var files [][]byte
	for from, size := 0, 2+r.IntN(8); from < days+4; from += size {
		first, last := start.AddDate(0, 0, from), start.AddDate(0, 0, from+size-1)
		var rows []movement
		for _, m := range all {
			if !m.booked.Before(first) && !m.booked.After(last) {
				rows = append(rows, m)
			}
		}
		if len(rows) > 0 {
			files = append(files, statementFile(first, last, rows))
		}
	}
	r.Shuffle(len(files), func(i, j int) { files[i], files[j] = files[j], files[i] })
	if len(entries) > 0 {
		at := 0
		if r.IntN(3) == 0 {
			at = r.IntN(len(files) + 1)
		}
		files = append(files[:at], append([][]byte{history(entries)}, files[at:]...)...)
	}

	for _, data := range files {
		bank := data[0] == '<'
		var p ledger.Preview
		if bank {
			p = b.preview(b.Alice, data)
		} else {
			p = b.historyPreview(b.Alice, data)
		}
		var in ledger.ImportChoices
		for _, a := range p.Accounts {
			in.Accounts = append(in.Accounts, ledger.AccountChoice{Key: a.Key, Currency: a.Currency, Account: &account})
		}
		var err error
		p, err = b.ChooseImport(ctx, b.Alice, in)
		b.must(err)
		if p.Counts["rejected"] > 0 {
			b.t.Fatalf("run %d: %q", run, decisions(p))
		}
		// Which movement an operation is: the person knows their own purchases.
		var movementOf map[uuid.UUID]string
		if p.Counts["check"] > 0 {
			movementOf = b.movements(account)
		}
		var answers []ledger.RowChoice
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
			c := ledger.Choice{New: true}
			for _, x := range row.Targets {
				switch {
				case x.Kind == "link" && movementOf[*x.Operation] == own && !taken[*x.Operation]:
					c, taken[*x.Operation] = ledger.Choice{Link: x.Operation}, true
				case x.Kind == "same" && bank && x.LineDate != "":
					// Taken by another line: added.
				case x.Kind == "same" && movementOf[*x.Operation] == own:
					c = ledger.Choice{Ignore: true}
				}
			}
			answers = append(answers, ledger.RowChoice{Position: row.Position, Choice: c})
		}
		if len(answers) > 0 {
			p = b.choose(b.Alice, answers...)
		}
		b.commit(b.Alice, p)
	}
	return asked, len(b.operationsOf(b.Alice, account)) == len(all) && b.balance(b.Alice, account) == francs(sum)
}

// movements names the movement of each operation of an account: that of the history entry it was made
// from, else that of its bank line.
func (b book) movements(account uuid.UUID) map[uuid.UUID]string {
	b.t.Helper()
	out := map[uuid.UUID]string{}
	rows, err := b.db.Super.Query(ctx, `SELECT o.id, CASE WHEN h.operation_id IS NOT NULL THEN p.name ELSE substr(l.text, 6) END
		FROM talent.operation o
		LEFT JOIN talent.history_entry h ON h.operation_id = o.id
		LEFT JOIN talent.payee p ON p.id = o.payee_id
		LEFT JOIN talent.allocation a ON a.operation_id = o.id
		LEFT JOIN talent.bank_line l ON l.id = a.line_id
		WHERE o.account_id = $1`, account)
	b.must(err)
	var id uuid.UUID
	var name *string
	_, err = pgx.ForEachRow(rows, []any{&id, &name}, func() error {
		if name != nil {
			out[id] = *name
		}
		return nil
	})
	b.must(err)
	return out
}
