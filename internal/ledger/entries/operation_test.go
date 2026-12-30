package entries_test

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
)

func TestCreateIsIdempotent(t *testing.T) {
	b := ledgertest.New(t)
	in := b.Spend(b.Joint, "-20.00")
	in.Payee = "Corner Shop"
	first := b.Create(b.Alice, in)
	if first.Replayed() || first.Version != 1 || first.Status != "entered" || b.Balance(b.Alice, b.Joint) != "480.00" {
		t.Fatalf("first = %+v", first)
	}
	// Sent twice by a phone, with the payee typed the same or not.
	in.Payee = "  corner shop "
	again := b.Create(b.Alice, in)
	if !again.Replayed() || again.ID != first.ID || again.Version != 1 || b.Balance(b.Alice, b.Joint) != "480.00" {
		t.Fatalf("again = %+v", again)
	}
	// A later change does not turn the retry into a conflict: the original creation counts.
	note := "changed"
	b.Patch(b.Alice, first.ID, 1, entries.OperationPatch{Note: &note})
	if got := b.Create(b.Alice, in); got.Note != "changed" || got.Version != 2 {
		t.Fatalf("after a change = %+v", got)
	}
	in.Note = "other"
	_, err := b.Entries.CreateOperation(ctx, b.Alice, in)
	ledgertest.Code(t, err, "id_reused")
}

// An id used out of sight, deleted or not, answers like any other used id.
func TestIDOutOfSight(t *testing.T) {
	b := ledgertest.New(t)
	in := b.Spend(b.Private, "-1.00")
	b.Create(b.Alice, in)
	other := b.Spend(b.Joint, "-1.00")
	other.ID = in.ID
	_, err := b.Entries.CreateOperation(ctx, b.Bruno, other)
	ledgertest.Code(t, err, "id_reused")
	b.Remove(b.Alice, in.ID, 1)
	_, err = b.Entries.CreateOperation(ctx, b.Bruno, other)
	ledgertest.Code(t, err, "id_reused")
	_, err = b.Entries.GetOperation(ctx, b.Bruno, in.ID)
	ledgertest.Code(t, err, "not_found")
}

func TestRecreateDeleted(t *testing.T) {
	b := ledgertest.New(t)
	in := b.Spend(b.Joint, "-20.00")
	b.Create(b.Bruno, in)
	b.Remove(b.Bruno, in.ID, 1)
	_, err := b.Entries.CreateOperation(ctx, b.Bruno, in)
	if !errors.Is(err, terms.ErrGone) {
		t.Fatalf("err = %v", err)
	}
	_, err = b.Entries.GetOperation(ctx, b.Alice, in.ID)
	if !errors.Is(err, terms.ErrGone) {
		t.Fatalf("err = %v", err)
	}
	_, err = b.Entries.UpdateOperation(ctx, b.Alice, in.ID, 1, entries.OperationPatch{})
	if !errors.Is(err, terms.ErrGone) {
		t.Fatalf("err = %v", err)
	}
	if _, err := b.Entries.DeleteOperation(ctx, b.Bruno, in.ID, 1); !errors.Is(err, terms.ErrGone) {
		t.Fatalf("deleted twice: %v", err)
	}
}

// Test 5: a purchase in the currency of the account never meets a rate.
func TestSpendInAccountCurrency(t *testing.T) {
	b := ledgertest.New(t)
	op := b.Create(b.Alice, entries.OperationInput{ID: uuid.NewV7(), Account: b.Euros, Amount: ledgertest.Amount("EUR", "-48.00"),
		OperatedOn: ledgertest.Date("2026-02-01")})
	if op.Amount.Currency != "EUR" || op.Original != nil || len(op.Splits) != 1 || op.Splits[0].Amount.Currency != "EUR" ||
		op.Splits[0].Category != nil {
		t.Fatalf("op = %+v", op)
	}
	var n int
	b.Must(b.DB.Super.QueryRow(ctx, `SELECT count(*) FROM (SELECT currency, original_currency FROM talent.operation
		UNION ALL SELECT currency, NULL FROM talent.split) x WHERE currency <> 'EUR' OR original_currency IS NOT NULL`).Scan(&n))
	if n != 0 {
		t.Fatalf("%d rows in another currency", n)
	}
}

