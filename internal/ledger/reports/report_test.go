package reports_test

import (
	"context"
	"errors"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/reports"
	"github.com/fjacquet/talent/internal/ledger/securities"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
)

var ctx = context.Background()

// report is a family with a parent category, refunds, a fee, an exchange, no category, a closed
// account, one that Bruno does not see and one of which he sees the balance alone.
func report(t *testing.T) (b ledgertest.Book, veg, market uuid.UUID) {
	b = ledgertest.New(t).At("2026-04-15T10:00:00Z")
	cat, err := b.Names.CreateCategory(ctx, b.Alice, names.CategoryInput{Name: "Vegetables", Sense: "expense", Parent: &b.Food})
	b.Must(err)
	veg = cat.ID
	add := func(account uuid.UUID, day, total, payee string, lines ...entries.SplitInput) entries.Operation {
		in := b.Spend(account, total)
		in.OperatedOn, in.Payee, in.Splits = ledgertest.Date(day), payee, lines
		return b.Create(b.Alice, in)
	}
	line := func(category *uuid.UUID, a string) entries.SplitInput {
		return entries.SplitInput{Category: category, Amount: ledgertest.Amount("CHF", a)}
	}
	first := add(b.Joint, "2026-02-03", "-100.00", "Market", line(&b.Food, "-60.00"), line(&veg, "-40.00"))
	market = *first.PayeeID
	add(b.Joint, "2026-02-10", "10.00", "Market", line(&veg, "10.00")) // refund
	add(b.Joint, "2026-02-11", "-7.00", "")                            // no category, spent
	add(b.Joint, "2026-02-12", "20.00", "")                            // no category, received
	add(b.Joint, "2026-03-05", "-5.00", "", entries.SplitInput{Kind: "adjustment", Amount: ledgertest.Amount("CHF", "-5.00")})
	b.Move(b.Alice, add(b.Joint, "2026-03-06", "-999.00", "Market", line(&b.Food, "-999.00")), "cancel")
	add(b.Joint, "2150-01-01", "-888.00", "Market", line(&b.Food, "-888.00")) // planned
	add(b.Private, "2026-03-07", "-300.00", "Secret", line(&b.Food, "-300.00"))
	fee := ledgertest.Amount("CHF", "2.00")
	in := ledgertest.Chf(b.Joint, b.Euros, "50.00")
	in.Received, in.Fee, in.FeeCategory, in.Date = ledgertest.Amount("EUR", "53.00"), &fee, &b.Fees, "2026-03-09"
	b.Transfer(b.Alice, in)
	return b, veg, market
}

func rows(list []reports.ReportRow) (s []string) {
	for _, r := range list {
		name := r.Name
		if r.Direct {
			name += " (direct)"
		}
		s = append(s, name+" "+r.Total.String()+" "+strconv.Itoa(r.Count))
		for _, c := range rows(r.Children) {
			s = append(s, "  "+c)
		}
	}
	return s
}

