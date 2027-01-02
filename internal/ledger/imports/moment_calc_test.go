package imports

import (
	"testing"
	"uuid"

	"github.com/fjacquet/go-bankfiles/statement"
	"github.com/fjacquet/talent/internal/money"
)

func francs(t *testing.T, amount, currency string) *money.Money {
	t.Helper()
	m, err := money.Parse(amount, currency)
	if err != nil {
		t.Fatal(err)
	}
	return &m
}

// half is a new row of a file that the bank marks as one side of a transfer.
func half(t *testing.T, account uuid.UUID, amount, currency, at string) *importRow {
	t.Helper()
	m := francs(t, amount, currency)
	return &importRow{account: account, amount: m, moved: m, decision: "new", day: dayNumber(at[:10]),
		data: storedRow{Row: &statement.Row{Kind: "transfer", OperatedOn: at[:10], At: at}}}
}

func TestPocketsPairByTheirSecond(t *testing.T) {
	current, savings := uuid.NewV7(), uuid.NewV7()
	d := &importDraft{rows: []*importRow{
		half(t, current, "-1", "CHF", "2026-01-05T10:00:00"), half(t, savings, "1", "CHF", "2026-01-06T11:00:00"),
		half(t, current, "-1", "CHF", "2026-01-06T11:00:00"), half(t, savings, "1", "CHF", "2026-01-05T10:00:00"),
	}}
	halvesInFile(d)
	for i, want := range []int{3, 2, 1, 0} {
		if d.rows[i].pair != d.rows[want] {
			t.Errorf("row %d is not paired with row %d", i, want)
		}
	}
}

// The books hold a payment of the same amount a few days later: the side of the same second, in the file, wins.
func TestTheSideOfTheSameFileWinsOverTheBooks(t *testing.T) {
	current, savings, bank := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	const at = "2026-01-05T10:00:00"
	plain := func() *candidate {
		m := francs(t, "-5", "CHF")
		return &candidate{id: uuid.NewV7(), account: bank, amount: *m, transferred: *m, day: dayNumber("2026-01-08"), date: "2026-01-08", state: "posted", simple: true}
	}
	for name, c := range map[string]*candidate{"a payment": plain(), "half a transfer": waiting(t, bank, "-5", "camt", "2026-01-08T09:00:00")} {
		out, in := half(t, current, "-5", "CHF", at), half(t, savings, "5", "CHF", at)
		alone := half(t, savings, "5", "CHF", "2026-01-06T11:00:00")
		d := &importDraft{source: "revolut", rows: []*importRow{out, in, alone}, editable: map[uuid.UUID]editableAccount{current: {}, savings: {}, bank: {}}}
		halves(d, []*candidate{c}, map[uuid.UUID]bool{})
		if out.pair != in || in.pair != out || in.decision != "new" || len(in.targets) != 1 {
			t.Errorf("%s: decision %q, reason %q, %d targets", name, in.decision, in.reason, len(in.targets))
		}
		// A row without its other side in the file is still offered what the books hold.
		if len(alone.targets) != 1 || alone.targets[0].Operation == nil {
			t.Errorf("%s: nothing is offered to the row alone", name)
		}
	}
}

func TestInvestmentTransferAcrossCurrencies(t *testing.T) {
	pocket, broker, other := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	const at = "2026-01-05T10:00:00"
	from := func(account uuid.UUID, amount, currency, second string) *candidate {
		m := francs(t, amount, currency)
		return &candidate{id: uuid.NewV7(), account: account, amount: *m, transferred: *m, awaiting: true, state: "posted",
			day: dayNumber(second[:10]), seconds: []string{second}}
	}
	for name, x := range map[string]struct {
		list             []*candidate
		decision, reason string
		targets          int
	}{
		"another currency":     {[]*candidate{from(pocket, "-100", "CHF", at)}, "new", "other_half", 1},
		"seven seconds":        {[]*candidate{from(pocket, "-100", "CHF", "2026-01-05T10:00:07")}, "new", "other_half", 1},
		"nine seconds":         {[]*candidate{from(pocket, "-100", "CHF", "2026-01-05T10:00:09")}, "new", "", 0},
		"another broker":       {[]*candidate{from(other, "-100", "CHF", at)}, "new", "", 0},
		"the same way":         {[]*candidate{from(pocket, "100", "CHF", at)}, "new", "", 0},
		"other sum of dollars": {[]*candidate{from(pocket, "-100", "USD", at)}, "new", "", 0},
		"two of them":          {[]*candidate{from(pocket, "-100", "CHF", at), from(pocket, "-90", "EUR", at)}, "check", "several_halves", 2},
	} {
		r := half(t, broker, "110", "USD", at)
		d := &importDraft{rows: []*importRow{r}, editable: map[uuid.UUID]editableAccount{
			pocket: {currency: "CHF"}, broker: {currency: "USD", invest: true}, other: {currency: "CHF", invest: true}}}
		halves(d, x.list, map[uuid.UUID]bool{})
		if r.decision != x.decision || r.reason != x.reason || len(r.targets) != x.targets {
			t.Errorf("%s: %s, %q, %d targets", name, r.decision, r.reason, len(r.targets))
		}
	}
}

