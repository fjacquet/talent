package ledger_test

import (
	"encoding/json"
	"slices"
	"testing"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/store"
)

// spent writes a posted operation of one Food line on day, by Alice.
func (b book) spent(account uuid.UUID, day, total, payee string, excluded ...bool) {
	b.t.Helper()
	in := b.spend(account, total)
	in.OperatedOn, in.Payee = date(day), payee
	in.Splits[0].Excluded = len(excluded) > 0
	// Without a payee, without a category: its sign says on which side it is.
	if payee == "" {
		in.Splits[0].Category = nil
	}
	b.create(b.Alice, in)
}

func (b book) forecast(who store.Who, months int) ledger.ForecastReport {
	b.t.Helper()
	out, err := b.Forecast(ctx, who, months)
	b.must(err)
	return out
}

// lineOf is the line of an account, or of the currency for the nil id.
func lineOf(t *testing.T, r ledger.ForecastReport, currency string, account uuid.UUID) ledger.ForecastLine {
	t.Helper()
	for _, l := range r.Lines {
		id := uuid.Nil()
		if l.Account != nil {
			id = *l.Account
		}
		if l.Currency == currency && id == account {
			return l
		}
	}
	t.Fatalf("no line for %s %s in %+v", currency, account, r.Lines)
	return ledger.ForecastLine{}
}

func figures(l ledger.ForecastLine) []string {
	out := []string{l.Today.String(), l.Planned.String()}
	if l.Habits != nil {
		out = append(out, l.Habits.Spent.String(), l.Habits.Received.String())
	}
	return append(out, l.End.String())
}

func wantFigures(t *testing.T, l ledger.ForecastLine, want ...string) {
	t.Helper()
	if got := figures(l); !slices.Equal(got, want) {
		t.Fatalf("figures = %q, want %q", got, want)
	}
}

// The example of the guide, worked by hand: 184 days from July to December, 90 days ahead.
func TestForecastPlannedAndHabits(t *testing.T) {
	b, _ := clocked(t, "2027-01-10")
	for _, m := range []string{"07", "08", "09", "10", "11", "12"} {
		b.spent(b.Joint, "2026-"+m+"-01", "-300.00", "Grocer")
		b.spent(b.Joint, "2026-"+m+"-05", "-1000.00", "Landlord") // the rent, entered by hand before the series
		b.spent(b.Joint, "2026-"+m+"-25", "100.00", "")
	}
	b.spent(b.Joint, "2026-09-15", "-8000.00", "Garage") // a car, once
	b.spent(b.Joint, "2026-10-02", "20.00", "Grocer")    // a refund: Food is spending
	b.spent(b.Joint, "2026-11-03", "-999.00", "Grocer", true)
	move := chf(b.Joint, b.Savings, "100.00")
	move.Date = "2026-11-02"
	b.transfer(b.Alice, move)
	rent := b.rent(b.Joint, "2027-01-31")
	rent.Amount, rent.Splits[0].Amount = amount("CHF", "-1050.00"), amount("CHF", "-1050.00")
	b.series(b.Alice, rent)

	r := b.forecast(b.Alice, 3)
	if r.Until != "2027-04-10" {
		t.Fatalf("until = %s", r.Until)
	}
	l := lineOf(t, r, "CHF", b.Joint)
	// Planned: 31 January (written), 28 February and 31 March (later). Spent: 1780 × 90 / 184; received: 600 × 90 / 184.
	wantFigures(t, l, "-15779.00", "-3150.00", "-870.65", "293.48", "-19506.17")
	if l.Habits.Months != 6 {
		t.Fatalf("months = %d", l.Habits.Months)
	}
	if l.Lowest.Date != "2027-04-10" || l.Lowest.Balance.String() != "-19506.17" {
		t.Fatalf("lowest = %+v", l.Lowest)
	}
	first, last := l.Points[0], l.Points[len(l.Points)-1]
	if first.Date != "2027-01-10" || first.Balance.String() != "-15779.00" || last.Date != "2027-04-10" || last.Balance.String() != "-19506.17" {
		t.Fatalf("points = %+v", l.Points)
	}
}

// Fewer than three whole months: no habits, and the line says so.
func TestForecastNeedsThreeWholeMonths(t *testing.T) {
	b, _ := clocked(t, "2027-01-10")
	l := lineOf(t, b.forecast(b.Alice, 3), "CHF", b.Joint)
	wantFigures(t, l, "500.00", "0.00", "500.00")
	if l.WithoutHabits != 1 {
		t.Fatalf("without = %d", l.WithoutHabits)
	}
	// October is not whole: November and December are two.
	b.spent(b.Joint, "2026-10-02", "-10.00", "A")
	b.spent(b.Joint, "2026-11-02", "-10.00", "B")
	if l := lineOf(t, b.forecast(b.Alice, 3), "CHF", b.Joint); l.Habits != nil {
		t.Fatalf("habits = %+v", l.Habits)
	}
	b.spent(b.Joint, "2026-10-01", "-10.00", "C")
	l = lineOf(t, b.forecast(b.Alice, 3), "CHF", b.Joint)
	if l.Habits == nil || l.Habits.Months != 3 {
		t.Fatalf("habits = %+v", l.Habits)
	}
}