func TestSpendingReport(t *testing.T) {
	b, veg, market := report(t)
	query := func(by string) reports.SpendingQuery {
		return reports.SpendingQuery{From: "2026-01-01", To: "2026-12-31", By: by}
	}
	for _, test := range []struct {
		name            string
		who             store.Who
		query           reports.SpendingQuery
		spent, received []string
		total           string
	}{
		{"by category", b.Bruno, query("category"),
			[]string{"Food 90.00 2", "  Food (direct) 60.00 1", "  Vegetables 30.00 2", " 7.00 1", "Fees 2.00 1"},
			[]string{" 20.00 1"}, "99.00"},
		{"by payee", b.Bruno, query("payee"), []string{"Market 90.00 2", " 9.00 2"}, []string{" 20.00 1"}, "99.00"},
		{"by account", b.Bruno, query("account"), []string{"Joint 99.00 4"}, []string{"Joint 20.00 1"}, "99.00"},
		{"Alice sees hers", b.Alice, query("account"), []string{"Private 300.00 1", "Joint 99.00 4"}, []string{"Joint 20.00 1"}, "399.00"},
		{"a category and its children", b.Bruno, reports.SpendingQuery{By: "category", Category: &b.Food},
			[]string{"Food 90.00 2", "  Food (direct) 60.00 1", "  Vegetables 30.00 2"}, nil, "90.00"},
		{"an account out of sight", b.Bruno, reports.SpendingQuery{By: "category", Account: &b.Private}, nil, nil, ""},
	} {
		out := b.SpendingOf(test.who, test.query)
		var spent, received []string
		total := ""
		for _, c := range out.Currencies {
			if c.Currency != "CHF" {
				t.Fatalf("%s: %s", test.name, c.Currency)
			}
			spent, received, total = rows(c.Spent.Rows), rows(c.Received.Rows), c.Spent.Total.String()
		}
		if !slices.Equal(spent, test.spent) || !slices.Equal(received, test.received) || total != test.total {
			t.Errorf("%s: %q %q %s", test.name, spent, received, total)
		}
	}
	// The totals are those of the summary.
	sum := b.SummaryLines(b.Bruno)
	if !slices.Equal(sum, []string{"CHF 99.00 20.00"}) {
		t.Fatalf("summary = %v", sum)
	}
	_, err := b.Reports.Spending(ctx, b.Bruno, reports.SpendingQuery{By: "color"})
	ledgertest.Code(t, err, "invalid_request")

	// Each row opens the list, whose count and total are those of the row.
	none, spent := true, "spent"
	for _, test := range []struct {
		name   string
		filter entries.ListFilter
		count  int
		total  string
	}{
		{"parent with children", entries.ListFilter{Category: &b.Food, Subcategories: true, Side: spent}, 2, "-90.00"},
		{"parent alone", entries.ListFilter{Category: &b.Food, Side: spent}, 1, "-60.00"},
		{"child", entries.ListFilter{Category: &veg, Side: spent}, 2, "-30.00"},
		{"without category", entries.ListFilter{Uncategorized: none, Side: spent}, 1, "-7.00"},
		{"without category, received", entries.ListFilter{Uncategorized: none, Side: "received"}, 1, "20.00"},
		{"payee", entries.ListFilter{Payee: &market, Side: spent}, 2, "-90.00"},
		{"without payee", entries.ListFilter{NoPayee: none, Side: spent}, 2, "-9.00"},
		{"account", entries.ListFilter{Account: &b.Joint, Side: spent}, 4, "-99.00"},
	} {
		test.filter.State, test.filter.Currency = "posted", "CHF"
		page, err := b.Entries.ListOperations(ctx, b.Bruno, test.filter)
		b.Must(err)
		var got []string
		for _, m := range page.Totals {
			if m.Currency == "CHF" {
				got = append(got, m.String())
			}
		}
		if page.Count != test.count || !slices.Equal(got, []string{test.total}) {
			t.Errorf("%s: %d %v", test.name, page.Count, got)
		}
		if test.name == "parent with children" && page.Operations[len(page.Operations)-1].MatchingAmount.String() != "-100.00" {
			t.Errorf("matching = %v", page.Operations[len(page.Operations)-1].MatchingAmount)
		}
	}
	_, err = b.Entries.ListOperations(ctx, b.Bruno, entries.ListFilter{Side: "lost"})
	ledgertest.Code(t, err, "invalid_request")
}

func worth(out reports.NetWorthReport) (s []string) {
	for _, c := range out.Currencies {
		for _, p := range c.Points {
			s = append(s, c.Currency+" "+string(p.Date)+" "+p.Balance.String())
		}
	}
	return s
}