// Test 17.
func TestThreeWaySplit(t *testing.T) {
	b := ledgertest.New(t)
	in := b.Spend(b.Joint, "-100.00")
	in.Splits = nil
	for _, a := range []string{"-33.34", "-33.33", "-33.33"} {
		in.Splits = append(in.Splits, entries.SplitInput{Kind: "category", Category: &b.Food, Amount: ledgertest.Amount("CHF", a)})
	}
	op := b.Create(b.Alice, in)
	var got []string
	for _, l := range b.Get(b.Alice, op.ID).Splits {
		got = append(got, l.Amount.String())
	}
	if !slices.Equal(got, []string{"-33.34", "-33.33", "-33.33"}) {
		t.Fatalf("splits = %v", got)
	}
	// The amount cannot move away from three lines.
	more := ledgertest.Amount("CHF", "-90.00")
	_, err := b.Entries.UpdateOperation(ctx, b.Alice, op.ID, 1, entries.OperationPatch{Amount: &more})
	ledgertest.Code(t, err, "operation_unbalanced")
}

func TestRefusedInput(t *testing.T) {
	b := ledgertest.New(t)
	for name, c := range map[string]struct {
		edit func(*entries.OperationInput)
		want string
	}{
		"transfer":      {func(in *entries.OperationInput) { in.Splits[0].Kind = "transfer"; in.Splits[0].Category = nil }, "invalid_request"},
		"no line":       {func(in *entries.OperationInput) { in.Splits = []entries.SplitInput{} }, "invalid_request"},
		"other line":    {func(in *entries.OperationInput) { in.Splits[0].Amount = ledgertest.Amount("EUR", "-1.00") }, "currency_mismatch"},
		"other amount":  {func(in *entries.OperationInput) { in.Amount = ledgertest.Amount("EUR", "-1.00") }, "currency_mismatch"},
		"no amount":     {func(in *entries.OperationInput) { in.Amount = money.Money{} }, "invalid_request"},
		"no date":       {func(in *entries.OperationInput) { in.OperatedOn = nil }, "invalid_request"},
		"bad date":      {func(in *entries.OperationInput) { in.OperatedOn = ledgertest.Date("2026-02-30") }, "invalid_request"},
		"unknown cat":   {func(in *entries.OperationInput) { id := uuid.NewV7(); in.Splits[0].Category = &id }, "invalid_request"},
		"no id":         {func(in *entries.OperationInput) { in.ID = uuid.Nil() }, "invalid_request"},
		"payee hidden":  {func(in *entries.OperationInput) { in.Payee = "a\u202eb" }, "invalid_request"},
		"not balanced":  {func(in *entries.OperationInput) { in.Splits[0].Amount = ledgertest.Amount("CHF", "-2.00") }, "operation_unbalanced"},
		"before opened": {func(in *entries.OperationInput) { in.BookedOn = ledgertest.Date("2025-12-31") }, "before_opening"},
	} {
		in := b.Spend(b.Joint, "-1.00")
		c.edit(&in)
		_, err := b.Entries.CreateOperation(ctx, b.Alice, in)
		t.Run(name, func(t *testing.T) { ledgertest.Code(t, err, c.want) })
	}
}

func TestVersionConflict(t *testing.T) {
	b := ledgertest.New(t)
	op := b.Create(b.Alice, b.Spend(b.Joint, "-20.00"))
	first, second := ledgertest.Amount("CHF", "-21.00"), ledgertest.Amount("CHF", "-22.00")
	b.Patch(b.Alice, op.ID, 1, entries.OperationPatch{Amount: &first})
	_, err := b.Entries.UpdateOperation(ctx, b.Bruno, op.ID, 1, entries.OperationPatch{Amount: &second})
	var conflict *terms.ErrConflict
	if !errors.As(err, &conflict) || conflict.Code != "version_conflict" {
		t.Fatalf("err = %v", err)
	}
	current := conflict.Current.(entries.Operation)
	if current.Version != 2 || current.Amount.String() != "-21.00" || current.Splits[0].Amount.String() != "-21.00" {
		t.Fatalf("current = %+v", current)
	}
	if got := b.Get(b.Alice, op.ID); got.Version != 2 || got.Amount.String() != "-21.00" {
		t.Fatalf("overwritten: %+v", got)
	}
	ledgertest.Code(t, drop(b, b.Alice, op.ID, 1), "version_conflict")
	_, err = b.Entries.Transition(ctx, b.Alice, op.ID, 1, "clear")
	ledgertest.Code(t, err, "version_conflict")
}