func TestForecastMonthEndsAndSeriesThatEnd(t *testing.T) {
	b, _ := clocked(t, "2026-11-30")
	b.series(b.Alice, b.rent(b.Joint, "2026-12-31"))
	short := b.rent(b.Private, "2026-12-31")
	until := ledger.Date("2027-01-31")
	short.Until = &until
	b.series(b.Alice, short)
	for months, want := range map[int]struct {
		until ledger.Date
		joint string
	}{3: {"2027-02-28", "-300.00"}, 6: {"2027-05-30", "-500.00"}, 12: {"2027-11-30", "-1200.00"}} {
		r := b.forecast(b.Alice, months)
		if r.Until != want.until {
			t.Errorf("%d: until = %s", months, r.Until)
		}
		if got := lineOf(t, r, "CHF", b.Joint).Planned.String(); got != want.joint {
			t.Errorf("%d: planned = %s, want %s", months, got, want.joint)
		}
		if got := lineOf(t, r, "CHF", b.Private).Planned.String(); got != "-200.00" {
			t.Errorf("%d: ended series planned = %s", months, got)
		}
	}
	_, err := b.Forecast(ctx, b.Alice, 4)
	code(t, err, "invalid_request")
}

func TestForecastCurrenciesAndMinimum(t *testing.T) {
	b, _ := clocked(t, "2027-01-10")
	floor := amount("CHF", "600.00")
	b.must(b.SetMinimum(ctx, b.Alice, b.Joint, &floor))
	floor = amount("CHF", "900.00")
	b.must(b.SetMinimum(ctx, b.Alice, b.Private, &floor))
	b.series(b.Alice, b.rent(b.Private, "2027-01-15")) // 1000, then 900 on 15 January and 800 on 15 February
	r := b.forecast(b.Alice, 3)
	// Already below: today.
	if l := lineOf(t, r, "CHF", b.Joint); l.Below != "2027-01-10" || l.Minimum.String() != "600.00" {
		t.Fatalf("joint = %s %v", l.Below, l.Minimum)
	}
	if l := lineOf(t, r, "CHF", b.Private); l.Below != "2027-02-15" || l.Lowest.Date != "2027-03-15" {
		t.Fatalf("private = %s %+v", l.Below, l.Lowest)
	}
	total := lineOf(t, r, "CHF", uuid.Nil())
	wantFigures(t, total, "3500.00", "-300.00", "3200.00")
	if total.Minimum != nil || total.Below != "" || total.WithoutHabits != 3 {
		t.Fatalf("total = %+v", total)
	}
	wantFigures(t, lineOf(t, r, "EUR", b.Euros), "3000.00", "0.00", "3000.00")
	// One account of a currency is its own total.
	if n := len(r.Lines); n != 6 {
		t.Fatalf("lines = %d", n)
	}
}

// A person reads their forecast from what they read: nothing else moves it.
func TestForecastPrivacy(t *testing.T) {
	b, _ := clocked(t, "2027-01-10")
	read := func() string {
		text, err := json.Marshal(b.forecast(b.Bruno, 12))
		b.must(err)
		return string(text)
	}
	b.spent(b.Joint, "2026-07-01", "-30.00", "Grocer")
	before := read()
	for _, m := range []string{"07", "08", "09"} {
		b.spent(b.Private, "2026-"+m+"-01", "-70.00", "Secret")
		b.spent(b.Savings, "2026-"+m+"-01", "-70.00", "Secret")
	}
	b.series(b.Alice, b.rent(b.Private, "2027-01-15"))
	b.series(b.Alice, b.rent(b.Savings, "2027-01-15"))
	if after := read(); after != before {
		t.Fatalf("Bruno sees\n%s\nthen\n%s", before, after)
	}
	// Savings, of which he sees the balance, has no forecast.
	if r := b.forecast(b.Bruno, 3); len(r.Lines) != 1 || *r.Lines[0].Account != b.Joint {
		t.Fatalf("lines = %+v", r.Lines)
	}
}

// Without a payee, the category and the amount say that it is the series'; and what is late is still
// expected.
func TestForecastLookAlikeAndLate(t *testing.T) {
	b, at := clocked(t, "2027-01-10")
	for _, m := range []string{"07", "08", "09", "10", "11", "12"} {
		in := b.spend(b.Joint, "-100.00")
		in.OperatedOn = date("2026-" + m + "-01")
		b.create(b.Alice, in)
		in = b.spend(b.Joint, "-40.00")
		in.OperatedOn = date("2026-" + m + "-02")
		b.create(b.Alice, in)
	}
	rent := b.rent(b.Joint, "2027-01-15")
	rent.Payee = ""
	b.series(b.Alice, rent)
	at("2027-01-20") // the 15th was not confirmed
	l := lineOf(t, b.forecast(b.Alice, 3), "CHF", b.Joint)
	// Habits are the 40 alone: 240 × 90 / 184.
	wantFigures(t, l, "-340.00", "-400.00", "-117.39", "0.00", "-857.39")
	if p := l.Points; p[1].Date != "2027-01-21" {
		t.Fatalf("points = %+v", p)
	}
}
