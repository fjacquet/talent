package ledger_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
)

func amount(currency, a string) money.Money {
	m, err := money.Parse(a, currency)
	if err != nil {
		panic(err)
	}
	return m
}

func date(d string) *ledger.Date { x := ledger.Date(d); return &x }

// spend is a CHF operation of one line in Food, on 2026-02-01.
func (b book) spend(account uuid.UUID, a string) ledger.OperationInput {
	return ledger.OperationInput{ID: uuid.NewV7(), Account: account, Amount: amount("CHF", a), OperatedOn: date("2026-02-01"),
		Splits: []ledger.SplitInput{{Category: &b.Food, Amount: amount("CHF", a)}}}
}

func (b book) create(who store.Who, in ledger.OperationInput) ledger.Operation {
	b.t.Helper()
	op, err := b.CreateOperation(ctx, who, in)
	b.must(err)
	return op
}

func (b book) get(who store.Who, id uuid.UUID) ledger.Operation {
	b.t.Helper()
	op, err := b.GetOperation(ctx, who, id)
	b.must(err)
	return op
}

func (b book) patch(who store.Who, id uuid.UUID, version int, p ledger.OperationPatch) ledger.Operation {
	b.t.Helper()
	op, err := b.UpdateOperation(ctx, who, id, version, p)
	b.must(err)
	return op
}

func (b book) move(who store.Who, op ledger.Operation, action string) ledger.Operation {
	b.t.Helper()
	op, err := b.Transition(ctx, who, op.ID, op.Version, action)
	b.must(err)
	return op
}

func (b book) balance(who store.Who, account uuid.UUID) string {
	b.t.Helper()
	return find(b.t, b.accounts(who), account).Balance.String()
}

func TestCreateIsIdempotent(t *testing.T) {
	b := newBook(t)
	in := b.spend(b.Joint, "-20.00")
	in.Payee = "Corner Shop"
	first := b.create(b.Alice, in)
	if first.Replayed() || first.Version != 1 || first.Status != "entered" || b.balance(b.Alice, b.Joint) != "480.00" {
		t.Fatalf("first = %+v", first)
	}
	// Sent twice by a phone, with the payee typed the same or not.
	in.Payee = "  corner shop "
	again := b.create(b.Alice, in)
	if !again.Replayed() || again.ID != first.ID || again.Version != 1 || b.balance(b.Alice, b.Joint) != "480.00" {
		t.Fatalf("again = %+v", again)
	}
	// A later change does not turn the retry into a conflict: the original creation counts.
	note := "changed"
	b.patch(b.Alice, first.ID, 1, ledger.OperationPatch{Note: &note})
	if got := b.create(b.Alice, in); got.Note != "changed" || got.Version != 2 {
		t.Fatalf("after a change = %+v", got)
	}
	in.Note = "other"
	_, err := b.CreateOperation(ctx, b.Alice, in)
	code(t, err, "id_reused")
}

// An id used out of sight, deleted or not, answers like any other used id.
func TestIDOutOfSight(t *testing.T) {
	b := newBook(t)
	in := b.spend(b.Private, "-1.00")
	b.create(b.Alice, in)
	other := b.spend(b.Joint, "-1.00")
	other.ID = in.ID
	_, err := b.CreateOperation(ctx, b.Bruno, other)
	code(t, err, "id_reused")
	b.remove(b.Alice, in.ID, 1)
	_, err = b.CreateOperation(ctx, b.Bruno, other)
	code(t, err, "id_reused")
	_, err = b.GetOperation(ctx, b.Bruno, in.ID)
	code(t, err, "not_found")
}

func TestRecreateDeleted(t *testing.T) {
	b := newBook(t)
	in := b.spend(b.Joint, "-20.00")
	b.create(b.Bruno, in)
	b.remove(b.Bruno, in.ID, 1)
	_, err := b.CreateOperation(ctx, b.Bruno, in)
	if !errors.Is(err, ledger.ErrGone) {
		t.Fatalf("err = %v", err)
	}
	_, err = b.GetOperation(ctx, b.Alice, in.ID)
	if !errors.Is(err, ledger.ErrGone) {
		t.Fatalf("err = %v", err)
	}
	_, err = b.UpdateOperation(ctx, b.Alice, in.ID, 1, ledger.OperationPatch{})
	if !errors.Is(err, ledger.ErrGone) {
		t.Fatalf("err = %v", err)
	}
	if _, err := b.DeleteOperation(ctx, b.Bruno, in.ID, 1); !errors.Is(err, ledger.ErrGone) {
		t.Fatalf("deleted twice: %v", err)
	}
}

