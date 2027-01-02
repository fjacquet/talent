package httpapi

// What the access matrix runs on: the people, their accounts, and what each answer is checked against.

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"math/big"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/budgets"
	"github.com/fjacquet/talent/internal/ledger/claims"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/imports"
	"github.com/fjacquet/talent/internal/ledger/loans"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/plan"
	"github.com/fjacquet/talent/internal/ledger/reports"
	"github.com/fjacquet/talent/internal/ledger/securities"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/quotes"
	"github.com/fjacquet/talent/internal/testdb"
	"github.com/go-webauthn/webauthn/webauthn"
	"github.com/jackc/pgx/v5"
)

// secret is what one account of the first space holds, each with a text found nowhere else.
type secret struct {
	id, name, currency, iban, note, payee, opening, amount, balance string
	closed                                                          bool
	// logo is that of the account: who sees the account may know it.
	logo   string
	levels [people]int
	// more texts that who does not read the account must never get.
	more []string
}

type stage struct {
	*world
	clients [people]*client
	values  map[string]string
	spaces  [people]string
	secrets []secret
	// otherAccount is David's, in his own space.
	otherAccount string
	// names of the first space and of its people, which no outsider may read.
	names  []string
	member [people]string
}

// noQuotes is a source that finds nothing: nothing leaves a test.
type noQuotes struct{}

func (noQuotes) Search(context.Context, string) ([]string, error) { return nil, nil }

func (noQuotes) History(context.Context, string, time.Time) (quotes.History, error) {
	return quotes.History{}, quotes.ErrFailed
}