const paidAt = "2026-01-05T10:00:00"

// coin is a new row of a file of crypto, as read: the fee of a buy on top of its value, that of a sale taken off.
func coin(t *testing.T, kind, amount, moved, fee string) *importRow {
	t.Helper()
	return &importRow{account: uuid.NewV7(), amount: francs(t, amount, "CHF"), moved: francs(t, moved, "CHF"), fee: francs(t, fee, "CHF"),
		decision: "new", fingerprint: "row:1:x", day: dayNumber(paidAt[:10]),
		data: storedRow{Row: &statement.Row{OperatedOn: paidAt[:10], At: paidAt, Security: &statement.Movement{Kind: kind, Crypto: true}}}}
}

func paying(t *testing.T, amount, at string) *candidate {
	t.Helper()
	m := francs(t, amount, "CHF")
	return &candidate{id: uuid.NewV7(), account: uuid.NewV7(), amount: *m, transferred: *m, awaiting: true, state: "posted", seconds: []string{at}}
}

// settle runs the two steps of a file of crypto over rows.
func settle(rows []*importRow, list []*candidate) {
	d := &importDraft{format: "revolut-crypto", rows: rows, editable: map[uuid.UUID]editableAccount{}}
	paidByBank(d, list)
	waitForBank(d)
}

func TestPaidByBank(t *testing.T) {
	for name, x := range map[string]struct {
		kind, amount, moved, fee string
		bank, at                 string
		want                     string // decision, reason, amount, moved, fee
	}{
		"fee within the value": {"buy", "-101", "-100", "1", "-100", paidAt, "new other_half -100.00 -99.00 1.00"},
		"fee on top":           {"buy", "-101", "-100", "1", "-101", "2026-01-05T10:00:02", "new other_half -101.00 -100.00 1.00"},
		"another amount":       {"buy", "-101", "-100", "1", "-90", paidAt, "check bank_amount -101.00 -100.00 1.00"},
		"another moment":       {"buy", "-101", "-100", "1", "-101", "2026-01-05T10:00:03", "ignored no_bank_line -101.00 -100.00 1.00"},
		"the other way":        {"buy", "-101", "-100", "1", "101", paidAt, "ignored no_bank_line -101.00 -100.00 1.00"},
		"a sale":               {"sell", "49", "50", "1", "49", paidAt, "new other_half 49.00 50.00 1.00"},
		"a sale, its value":    {"sell", "49", "50", "1", "50", paidAt, "check bank_amount 49.00 50.00 1.00"},
		"a reward":             {"reward", "0", "0", "0", "-1", paidAt, "new  0.00 0.00 0.00"},
	} {
		r, c := coin(t, x.kind, x.amount, x.moved, x.fee), paying(t, x.bank, x.at)
		settle([]*importRow{r}, []*candidate{c})
		if got := r.decision + " " + r.reason + " " + r.amount.String() + " " + r.moved.String() + " " + r.fee.String(); got != x.want {
			t.Errorf("%s: %s, want %s", name, got, x.want)
		}
		if joined := r.paid != nil && *r.paid == c.id; joined != (r.reason == "other_half") {
			t.Errorf("%s: targets = %+v", name, r.targets)
		}
		if (r.spare != "") != (r.decision == "ignored") {
			t.Errorf("%s: spare = %q", name, r.spare)
		}
	}
}