// Test 5: a purchase in the currency of the account never meets a rate.
func TestSpendInAccountCurrency(t *testing.T) {
	b := newBook(t)
	op := b.create(b.Alice, ledger.OperationInput{ID: uuid.NewV7(), Account: b.Euros, Amount: amount("EUR", "-48.00"),
		OperatedOn: date("2026-02-01")})
	if op.Amount.Currency != "EUR" || op.Original != nil || len(op.Splits) != 1 || op.Splits[0].Amount.Currency != "EUR" ||
		op.Splits[0].Category != nil {
		t.Fatalf("op = %+v", op)
	}
	var n int
	b.must(b.db.Super.QueryRow(ctx, `SELECT count(*) FROM (SELECT currency, original_currency FROM talent.operation
		UNION ALL SELECT currency, NULL FROM talent.split) x WHERE currency <> 'EUR' OR original_currency IS NOT NULL`).Scan(&n))
	if n != 0 {
		t.Fatalf("%d rows in another currency", n)
	}
}

// Test 17.
func TestThreeWaySplit(t *testing.T) {
	b := newBook(t)
	in := b.spend(b.Joint, "-100.00")
	in.Splits = nil
	for _, a := range []string{"-33.34", "-33.33", "-33.33"} {
		in.Splits = append(in.Splits, ledger.SplitInput{Kind: "category", Category: &b.Food, Amount: amount("CHF", a)})
	}
	op := b.create(b.Alice, in)
	var got []string
	for _, l := range b.get(b.Alice, op.ID).Splits {
		got = append(got, l.Amount.String())
	}
	if !slices.Equal(got, []string{"-33.34", "-33.33", "-33.33"}) {
		t.Fatalf("splits = %v", got)
	}
	// The amount cannot move away from three lines.
	more := amount("CHF", "-90.00")
	_, err := b.UpdateOperation(ctx, b.Alice, op.ID, 1, ledger.OperationPatch{Amount: &more})
	code(t, err, "operation_unbalanced")
}

func TestRefusedInput(t *testing.T) {
	b := newBook(t)
	for name, c := range map[string]struct {
		edit func(*ledger.OperationInput)
		want string
	}{
		"transfer":      {func(in *ledger.OperationInput) { in.Splits[0].Kind = "transfer"; in.Splits[0].Category = nil }, "invalid_request"},
		"no line":       {func(in *ledger.OperationInput) { in.Splits = []ledger.SplitInput{} }, "invalid_request"},
		"other line":    {func(in *ledger.OperationInput) { in.Splits[0].Amount = amount("EUR", "-1.00") }, "currency_mismatch"},
		"other amount":  {func(in *ledger.OperationInput) { in.Amount = amount("EUR", "-1.00") }, "currency_mismatch"},
		"no amount":     {func(in *ledger.OperationInput) { in.Amount = money.Money{} }, "invalid_request"},
		"no date":       {func(in *ledger.OperationInput) { in.OperatedOn = nil }, "invalid_request"},
		"bad date":      {func(in *ledger.OperationInput) { in.OperatedOn = date("2026-02-30") }, "invalid_request"},
		"unknown cat":   {func(in *ledger.OperationInput) { id := uuid.NewV7(); in.Splits[0].Category = &id }, "invalid_request"},
		"no id":         {func(in *ledger.OperationInput) { in.ID = uuid.Nil() }, "invalid_request"},
		"payee hidden":  {func(in *ledger.OperationInput) { in.Payee = "a\u202eb" }, "invalid_request"},
		"not balanced":  {func(in *ledger.OperationInput) { in.Splits[0].Amount = amount("CHF", "-2.00") }, "operation_unbalanced"},
		"before opened": {func(in *ledger.OperationInput) { in.BookedOn = date("2025-12-31") }, "before_opening"},
	} {
		in := b.spend(b.Joint, "-1.00")
		c.edit(&in)
		_, err := b.CreateOperation(ctx, b.Alice, in)
		t.Run(name, func(t *testing.T) { code(t, err, c.want) })
	}
}

