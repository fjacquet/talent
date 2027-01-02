package imports_test

import (
	"io/fs"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fjacquet/go-bankfiles/statement"
	"github.com/fjacquet/talent/internal/invest"
	"github.com/fjacquet/talent/internal/ledger/imports"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/securities"
	"github.com/jackc/pgx/v5"
)

// The files of securities, and the accounts of Revolut that paid them, under the folders of STATEMENT_REAL go into one family, the oldest first:
// counts only are printed, never a name or an amount.
//
//	STATEMENT_REAL=/some/folder go test -run TestRealSecuritiesImport -v ./internal/ledger/imports
func TestRealSecuritiesImport(t *testing.T) {
	root := os.Getenv("STATEMENT_REAL")
	if root == "" {
		t.Skip("STATEMENT_REAL is not set")
	}
	type source struct {
		data         []byte
		format, from string
	}
	var files []source
	for _, folder := range filepath.SplitList(root) {
		if err := filepath.WalkDir(folder, func(path string, e fs.DirEntry, err error) error {
			if err != nil || e.IsDir() {
				return err
			}
			data, err := os.ReadFile(path)
			if err != nil {
				return nil
			}
			format, ok := statement.Detect(data[:min(len(data), 4096)])
			if !ok || format != "selma" && !strings.HasPrefix(format, "revolut") {
				return nil
			}
			res, err := statement.Parse(ctx, format, strings.NewReader(string(data)), nil)
			if err != nil {
				return nil
			}
			from := ""
			for _, st := range res.Statements {
				if d := firstDay(st.Rows); from == "" || d < from {
					from = d
				}
			}
			files = append(files, source{data, format, from})
			return nil
		}); err != nil {
			t.Fatal("cannot walk a folder")
		}
	}
	slices.SortStableFunc(files, func(a, b source) int { return strings.Compare(a.from, b.from) })

	b := ledgertest.New(t).At(time.Now().UTC().Format(time.RFC3339))
	counts := map[string]map[string]int{}
	add := func(format, key string, n int) {
		if counts[format] == nil {
			counts[format] = map[string]int{}
		}
		counts[format][key] += n
	}
	check := func(who string) {
		for _, f := range files {
			p, err := b.Imports.PreviewImport(ctx, b.David, imports.ImportFile{Name: "file", Data: f.data})
			b.Must(err)
			p = b.MakeAccounts(b.David, p)
			var answers []imports.RowChoice
			for _, row := range p.Rows {
				if row.Decision == "check" {
					add(f.format, who+"asked "+row.Reason, 1)
					// A doubt is another movement here: the files are the only source.
					answers = append(answers, imports.RowChoice{Position: row.Position, Choice: imports.Choice{New: true}})
				}
				if row.Decision == "rejected" {
					add(f.format, who+"rejected "+row.Reason, 1)
				}
				if row.Decision == "ignored" {
					add(f.format, who+"ignored "+row.Reason, 1)
				}
			}
			if len(answers) > 0 {
				p = b.Choose(b.David, answers...)
			}
			r, err := b.Imports.CommitImport(ctx, b.David, p.Digest, false)
			b.Must(err)
			add(f.format, who+"added", r.Added)
			add(f.format, who+"known", r.Known)
			add(f.format, who+"awaiting", r.Awaiting)
			add(f.format, who+"uncategorised", r.Uncategorised)
		}
	}
	check("")
	check("again ")
	t.Logf("files %d, %v", len(files), counts)

	all := func(sql string) int { return b.RowCount(sql) }
	t.Logf("securities: positions %d, traded %d", all("SELECT count(*) FROM talent.holding WHERE isin IS NOT NULL"),
		all("SELECT count(DISTINCT holding_id) FROM talent.trade t JOIN talent.holding h ON h.id = t.holding_id WHERE h.isin IS NOT NULL AND t.kind IN ('buy', 'sell')"))
	rows, err := b.DB.Super.Query(ctx, `SELECT a.type || ' ' || a.currency || ' ' || coalesce(left(l.text, 24), 'no line'), count(*)
		FROM talent.split s JOIN talent.operation o ON (o.space_id, o.id) = (s.space_id, s.operation_id)
		JOIN talent.account a ON (a.space_id, a.id) = (o.space_id, o.account_id)
		LEFT JOIN talent.allocation x ON (x.space_id, x.operation_id) = (o.space_id, o.id)
		LEFT JOIN talent.bank_line l ON (l.space_id, l.id) = (x.space_id, x.line_id)
		WHERE s.kind = 'transfer' AND (SELECT count(*) FROM talent.split y WHERE y.transfer_id = s.transfer_id) = 1
		  AND (l.text IS NULL OR l.text ~ 'Pocket|Digital Assets|investissement|CASH')
		GROUP BY 1 ORDER BY 1`)
	b.Must(err)
	var kind string
	var n int
	_, err = pgx.ForEachRow(rows, []any{&kind, &n}, func() error { t.Logf("lone sides: %s: %d", kind, n); return nil })
	b.Must(err)
	accounts := b.AccountList(b.David)
	for _, account := range accounts.Accounts {
		if account.Type != "invest" {
			continue
		}
		p, err := b.Securities.Portfolio(ctx, b.David, &account.ID)
		b.Must(err)
		var held, sold, negative, counted int
		for _, x := range p.Positions {
			d, err := b.Securities.HoldingDetail(ctx, b.David, x.ID)
			b.Must(err)
			q, _ := new(big.Rat).SetString(x.Quantity)
			switch {
			case q.Sign() > 0:
				held++
			case slices.ContainsFunc(d.Trades, func(t securities.Trade) bool { return t.Kind == "sell" }):
				sold++
			}
			var days []string
			var list []invest.Trade
			for _, tr := range d.Trades {
				q, _ := new(big.Rat).SetString(tr.Quantity)
				list = append(list, invest.Trade{Day: string(tr.Day), Kind: tr.Kind, Quantity: q})
				days = append(days, string(tr.Day))
			}
			slices.Sort(days)
			for _, q := range invest.Quantities(list, days) {
				if q.Sign() < 0 {
					negative++
				}
			}
			counted++
		}
		t.Logf("an account: positions %d, held %d, sold entirely %d, days negative %d, cash below zero %v, zero %v", counted, held, sold,
			negative, strings.HasPrefix(account.Balance.String(), "-"), account.Balance.IsZero())
	}
}