func TestPaidByBankTakesEachLineOnce(t *testing.T) {
	a, b, c := coin(t, "buy", "-101", "-100", "1"), coin(t, "buy", "-101", "-100", "1"), coin(t, "buy", "-20", "-20", "0")
	settle([]*importRow{a, b, c}, []*candidate{paying(t, "-20", paidAt), paying(t, "-101", paidAt)})
	if a.reason != "other_half" || b.reason != "no_bank_line" || c.reason != "other_half" {
		t.Fatalf("reasons = %q, %q, %q", a.reason, b.reason, c.reason)
	}
	// The line of the full amount first, whatever the order of the file.
	within, onTop := coin(t, "buy", "-101", "-100", "1"), coin(t, "buy", "-100", "-99", "1")
	settle([]*importRow{within, onTop}, []*candidate{paying(t, "-100", paidAt)})
	if within.reason != "no_bank_line" || onTop.reason != "other_half" {
		t.Fatalf("reasons = %q, %q", within.reason, onTop.reason)
	}
	// Another account of securities pays nothing; a validated statement keeps its line, which still pays.
	r, broker, locked := coin(t, "buy", "-101", "-100", "1"), paying(t, "-101", paidAt), paying(t, "-101", paidAt)
	locked.locked = true
	d := &importDraft{format: revolutCrypto, rows: []*importRow{r}, editable: map[uuid.UUID]editableAccount{broker.account: {invest: true}}}
	paidByBank(d, []*candidate{broker})
	if r.paid != nil {
		t.Fatal("paid by another broker")
	}
	paidByBank(d, []*candidate{broker, locked})
	if r.paid == nil || *r.paid != locked.id {
		t.Fatalf("paid = %v", r.paid)
	}
}

// waiting is a side of a transfer in the books that awaits the other, from a file of source.
func waiting(t *testing.T, account uuid.UUID, amount, source string, at string) *candidate {
	t.Helper()
	m := francs(t, amount, "CHF")
	c := &candidate{id: uuid.NewV7(), account: account, amount: *m, transferred: *m, awaiting: true, state: "posted", day: dayNumber(at[:10])}
	if source != "" {
		c.seconds, c.sources, c.fingerprints = []string{at}, []string{source}, []string{"row:1:" + at}
	}
	return c
}

// The books hold one side of a daily move: only that of its own second takes it, without a question.
func TestDailyMovesJoinTheirOwnDay(t *testing.T) {
	current, savings := uuid.NewV7(), uuid.NewV7()
	monday := waiting(t, current, "-1", "revolut", "2026-01-05T10:00:00")
	rows := []*importRow{half(t, savings, "1", "CHF", "2026-01-05T10:00:00"), half(t, savings, "1", "CHF", "2026-01-06T11:00:00")}
	d := &importDraft{format: "revolut", source: "revolut", rows: rows, editable: map[uuid.UUID]editableAccount{current: {}, savings: {}}}
	halves(d, []*candidate{monday}, map[uuid.UUID]bool{})
	if rows[0].reason != "other_half" || rows[1].reason != "" || rows[0].decision != "new" || rows[1].decision != "new" {
		t.Fatalf("reasons = %q, %q", rows[0].reason, rows[1].reason)
	}
	// Another kind of file has its own clock: the amount and the day speak.
	r := half(t, savings, "1", "CHF", "2026-01-06T11:00:00")
	d.rows = []*importRow{r}
	halves(d, []*candidate{waiting(t, current, "-1", "csv:x", "2026-01-05T10:00:00")}, map[uuid.UUID]bool{})
	if r.reason != "other_half" {
		t.Fatalf("another source: %q", r.reason)
	}
}

// The accounts taken back and given again find the side that the file of crypto wrote.
func TestBankLineFindsTheMoneyOfItsTrade(t *testing.T) {
	pocket, coins, other := uuid.NewV7(), uuid.NewV7(), uuid.NewV7()
	for name, x := range map[string]struct {
		from   uuid.UUID
		source string
		want   string
	}{"the account of crypto": {coins, "", "other_half"}, "an account of money": {other, "", ""}, "a line of a bank": {coins, "revolut-invest", ""}} {
		r := half(t, pocket, "-100", "CHF", paidAt)
		r.data.Row.Kind = "exchange"
		d := &importDraft{format: "revolut", source: "revolut", rows: []*importRow{r},
			editable: map[uuid.UUID]editableAccount{pocket: {}, coins: {invest: true}, other: {}}}
		halves(d, []*candidate{waiting(t, x.from, "100", x.source, paidAt)}, map[uuid.UUID]bool{})
		if r.reason != x.want {
			t.Errorf("%s: %q", name, r.reason)
		}
	}
}