func TestVersionConflict(t *testing.T) {
	b := newBook(t)
	op := b.create(b.Alice, b.spend(b.Joint, "-20.00"))
	first, second := amount("CHF", "-21.00"), amount("CHF", "-22.00")
	b.patch(b.Alice, op.ID, 1, ledger.OperationPatch{Amount: &first})
	_, err := b.UpdateOperation(ctx, b.Bruno, op.ID, 1, ledger.OperationPatch{Amount: &second})
	var conflict *ledger.ErrConflict
	if !errors.As(err, &conflict) || conflict.Code != "version_conflict" {
		t.Fatalf("err = %v", err)
	}
	current := conflict.Current.(ledger.Operation)
	if current.Version != 2 || current.Amount.String() != "-21.00" || current.Splits[0].Amount.String() != "-21.00" {
		t.Fatalf("current = %+v", current)
	}
	if got := b.get(b.Alice, op.ID); got.Version != 2 || got.Amount.String() != "-21.00" {
		t.Fatalf("overwritten: %+v", got)
	}
	code(t, b.drop(b.Alice, op.ID, 1), "version_conflict")
	_, err = b.Transition(ctx, b.Alice, op.ID, 1, "clear")
	code(t, err, "version_conflict")
}

// The labels of transitions.md, bank links apart, and the changes each state allows.
func TestStatusLabels(t *testing.T) {
	b := newBook(t)
	op := b.create(b.Alice, b.spend(b.Joint, "-20.00"))
	is := func(op ledger.Operation, status, balance string) {
		t.Helper()
		if op.Status != status || b.balance(b.Alice, b.Joint) != balance {
			t.Fatalf("status = %s balance %s, want %s %s", op.Status, b.balance(b.Alice, b.Joint), status, balance)
		}
	}
	refused := func(op ledger.Operation, action, want string) {
		t.Helper()
		_, err := b.Transition(ctx, b.Alice, op.ID, op.Version, action)
		code(t, err, want)
	}
	is(op, "entered", "480.00")
	refused(op, "confirm", "invalid_state")
	refused(op, "unclear", "invalid_state")
	refused(op, "restore", "invalid_state")
	op = b.move(b.Alice, op, "clear")
	is(op, "cleared", "480.00")
	if op.ClearedBy == nil || *op.ClearedBy != b.Alice.User || op.ClearedAt == nil {
		t.Fatalf("cleared = %+v", op)
	}
	refused(op, "clear", "invalid_state")
	refused(op, "cancel", "invalid_state")
	code(t, b.drop(b.Alice, op.ID, op.Version), "invalid_state")
	op = b.move(b.Alice, op, "unclear")
	is(op, "entered", "480.00")
	op = b.move(b.Alice, op, "cancel")
	is(op, "cancelled", "500.00")
	refused(op, "clear", "invalid_state")
	op = b.move(b.Alice, op, "restore")
	is(op, "entered", "480.00")

	planned := b.spend(b.Joint, "-5.00")
	planned.OperatedOn = date("2150-01-01")
	p := b.create(b.Alice, planned)
	is(p, "planned", "480.00")
	refused(p, "clear", "invalid_state")
	refused(p, "confirm", "date_in_future")
	p = b.move(b.Alice, p, "cancel")
	is(p, "cancelled", "480.00")
	p = b.move(b.Alice, p, "restore")
	is(p, "planned", "480.00")
	p = b.patch(b.Alice, p.ID, p.Version, ledger.OperationPatch{OperatedOn: ledger.Set(date("2026-02-01"))})
	is(p, "planned", "480.00")
	// Cancelled while planned, restored as planned.
	p = b.move(b.Alice, b.move(b.Alice, p, "cancel"), "restore")
	is(p, "planned", "480.00")
	is(b.move(b.Alice, p, "confirm"), "entered", "475.00")
	b.remove(b.Alice, p.ID, p.Version+1)

	// Locked: part of a validated statement.
	b.db.Lock(t, op.ID)
	op = b.get(b.Alice, op.ID)
	is(op, "locked", "480.00")
	for _, action := range []string{"clear", "unclear", "cancel", "restore", "confirm"} {
		refused(op, action, "operation_locked")
	}
	code(t, b.drop(b.Alice, op.ID, op.Version), "operation_locked")
	more := amount("CHF", "-1.00")
	_, err := b.UpdateOperation(ctx, b.Alice, op.ID, op.Version, ledger.OperationPatch{Amount: &more})
	code(t, err, "operation_locked")
	// Payee, note and the sharing between categories stay open.
	payee := "Baker"
	got := b.patch(b.Alice, op.ID, op.Version, ledger.OperationPatch{Payee: &payee, Splits: []ledger.SplitInput{
		{Category: &b.Food, Amount: amount("CHF", "-15.00")}, {Category: &b.Fees, Amount: amount("CHF", "-5.00")}}})
	if got.Status != "locked" || got.Payee != "Baker" || len(got.Splits) != 2 {
		t.Fatalf("locked = %+v", got)
	}
}