func TestNetWorth(t *testing.T) {
	b, _, _ := report(t)
	out, err := b.Reports.NetWorth(ctx, b.Bruno, reports.NetWorthQuery{From: "2025-12-01", Step: "month"})
	b.Must(err)
	// Joint alone, from its opening; today's balance last. Savings is a balance only: left out.
	want := []string{"CHF 2026-01-31 500.00", "CHF 2026-02-28 423.00", "CHF 2026-03-31 368.00", "CHF 2026-04-15 368.00"}
	if got := worth(out); !slices.Equal(got, want) || out.LeftOut != 1 {
		t.Fatalf("Bruno = %v, %d", got, out.LeftOut)
	}
	// Hidden accounts are neither counted nor announced.
	if chloe, err := b.Reports.NetWorth(ctx, b.Chloe, reports.NetWorthQuery{From: "2026-04-01", Step: "year"}); err != nil || chloe.LeftOut != 0 ||
		!slices.Equal(worth(chloe), []string{"CHF 2026-04-15 368.00"}) {
		t.Fatalf("Chloe = %v %d %v", worth(chloe), chloe.LeftOut, err)
	}
	// A closed account counts while it was open; one that is out of the total does not.
	old, err := b.Accounts.CreateAccount(ctx, b.Alice, ledgertest.Cash("CHF", "40.00"))
	b.Must(err)
	in := ledgertest.Chf(old.ID, b.Private, "40.00")
	in.Date = "2026-03-20"
	b.Transfer(b.Alice, in)
	b.Must(b.Accounts.CloseAccount(ctx, b.Alice, old.ID))
	out, err = b.Reports.NetWorth(ctx, b.Alice, reports.NetWorthQuery{From: "2026-02-01", To: "2026-03-31", Step: "month"})
	b.Must(err)
	var francs []string
	for _, p := range worth(out) {
		if p[:3] == "CHF" {
			francs = append(francs, p)
		}
	}
	// 423 + 1000 + 2000 + 40, then 368 + 740 + 2000 + 0 still open at the end of March.
	want = []string{"CHF 2026-02-28 3463.00", "CHF 2026-03-31 3108.00"}
	if !slices.Equal(francs, want) || out.LeftOut != 0 {
		t.Fatalf("Alice = %v %d", francs, out.LeftOut)
	}
	no := false
	b.Must(b.Accounts.SetView(ctx, b.Alice, []accounts.View{{Account: b.Private, InTotal: &no}, {Account: b.Savings, InTotal: &no}}))
	out, err = b.Reports.NetWorth(ctx, b.Alice, reports.NetWorthQuery{From: "2026-03-01", To: "2026-03-31", Step: "quarter"})
	b.Must(err)
	if got := worth(out); !slices.Equal(got, []string{"CHF 2026-03-31 368.00", "EUR 2026-03-31 3053.00", "USD 2026-03-31 0.00"}) {
		t.Fatalf("quarter = %v", got)
	}
	_, err = b.Reports.NetWorth(ctx, b.Alice, reports.NetWorthQuery{Step: "decade"})
	ledgertest.Code(t, err, "invalid_request")
	_, err = b.Reports.NetWorth(ctx, b.Alice, reports.NetWorthQuery{From: "2026-03-02", To: "2026-03-01", Step: "month"})
	ledgertest.Code(t, err, "invalid_request")
}

// By day and by week the points are counted back from today, a month or a year of them unless told.
func TestNetWorthByDayAndWeek(t *testing.T) {
	b, _, _ := report(t)
	joint := func(from, to terms.Date, step string) (points []string) {
		out, err := b.Reports.NetWorth(ctx, b.Bruno, reports.NetWorthQuery{From: from, To: to, Step: step})
		b.Must(err)
		return worth(out)
	}
	if got := joint("", "", "day"); len(got) != 31 || got[0] != "CHF 2026-03-16 368.00" || got[30] != "CHF 2026-04-15 368.00" {
		t.Fatalf("days = %v", got)
	}
	// 53 weeks, of which those since the account opened; the same figures as by month on the same day.
	weeks := joint("", "", "week")
	if len(weeks) < 14 || len(weeks) > 53 || weeks[len(weeks)-1] != "CHF 2026-04-15 368.00" || weeks[len(weeks)-2][:14] != "CHF 2026-04-08" {
		t.Fatalf("weeks = %v", weeks)
	}
	if got := joint("2026-02-27", "2026-02-28", "day"); len(got) != 2 || got[1] != "CHF 2026-02-28 423.00" {
		t.Fatalf("two days = %v", got)
	}
	_, err := b.Reports.NetWorth(ctx, b.Bruno, reports.NetWorthQuery{From: "2020-01-01", Step: "day"})
	ledgertest.Code(t, err, "invalid_request")
}