// The labels of transitions.md, bank links apart, and the changes each state allows.
func TestStatusLabels(t *testing.T) {
	b := ledgertest.New(t)
	op := b.Create(b.Alice, b.Spend(b.Joint, "-20.00"))
	is := func(op entries.Operation, status, balance string) {
		t.Helper()
		if op.Status != status || b.Balance(b.Alice, b.Joint) != balance {
			t.Fatalf("status = %s balance %s, want %s %s", op.Status, b.Balance(b.Alice, b.Joint), status, balance)
		}
	}
	refused := func(op entries.Operation, action, want string) {
		t.Helper()
		_, err := b.Entries.Transition(ctx, b.Alice, op.ID, op.Version, action)
		ledgertest.Code(t, err, want)
	}
	is(op, "entered", "480.00")
	refused(op, "confirm", "invalid_state")
	refused(op, "unclear", "invalid_state")
	refused(op, "restore", "invalid_state")
	op = b.Move(b.Alice, op, "clear")
	is(op, "cleared", "480.00")
	if op.ClearedBy == nil || *op.ClearedBy != b.Alice.User || op.ClearedAt == nil {
		t.Fatalf("cleared = %+v", op)
	}
	refused(op, "clear", "invalid_state")
	refused(op, "cancel", "invalid_state")
	ledgertest.Code(t, drop(b, b.Alice, op.ID, op.Version), "invalid_state")
	op = b.Move(b.Alice, op, "unclear")
	is(op, "entered", "480.00")
	op = b.Move(b.Alice, op, "cancel")
	is(op, "cancelled", "500.00")
	refused(op, "clear", "invalid_state")
	op = b.Move(b.Alice, op, "restore")
	is(op, "entered", "480.00")

	planned := b.Spend(b.Joint, "-5.00")
	planned.OperatedOn = ledgertest.Date("2150-01-01")
	p := b.Create(b.Alice, planned)
	is(p, "planned", "480.00")
	refused(p, "clear", "invalid_state")
	refused(p, "confirm", "date_in_future")
	p = b.Move(b.Alice, p, "cancel")
	is(p, "cancelled", "480.00")
	p = b.Move(b.Alice, p, "restore")
	is(p, "planned", "480.00")
	p = b.Patch(b.Alice, p.ID, p.Version, entries.OperationPatch{OperatedOn: entries.Set(ledgertest.Date("2026-02-01"))})
	is(p, "planned", "480.00")
	// Cancelled while planned, restored as planned.
	p = b.Move(b.Alice, b.Move(b.Alice, p, "cancel"), "restore")
	is(p, "planned", "480.00")
	is(b.Move(b.Alice, p, "confirm"), "entered", "475.00")
	b.Remove(b.Alice, p.ID, p.Version+1)

	// Locked: part of a validated statement.
	b.DB.Lock(t, op.ID)
	op = b.Get(b.Alice, op.ID)
	is(op, "locked", "480.00")
	for _, action := range []string{"clear", "unclear", "cancel", "restore", "confirm"} {
		refused(op, action, "operation_locked")
	}
	ledgertest.Code(t, drop(b, b.Alice, op.ID, op.Version), "operation_locked")
	more := ledgertest.Amount("CHF", "-1.00")
	_, err := b.Entries.UpdateOperation(ctx, b.Alice, op.ID, op.Version, entries.OperationPatch{Amount: &more})
	ledgertest.Code(t, err, "operation_locked")
	// Payee, note and the sharing between categories stay open.
	payee := "Baker"
	got := b.Patch(b.Alice, op.ID, op.Version, entries.OperationPatch{Payee: &payee, Splits: []entries.SplitInput{
		{Category: &b.Food, Amount: ledgertest.Amount("CHF", "-15.00")}, {Category: &b.Fees, Amount: ledgertest.Amount("CHF", "-5.00")}}})
	if got.Status != "locked" || got.Payee != "Baker" || len(got.Splits) != 2 {
		t.Fatalf("locked = %+v", got)
	}
}