func (b book) at(instant string) book {
	now, err := time.Parse(time.RFC3339, instant)
	b.must(err)
	b.Service = ledger.New(b.db.App, func() time.Time { return now })
	return b
}

func TestFutureDateIsPlanned(t *testing.T) {
	b := newBook(t).at("2026-03-10T12:00:00Z")
	on := func(day string) ledger.Operation {
		t.Helper()
		in := b.spend(b.Joint, "-1.00")
		in.OperatedOn = date(day)
		return b.create(b.Alice, in)
	}
	tomorrow, later := on("2026-03-11"), on("2026-03-12")
	if tomorrow.Status != "entered" || later.Status != "planned" || b.balance(b.Alice, b.Joint) != "499.00" {
		t.Fatalf("tomorrow %s, later %s", tomorrow.Status, later.Status)
	}
	// The effective date is that of the operation, whatever the bank says later.
	in := b.spend(b.Joint, "-1.00")
	in.OperatedOn, in.BookedOn = date("2026-03-09"), date("2026-03-20")
	if op := b.create(b.Alice, in); op.Status != "entered" {
		t.Fatalf("booked later = %s", op.Status)
	}
	_, err := b.UpdateOperation(ctx, b.Alice, tomorrow.ID, 1, ledger.OperationPatch{OperatedOn: ledger.Set(date("2026-03-12"))})
	code(t, err, "date_in_future")
}

func TestTodayUsesSpaceTimezone(t *testing.T) {
	// 23:30 UTC is already the 11th in Zurich: the 12th is its tomorrow.
	b := newBook(t).at("2026-03-10T23:30:00Z")
	in := b.spend(b.Joint, "-1.00")
	in.OperatedOn = date("2026-03-12")
	if op := b.create(b.Alice, in); op.Status != "entered" {
		t.Fatalf("status = %s", op.Status)
	}
}

func (b book) summary(who store.Who) (s []string) {
	b.t.Helper()
	sum, err := b.Summary(ctx, who, "2026-01-01", "2026-12-31")
	b.must(err)
	for _, c := range sum.Currencies {
		s = append(s, c.Spent.Currency+" "+c.Spent.String()+" "+c.Received.String())
	}
	return s
}

func TestRefundReducesExpense(t *testing.T) {
	b := newBook(t)
	b.create(b.Alice, b.spend(b.Joint, "-120.00"))
	b.create(b.Alice, b.spend(b.Joint, "30.00"))
	if got := b.summary(b.Alice); !slices.Equal(got, []string{"CHF 90.00 0.00"}) {
		t.Fatalf("summary = %v", got)
	}
}

func TestSummaryRules(t *testing.T) {
	b := newBook(t)
	salary, gifts := uuid.NewV7(), uuid.NewV7()
	b.exec(b.Alice, "INSERT INTO category (space_id, id, name, sense) VALUES ($1, $2, 'Salary', 'income'), ($1, $3, 'Gifts', 'both')",
		b.Alice.Space, salary, gifts)
	line := func(category *uuid.UUID, a string, refund bool) ledger.SplitInput {
		return ledger.SplitInput{Category: category, Amount: amount("CHF", a), Refund: refund}
	}
	add := func(account uuid.UUID, total string, lines ...ledger.SplitInput) ledger.Operation {
		in := b.spend(account, total)
		in.Splits = lines
		return b.create(b.Alice, in)
	}
	add(b.Joint, "1000.00", line(&salary, "1100.00", false), line(&salary, "-100.00", false)) // received 1000
	add(b.Joint, "-40.00", line(&gifts, "-40.00", false))                                     // spent 40
	add(b.Joint, "25.00", line(&gifts, "25.00", false))                                       // received 25
	add(b.Joint, "10.00", line(&gifts, "10.00", true))                                        // spent -10
	add(b.Joint, "-5.00", line(nil, "-5.00", true))                                           // received -5
	add(b.Joint, "-7.00", ledger.SplitInput{Kind: "adjustment", Amount: amount("CHF", "-7.00")})
	b.move(b.Alice, add(b.Joint, "-1000.00", line(&b.Food, "-1000.00", false)), "cancel")
	add(b.Private, "-300.00", line(&b.Food, "-300.00", false))
	if got := b.summary(b.Bruno); !slices.Equal(got, []string{"CHF 30.00 1020.00"}) {
		t.Fatalf("Bruno = %v", got)
	}
	if got := b.summary(b.Alice); !slices.Equal(got, []string{"CHF 330.00 1020.00"}) {
		t.Fatalf("Alice = %v", got)
	}
	empty, err := b.Summary(ctx, b.Alice, "2027-01-01", "")
	b.must(err)
	if len(empty.Currencies) != 0 {
		t.Fatalf("2027 = %+v", empty)
	}
}

