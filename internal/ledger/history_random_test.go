package ledger_test

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"github.com/fjacquet/talent/internal/ledger"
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
// files and rows in any order, the history before, between or after the statements.
func TestHistoryRandomNeverCountsTwiceUnasked(t *testing.T) {
	var b book
	const runs = 200
	silent, wrong := 0, 0
	for run := range runs {
		// Fresh books now and then: what every past run left there makes each look slower.
		if run%20 == 0 {
			b = newBook(t)
		}
		r := rand.New(rand.NewPCG(uint64(run), 24))
		// Each run on an account and days of its own.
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

		asked := false
		for _, data := range files {
			var p ledger.Preview
			if data[0] == '<' {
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
			if p.Counts["check"] > 0 {
				asked = true
				break
			}
			if p.Counts["rejected"] > 0 {
				t.Fatalf("run %d: %q", run, decisions(p))
			}
			b.commit(b.Alice, p)
		}
		if asked {
			b.must(b.DropPreview(ctx, b.Alice))
			continue
		}
		silent++
		ops := b.operationsOf(b.Alice, account)
		if len(ops) != len(all) || b.balance(b.Alice, account) != francs(sum) {
			wrong++
			if wrong <= 5 {
				t.Logf("run %d: %d operations for %d movements, %s for %s", run, len(ops), len(all), b.balance(b.Alice, account), francs(sum))
			}
		}
	}
	t.Logf("%d runs without a question of %d", silent, runs)
	if wrong > 0 {
		t.Errorf("%d runs counted wrong without a question", wrong)
	}
	// A test where everything is asked proves nothing.
	if silent < runs/10 {
		t.Errorf("only %d runs without a question", silent)
	}
}
