package ledger_test

import (
	"slices"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/imports"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/securities"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/store"
)

// Alice holds the accounts, Bruno edits the joint one only: each is told what they may settle, and
// each number is that of the screen it opens.
func TestTodo(t *testing.T) {
	b := ledgertest.New(t).At("2026-03-15T10:00:00Z")
	// A file feeds the joint account and another the private one, both of January; the eight months before had some too.
	b.Exec(b.Alice, "UPDATE account_private SET iban = $2 WHERE account_id = $1", b.Joint, ledgertest.IbanJoint)
	b.Exec(b.Alice, "UPDATE account_private SET iban = $2 WHERE account_id = $1", b.Private, ledgertest.IbanOther)
	for _, iban := range []string{ledgertest.IbanJoint, ledgertest.IbanOther} {
		b.Load(b.Alice, ledgertest.Camt(iban, 100_000, 1, 31, []ledgertest.BankEntry{{Day: 5, Cents: -1200, Ref: "R1", Info: "PMT CARTE SHOP"}}))
	}
	b.Exec(b.Alice, `INSERT INTO bank_line (space_id, id, account_id, import_id, currency, amount, booked_on, text, fingerprint)
		SELECT space_id, uuidv7(), account_id, import_id, currency, amount, booked_on - n * interval '1 month', text, 'ref:1:before' || n
		FROM bank_line, generate_series(1, 8) n`)
	// Lines of the file that no operation takes.
	b.Exec(b.Alice, "DELETE FROM allocation")

	day := func(account uuid.UUID, on, amount string, change ...func(*entries.SplitInput)) uuid.UUID {
		b.T.Helper()
		in := b.Spend(account, amount)
		in.OperatedOn = ledgertest.Date(on)
		in.Splits = []entries.SplitInput{{Amount: in.Amount}}
		for _, c := range change {
			c(&in.Splits[0])
		}
		return b.Create(b.Alice, in).ID
	}
	day(b.Joint, "2025-03-15", "-1.00") // twelve months ago to the day
	day(b.Joint, "2025-03-14", "-2.00") // older
	day(b.Joint, "2026-03-01", "-3.00", func(s *entries.SplitInput) { s.Excluded = true })
	day(b.Private, "2026-03-01", "-4.00")
	// What there is to check in February.
	filed := func(s *entries.SplitInput) { s.Category = &b.Food }
	day(b.Joint, "2026-02-10", "-1.00", filed)
	day(b.Private, "2026-02-10", "-1.00", filed)
	saved := day(b.Savings, "2026-02-10", "-1.00", filed)
	// Planned ahead, then past: late. One of today is not.
	before := b.At("2026-02-01T10:00:00Z")
	for account, on := range map[uuid.UUID]string{b.Joint: "2026-03-14", b.Private: "2026-03-01"} {
		in := before.Spend(account, "-5.00")
		in.OperatedOn = ledgertest.Date(on)
		before.Create(b.Alice, in)
	}
	in := before.Spend(b.Joint, "-6.00")
	in.OperatedOn = ledgertest.Date("2026-03-15")
	before.Create(b.Alice, in)

	of := func(who store.Who) ledger.Todo {
		b.T.Helper()
		out, err := b.Todo(ctx, who)
		b.Must(err)
		return out
	}
	for name, c := range map[string]struct {
		who      store.Who
		accounts []uuid.UUID
	}{
		"holder": {b.Alice, []uuid.UUID{b.Joint, b.Private}},
		"editor": {b.Bruno, []uuid.UUID{b.Joint}},
		"reader": {b.Chloe, nil},
	} {
		t.Run(name, func(t *testing.T) {
			b := b
			b.T = t
			got := of(c.who)
			sorted := func(ids []uuid.UUID) []uuid.UUID {
				slices.SortFunc(ids, uuid.UUID.Compare)
				return ids
			}
			var imports, statements, lines []uuid.UUID
			for _, x := range got.Imports {
				imports = append(imports, x.Account)
			}
			for _, x := range got.Statements {
				statements = append(statements, x.Account)
				if x.Month != "2026-02" {
					t.Errorf("month = %s", x.Month)
				}
			}
			for _, x := range got.Lines {
				lines = append(lines, x.Account)
				list, err := b.Entries.BankLines(ctx, c.who, x.Account)
				b.Must(err)
				if x.Count != len(list) || x.Count == 0 {
					t.Errorf("%d lines said, %d on the page", x.Count, len(list))
				}
			}
			for what, ids := range map[string][]uuid.UUID{"imports": imports, "statements": statements, "lines": lines} {
				if !slices.Equal(sorted(ids), sorted(slices.Clone(c.accounts))) {
					t.Errorf("%s of %v, want %v", what, ids, c.accounts)
				}
			}
			if c.accounts == nil {
				if got.Uncategorised.Count != 0 || len(got.Late) != 0 {
					t.Errorf("a reader is told %+v", got)
				}
				return
			}
			list := func(f entries.ListFilter) entries.Page {
				page, err := b.Entries.ListOperations(ctx, c.who, f)
				b.Must(err)
				return page
			}
			u := got.Uncategorised
			page := list(entries.ListFilter{Only: "uncategorised", State: "posted", From: u.From, Among: u.Accounts})
			// The two of the file, the old one of the joint account, and Alice's own.
			want := map[int]int{1: 2, 2: 4}[len(c.accounts)]
			if u.From != "2025-03-15" || u.Count != page.Count || u.Count != want {
				t.Errorf("uncategorised from %s: %d said, %d listed, want %d", u.From, u.Count, page.Count, want)
			}
			late := list(entries.ListFilter{State: "planned", To: "2026-03-14", Among: u.Accounts})
			if len(got.Late) != late.Count || late.Count != len(c.accounts) {
				t.Errorf("late: %d said, %d listed", len(got.Late), late.Count)
			}
		})
	}
	// An account checked once is asked for the last whole month in which it moved, until that is validated.
	savings := func() (n int) {
		for _, x := range of(b.Alice).Statements {
			if x.Account == b.Savings {
				n++
			}
		}
		return n
	}
	for i, to := range []string{"2026-01-31", "2026-02-10"} {
		v, err := b.Entries.OpenStatement(ctx, b.Alice, b.Savings, entries.StatementInput{To: to, Closing: ledgertest.Amount("CHF", []string{"2000.00", "1999.00"}[i])})
		b.Must(err)
		if i == 1 {
			_, err = b.Entries.Tick(ctx, b.Alice, v.ID, []uuid.UUID{saved}, true)
			b.Must(err)
		}
		_, err = b.Entries.CloseStatement(ctx, b.Alice, v.ID)
		b.Must(err)
		if want := 1 - i; savings() != want {
			t.Errorf("validated to %s: %d asked", to, savings())
		}
		// Once an account of securities, it is asked no more, validated statements or not.
		b.SetType(b.Savings, "invest")
		if savings() != 0 {
			t.Errorf("an account of securities is asked after %s", to)
		}
		b.SetType(b.Savings, "current")
	}
}