// grand-livre.md: the change of net worth is the category, adjustment and transfer lines of the
// period, in each currency, on what one sees, over a period in which no account opens.
func TestNetWorthCrossCheck(t *testing.T) {
	seed := rand.Uint64()
	t.Logf("seed %d", seed)
	r := rand.New(rand.NewPCG(seed, 0))
	b := ledgertest.New(t).At("2026-12-20T10:00:00Z")
	accounts := []uuid.UUID{b.Joint, b.Private, b.Savings, b.Euros, b.Dollars}
	currency := []string{"CHF", "CHF", "CHF", "EUR", "USD"}
	money := func(c string) string { return strconv.Itoa(2+r.IntN(500)) + "." + strconv.Itoa(10+r.IntN(90)) }
	day := func() string {
		return time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC).AddDate(0, 0, r.IntN(330)).Format(time.DateOnly)
	}
	for range 120 {
		from, to := r.IntN(len(accounts)), r.IntN(len(accounts))
		a, d := money(currency[from]), day()
		sign := []string{"", "-"}[r.IntN(2)]
		switch kind := r.IntN(4); {
		case kind == 0 && from != to:
			in := ledgertest.Chf(accounts[from], accounts[to], a)
			in.Sent, in.Received, in.Date = ledgertest.Amount(currency[from], a), ledgertest.Amount(currency[to], money(currency[to])), terms.Date(d)
			if currency[from] == currency[to] {
				in.Received = in.Sent
			}
			if r.IntN(2) == 0 {
				fee := ledgertest.Amount(currency[from], "1.25")
				in.Fee, in.FeeCategory = &fee, &b.Fees
				if currency[from] == currency[to] {
					var err error
					in.Received, err = in.Sent.Add(fee.Neg())
					b.Must(err)
				}
			}
			b.Transfer(b.Alice, in)
		default:
			in := b.Spend(accounts[from], "1")
			in.Amount, in.OperatedOn = ledgertest.Amount(currency[from], sign+a), ledgertest.Date(d)
			in.Splits = []entries.SplitInput{{Amount: in.Amount}}
			if kind == 1 {
				in.Splits[0].Kind = "adjustment"
			}
			op := b.Create(b.Alice, in)
			if r.IntN(8) == 0 {
				b.Move(b.Alice, op, "cancel")
			}
		}
	}
	for _, who := range []store.Who{b.Alice, b.Bruno, b.Chloe} {
		out, err := b.Reports.NetWorth(ctx, who, reports.NetWorthQuery{From: "2026-01-01", To: "2026-12-20", Step: "month"})
		b.Must(err)
		for _, c := range out.Currencies {
			for i := 1; i < len(c.Points); i++ {
				var lines string
				b.Must(b.DB.Super.QueryRow(ctx, `SELECT coalesce(sum(s.amount), 0)::numeric(38,2)::text FROM talent.split s
					JOIN talent.operation o ON o.id = s.operation_id
					JOIN talent.account_access x ON x.account_id = o.account_id AND x.user_id = $1 AND x.level >= 2
					WHERE o.state = 'posted' AND o.currency = $2 AND o.op_date > $3::text::date AND o.op_date <= $4::text::date`,
					who.User, c.Currency, string(c.Points[i-1].Date), string(c.Points[i].Date)).Scan(&lines))
				change, err := c.Points[i].Balance.Add(c.Points[i-1].Balance.Neg())
				b.Must(err)
				if change.String() != lines {
					t.Fatalf("%s %s: net worth moved by %s, lines add up to %s", c.Currency, c.Points[i].Date, change, lines)
				}
			}
		}
	}
}