func TestChangeAccount(t *testing.T) {
	b := newBook(t)
	op := b.create(b.Alice, b.spend(b.Private, "-20.00"))
	_, err := b.UpdateOperation(ctx, b.Alice, op.ID, 1, ledger.OperationPatch{Account: &b.Euros})
	code(t, err, "currency_mismatch")
	_, err = b.UpdateOperation(ctx, b.Bruno, op.ID, 1, ledger.OperationPatch{Account: &b.Joint})
	code(t, err, "not_found")
	moved := b.patch(b.Alice, op.ID, 1, ledger.OperationPatch{Account: &b.Joint})
	if moved.Account != b.Joint || moved.Version != 2 || len(moved.Splits) != 1 ||
		b.balance(b.Alice, b.Joint) != "480.00" || b.balance(b.Alice, b.Private) != "1000.00" {
		t.Fatalf("moved = %+v", moved)
	}
	history := func(who store.Who) []ledger.Entry {
		t.Helper()
		list, err := b.History(ctx, who, op.ID)
		b.must(err)
		return list
	}
	// Bruno learns that it came from somewhere, and nothing about where.
	theirs := history(b.Bruno)
	if len(theirs) != 1 || theirs[0].Action != "moved" || theirs[0].Before != nil || theirs[0].After.Account != b.Joint ||
		theirs[0].Author != "Alice" {
		t.Fatalf("Bruno reads %+v", theirs)
	}
	mine := history(b.Alice)
	if len(mine) != 2 || mine[0].Action != "moved" || mine[0].Before.Account != b.Private || mine[0].After.Account != b.Joint ||
		mine[1].Action != "create" {
		t.Fatalf("Alice reads %+v", mine)
	}
	// And back out of his sight.
	b.patch(b.Alice, op.ID, 2, ledger.OperationPatch{Account: &b.Private})
	theirs = history(b.Bruno)
	if len(theirs) != 2 || theirs[0].Action != "moved" || theirs[0].After != nil || theirs[0].Before.Account != b.Joint {
		t.Fatalf("Bruno reads %+v", theirs)
	}
	for _, f := range []func() error{
		func() error { _, err := b.GetOperation(ctx, b.Bruno, op.ID); return err },
		func() error {
			_, err := b.UpdateOperation(ctx, b.Bruno, op.ID, 2, ledger.OperationPatch{})
			return err
		},
		func() error { return b.drop(b.Bruno, op.ID, 2) },
	} {
		code(t, f(), "not_found")
	}
}

func TestPayeeStaysPrivate(t *testing.T) {
	b := newBook(t)
	in := b.spend(b.Private, "-1.00")
	in.Payee = "Dentist"
	mine := b.create(b.Alice, in)
	// The same name from someone who cannot see it: a new payee of their own, and nothing said.
	b.must(b.SetAccess(ctx, b.Alice, b.Euros, b.Bruno.User, ledger.LevelEdit))
	theirs := b.create(b.Bruno, ledger.OperationInput{ID: uuid.NewV7(), Account: b.Euros, Amount: amount("EUR", "-1.00"),
		OperatedOn: date("2026-02-01"), Payee: " DENTIST "})
	if theirs.Payee != "DENTIST" || *theirs.PayeeID == *mine.PayeeID {
		t.Fatalf("theirs = %+v", theirs)
	}
	// The one a caller sees is reused.
	in = b.spend(b.Private, "-2.00")
	in.Payee = "dentist"
	// The common one first: Bruno's became so when he used it where Alice reads.
	if again := b.create(b.Alice, in); again.Payee != "DENTIST" || *again.PayeeID != *theirs.PayeeID {
		t.Fatalf("again = %+v", again)
	}
	empty := ""
	if got := b.patch(b.Alice, mine.ID, 1, ledger.OperationPatch{Payee: &empty}); got.Payee != "" || got.PayeeID != nil {
		t.Fatalf("removed = %+v", got)
	}
}