func TestFutureDateIsPlanned(t *testing.T) {
	b := ledgertest.New(t).At("2026-03-10T12:00:00Z")
	on := func(day string) entries.Operation {
		t.Helper()
		in := b.Spend(b.Joint, "-1.00")
		in.OperatedOn = ledgertest.Date(day)
		return b.Create(b.Alice, in)
	}
	tomorrow, later := on("2026-03-11"), on("2026-03-12")
	if tomorrow.Status != "entered" || later.Status != "planned" || b.Balance(b.Alice, b.Joint) != "499.00" {
		t.Fatalf("tomorrow %s, later %s", tomorrow.Status, later.Status)
	}
	// The effective date is that of the operation, whatever the bank says later.
	in := b.Spend(b.Joint, "-1.00")
	in.OperatedOn, in.BookedOn = ledgertest.Date("2026-03-09"), ledgertest.Date("2026-03-20")
	if op := b.Create(b.Alice, in); op.Status != "entered" {
		t.Fatalf("booked later = %s", op.Status)
	}
	_, err := b.Entries.UpdateOperation(ctx, b.Alice, tomorrow.ID, 1, entries.OperationPatch{OperatedOn: entries.Set(ledgertest.Date("2026-03-12"))})
	ledgertest.Code(t, err, "date_in_future")
}

func TestTodayUsesSpaceTimezone(t *testing.T) {
	// 23:30 UTC is already the 11th in Zurich: the 12th is its tomorrow.
	b := ledgertest.New(t).At("2026-03-10T23:30:00Z")
	in := b.Spend(b.Joint, "-1.00")
	in.OperatedOn = ledgertest.Date("2026-03-12")
	if op := b.Create(b.Alice, in); op.Status != "entered" {
		t.Fatalf("status = %s", op.Status)
	}
}

func TestRefundReducesExpense(t *testing.T) {
	b := ledgertest.New(t)
	b.Create(b.Alice, b.Spend(b.Joint, "-120.00"))
	b.Create(b.Alice, b.Spend(b.Joint, "30.00"))
	if got := b.SummaryLines(b.Alice); !slices.Equal(got, []string{"CHF 90.00 0.00"}) {
		t.Fatalf("summary = %v", got)
	}
}

func TestSummaryRules(t *testing.T) {
	b := ledgertest.New(t)
	salary, gifts := uuid.NewV7(), uuid.NewV7()
	b.Exec(b.Alice, "INSERT INTO category (space_id, id, name, sense) VALUES ($1, $2, 'Salary', 'income'), ($1, $3, 'Gifts', 'both')",
		b.Alice.Space, salary, gifts)
	line := func(category *uuid.UUID, a string, refund bool) entries.SplitInput {
		return entries.SplitInput{Category: category, Amount: ledgertest.Amount("CHF", a), Refund: refund}
	}
	add := func(account uuid.UUID, total string, lines ...entries.SplitInput) entries.Operation {
		in := b.Spend(account, total)
		in.Splits = lines
		return b.Create(b.Alice, in)
	}
	add(b.Joint, "1000.00", line(&salary, "1100.00", false), line(&salary, "-100.00", false)) // received 1000
	add(b.Joint, "-40.00", line(&gifts, "-40.00", false))                                     // spent 40
	add(b.Joint, "25.00", line(&gifts, "25.00", false))                                       // received 25
	add(b.Joint, "10.00", line(&gifts, "10.00", true))                                        // spent -10
	add(b.Joint, "-5.00", line(nil, "-5.00", true))                                           // received -5
	add(b.Joint, "-7.00", entries.SplitInput{Kind: "adjustment", Amount: ledgertest.Amount("CHF", "-7.00")})
	b.Move(b.Alice, add(b.Joint, "-1000.00", line(&b.Food, "-1000.00", false)), "cancel")
	add(b.Private, "-300.00", line(&b.Food, "-300.00", false))
	if got := b.SummaryLines(b.Bruno); !slices.Equal(got, []string{"CHF 30.00 1020.00"}) {
		t.Fatalf("Bruno = %v", got)
	}
	if got := b.SummaryLines(b.Alice); !slices.Equal(got, []string{"CHF 330.00 1020.00"}) {
		t.Fatalf("Alice = %v", got)
	}
	empty, err := b.Entries.Summary(ctx, b.Alice, "2027-01-01", "")
	b.Must(err)
	if len(empty.Currencies) != 0 {
		t.Fatalf("2027 = %+v", empty)
	}
}