// "auto" takes the finest step that keeps the points under 400, from the oldest account when nobody says from when.
func TestNetWorthAutoStep(t *testing.T) {
	b, _, _ := report(t)
	opened := func(day string) {
		_, err := b.DB.Super.Exec(ctx, "UPDATE talent.account_private SET opening_date = $1::text::date", day)
		b.Must(err)
	}
	francs := func(from, to terms.Date) (days []terms.Date) {
		out, err := b.Reports.NetWorth(ctx, b.Bruno, reports.NetWorthQuery{From: from, To: to, Step: "auto"})
		b.Must(err)
		for _, p := range out.Currencies[0].Points {
			days = append(days, p.Date)
		}
		return days
	}
	opened("1960-01-01")
	// The clock says 2026-04-15: 400 days with it, then 401, then sixty years.
	if got := francs("2025-03-12", ""); len(got) != 400 || got[1] != "2025-03-13" {
		t.Fatalf("400 days = %d %v", len(got), got[:2])
	}
	if got := francs("2025-03-11", ""); len(got) != 58 || got[57] != "2026-04-15" || got[56] != "2026-04-08" {
		t.Fatalf("401 days = %d %v", len(got), got)
	}
	if got := francs("1966-04-15", ""); len(got) != 241 || got[0] != "1966-06-30" || got[1] != "1966-09-30" {
		t.Fatalf("60 years = %d %v", len(got), got[:2])
	}
	leap := francs("2024-02-28", "2024-03-31")
	if len(leap) != 33 || leap[1] != "2024-02-29" || len(slices.Compact(slices.Clone(leap))) != 33 {
		t.Fatalf("leap = %d %v", len(leap), leap)
	}
	// 400 weeks hold 2800 days with today: 2801 is the first that they do not.
	if got := francs("2018-08-16", ""); len(got) != 400 || got[398] != "2026-04-08" {
		t.Fatalf("2800 days = %d %v", len(got), got[:2])
	}
	if got := francs("2018-08-15", ""); len(got) != 93 || got[0] != "2018-08-31" || got[92] != "2026-04-15" {
		t.Fatalf("2801 days = %d %v", len(got), got[:2])
	}
	// Without from, only the accounts Bruno counts say where it starts: not Alice's private one, nor the one
	// whose balance alone he sees, both opened in 1960.
	_, err := b.DB.Super.Exec(ctx, "UPDATE talent.account_private SET opening_date = '2026-03-01' WHERE account_id = $1", b.Joint)
	b.Must(err)
	if got := francs("", ""); len(got) != 46 || got[0] != "2026-03-01" {
		t.Fatalf("no from = %d %v", len(got), got)
	}
}

// Days on which no account of a currency was open are points without a figure, not joined over.
func TestNetWorthGap(t *testing.T) {
	b, _, _ := report(t)
	later := ledgertest.Cash("USD", "7.00")
	later.OpeningDate = "2026-04-10"
	_, err := b.Accounts.CreateAccount(ctx, b.Alice, later)
	b.Must(err)
	_, err = b.DB.Super.Exec(ctx, "UPDATE talent.account SET closed_at = '2026-04-05T10:00:00Z' WHERE id = $1", b.Dollars)
	b.Must(err)
	out, err := b.Reports.NetWorth(ctx, b.Alice, reports.NetWorthQuery{From: "2026-04-01", Step: "day"})
	b.Must(err)
	for _, c := range out.Currencies {
		if c.Currency != "USD" {
			continue
		}
		var got string
		for _, p := range c.Points {
			if p.Balance == nil {
				got += "-"
			} else {
				got += "x"
			}
		}
		if got != "xxxx-----xxxxxx" {
			t.Fatalf("USD = %s", got)
		}
		return
	}
	t.Fatal("no USD")
}