func TestListOperations(t *testing.T) {
	b := newBook(t)
	add := func(account uuid.UUID, a, day, payee, note string) ledger.Operation {
		in := b.spend(account, a)
		in.OperatedOn, in.Payee, in.Note = date(day), payee, note
		return b.create(b.Alice, in)
	}
	add(b.Joint, "-1.00", "2026-02-01", "Épicerie du Marché", "")
	add(b.Joint, "-2.00", "2026-02-02", "", "rabais 50% à l'ÉPICERIE")
	add(b.Joint, "-4.00", "2150-01-01", "Bœuf & Co", "")
	b.move(b.Alice, add(b.Joint, "-8.00", "2026-02-04", "", "a_b"), "cancel")
	add(b.Private, "-16.00", "2026-02-05", "Secret epicerie", "")
	list := func(who store.Who, f ledger.ListFilter) (ledger.Page, []string) {
		t.Helper()
		page, err := b.ListOperations(ctx, who, f)
		b.must(err)
		var got []string
		for _, o := range page.Operations {
			got = append(got, o.Amount.String())
		}
		return page, got
	}
	page, got := list(b.Bruno, ledger.ListFilter{})
	if !slices.Equal(got, []string{"-4.00", "-8.00", "-2.00", "-1.00"}) || page.Count != 4 ||
		len(page.Totals) != 1 || page.Totals[0].String() != "-3.00" || page.NextCursor != "" {
		t.Fatalf("Bruno = %v %+v", got, page)
	}
	if page, _ := list(b.Alice, ledger.ListFilter{}); page.Count != 5 || page.Totals[0].String() != "-19.00" {
		t.Fatalf("Alice = %+v", page)
	}
	for text, want := range map[string][]string{
		"epicerie": {"-2.00", "-1.00"}, "ÉPICERIE": {"-2.00", "-1.00"}, "boeuf": {"-4.00"}, "50%": {"-2.00"},
		"a_b": {"-8.00"}, "%": {"-2.00"}, "_": {"-8.00"}, "secret": nil,
	} {
		if _, got := list(b.Bruno, ledger.ListFilter{Text: text}); !slices.Equal(got, want) {
			t.Errorf("%q = %v, want %v", text, got, want)
		}
	}
	for name, c := range map[string]struct {
		f    ledger.ListFilter
		want int
	}{
		"account": {ledger.ListFilter{Account: &b.Joint}, 4}, "hidden account": {ledger.ListFilter{Account: &b.Private}, 0},
		"dates": {ledger.ListFilter{From: "2026-02-02", To: "2026-02-04"}, 2}, "category": {ledger.ListFilter{Category: &b.Food}, 4},
		"other category": {ledger.ListFilter{Category: &b.Fees}, 0}, "state": {ledger.ListFilter{State: "planned"}, 1},
	} {
		if page, _ := list(b.Bruno, c.f); page.Count != c.want {
			t.Errorf("%s: count = %d, want %d", name, page.Count, c.want)
		}
	}
	// Pages hold still while others insert, and count the whole selection.
	first, got := list(b.Bruno, ledger.ListFilter{Limit: 3})
	if len(got) != 3 || first.NextCursor == "" || first.Count != 4 {
		t.Fatalf("first = %v %+v", got, first)
	}
	add(b.Joint, "-32.00", "2200-01-01", "", "")
	rest, got := list(b.Bruno, ledger.ListFilter{Limit: 3, Cursor: first.NextCursor})
	if !slices.Equal(got, []string{"-1.00"}) || rest.NextCursor != "" || rest.Count != 5 {
		t.Fatalf("rest = %v %+v", got, rest)
	}
	for _, f := range []ledger.ListFilter{{Cursor: "nonsense"}, {From: "yesterday"}, {State: "cleared"}, {Limit: 501}} {
		_, err := b.ListOperations(ctx, b.Bruno, f)
		code(t, err, "invalid_request")
	}
}