// A payment by card of the moment of a top-up is no side of it.
func TestAPlainRowIsNoSideOfATopUp(t *testing.T) {
	card, broker := uuid.NewV7(), uuid.NewV7()
	r := half(t, card, "-5", "EUR", paidAt)
	r.data.Row.Kind = ""
	d := &importDraft{rows: []*importRow{r}, editable: map[uuid.UUID]editableAccount{card: {}, broker: {invest: true}}}
	halves(d, []*candidate{waiting(t, broker, "110", "revolut-invest", paidAt)}, map[uuid.UUID]bool{})
	if len(r.targets) != 0 {
		t.Fatalf("targets = %+v", r.targets)
	}
}

// What the bank took instead is shown, and is no choice.
func TestAnotherAmountShowsTheBankLine(t *testing.T) {
	r, c := coin(t, "buy", "-101", "-100", "1"), paying(t, "-90", paidAt)
	settle([]*importRow{r}, []*candidate{c})
	if len(r.targets) != 1 || r.targets[0].Kind != "same" || r.targets[0].Amount.String() != "-90.00" {
		t.Fatalf("targets = %+v", r.targets)
	}
}

// joinsBank says whether the other side is written: not for a trade said to be no transfer.
func TestJoinsBank(t *testing.T) {
	id := uuid.NewV7()
	for name, x := range map[string]struct {
		row  importRow
		want bool
	}{
		"tied":              {importRow{paid: &id, reason: "other_half"}, true},
		"not a transfer":    {importRow{paid: &id, reason: "other_half", choice: &Choice{New: true}}, false},
		"typed, added anew": {importRow{paid: &id, reason: "in_books", choice: &Choice{New: true}}, true},
		"not tied":          {importRow{reason: "other_half"}, false},
	} {
		if got := x.row.joinsBank(); got != x.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}

// A second reading of a trade whose fee was within its value finds it as it was written.
func TestKnownBuyKeepsTheFeeOfTheBank(t *testing.T) {
	for held, want := range map[string]string{"-100": "known", "-101": "known", "-90": "rejected"} {
		r := coin(t, "buy", "-101", "-100", "1")
		r.decision = "known"
		d := &importDraft{format: "revolut-crypto", rows: []*importRow{r}}
		if err := d.reconcile(func(uuid.UUID, string) money.Money { return *francs(t, held, "CHF") },
			func(uuid.UUID, string) []string { return nil }); err != nil {
			t.Fatal(err)
		}
		if r.decision != want {
			t.Errorf("held %s: %s", held, r.decision)
		}
	}
}

// A side that awaits its other one takes a plain row alone; one that looks like a purchase is asked.
func TestPurchaseOfTheAmountOfATransferIsAsked(t *testing.T) {
	savings, category := uuid.NewV7(), uuid.NewV7()
	for name, x := range map[string]struct {
		known    *uuid.UUID
		rule     *ImportRule
		decision string
	}{
		"nothing known":           {nil, nil, "new other_half"},
		"a known name":            {&category, nil, "check maybe_half"},
		"a rule with a category":  {nil, &ImportRule{Category: &category}, "check maybe_half"},
		"a rule without category": {nil, &ImportRule{}, "new other_half"},
	} {
		r := half(t, uuid.NewV7(), "-50", "CHF", "2026-01-07")
		r.data.Row.Kind, r.data.Row.At, r.known, r.rule = "", "", x.known, x.rule
		m := francs(t, "50", "CHF")
		c := &candidate{id: uuid.NewV7(), account: savings, amount: *m, transferred: *m, awaiting: true, state: "posted", day: dayNumber("2026-01-05")}
		halves(&importDraft{rows: []*importRow{r}, editable: map[uuid.UUID]editableAccount{}}, []*candidate{c}, map[uuid.UUID]bool{})
		if got := r.decision + " " + r.reason; got != x.decision || len(r.targets) != 1 {
			t.Errorf("%s: %s, %d targets", name, got, len(r.targets))
		}
	}
}