// The line of one account: money and values as on its page, in the total or not, for who reads it.
func TestNetWorthOfOneAccount(t *testing.T) {
	b, h := ledgertest.InvestBook(t) // the clock says 2026-04-15
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-02", "buy", "10", "100.00", "5.00"))
	coin := b.Holding(b.Alice, b.Joint, "Sample Coin", "COIN", "USD")
	b.Trade(b.Alice, ledgertest.Deal(coin, "2026-03-02", "in", "0.5", "10.00", ""))
	b.Must(b.Securities.SetPrice(ctx, b.Alice, coin.ID, "2026-04-01", "30"))
	of := func(who store.Who, account uuid.UUID) (reports.NetWorthReport, error) {
		return b.Reports.NetWorth(ctx, who, reports.NetWorthQuery{Step: "auto", Account: &account})
	}
	ends := func(out reports.NetWorthReport) (s []string) {
		for _, c := range out.Currencies {
			p := c.Points[len(c.Points)-1]
			s = append(s, string(p.Date)+" "+p.Balance.String()+" "+c.Currency)
		}
		return s
	}

	joint := ledgertest.Find(t, b.AccountList(b.Alice), b.Joint)
	if joint.Balance.String() != "395.00" || len(joint.Values) != 2 || joint.Values[0].String() != "100.00" || joint.Values[1].String() != "15.00" {
		t.Fatalf("joint = %+v", joint)
	}
	want := []string{"2026-04-15 495.00 CHF", "2026-04-15 15.00 USD"}
	// Out of the total it answers all the same, and Alice's other accounts are not in its line.
	for _, inTotal := range []bool{true, false} {
		b.Must(b.Accounts.SetView(ctx, b.Alice, []accounts.View{{Account: b.Joint, InTotal: &inTotal}}))
		out, err := of(b.Alice, b.Joint)
		b.Must(err)
		if got := ends(out); !slices.Equal(got, want) || out.LeftOut != 0 || out.Currencies[0].Points[0].Date != "2026-01-01" {
			t.Fatalf("in total %v = %v %+v", inTotal, got, out)
		}
	}

	// Closed, it stops the day before.
	_, err := b.DB.Super.Exec(ctx, "UPDATE talent.account SET closed_at = '2026-04-05T10:00:00Z' WHERE id = $1", b.Euros)
	b.Must(err)
	out, err := of(b.Alice, b.Euros)
	b.Must(err)
	if got := ends(out); len(got) != 1 || got[0][:10] != "2026-04-04" {
		t.Fatalf("closed = %v", got)
	}

	// Bruno sees the balance alone of the joint account, and nothing of Alice's private one: both are
	// missing, with the Go checks and without.
	b.Must(b.Accounts.SetAccess(ctx, b.Alice, b.Joint, b.Bruno.User, terms.LevelBalance))
	for _, skip := range []bool{false, true} {
		b.SetSkipAccessChecks(skip)
		for _, account := range []uuid.UUID{b.Joint, b.Private, uuid.NewV7()} {
			if out, err := of(b.Bruno, account); !errors.Is(err, terms.ErrNotFound) {
				t.Fatalf("skip %v, account %v = %+v %v", skip, account, out, err)
			}
		}
	}
}

// A posted operation may be dated tomorrow, a price too: the account and the net worth count them on
// their last point, dated today, as the accounts page does. A day asked for stays that day.
func TestNetWorthTakesTomorrowAsTheAccountsPageDoes(t *testing.T) {
	b, h := ledgertest.InvestBook(t) // the clock says 2026-04-15
	b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-02", "buy", "10", "100.00", "5.00"))
	ahead := b.Spend(b.Joint, "-20.00")
	ahead.OperatedOn = ledgertest.Date("2026-04-16")
	b.Create(b.Alice, ahead)
	b.Must(b.Securities.SetPrice(ctx, b.Alice, h.ID, "2026-04-16", "13"))
	opening := ledgertest.Cash("CHF", "7.00")
	opening.OpeningDate = "2026-04-16"
	next, err := b.Accounts.CreateAccount(ctx, b.Alice, opening)
	b.Must(err)

	list := b.AccountList(b.Alice)
	joint := ledgertest.Find(t, list, b.Joint)
	if joint.Balance.String() != "375.00" || joint.Values[0].String() != "130.00" {
		t.Fatalf("joint = %+v", joint)
	}
	ends := func(q reports.NetWorthQuery) (s []string) {
		out, err := b.Reports.NetWorth(ctx, b.Alice, q)
		b.Must(err)
		for _, c := range out.Currencies {
			p := c.Points[len(c.Points)-1]
			if p.Date != "2026-04-15" {
				t.Fatalf("%+v: last point of %s on %s", q, c.Currency, p.Date)
			}
			s = append(s, p.Balance.String()+" "+c.Currency)
		}
		return s
	}
	for _, step := range []string{"day", "month", "auto"} {
		if got := ends(reports.NetWorthQuery{Step: step, Account: &b.Joint}); !slices.Equal(got, []string{"505.00 CHF"}) {
			t.Fatalf("%s, joint = %v", step, got)
		}
		if got := ends(reports.NetWorthQuery{Step: step, Account: &next.ID}); !slices.Equal(got, []string{"7.00 CHF"}) {
			t.Fatalf("%s, opening tomorrow = %v", step, got)
		}
		if got, want := ends(reports.NetWorthQuery{Step: step}), ledgertest.Totals(list); !slices.Equal(got, want) {
			t.Fatalf("%s, whole = %v, the accounts page says %v", step, got, want)
		}
	}
	// 395 and ten units at the price of the buy.
	if got := ends(reports.NetWorthQuery{Step: "day", To: "2026-04-15", Account: &b.Joint}); !slices.Equal(got, []string{"495.00 CHF"}) {
		t.Fatalf("to today = %v", got)
	}
}