func TestSuggestPayees(t *testing.T) {
	b := newBook(t)
	add := func(who store.Who, account uuid.UUID, day, payee string, category *uuid.UUID) {
		in := b.spend(account, "-1.00")
		in.OperatedOn, in.Payee, in.Splits[0].Category = date(day), payee, category
		b.create(who, in)
	}
	add(b.Alice, b.Joint, "2026-02-01", "Café", &b.Food)
	add(b.Alice, b.Joint, "2026-02-03", "Café", &b.Fees)
	add(b.Alice, b.Joint, "2026-02-09", "Cinema", &b.Food)
	add(b.Alice, b.Joint, "2026-02-02", "Carwash", &b.Food)
	add(b.Alice, b.Private, "2026-03-01", "Casino", &b.Food)
	for range 3 {
		add(b.Alice, b.Private, "2026-03-01", "Café", &b.Food)
	}
	suggest := func(who store.Who, prefix string) (got []ledger.PayeeSuggestion, names []string) {
		t.Helper()
		got, err := b.SuggestPayees(ctx, who, prefix)
		b.must(err)
		for _, p := range got {
			names = append(names, p.Name)
		}
		return got, names
	}
	got, names := suggest(b.Bruno, "ca")
	// Frequency then date, and nothing of the private account counts.
	if !slices.Equal(names, []string{"Café", "Carwash"}) {
		t.Fatalf("Bruno = %v", names)
	}
	if *got[0].Category != b.Fees || *got[0].Account != b.Joint || got[0].Refund {
		t.Fatalf("last = %+v", got[0])
	}
	got, names = suggest(b.Alice, "CA")
	if !slices.Equal(names, []string{"Café", "Casino", "Carwash"}) || *got[0].Account != b.Private {
		t.Fatalf("Alice = %v %+v", names, got[0])
	}
	if _, names := suggest(b.Bruno, ""); !slices.Equal(names, []string{"Café", "Cinema", "Carwash"}) {
		t.Fatalf("all = %v", names)
	}
	// A last operation of several lines gives nothing to copy.
	in := b.spend(b.Joint, "-2.00")
	in.Payee, in.OperatedOn = "Cinema", date("2026-04-01")
	in.Splits = []ledger.SplitInput{{Amount: amount("CHF", "-1.00")}, {Amount: amount("CHF", "-1.00")}}
	b.create(b.Alice, in)
	got, _ = suggest(b.Bruno, "cin")
	if got[0].Category != nil || got[0].Account != nil {
		t.Fatalf("split = %+v", got[0])
	}
	for i := range 12 {
		add(b.Alice, b.Joint, "2026-02-01", "Zoo "+string(rune('a'+i)), nil)
	}
	if got, _ := suggest(b.Bruno, "zoo"); len(got) != 10 {
		t.Fatalf("%d suggestions", len(got))
	}
}

// Without the Go checks the database refuses on its own.
func TestOperationRightsWithoutGoChecks(t *testing.T) {
	b := newBook(t)
	op := b.create(b.Alice, b.spend(b.Joint, "-1.00"))
	for _, skip := range []bool{false, true} {
		b.SkipAccessChecks = skip
		_, err := b.CreateOperation(ctx, b.Chloe, b.spend(b.Joint, "-1.00"))
		refusal := map[bool]string{false: "forbidden", true: "not_found"}[skip]
		code(t, err, refusal)
		code(t, b.drop(b.Chloe, op.ID, 1), refusal)
		_, err = b.Transition(ctx, b.Chloe, op.ID, 1, "clear")
		code(t, err, refusal)
		_, err = b.UpdateOperation(ctx, b.Chloe, op.ID, 1, ledger.OperationPatch{Note: new("x")})
		code(t, err, refusal)
		_, err = b.GetOperation(ctx, b.David, op.ID)
		code(t, err, "not_found")
		page, err := b.ListOperations(ctx, b.David, ledger.ListFilter{})
		b.must(err)
		if page.Count != 0 {
			t.Fatalf("David sees %d", page.Count)
		}
	}
	if got := b.get(b.Alice, op.ID); got.Version != 1 || got.Status != "entered" {
		t.Fatalf("op = %+v", got)
	}
}