// A file of securities may hold movements without money, which no bank line says: their day counts
// like that of a line. What is entered by hand does not.
func TestTodoImportedMovements(t *testing.T) {
	b := ledgertest.New(t).At("2026-04-15T10:00:00Z")
	// One in each of the eight months before.
	rewards := ""
	for _, month := range []string{"mai", "juin", "juil.", "août", "sept.", "oct.", "nov.", "déc."} {
		rewards += `BTC,Récompense de staking,"0,000000000000000001",,,,"20 ` + month + ` 2025, 10:00:00"` + "\n"
	}
	first := b.MakeAccounts(b.Alice, b.PreviewFile(b.Alice, []byte(ledgertest.CoinHead+
		`BTC,Achat,"0,002","50 000,00 CHF","100,00 CHF","1,00 CHF","5 janv. 2026, 10:00:00"`+"\n"+rewards+
		`BTC,Récompense de staking,"0,000000000000000001",,,,"20 janv. 2026, 10:00:00"`+"\n")))
	// Its bank line is not there: added all the same.
	b.Commit(b.Alice, b.Choose(b.Alice, imports.RowChoice{Position: first.Rows[0].Position, Choice: imports.Choice{New: true}}))
	account := *first.Accounts[0].Account
	last := func(want terms.Date) {
		t.Helper()
		out, err := b.Todo(ctx, b.Alice)
		b.Must(err)
		if len(out.Imports) != 1 || out.Imports[0].Account != account || out.Imports[0].Last != want {
			t.Errorf("imports = %+v, want %s", out.Imports, want)
		}
	}
	last("2026-01-20")
	// Another member who may write it is told the same, from a file that also wrote operations.
	b.Must(b.Accounts.SetAccess(ctx, b.Alice, account, b.Bruno.User, terms.LevelEdit))
	theirs, err := b.Todo(ctx, b.Bruno)
	b.Must(err)
	if len(theirs.Imports) != 1 || theirs.Imports[0].Last != "2026-01-20" {
		t.Errorf("another member: %+v", theirs.Imports)
	}
	// A later export of the same history: only a reward is new in it.
	p := b.PreviewFile(b.Alice, []byte(ledgertest.CoinHead+
		`BTC,Achat,"0,002","50 000,00 CHF","100,00 CHF","1,00 CHF","5 janv. 2026, 10:00:00"`+"\n"+
		`BTC,Récompense de staking,"0,000000000000000002",,,,"10 févr. 2026, 10:00:00"`+"\n"))
	if p.Accounts[0].Account == nil {
		p, err = b.Imports.ChooseImport(ctx, b.Alice, imports.ImportChoices{Accounts: []imports.AccountChoice{
			{Key: p.Accounts[0].Key, Currency: p.Accounts[0].Currency, Account: &account}}})
		b.Must(err)
	}
	b.Commit(b.Alice, p)
	last("2026-02-10")
	var holding uuid.UUID
	b.Must(b.DB.Super.QueryRow(ctx, "SELECT id FROM talent.holding WHERE account_id = $1", account).Scan(&holding))
	_, err = b.Securities.CreateTrade(ctx, b.Alice, securities.TradeInput{ID: uuid.NewV7(), Holding: holding, Day: "2026-03-01",
		Kind: "reward", Quantity: "1"})
	b.Must(err)
	last("2026-02-10")
}