// A closed account ends the day before its closing, whatever the step, and the steps are counted from there.
func TestNetWorthOfAClosedAccount(t *testing.T) {
	b, _, _ := report(t) // the clock says 2026-04-15
	in := ledgertest.Cash("CHF", "40.00")
	in.OpeningDate = "2024-01-01"
	old, err := b.Accounts.CreateAccount(ctx, b.Alice, in)
	b.Must(err)
	spend := b.Spend(old.ID, "-15.00")
	spend.OperatedOn = ledgertest.Date("2026-04-06")
	b.Create(b.Alice, spend)
	_, err = b.DB.Super.Exec(ctx, "UPDATE talent.account SET closed_at = '2026-04-08T10:00:00Z' WHERE id = $1", old.ID)
	b.Must(err)
	line := func(q reports.NetWorthQuery) (s []string) {
		q.Account = &old.ID
		out, err := b.Reports.NetWorth(ctx, b.Alice, q)
		b.Must(err)
		for _, c := range out.Currencies {
			for _, p := range c.Points {
				s = append(s, string(p.Date)+" "+p.Balance.String())
			}
		}
		return s
	}
	for _, test := range []struct{ step, before string }{
		{"day", "2026-04-06 25.00"}, {"week", "2026-03-31 40.00"}, {"month", "2026-03-31 40.00"},
		{"quarter", "2026-03-31 40.00"}, {"auto", "2026-03-31 40.00"},
	} {
		got := line(reports.NetWorthQuery{Step: test.step})
		if len(got) < 2 || got[len(got)-1] != "2026-04-07 25.00" || got[len(got)-2] != test.before {
			t.Fatalf("%s = %v", test.step, got)
		}
	}
	for _, from := range []terms.Date{"2026-04-08", "2026-04-15"} {
		if got := line(reports.NetWorthQuery{Step: "day", From: from}); got != nil {
			t.Fatalf("from %s = %v", from, got)
		}
	}
	// A day asked for before the closing stays the last.
	if got := line(reports.NetWorthQuery{Step: "day", From: "2026-04-01", To: "2026-04-02"}); !slices.Equal(got, []string{"2026-04-01 40.00", "2026-04-02 40.00"}) {
		t.Fatalf("to = %v", got)
	}
}

// parts says each day its balance, its part of securities and what it lacks.
func parts(out reports.NetWorthReport) (s []string) {
	for _, c := range out.Currencies {
		for _, p := range c.Points {
			text := c.Currency + " " + string(p.Date)
			for _, m := range []*money.Money{p.Balance, p.Securities} {
				if m == nil {
					text += " -"
				} else {
					text += " " + m.String()
				}
			}
			if len(p.Unpriced) > 0 {
				text += " " + strings.Join(p.Unpriced, ",")
			}
			s = append(s, text)
		}
	}
	return s
}