func TestChangeAccount(t *testing.T) {
	b := ledgertest.New(t)
	op := b.Create(b.Alice, b.Spend(b.Private, "-20.00"))
	_, err := b.Entries.UpdateOperation(ctx, b.Alice, op.ID, 1, entries.OperationPatch{Account: &b.Euros})
	ledgertest.Code(t, err, "currency_mismatch")
	_, err = b.Entries.UpdateOperation(ctx, b.Bruno, op.ID, 1, entries.OperationPatch{Account: &b.Joint})
	ledgertest.Code(t, err, "not_found")
	moved := b.Patch(b.Alice, op.ID, 1, entries.OperationPatch{Account: &b.Joint})
	if moved.Account != b.Joint || moved.Version != 2 || len(moved.Splits) != 1 ||
		b.Balance(b.Alice, b.Joint) != "480.00" || b.Balance(b.Alice, b.Private) != "1000.00" {
		t.Fatalf("moved = %+v", moved)
	}
	history := func(who store.Who) []ledger.Entry {
		t.Helper()
		list, err := b.History(ctx, who, op.ID)
		b.Must(err)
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
	b.Patch(b.Alice, op.ID, 2, entries.OperationPatch{Account: &b.Private})
	theirs = history(b.Bruno)
	if len(theirs) != 2 || theirs[0].Action != "moved" || theirs[0].After != nil || theirs[0].Before.Account != b.Joint {
		t.Fatalf("Bruno reads %+v", theirs)
	}
	for _, f := range []func() error{
		func() error { _, err := b.Entries.GetOperation(ctx, b.Bruno, op.ID); return err },
		func() error {
			_, err := b.Entries.UpdateOperation(ctx, b.Bruno, op.ID, 2, entries.OperationPatch{})
			return err
		},
		func() error { return drop(b, b.Bruno, op.ID, 2) },
	} {
		ledgertest.Code(t, f(), "not_found")
	}
}

func TestPayeeStaysPrivate(t *testing.T) {
	b := ledgertest.New(t)
	in := b.Spend(b.Private, "-1.00")
	in.Payee = "Dentist"
	mine := b.Create(b.Alice, in)
	// The same name from someone who cannot see it: a new payee of their own, and nothing said.
	b.Must(b.Accounts.SetAccess(ctx, b.Alice, b.Euros, b.Bruno.User, terms.LevelEdit))
	theirs := b.Create(b.Bruno, entries.OperationInput{ID: uuid.NewV7(), Account: b.Euros, Amount: ledgertest.Amount("EUR", "-1.00"),
		OperatedOn: ledgertest.Date("2026-02-01"), Payee: " DENTIST "})
	if theirs.Payee != "DENTIST" || *theirs.PayeeID == *mine.PayeeID {
		t.Fatalf("theirs = %+v", theirs)
	}
	// The one a caller sees is reused.
	in = b.Spend(b.Private, "-2.00")
	in.Payee = "dentist"
	// The common one first: Bruno's became so when he used it where Alice reads.
	if again := b.Create(b.Alice, in); again.Payee != "DENTIST" || *again.PayeeID != *theirs.PayeeID {
		t.Fatalf("again = %+v", again)
	}
	empty := ""
	if got := b.Patch(b.Alice, mine.ID, 1, entries.OperationPatch{Payee: &empty}); got.Payee != "" || got.PayeeID != nil {
		t.Fatalf("removed = %+v", got)
	}
}

func TestListOperations(t *testing.T) {
	b := ledgertest.New(t)
	add := func(account uuid.UUID, a, day, payee, note string) entries.Operation {
		in := b.Spend(account, a)
		in.OperatedOn, in.Payee, in.Note = ledgertest.Date(day), payee, note
		return b.Create(b.Alice, in)
	}
	add(b.Joint, "-1.00", "2026-02-01", "Épicerie du Marché", "")
	add(b.Joint, "-2.00", "2026-02-02", "", "rabais 50% à l'ÉPICERIE")
	add(b.Joint, "-4.00", "2150-01-01", "Bœuf & Co", "")
	b.Move(b.Alice, add(b.Joint, "-8.00", "2026-02-04", "", "a_b"), "cancel")
	add(b.Private, "-16.00", "2026-02-05", "Secret epicerie", "")
	list := func(who store.Who, f entries.ListFilter) (entries.Page, []string) {
		t.Helper()
		page, err := b.Entries.ListOperations(ctx, who, f)
		b.Must(err)
		var got []string
		for _, o := range page.Operations {
			got = append(got, o.Amount.String())
		}
		return page, got
	}
	page, got := list(b.Bruno, entries.ListFilter{})
	if !slices.Equal(got, []string{"-4.00", "-8.00", "-2.00", "-1.00"}) || page.Count != 4 ||
		len(page.Totals) != 1 || page.Totals[0].String() != "-3.00" || page.NextCursor != "" {
		t.Fatalf("Bruno = %v %+v", got, page)
	}
	if page, _ := list(b.Alice, entries.ListFilter{}); page.Count != 5 || page.Totals[0].String() != "-19.00" {
		t.Fatalf("Alice = %+v", page)
	}
	for text, want := range map[string][]string{
		"epicerie": {"-2.00", "-1.00"}, "ÉPICERIE": {"-2.00", "-1.00"}, "boeuf": {"-4.00"}, "50%": {"-2.00"},
		"a_b": {"-8.00"}, "%": {"-2.00"}, "_": {"-8.00"}, "secret": nil,
	} {
		if _, got := list(b.Bruno, entries.ListFilter{Text: text}); !slices.Equal(got, want) {
			t.Errorf("%q = %v, want %v", text, got, want)
		}
	}
	for name, c := range map[string]struct {
		f    entries.ListFilter
		want int
	}{
		"account": {entries.ListFilter{Account: &b.Joint}, 4}, "hidden account": {entries.ListFilter{Account: &b.Private}, 0},
		"dates": {entries.ListFilter{From: "2026-02-02", To: "2026-02-04"}, 2}, "category": {entries.ListFilter{Category: &b.Food}, 4},
		"other category": {entries.ListFilter{Category: &b.Fees}, 0}, "state": {entries.ListFilter{State: "planned"}, 1},
	} {
		if page, _ := list(b.Bruno, c.f); page.Count != c.want {
			t.Errorf("%s: count = %d, want %d", name, page.Count, c.want)
		}
	}
	// Pages hold still while others insert, and count the whole selection.
	first, got := list(b.Bruno, entries.ListFilter{Limit: 3})
	if len(got) != 3 || first.NextCursor == "" || first.Count != 4 {
		t.Fatalf("first = %v %+v", got, first)
	}
	add(b.Joint, "-32.00", "2200-01-01", "", "")
	rest, got := list(b.Bruno, entries.ListFilter{Limit: 3, Cursor: first.NextCursor})
	if !slices.Equal(got, []string{"-1.00"}) || rest.NextCursor != "" || rest.Count != 5 {
		t.Fatalf("rest = %v %+v", got, rest)
	}
	for _, f := range []entries.ListFilter{{Cursor: "nonsense"}, {From: "yesterday"}, {State: "cleared"}, {Limit: 501}} {
		_, err := b.Entries.ListOperations(ctx, b.Bruno, f)
		ledgertest.Code(t, err, "invalid_request")
	}
}

func TestSuggestPayees(t *testing.T) {
	b := ledgertest.New(t)
	add := func(who store.Who, account uuid.UUID, day, payee string, category *uuid.UUID) {
		in := b.Spend(account, "-1.00")
		in.OperatedOn, in.Payee, in.Splits[0].Category = ledgertest.Date(day), payee, category
		b.Create(who, in)
	}
	add(b.Alice, b.Joint, "2026-02-01", "Café", &b.Food)
	add(b.Alice, b.Joint, "2026-02-03", "Café", &b.Fees)
	add(b.Alice, b.Joint, "2026-02-09", "Cinema", &b.Food)
	add(b.Alice, b.Joint, "2026-02-02", "Carwash", &b.Food)
	add(b.Alice, b.Private, "2026-03-01", "Casino", &b.Food)
	for range 3 {
		add(b.Alice, b.Private, "2026-03-01", "Café", &b.Food)
	}
	suggest := func(who store.Who, prefix string) (got []names.PayeeSuggestion, names []string) {
		t.Helper()
		got, err := b.Names.SuggestPayees(ctx, who, prefix)
		b.Must(err)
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
	in := b.Spend(b.Joint, "-2.00")
	in.Payee, in.OperatedOn = "Cinema", ledgertest.Date("2026-04-01")
	in.Splits = []entries.SplitInput{{Amount: ledgertest.Amount("CHF", "-1.00")}, {Amount: ledgertest.Amount("CHF", "-1.00")}}
	b.Create(b.Alice, in)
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
	b := ledgertest.New(t)
	op := b.Create(b.Alice, b.Spend(b.Joint, "-1.00"))
	for _, skip := range []bool{false, true} {
		b.SetSkipAccessChecks(skip)
		_, err := b.Entries.CreateOperation(ctx, b.Chloe, b.Spend(b.Joint, "-1.00"))
		refusal := map[bool]string{false: "forbidden", true: "not_found"}[skip]
		ledgertest.Code(t, err, refusal)
		ledgertest.Code(t, drop(b, b.Chloe, op.ID, 1), refusal)
		_, err = b.Entries.Transition(ctx, b.Chloe, op.ID, 1, "clear")
		ledgertest.Code(t, err, refusal)
		_, err = b.Entries.UpdateOperation(ctx, b.Chloe, op.ID, 1, entries.OperationPatch{Note: new("x")})
		ledgertest.Code(t, err, refusal)
		_, err = b.Entries.GetOperation(ctx, b.David, op.ID)
		ledgertest.Code(t, err, "not_found")
		page, err := b.Entries.ListOperations(ctx, b.David, entries.ListFilter{})
		b.Must(err)
		if page.Count != 0 {
			t.Fatalf("David sees %d", page.Count)
		}
	}
	if got := b.Get(b.Alice, op.ID); got.Version != 1 || got.Status != "entered" {
		t.Fatalf("op = %+v", got)
	}
}

// Amounts are compared without sign, in the currency of each operation.
func TestSearchAmounts(t *testing.T) {
	b := ledgertest.New(t)
	add := func(account uuid.UUID, a, payee string) {
		in := b.Spend(account, a)
		in.Payee = payee
		b.Create(b.Alice, in)
	}
	add(b.Joint, "-49.90", "Coop")
	add(b.Joint, "50.00", "Coop")
	add(b.Joint, "-120.00", "Garage")
	add(b.Joint, "-7.00", "Kiosk 49.90")
	add(b.Private, "-49.90", "Coop")
	for name, c := range map[string]struct {
		f    entries.ListFilter
		want []string
	}{
		"over":          {entries.ListFilter{AmountGt: "49.90"}, []string{"-120.00", "50.00"}},
		"from":          {entries.ListFilter{AmountGte: "50"}, []string{"-120.00", "50.00"}},
		"under":         {entries.ListFilter{AmountLt: "49.90"}, []string{"-7.00"}},
		"up to":         {entries.ListFilter{AmountLte: "49.9"}, []string{"-49.90", "-7.00"}},
		"with text":     {entries.ListFilter{Text: "coop", AmountGt: "49.95"}, []string{"50.00"}},
		"text or exact": {entries.ListFilter{Text: "49.90", OrAmount: "49.90"}, []string{"-49.90", "-7.00"}},
		"currency":      {entries.ListFilter{AmountGte: "0", AmountCurrency: "EUR"}, nil},
		"both currency": {entries.ListFilter{Currency: "CHF", AmountCurrency: "EUR"}, nil},
	} {
		page, err := b.Entries.ListOperations(ctx, b.Bruno, c.f)
		b.Must(err)
		var got []string
		for _, o := range page.Operations {
			got = append(got, o.Amount.String())
		}
		slices.Sort(got)
		if !slices.Equal(got, c.want) || page.Count != len(c.want) {
			t.Errorf("%s = %v (%d), want %v", name, got, page.Count, c.want)
		}
	}
	for _, bad := range []entries.ListFilter{
		{AmountGt: "-1"}, {AmountGte: "1,5"}, {AmountLt: "1e3"}, {AmountLte: "NaN"}, {OrAmount: "5"}, {Text: "a", OrAmount: " 5"},
		{AmountGt: "1234567890123456"}, {AmountCurrency: "XXX"},
	} {
		_, err := b.Entries.ListOperations(ctx, b.Bruno, bad)
		ledgertest.Code(t, err, "invalid_request")
	}
}

// What a query string can hold and the database cannot is refused, not failed.
func TestSearchInput(t *testing.T) {
	b := ledgertest.New(t)
	for _, text := range []string{"a\x00b", "a\xffb", strings.Repeat("é", 101)} {
		_, err := b.Entries.ListOperations(ctx, b.Bruno, entries.ListFilter{Text: text})
		ledgertest.Code(t, err, "invalid_request")
		_, err = b.Names.SuggestPayees(ctx, b.Bruno, text)
		ledgertest.Code(t, err, "invalid_request")
	}
	long := strings.Repeat("é", 100)
	_, err := b.Entries.ListOperations(ctx, b.Bruno, entries.ListFilter{Text: long})
	b.Must(err)
	_, err = b.Names.SuggestPayees(ctx, b.Bruno, long)
	b.Must(err)
}

// The usual amount of a payee comes from what the caller reads alone: neither its value nor the count of
// five moves with an account of another, with the Go checks or without them.
func TestUsualAmountOfAPayee(t *testing.T) {
	b := ledgertest.New(t)
	add := func(account uuid.UUID, a string) {
		in := b.Spend(account, a)
		in.Payee = "Café"
		b.Create(b.Alice, in)
	}
	usual := func(who store.Who) []money.Money {
		t.Helper()
		got, err := b.Names.SuggestPayees(ctx, who, "Café")
		b.Must(err)
		return got[0].Usual
	}
	for _, a := range []string{"-10.00", "-20.00", "-30.00", "-41.00"} {
		add(b.Joint, a)
	}
	add(b.Private, "-500.00")
	for _, skip := range []bool{false, true} {
		b.SetSkipAccessChecks(skip)
		if got := usual(b.Bruno); got != nil {
			t.Fatalf("four read and one unread (skip %v) = %v", skip, got)
		}
	}
	b.SetSkipAccessChecks(false)
	for _, a := range []string{"-50.00", "-60.00"} {
		add(b.Joint, a)
	}
	// Six read: the mean of the two middle ones.
	for _, skip := range []bool{false, true} {
		b.SetSkipAccessChecks(skip)
		if got := usual(b.Bruno); !slices.Equal(got, []money.Money{ledgertest.Amount("CHF", "35.50")}) {
			t.Fatalf("Bruno (skip %v) = %v", skip, got)
		}
		if got := usual(b.Alice); !slices.Equal(got, []money.Money{ledgertest.Amount("CHF", "41.00")}) {
			t.Fatalf("Alice (skip %v) = %v", skip, got)
		}
	}
}

// drop is the refusal of a deletion.
func drop(b ledgertest.Book, who store.Who, id uuid.UUID, version int) error {
	_, err := b.Entries.DeleteOperation(ctx, who, id, version)
	return err
}