// Amounts are compared without sign, in the currency of each operation.
func TestSearchAmounts(t *testing.T) {
	b := newBook(t)
	add := func(account uuid.UUID, a, payee string) {
		in := b.spend(account, a)
		in.Payee = payee
		b.create(b.Alice, in)
	}
	add(b.Joint, "-49.90", "Coop")
	add(b.Joint, "50.00", "Coop")
	add(b.Joint, "-120.00", "Garage")
	add(b.Joint, "-7.00", "Kiosk 49.90")
	add(b.Private, "-49.90", "Coop")
	for name, c := range map[string]struct {
		f    ledger.ListFilter
		want []string
	}{
		"over":          {ledger.ListFilter{AmountGt: "49.90"}, []string{"-120.00", "50.00"}},
		"from":          {ledger.ListFilter{AmountGte: "50"}, []string{"-120.00", "50.00"}},
		"under":         {ledger.ListFilter{AmountLt: "49.90"}, []string{"-7.00"}},
		"up to":         {ledger.ListFilter{AmountLte: "49.9"}, []string{"-49.90", "-7.00"}},
		"with text":     {ledger.ListFilter{Text: "coop", AmountGt: "49.95"}, []string{"50.00"}},
		"text or exact": {ledger.ListFilter{Text: "49.90", OrAmount: "49.90"}, []string{"-49.90", "-7.00"}},
		"currency":      {ledger.ListFilter{AmountGte: "0", AmountCurrency: "EUR"}, nil},
		"both currency": {ledger.ListFilter{Currency: "CHF", AmountCurrency: "EUR"}, nil},
	} {
		page, err := b.ListOperations(ctx, b.Bruno, c.f)
		b.must(err)
		var got []string
		for _, o := range page.Operations {
			got = append(got, o.Amount.String())
		}
		slices.Sort(got)
		if !slices.Equal(got, c.want) || page.Count != len(c.want) {
			t.Errorf("%s = %v (%d), want %v", name, got, page.Count, c.want)
		}
	}
	for _, bad := range []ledger.ListFilter{
		{AmountGt: "-1"}, {AmountGte: "1,5"}, {AmountLt: "1e3"}, {AmountLte: "NaN"}, {OrAmount: "5"}, {Text: "a", OrAmount: " 5"},
		{AmountGt: "1234567890123456"}, {AmountCurrency: "XXX"},
	} {
		_, err := b.ListOperations(ctx, b.Bruno, bad)
		code(t, err, "invalid_request")
	}
}

// What a query string can hold and the database cannot is refused, not failed.
func TestSearchInput(t *testing.T) {
	b := newBook(t)
	for _, text := range []string{"a\x00b", "a\xffb", strings.Repeat("é", 101)} {
		_, err := b.ListOperations(ctx, b.Bruno, ledger.ListFilter{Text: text})
		code(t, err, "invalid_request")
		_, err = b.SuggestPayees(ctx, b.Bruno, text)
		code(t, err, "invalid_request")
	}
	long := strings.Repeat("é", 100)
	_, err := b.ListOperations(ctx, b.Bruno, ledger.ListFilter{Text: long})
	b.must(err)
	_, err = b.SuggestPayees(ctx, b.Bruno, long)
	b.must(err)
}

// The usual amount of a payee comes from what the caller reads alone: neither its value nor the count of
// five moves with an account of another, with the Go checks or without them.
func TestUsualAmountOfAPayee(t *testing.T) {
	b := newBook(t)
	add := func(account uuid.UUID, a string) {
		in := b.spend(account, a)
		in.Payee = "Café"
		b.create(b.Alice, in)
	}
	usual := func(who store.Who) []money.Money {
		t.Helper()
		got, err := b.SuggestPayees(ctx, who, "Café")
		b.must(err)
		return got[0].Usual
	}
	for _, a := range []string{"-10.00", "-20.00", "-30.00", "-41.00"} {
		add(b.Joint, a)
	}
	add(b.Private, "-500.00")
	for _, skip := range []bool{false, true} {
		b.SkipAccessChecks = skip
		if got := usual(b.Bruno); got != nil {
			t.Fatalf("four read and one unread (skip %v) = %v", skip, got)
		}
	}
	b.SkipAccessChecks = false
	for _, a := range []string{"-50.00", "-60.00"} {
		add(b.Joint, a)
	}
	// Six read: the mean of the two middle ones.
	for _, skip := range []bool{false, true} {
		b.SkipAccessChecks = skip
		if got := usual(b.Bruno); !slices.Equal(got, []money.Money{amount("CHF", "35.50")}) {
			t.Fatalf("Bruno (skip %v) = %v", skip, got)
		}
		if got := usual(b.Alice); !slices.Equal(got, []money.Money{amount("CHF", "41.00")}) {
			t.Fatalf("Alice (skip %v) = %v", skip, got)
		}
	}
}