func TestNetWorthTellsSecuritiesApart(t *testing.T) {
	b := ledgertest.New(t).At("2026-04-15T10:00:00Z")
	_, err := b.Accounts.CreateAccount(ctx, b.David, ledgertest.Cash("CHF", "1000.00"))
	b.Must(err)
	in := ledgertest.Cash("CHF", "0")
	in.Type = "invest"
	broker, err := b.Accounts.CreateAccount(ctx, b.David, in)
	b.Must(err)
	h := b.Holding(b.David, broker.ID, "Sample Fund", "SMPL", "CHF")
	b.Trade(b.David, ledgertest.Deal(h, "2026-02-02", "in", "3", "1.00", ""))
	b.Must(b.Securities.SetPrice(ctx, b.David, h.ID, "2026-03-02", "100"))
	b.Trade(b.David, ledgertest.Deal(h, "2026-04-02", "out", "3", "", ""))

	out, err := b.Reports.NetWorth(ctx, b.David, reports.NetWorthQuery{From: "2026-01-31", Step: "month"})
	b.Must(err)
	// Before the movement, without a price, valued, all sold.
	want := []string{"CHF 2026-01-31 1000.00 -", "CHF 2026-02-28 1000.00 - Sample Fund",
		"CHF 2026-03-31 1300.00 300.00", "CHF 2026-04-15 1000.00 0.00"}
	if got := parts(out); !slices.Equal(got, want) {
		t.Fatalf("net worth = %q", got)
	}
}

func TestNetWorthOfSecuritiesAlone(t *testing.T) {
	b, h := ledgertest.InvestBook(t) // the clock says 2026-04-15; Bruno edits the joint account
	held := func(h securities.Holding, price string) {
		b.Trade(b.Alice, ledgertest.Deal(h, "2026-02-02", "in", "1", "1.00", ""))
		b.Must(b.Securities.SetPrice(ctx, b.Alice, h.ID, "2026-04-01", price))
	}
	held(h, "10")
	held(b.Holding(b.Alice, b.Invest(b.Private), "Sample Coin", "COIN", "CHF"), "200")
	held(b.Holding(b.Alice, b.Invest(b.Savings), "Sample Bond", "BOND", "CHF"), "3000")
	old, err := b.Accounts.CreateAccount(ctx, b.Alice, ledgertest.Cash("CHF", "0"))
	b.Must(err)
	held(b.Holding(b.Alice, b.Invest(old.ID), "Old Fund", "OLD", "CHF"), "40000")
	_, err = b.DB.Super.Exec(ctx, "UPDATE talent.account SET closed_at = '2026-04-08T10:00:00Z' WHERE id = $1", old.ID)
	b.Must(err)
	no := false
	b.Must(b.Accounts.SetView(ctx, b.Alice, []accounts.View{{Account: b.Joint, InTotal: &no}}))

	alone := func(who store.Who, from terms.Date) reports.NetWorthReport {
		out, err := b.Reports.NetWorth(ctx, who, reports.NetWorthQuery{From: from, Step: "day", Securities: true})
		b.Must(err)
		return out
	}
	// Out of the total or not; the closed one until the day before its closing. No money.
	all := alone(b.Alice, "2026-04-07")
	got := parts(all)
	if len(got) != 9 || got[0] != "CHF 2026-04-07 43210.00 -" || got[1] != "CHF 2026-04-08 3210.00 -" || got[8] != "CHF 2026-04-15 3210.00 -" || all.LeftOut != 0 {
		t.Fatalf("Alice = %q, %d", got, all.LeftOut)
	}
	portfolio, err := b.Securities.Portfolio(ctx, b.Alice, nil)
	b.Must(err)
	total := ledgertest.Amount("CHF", "0")
	for _, p := range portfolio.Positions {
		total, err = total.Add(*p.Value)
		b.Must(err)
	}
	if last := all.Currencies[0].Points[8].Balance; last.String() != total.String() {
		t.Fatalf("last point %s, portfolio %s", last, total)
	}
	// Bruno: neither Alice's private account, nor the one at the balance level, which is only counted.
	seen := alone(b.Bruno, "2026-04-15")
	if got := parts(seen); !slices.Equal(got, []string{"CHF 2026-04-15 10.00 -"}) || seen.LeftOut != 1 {
		t.Fatalf("Bruno = %q, %d", got, seen.LeftOut)
	}
	_, err = b.Reports.NetWorth(ctx, b.Alice, reports.NetWorthQuery{Step: "day", Securities: true, Account: &b.Joint})
	ledgertest.InvalidField(t, err, "securities")
}