func newStage(t *testing.T, skipChecks bool) *stage {
	t.Helper()
	w := newWorld(t)
	w.ledger.SetSkipAccessChecks(skipChecks)
	w.ledger.Securities.Quotes = noQuotes{}
	f := testdb.Seed(t, w.db)
	ctx := context.Background()
	space := f.Alice.Space
	super := func(sql string, args ...any) {
		t.Helper()
		if _, err := w.db.Super.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	dana, erin, frank, gina := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	for _, m := range []struct {
		id         uuid.UUID
		name, role string
	}{{dana, "Dana", "member"}, {erin, "Erin", "member"}, {frank, "Frank", "admin"}, {gina, "Gina", "member"}} {
		super("INSERT INTO talent.app_user (id, name) VALUES ($1, $2)", m.id, m.name)
		super("INSERT INTO talent.membership (space_id, user_id, role) VALUES ($1, $2, $3)", space, m.id, m.role)
	}

	s := &stage{world: w, otherAccount: f.Other.String()}
	empty, closed, loanID := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	err := w.db.App.Write(ctx, f.Alice, func(tx pgx.Tx) error {
		exec := func(sql string, args ...any) {
			t.Helper()
			if _, err := tx.Exec(ctx, sql, args...); err != nil {
				t.Fatal(err)
			}
		}
		for _, id := range []uuid.UUID{empty, closed} {
			exec("SELECT create_account($1, 'Spare', 'current', 'CHF', NULL, NULL, 0, '2026-01-01')", id)
			for user, level := range map[uuid.UUID]int{f.Bruno.User: 3, f.Chloe.User: 2} {
				exec("INSERT INTO account_access (space_id, account_id, user_id, level) VALUES ($1, $2, $3, $4)", space, id, user, level)
			}
		}
		// A loan shared like the spare accounts.
		exec("SELECT create_account($1, 'Loan', 'loan', 'CHF', NULL, NULL, -1000, '2026-01-01')", loanID)
		for user, level := range map[uuid.UUID]int{f.Bruno.User: 3, f.Chloe.User: 2} {
			exec("INSERT INTO account_access (space_id, account_id, user_id, level) VALUES ($1, $2, $3, $4)", space, loanID, user, level)
		}
		for _, id := range []uuid.UUID{f.Joint, empty, closed, loanID} {
			exec("INSERT INTO account_access (space_id, account_id, user_id, level) VALUES ($1, $2, $3, 1)", space, id, dana)
		}
		// Gina read the joint account before she was removed.
		exec("INSERT INTO account_access (space_id, account_id, user_id, level) VALUES ($1, $2, $3, 2)", space, f.Joint, gina)
		exec("UPDATE account SET closed_at = now() WHERE id = $1", closed)

		// What a person must not see has its own text, balances included: no two sums are alike.
		onlyAlice := [people]int{holder: 4}
		for i, a := range []struct {
			id                                      uuid.UUID
			currency, iban, opening, amount, result string
			levels                                  [people]int
		}{
			{f.Private, "CHF", "CH9300762011623852957", "71000.13", "-41.57", "70958.56", onlyAlice},
			{f.Joint, "CHF", "DE89370400440532013000", "82000.13", "-42.57", "82004.75", [people]int{4, 3, 2, 1}},
			{f.Savings, "CHF", "GB82WEST12345698765432", "93000.13", "-43.57", "92956.56", [people]int{4, 1}},
			{f.Euros, "EUR", "FR1420041010050500013M02606", "64000.13", "-61.77", "63938.36", onlyAlice},
			{f.Dollars, "USD", "IT60X0542811101000000123456", "55000.13", "", "55000.13", onlyAlice},
		} {
			n := string(rune('1' + i))
			x := secret{id: a.id.String(), name: "Hidden-name-" + n, currency: a.currency, iban: a.iban, note: "hidden-note-" + n,
				opening: a.opening, amount: a.amount, balance: a.result, levels: a.levels}
			exec("UPDATE account SET name = $2 WHERE id = $1", a.id, x.name)
			exec("UPDATE account_private SET iban = $2, note = $3, opening_balance = $4::text::numeric WHERE account_id = $1", a.id, x.iban, x.note, x.opening)
			if x.amount != "" {
				x.payee = "Hidden-payee-" + n
			}
			s.secrets = append(s.secrets, x)
		}
		for _, spare := range []struct {
			id     uuid.UUID
			closed bool
		}{{empty, false}, {closed, true}} {
			s.secrets = append(s.secrets, secret{id: spare.id.String(), currency: "CHF", balance: "0.00", closed: spare.closed,
				levels: [people]int{4, 3, 2, 1}})
		}
		s.secrets = append(s.secrets, secret{id: loanID.String(), currency: "CHF", balance: "-1000.00", levels: [people]int{4, 3, 2, 1}})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// A position on the private account and one on the shared one, which are accounts of securities, and an
	// empty one. No money: the balances stay. Before the operations, which stay the last that Alice can undo.
	super("UPDATE talent.account SET type = 'invest' WHERE id IN ($1, $2)", f.Private, f.Joint)
	holding := func(account uuid.UUID, name, symbol string) string {
		t.Helper()
		h, err := w.ledger.Securities.CreateHolding(ctx, f.Alice, securities.Holding{ID: uuid.NewV7(), Account: account, Name: name,
			Symbol: symbol, Nature: "security", Currency: "CHF"})
		if err != nil {
			t.Fatal(err)
		}
		return h.ID.String()
	}
	held := func(id string) string {
		t.Helper()
		cost, err := money.Parse("5.00", "CHF")
		if err != nil {
			t.Fatal(err)
		}
		out, err := w.ledger.Securities.CreateTrade(ctx, f.Alice, securities.TradeInput{ID: uuid.NewV7(), Holding: uuid.MustParse(id),
			Day: "2026-02-01", Kind: "in", Quantity: "3", Amount: &cost})
		if err != nil {
			t.Fatal(err)
		}
		return out.Trades[0].ID.String()
	}
	privateHolding, jointHolding := holding(f.Private, "Hidden-holding-1", "HID1"), holding(f.Joint, "Hidden-holding-2", "HID2")
	emptyHolding := holding(f.Joint, "Hidden-holding-3", "HID3")
	privateTrade, jointTrade := held(privateHolding), held(jointHolding)
	// A price to remove, on the empty position: it values nothing.
	if err := w.ledger.Securities.SetPrice(ctx, f.Alice, uuid.MustParse(emptyHolding), "2026-02-02", "2"); err != nil {
		t.Fatal(err)
	}
	s.secrets[0].more = append(s.secrets[0].more, "Hidden-holding-1", "HID1", privateHolding, privateTrade)
	s.secrets[1].more = append(s.secrets[1].more, "Hidden-holding-2", "HID2", jointHolding, jointTrade, "Hidden-holding-3", emptyHolding)
	// Through the service, so that they have a history. Private last: the next that Alice can undo.
	ops := map[string]string{}
	day := terms.Date("2026-02-01")
	// An exchange from an account of Alice alone to the shared one: 60.44 EUR and 1.33 of fee leave.
	transfer, out, in := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	chf := func(a string) money.Money {
		t.Helper()
		m, err := money.Parse(a, "CHF")
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	sent, err1 := money.Parse("61.77", "EUR")
	fee, err2 := money.Parse("1.33", "EUR")
	if err1 != nil || err2 != nil {
		t.Fatal(err1, err2)
	}
	if _, err := w.ledger.Entries.CreateTransfer(ctx, f.Alice, entries.TransferInput{ID: transfer, OutID: out, InID: in,
		From: f.Euros, To: f.Joint, Sent: sent, Received: chf("58.19"), Fee: &fee, Date: day, Note: "hidden-note-created"}); err != nil {
		t.Fatal(err)
	}
	note, payee := "hidden-note-transfer", "Hidden-payee-4"
	if _, err := w.ledger.Entries.UpdateOperation(ctx, f.Alice, out, 1, entries.OperationPatch{Note: &note, Payee: &payee}); err != nil {
		t.Fatal(err)
	}
	s.secrets[3].payee = payee
	// The rate is 58.19 / 60.44.
	// As amounts are written, not as the seconds of a time may be.
	s.secrets[3].more = []string{out.String(), note, "hidden-note-created", `"60.44`, "-60.44", `"1.33`, "-1.33", `"0.96277`}
	// Series on the private account, on the shared one and from one to the other, too far ahead to write
	// anything. Made before the operations, so that the next action that Alice can undo stays an operation.
	series := map[string]string{}
	for _, x := range []struct {
		name     string
		from     uuid.UUID
		to       *uuid.UUID
		template plan.Template
	}{
		{"privateSeries", f.Private, nil, plan.Template{Amount: chf("-17.31"), Payee: "Hidden-series-private"}},
		{"jointSeries", f.Joint, nil, plan.Template{Amount: chf("-18.31"), Payee: "Hidden-series-joint"}},
		{"transferSeries", f.Private, &f.Joint, plan.Template{Amount: chf("19.31"), Received: ptr(chf("19.31")), Note: "hidden-note-series"}},
	} {
		id := uuid.NewV7()
		series[x.name] = id.String()
		if _, err := w.ledger.Plan.CreateSchedule(ctx, f.Alice, plan.ScheduleInput{ID: id, Account: x.from, To: x.to,
			Template: x.template, Rule: plan.Rule{Every: 1, Unit: "month", Start: "2100-01-01"}}); err != nil {
			t.Fatal(err)
		}
	}
	s.secrets[0].more = append(s.secrets[0].more, series["privateSeries"], series["transferSeries"], "hidden-note-series", `"19.31`, "-19.31")
	s.secrets[1].more = append(s.secrets[1].more, "Hidden-series-joint", series["jointSeries"])
	s.secrets[0].more = append(s.secrets[0].more, "Hidden-series-private", "-17.31")
	// A claim on the shared account, paid from the private one, which only Alice may learn of; and one on the
	// private account. {jointRefund} is money on the shared account.
	jointSpent, jointRefund, hiddenRefund, privateSpent := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	// The balances stay what the secrets say.
	for _, x := range []struct {
		id, account uuid.UUID
		amount      string
	}{{jointSpent, f.Joint, "-5.00"}, {jointRefund, f.Joint, "5.00"}, {hiddenRefund, f.Private, "2.00"},
		{privateSpent, f.Private, "-2.00"}} {
		if _, err := w.ledger.Entries.CreateOperation(ctx, f.Alice, entries.OperationInput{ID: x.id, Account: x.account,
			Amount: chf(x.amount), OperatedOn: &day}); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.ledger.Claims.SetClaim(ctx, f.Alice, jointSpent, claims.ClaimInput{Amount: chf("5.00")}); err != nil {
		t.Fatal(err)
	}
	if err := w.ledger.Claims.SetRefund(ctx, f.Alice, hiddenRefund,
		[]claims.ClaimLink{{Operation: jointSpent, Amount: chf("2.00")}}); err != nil {
		t.Fatal(err)
	}
	// Paid from the private account, which only Alice may learn of.
	if err := w.ledger.Loans.SetLoan(ctx, f.Alice, loanID, loans.LoanInput{Kind: "fixed", Every: 1, FirstOn: "2026-02-01", Count: 10,
		Insurance: chf("0.00"), Rates: []loans.LoanRate{{From: "2026-01-01", Rate: "1.5"}}, Paying: entries.Set(&f.Private)}); err != nil {
		t.Fatal(err)
	}
	for _, i := range []int{1, 2, 0} {
		x := s.secrets[i]
		m, err := money.Parse(x.amount, "CHF")
		if err != nil {
			t.Fatal(err)
		}
		id := uuid.NewV7()
		ops[x.id] = id.String()
		_, err = w.ledger.Entries.CreateOperation(ctx, f.Alice, entries.OperationInput{ID: id, Account: uuid.MustParse(x.id), Amount: m,
			OperatedOn: &day, Payee: x.payee, Splits: []entries.SplitInput{{Category: &f.Food, Amount: m}}})
		if err != nil {
			t.Fatal(err)
		}
	}
	// Those three taught the family their payee, private account or not (TestEntriesTeach). Forgotten here,
	// so that the leaks still say that no answer gives the payee of an operation.
	var forgotten int
	if err := w.db.Super.QueryRow(ctx, `WITH gone AS (DELETE FROM talent.known_label WHERE written LIKE 'Hidden-payee-%' RETURNING 1)
		SELECT count(*) FROM gone`).Scan(&forgotten); err != nil || forgotten != 3 {
		t.Fatalf("payees taught: %d %v", forgotten, err)
	}
	// A budget on the shared account, shared with those who read it, one on the private one, and a goal.
	budgetOf := func(name string, account uuid.UUID) (uuid.UUID, string) {
		t.Helper()
		id, err := w.ledger.Budgets.CreateBudget(ctx, f.Alice, budgets.BudgetInput{Name: name, Currency: "CHF", Accounts: []uuid.UUID{account},
			Lines: []budgets.LineInput{{Category: &f.Food, Side: "spent", Amount: chf("500.00"), Every: 1, Unit: "month", Starts: "2026-01-01"}}})
		if err != nil {
			t.Fatal(err)
		}
		var line string
		if err := w.db.Super.QueryRow(ctx, "SELECT id::text FROM talent.budget_line WHERE budget_id = $1", id).Scan(&line); err != nil {
			t.Fatal(err)
		}
		return id, line
	}
	budget, budgetLine := budgetOf("Hidden-budget", f.Joint)
	privateBudget, _ := budgetOf("Hidden-budget-private", f.Private)
	if err := w.ledger.Budgets.ShareBudget(ctx, f.Alice, budget, []uuid.UUID{f.Bruno.User, f.Chloe.User}); err != nil {
		t.Fatal(err)
	}
	// The goal is a provision, paid once: its gestures have something to do, and to take back.
	aside, due, every := chf("322.09"), terms.Date("2027-01-31"), 12
	goal, err := w.ledger.Budgets.SetGoal(ctx, f.Alice, uuid.Nil(), budgets.GoalInput{Name: "Hidden-goal", Account: f.Joint, Target: chf("90000.00"),
		SetAside: entries.Set(&aside), Due: &due, Every: entries.Set(&every)})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.ledger.Budgets.PayProvision(ctx, f.Alice, goal, budgets.Payment{Version: 1, Amount: chf("1.00")}); err != nil {
		t.Fatal(err)
	}
	// The project is known to the family; what the private account spent on it is not.
	project, err := w.ledger.Entries.CreateProject(ctx, f.Alice, entries.ProjectInput{Name: "Hidden-space project", Amount: chf("70000.00")})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.ledger.Names.SetKnownLabel(ctx, f.Alice, names.KnownLabel{Kind: "name", Sense: "expense", Label: "kept shop", Category: f.Food}); err != nil {
		t.Fatal(err)
	}
	// An alias is known to the family; which payees it takes is not.
	alias, err := w.ledger.Names.CreateAlias(ctx, f.Alice, names.AliasInput{Name: "Family alias", Starts: []string{"hidden payee"}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.db.Super.Exec(ctx, "UPDATE talent.operation SET project_id = $1 WHERE id = ANY($2::uuid[])", project,
		[]string{ops[f.Joint.String()], ops[f.Private.String()]}); err != nil {
		t.Fatal(err)
	}
	back := 0
	saved, err := w.ledger.Reports.SaveReport(ctx, f.Alice, reports.ReportSettings{Name: "Hidden-report", Period: "month", Back: &back,
		Side: "spent", By: "category", Accounts: &[]uuid.UUID{f.Joint, f.Private}})
	if err != nil {
		t.Fatal(err)
	}
	s.secrets[1].more = append(s.secrets[1].more, "Hidden-report", saved.String())
	s.secrets[1].more = append(s.secrets[1].more, "Hidden-budget\"", budget.String(), goal.String(), "321.09")
	s.secrets[0].more = append(s.secrets[0].more, "Hidden-budget-private", privateBudget.String())
	rule, err := w.ledger.Imports.SaveImportRule(ctx, f.Alice, uuid.Nil(), imports.ImportRule{Text: "Hidden-rule", Sense: "expense",
		Account: &f.Private, Payee: "Hidden-ruled"}, false)
	if err != nil {
		t.Fatal(err)
	}
	s.secrets[1].more = append(s.secrets[1].more, "Hidden-rule", "Hidden-ruled", rule.Rule.ID.String())
	// Logos last, so that the suggestions and lists of the matrix hold their ids.
	payeeOf := func(op string) (id string) {
		t.Helper()
		if err := w.db.Super.QueryRow(ctx, "SELECT payee_id::text FROM talent.operation WHERE id = $1", op).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	privatePayee, sharedPayee := payeeOf(ops[f.Private.String()]), payeeOf(ops[f.Joint.String()])
	setLogo := func(of entries.LogoOf, id string) string {
		t.Helper()
		logo, err := w.ledger.Entries.SetLogo(ctx, f.Alice, of, uuid.MustParse(id), "", []byte("\x89PNG"))
		if err != nil {
			t.Fatal(err)
		}
		return logo.String()
	}
	privateLogo, jointLogo := setLogo(entries.AccountLogo, f.Private.String()), setLogo(entries.AccountLogo, f.Joint.String())
	payeeLogo, sharedLogo := setLogo(entries.PayeeLogo, privatePayee), setLogo(entries.PayeeLogo, sharedPayee)
	// secrets[0] is the private account, secrets[1] the shared one.
	s.secrets[0].logo, s.secrets[1].logo = privateLogo, jointLogo
	s.secrets[0].more = append(s.secrets[0].more, payeeLogo)
	var actionRef string
	if err := w.db.Super.QueryRow(ctx, "SELECT action_ref::text FROM talent.change_log WHERE object = 'operation' ORDER BY seq DESC LIMIT 1").Scan(&actionRef); err != nil {
		t.Fatal(err)
	}
	// An import of Alice, then her preview. The first only holds a row of nothing, so that it leaves the
	// books, their history and her next undo as they are.
	preview := func(name, amount string) imports.Preview {
		t.Helper()
		p, err := w.ledger.Imports.PreviewImport(ctx, f.Alice, imports.ImportFile{Name: name,
			Data: camtFile(s.secrets[0].iban, "2026-02-05", amount, "Hidden-text")})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	done, err := w.ledger.Imports.CommitImport(ctx, f.Alice, preview("Hidden-import", "0.00").Digest, false)
	if err != nil {
		t.Fatal(err)
	}
	pending := preview("Hidden-preview", "-3.00")
	s.secrets[0].more = append(s.secrets[0].more, "Hidden-import", "Hidden-preview", "Hidden-text", done.ID.String(), pending.ID.String())
	open := func(account uuid.UUID, to, closing string) entries.StatementView {
		t.Helper()
		v, err := w.ledger.Entries.OpenStatement(ctx, f.Alice, account, entries.StatementInput{To: to, Closing: chf(closing)})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	validate := func(account uuid.UUID, closing string) string {
		t.Helper()
		v, err := w.ledger.Entries.CloseStatement(ctx, f.Alice, open(account, "2026-01-31", closing).ID)
		if err != nil {
			t.Fatal(err)
		}
		return v.ID.String()
	}
	// The shared account was not yet one of securities when its statements were begun.
	super("UPDATE talent.account SET type = 'current' WHERE id = $1", f.Joint)
	jointDone, savingsDone := validate(f.Joint, "82000.13"), validate(f.Savings, "93000.13")
	// Five francs more than the books hold, so that there is a gap to adjust.
	jointDraft, emptyDraft := open(f.Joint, "2026-02-28", "82005.13").ID.String(), open(empty, "2026-02-28", "0").ID.String()
	super("UPDATE talent.account SET type = 'invest' WHERE id = $1", f.Joint)
	// A gap to adjust on an account that is checked: the loan owes 1000.
	loanDraft := open(loanID, "2026-02-28", "-995.00").ID.String()
	s.secrets[2].more = append(s.secrets[2].more, savingsDone)
	// Bank lines of the shared account, after the days of its statements: {line} is open, and {linkedOp}
	// holds two others. Written as the superuser, so that they leave no history.
	linkedOp, bankImport, line, lineA, lineB := uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	super(`INSERT INTO talent.import (space_id, id, author, state, format, file_name, file_hash, seq, done_at)
		VALUES ($1, $2, $3, 'done', 'csv', 'f', repeat('0', 64), 0, now())`, space, bankImport, f.Alice.User)
	for i, l := range []struct {
		id     uuid.UUID
		amount string
	}{{line, "-4.00"}, {lineA, "-5.00"}, {lineB, "-6.00"}} {
		super(`INSERT INTO talent.bank_line (space_id, id, account_id, import_id, currency, amount, booked_on, text, fingerprint)
			VALUES ($1, $2, $3, $4, 'CHF', $5::text::numeric, '2026-03-05', 'Hidden-line', 'row:1:' || $6::text)`,
			space, l.id, f.Joint, bankImport, l.amount, fmt.Sprint(i))
	}
	tx, err := w.db.Super.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		`INSERT INTO talent.operation (space_id, id, account_id, currency, amount, booked_on, state, cleared_by, cleared_at, created_by)
			VALUES ($1, $2, $3, 'CHF', -11, '2026-03-05', 'posted', $4, now(), $4)`,
		`INSERT INTO talent.split (space_id, id, operation_id, account_id, currency, amount, kind)
			VALUES ($1, gen_random_uuid(), $2, $3, 'CHF', -11, 'category') RETURNING $4::uuid`,
		`INSERT INTO talent.allocation (space_id, line_id, operation_id, account_id, currency, amount, method, author)
			SELECT $1, id, $2, $3, 'CHF', amount, 'manual', $4 FROM talent.bank_line WHERE amount IN (-5, -6)`,
	} {
		if _, err := tx.Exec(ctx, sql, space, linkedOp, f.Joint, f.Alice.User); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	s.secrets[1].more = append(s.secrets[1].more, "Hidden-line", line.String(), linkedOp.String())
	// An entry of a history on the private account and one on the shared one, for the control screen.
	for i, account := range []uuid.UUID{f.Private, f.Joint} {
		super(`INSERT INTO talent.history_entry (space_id, operation_id, account_id, import_id, fingerprint)
			VALUES ($1, $2, $3, $4, 'row:1:entry-' || $5::text)`, space, ops[account.String()], account, bankImport, fmt.Sprint(i))
	}
	super("DELETE FROM talent.membership WHERE user_id = $1", gina)
	super("UPDATE talent.space SET name = 'Hidden-space' WHERE id = $1", space)
	super("UPDATE talent.category SET name = 'Hidden-category-' || name WHERE space_id = $1", space)
	super("UPDATE talent.app_user SET name = 'Hidden-person-' || name WHERE id <> $1", f.David.User)
	s.names = []string{"Hidden-space", "Hidden-category-", "Hidden-person-"}
	for i, name := range map[int]string{holder: "Alice", editor: "Bruno", reader: "Chloe", balance: "Dana", none: "Erin",
		admin: "Frank", former: "Gina"} {
		s.member[i] = "Hidden-person-" + name
	}

	link, err := w.svc.InviteSpace(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// A pending invitation of Alice, under the id that the list gives it.
	super(`INSERT INTO talent.invitation (token_hash, kind, space_id, created_by, expires_at)
		VALUES ('\x01', 'member', $1, $2, $3::timestamptz + interval '1 day')`, space, f.Alice.User, w.now)

	// A token of Alice, to remove.
	aliceToken := uuid.NewV7()
	super(`INSERT INTO talent.access_token (id, token_hash, user_id, space_id, name, created_at, expires_at)
		VALUES ($1, '\x02', $2, $3, 'assistant', $4, $4::timestamptz + interval '1 day')`, aliceToken, f.Alice.User, space, w.now)

	s.values = map[string]string{"aliceToken": aliceToken.String(), "privateHolding": privateHolding, "jointHolding": jointHolding, "emptyHolding": emptyHolding,
		"privateTrade": privateTrade, "jointTrade": jointTrade, "newHolding": uuid.NewV7().String(), "newTrade": uuid.NewV7().String(),
		"memberInvitation": "01", "invitation": tokenOf(link), "joint": f.Joint.String(), "empty": empty.String(),
		"closed": closed.String(), "private": f.Private.String(), "jointOp": ops[f.Joint.String()], "privateOp": ops[f.Private.String()], "privateSpent": privateSpent.String(),
		"newOp": uuid.NewV7().String(), "newOut": uuid.NewV7().String(), "newIn": uuid.NewV7().String(), "actionRef": actionRef,
		"transfer": transfer.String(), "transferOut": out.String(), "transferIn": in.String(), "food": f.Food.String(), "fees": f.Fees.String(), "chloe": f.Chloe.User.String(), "png": picture(),
		"jointSpent": jointSpent.String(), "jointRefund": jointRefund.String(),
		"loan": loanID.String(), "newExpense": uuid.NewV7().String(), "newTransfer": uuid.NewV7().String(),
		"jointDone": jointDone, "savingsDone": savingsDone, "jointDraft": jointDraft, "emptyDraft": emptyDraft, "loanDraft": loanDraft, "euros": f.Euros.String(),
		"privatePayee": privatePayee, "sharedPayee": sharedPayee, "payeeLogo": payeeLogo, "sharedLogo": sharedLogo,
		"privateLogo": privateLogo, "jointLogo": jointLogo, "line": line.String(), "linkedOp": linkedOp.String(),
		"splitLine": lineB.String(), "done": done.ID.String(), "digest": pending.Digest,
		"privateSeries": series["privateSeries"], "jointSeries": series["jointSeries"],
		"transferSeries": series["transferSeries"],
		"project":        project.String(),
		"alias":          alias.String(),
		"budget":         budget.String(), "budgetLine": budgetLine, "goal": goal.String(), "savedReport": saved.String(),
		"rule": rule.Rule.ID.String(),
		"camt": base64.StdEncoding.EncodeToString(camtFile(s.secrets[0].iban, "2026-02-05", "-4.00", "their own"))}

	users := [people]uuid.UUID{f.Alice.User, f.Bruno.User, f.Chloe.User, dana, erin, frank, f.David.User, f.David.User, gina}
	for i := range people {
		c := w.client()
		s.clients[i] = c
		s.spaces[i] = space.String()
		if i == ownSpace {
			s.spaces[i] = f.David.Space.String()
		}
		if i == anonymous {
			continue
		}
		token, session := "token-"+personNames[i], uuid.NewV7()
		hash := sha256.Sum256([]byte(token))
		super(`INSERT INTO talent.session (id, token_hash, user_id, device, limited, created_at, used_at, verified_at, expires_at)
			VALUES ($1, $2, $3, '', false, $4, $4, $4, $4::timestamptz + interval '1 day')`, session, hash[:], users[i], w.now)
		c.cookies[sessionCookie] = &http.Cookie{Name: sessionCookie, Value: token}
		keys := []string{"key-" + personNames[i]}
		if i == holder {
			// A second key, so that removing one is allowed.
			keys = append(keys, "second")
			s.values["aliceSession"] = session.String()
			s.values["aliceKey"] = "c2Vjb25k" // "second" in base64url
		}
		// David has two columns and one set of keys.
		if i == otherSpace {
			keys = nil
		}
		for _, key := range keys {
			data, err := json.Marshal(webauthn.Credential{ID: []byte(key)})
			if err != nil {
				t.Fatal(err)
			}
			super(`INSERT INTO talent.credential (id, user_id, data, device, created_at, last_used_at)
				VALUES ($1, $2, $3, '', $4, $4)`, []byte(key), users[i], data, w.now)
		}
	}
	return s
}

// copy returns the same stage on a database of its own. s is only good for more copies afterwards.
func (s *stage) copy(t *testing.T) *stage {
	t.Helper()
	c := *s
	c.world = worldOn(t, s.db.Copy(t), s.now)
	c.ledger.SetSkipAccessChecks(s.ledger.SkipAccessChecks())
	c.ledger.Securities.Quotes = s.ledger.Securities.Quotes
	for i, from := range s.clients {
		to := *from
		to.w, to.cookies = c.world, maps.Clone(from.cookies)
		c.clients[i] = &to
	}
	return &c
}

func (s *stage) fill(text string, person int) string {
	text = strings.ReplaceAll(text, "{space}", s.spaces[person])
	for k, v := range s.values {
		text = strings.ReplaceAll(text, "{"+k+"}", v)
	}
	return text
}

// ledgerState is everything a refused request must leave as it was.
func (s *stage) ledgerState(t *testing.T) (state string) {
	t.Helper()
	for _, table := range []string{"space", "membership", "account", "account_private", "account_access", "account_view", "category",
		"payee", "operation", "split", "change_log", "logo", "known_site", "import", "import_account", "import_row", "bank_line", "allocation", "history_entry", "statement", "statement_tick", "merge", "schedule", "schedule_occurrence",
		"budget", "budget_account", "budget_share", "budget_line", "budget_amount", "goal", "holding", "trade", "price", "quote", "quote_split", "saved_report", "saved_report_account", "import_rule",
		"loan", "loan_rate", "loan_payer", "loan_record", "claim", "claim_part", "regular_ignored", "project", "payee_alias", "payee_alias_refused"} {
		var rows string
		err := s.db.Super.QueryRow(context.Background(),
			"SELECT coalesce(string_agg(x::text, ';' ORDER BY x::text), '') FROM talent."+table+" x").Scan(&rows)
		if err != nil {
			t.Fatal(err)
		}
		state += table + ":" + rows + "\n"
	}
	return state
}

// leaks checks an answer against what person may not know.
func (s *stage) leaks(t *testing.T, person int, body string) {
	t.Helper()
	var hidden []string
	for _, x := range s.secrets {
		// Never a whole number, even to the holder.
		if x.iban != "" {
			hidden = append(hidden, x.iban, x.iban[4:14])
		}
		if x.levels[person] < 2 {
			hidden = append(hidden, x.more...)
		}
		if x.levels[person] == 0 {
			hidden = append(hidden, x.logo)
		}
		if level := x.levels[person]; level < 2 && x.iban != "" {
			hidden = append(hidden, x.note, x.payee, x.opening, x.amount, strings.TrimPrefix(x.amount, "-"), `"`+x.iban[len(x.iban)-4:]+`"`)
			if level == 0 {
				hidden = append(hidden, x.id, x.name, x.balance)
			}
		}
	}
	// An outsider reads nothing of the first space. Their own name is theirs.
	if person == ownSpace || person == otherSpace || person == former || person == anonymous {
		for _, name := range s.names {
			if own := s.member[person]; own != "" {
				body = strings.ReplaceAll(body, own, "")
			}
			hidden = append(hidden, name)
		}
	}
	// The numbers of the space count what everyone does: no answer holds one.
	hidden = append(hidden, `"seq"`, `"last_seq"`, `"generation"`, `"undoes"`)
	for _, h := range hidden {
		if h != "" && strings.Contains(body, h) {
			t.Errorf("the answer holds %q: %s", h, body)
		}
	}
}

// exactAccounts checks the list and the totals that person gets: these accounts, these sums, no other.
func (s *stage) exactAccounts(t *testing.T, person int, body []byte) {
	t.Helper()
	type amount struct{ Amount, Currency string }
	var got struct {
		Accounts []struct {
			ID      string
			Balance amount
		}
		Totals []amount
	}
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	want, sums := map[string]string{}, map[string]*big.Rat{}
	for _, x := range s.secrets {
		if x.levels[person] == 0 {
			continue
		}
		want[x.id] = x.balance + " " + x.currency
		if x.closed {
			continue
		}
		if sums[x.currency] == nil {
			sums[x.currency] = new(big.Rat)
		}
		n, _ := new(big.Rat).SetString(x.balance)
		sums[x.currency].Add(sums[x.currency], n)
	}
	if person == ownSpace {
		want[s.otherAccount], sums["CHF"] = "0.00 CHF", new(big.Rat)
	}
	var totals, wantTotals []string
	for _, m := range got.Totals {
		totals = append(totals, m.Amount+" "+m.Currency)
	}
	for currency, sum := range sums {
		wantTotals = append(wantTotals, sum.FloatString(2)+" "+currency)
	}
	// The server sorts them by currency.
	slices.SortFunc(wantTotals, func(a, b string) int { return strings.Compare(a[len(a)-3:], b[len(b)-3:]) })
	accounts := map[string]string{}
	for _, a := range got.Accounts {
		accounts[a.ID] = a.Balance.Amount + " " + a.Balance.Currency
	}
	if len(got.Accounts) != len(accounts) || !maps.Equal(accounts, want) {
		t.Errorf("accounts = %v, want %v", accounts, want)
	}
	if !slices.Equal(totals, wantTotals) {
		t.Errorf("totals = %v, want %v", totals, wantTotals)
	}
}

func ptr[T any](v T) *T { return &v }
