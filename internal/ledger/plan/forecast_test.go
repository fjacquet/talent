package plan_test

import (
	"encoding/json"
	"slices"
	"testing"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/auth"
	"github.com/fjacquet/talent/internal/ledger/accounts"
	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/ledger/plan"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/store"
)

// spent writes a posted operation of one Food line on day, by Alice.
func spent(b ledgertest.Book, account uuid.UUID, day, total, payee string, excluded ...bool) {
	b.T.Helper()
	in := b.Spend(account, total)
	in.OperatedOn, in.Payee = ledgertest.Date(day), payee
	in.Splits[0].Excluded = len(excluded) > 0
	// Without a payee, without a category: its sign says on which side it is.
	if payee == "" {
		in.Splits[0].Category = nil
	}
	b.Create(b.Alice, in)
}

func forecast(b ledgertest.Book, who store.Who, months int) plan.ForecastReport {
	b.T.Helper()
	out, err := b.Plan.Forecast(ctx, who, months)
	b.Must(err)
	return out
}

// lineOf is the line of an account, or of the currency for the nil id.
func lineOf(t *testing.T, r plan.ForecastReport, currency string, account uuid.UUID) plan.ForecastLine {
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
	return plan.ForecastLine{}
}

func figures(l plan.ForecastLine) []string {
	out := []string{l.Today.String(), l.Planned.String()}
	if l.Habits != nil {
		out = append(out, l.Habits.Spent.String(), l.Habits.Received.String())
	}
	return append(out, l.End.String())
}

func wantFigures(t *testing.T, l plan.ForecastLine, want ...string) {
	t.Helper()
	if got := figures(l); !slices.Equal(got, want) {
		t.Fatalf("figures = %q, want %q", got, want)
	}
}

// The example of the guide, worked by hand: 184 days from July to December, 90 days ahead.
func TestForecastPlannedAndHabits(t *testing.T) {
	b, _ := ledgertest.Clocked(t, "2027-01-10")
	for _, m := range []string{"07", "08", "09", "10", "11", "12"} {
		spent(b, b.Joint, "2026-"+m+"-01", "-300.00", "Grocer")
		spent(b, b.Joint, "2026-"+m+"-05", "-1000.00", "Landlord") // the rent, entered by hand before the series
		spent(b, b.Joint, "2026-"+m+"-25", "100.00", "")
	}
	spent(b, b.Joint, "2026-09-15", "-8000.00", "Garage") // a car, once
	spent(b, b.Joint, "2026-10-02", "20.00", "Grocer")    // a refund: Food is spending
	spent(b, b.Joint, "2026-11-03", "-999.00", "Grocer", true)
	move := ledgertest.Chf(b.Joint, b.Savings, "100.00")
	move.Date = "2026-11-02"
	b.Transfer(b.Alice, move)
	rent := b.Rent(b.Joint, "2027-01-31")
	rent.Amount, rent.Splits[0].Amount = ledgertest.Amount("CHF", "-1050.00"), ledgertest.Amount("CHF", "-1050.00")
	b.Series(b.Alice, rent)

	r := forecast(b, b.Alice, 3)
	if r.Until != "2027-04-10" {
		t.Fatalf("until = %s", r.Until)
	}
	l := lineOf(t, r, "CHF", b.Joint)
	// Planned: 31 January (written), 28 February and 31 March (later). Spent: 1780 × 90 / 184 = 870.65, and the
	// rent by hand until the series begins, 6000 × 20 / 184 = 652.17; received: 600 × 90 / 184 = 293.48. Estimates
	// are round: tens, and hundreds from 10 000 (end: -20158.34).
	wantFigures(t, l, "-15779.00", "-3150.00", "-1520.00", "290.00", "-20200.00")
	// The car alone is exceptional, and it is named.
	if x := l.LeftOut; x == nil || x.Spent.String() != "-8000.00" || !x.Received.IsZero() || len(x.Operations) != 1 ||
		x.Operations[0].Date != "2026-09-15" || x.Operations[0].Amount.String() != "-8000.00" {
		t.Fatalf("left out = %+v", x)
	}
	if l.Habits.Months != 6 {
		t.Fatalf("months = %d", l.Habits.Months)
	}
	if l.Lowest.Date != "2027-04-10" || l.Lowest.Balance.String() != "-20200.00" {
		t.Fatalf("lowest = %+v", l.Lowest)
	}
	first, last := l.Points[0], l.Points[len(l.Points)-1]
	if first.Date != "2027-01-10" || first.Balance.String() != "-15779.00" || last.Date != "2027-04-10" || last.Balance.String() != "-20200.00" {
		t.Fatalf("points = %+v", l.Points)
	}
}

// Fewer than three whole months: no habits, and the line says so.
func TestForecastNeedsThreeWholeMonths(t *testing.T) {
	b, _ := ledgertest.Clocked(t, "2027-01-10")
	l := lineOf(t, forecast(b, b.Alice, 3), "CHF", b.Joint)
	wantFigures(t, l, "500.00", "0.00", "500.00")
	if l.WithoutHabits != 1 {
		t.Fatalf("without = %d", l.WithoutHabits)
	}
	// October is not whole: November and December are two.
	spent(b, b.Joint, "2026-10-02", "-10.00", "A")
	spent(b, b.Joint, "2026-11-02", "-10.00", "B")
	if l := lineOf(t, forecast(b, b.Alice, 3), "CHF", b.Joint); l.Habits != nil {
		t.Fatalf("habits = %+v", l.Habits)
	}
	spent(b, b.Joint, "2026-10-01", "-10.00", "C")
	l = lineOf(t, forecast(b, b.Alice, 3), "CHF", b.Joint)
	if l.Habits == nil || l.Habits.Months != 3 {
		t.Fatalf("habits = %+v", l.Habits)
	}
}

func TestForecastMonthEndsAndSeriesThatEnd(t *testing.T) {
	b, _ := ledgertest.Clocked(t, "2026-11-30")
	b.Series(b.Alice, b.Rent(b.Joint, "2026-12-31"))
	short := b.Rent(b.Private, "2026-12-31")
	until := terms.Date("2027-01-31")
	short.Until = &until
	b.Series(b.Alice, short)
	for months, want := range map[int]struct {
		until terms.Date
		joint string
	}{3: {"2027-02-28", "-300.00"}, 6: {"2027-05-30", "-500.00"}, 12: {"2027-11-30", "-1200.00"}} {
		r := forecast(b, b.Alice, months)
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
	_, err := b.Plan.Forecast(ctx, b.Alice, 4)
	ledgertest.Code(t, err, "invalid_request")
}

func TestForecastCurrenciesAndMinimum(t *testing.T) {
	b, _ := ledgertest.Clocked(t, "2027-01-10")
	floor := ledgertest.Amount("CHF", "600.00")
	b.Must(b.Accounts.SetMinimum(ctx, b.Alice, b.Joint, &floor))
	floor = ledgertest.Amount("CHF", "900.00")
	b.Must(b.Accounts.SetMinimum(ctx, b.Alice, b.Private, &floor))
	b.Series(b.Alice, b.Rent(b.Private, "2027-01-15")) // 1000, then 900 on 15 January and 800 on 15 February
	r := forecast(b, b.Alice, 3)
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
	b, _ := ledgertest.Clocked(t, "2027-01-10")
	read := func() string {
		text, err := json.Marshal(forecast(b, b.Bruno, 12))
		b.Must(err)
		return string(text)
	}
	spent(b, b.Joint, "2026-07-01", "-30.00", "Grocer")
	before := read()
	for _, m := range []string{"07", "08", "09"} {
		spent(b, b.Private, "2026-"+m+"-01", "-70.00", "Secret")
		spent(b, b.Savings, "2026-"+m+"-01", "-70.00", "Secret")
	}
	b.Series(b.Alice, b.Rent(b.Private, "2027-01-15"))
	b.Series(b.Alice, b.Rent(b.Savings, "2027-01-15"))
	if after := read(); after != before {
		t.Fatalf("Bruno sees\n%s\nthen\n%s", before, after)
	}
	// Savings, of which he sees the balance, has no forecast.
	if r := forecast(b, b.Bruno, 3); len(r.Lines) != 1 || *r.Lines[0].Account != b.Joint {
		t.Fatalf("lines = %+v", r.Lines)
	}
}

// Without a payee, the category and the amount say that it is the series'; and what is late is still
// expected.
func TestForecastLookAlikeAndLate(t *testing.T) {
	b, at := ledgertest.Clocked(t, "2027-01-10")
	for _, m := range []string{"07", "08", "09", "10", "11", "12"} {
		in := b.Spend(b.Joint, "-100.00")
		in.OperatedOn = ledgertest.Date("2026-" + m + "-01")
		b.Create(b.Alice, in)
		in = b.Spend(b.Joint, "-40.00")
		in.OperatedOn = ledgertest.Date("2026-" + m + "-02")
		b.Create(b.Alice, in)
	}
	rent := b.Rent(b.Joint, "2027-01-15")
	rent.Payee = ""
	b.Series(b.Alice, rent)
	at("2027-01-20") // the 15th was not confirmed
	l := lineOf(t, forecast(b, b.Alice, 3), "CHF", b.Joint)
	// Habits are the 40 alone: 240 × 90 / 184 = 117.39, said 120.
	wantFigures(t, l, "-340.00", "-400.00", "-120.00", "0.00", "-860.00")
	if p := l.Points; p[1].Date != "2027-01-21" {
		t.Fatalf("points = %+v", p)
	}
}

// monthly writes the same spending on the 1st of each month from July to December 2026.
func monthly(b ledgertest.Book, account uuid.UUID, total, payee string) {
	b.T.Helper()
	for _, m := range []string{"07", "08", "09", "10", "11", "12"} {
		spent(b, account, "2026-"+m+"-01", total, payee)
	}
}

func habitual(b ledgertest.Book, months int) string {
	b.T.Helper()
	l := lineOf(b.T, forecast(b, b.Alice, months), "CHF", b.Joint)
	if l.Habits == nil {
		return "none"
	}
	return l.Habits.Spent.String()
}

// A one-off left out no longer hides the next one.
func TestForecastOneOffBehindAnother(t *testing.T) {
	b, _ := ledgertest.Clocked(t, "2027-01-10")
	monthly(b, b.Joint, "-500.00", "Grocer")
	spent(b, b.Joint, "2026-08-10", "-3000.00", "Travel")
	spent(b, b.Joint, "2026-10-10", "-20000.00", "Garage")
	if got := habitual(b, 3); got != "-1470.00" { // 3000 × 90 / 184
		t.Fatalf("spent = %s", got)
	}
}

// What was paid back of a purchase left out is left out with it.
func TestForecastRefundOfAOneOff(t *testing.T) {
	b, _ := ledgertest.Clocked(t, "2027-01-10")
	monthly(b, b.Joint, "-300.00", "Grocer")
	spent(b, b.Joint, "2026-08-10", "-13000.00", "Garage")
	spent(b, b.Joint, "2026-09-10", "2400.00", "Garage")
	if got := habitual(b, 3); got != "-880.00" {
		t.Fatalf("spent = %s", got)
	}
}

// What a series wrote is no habit, however far from the series' amount it was confirmed.
func TestForecastWrittenBySeries(t *testing.T) {
	b, at := ledgertest.Clocked(t, "2026-07-01")
	s := b.Series(b.Alice, b.Rent(b.Joint, "2026-07-01"))
	for _, m := range []string{"07", "08", "09", "10", "11", "12"} {
		at("2026-" + m + "-02")
		run(b, b.Alice, s.ID)
		list, _ := b.Occurrences(b.Alice, b.Joint)
		for _, o := range list {
			if o.State == "planned" && string(*o.OperatedOn) <= "2026-"+m+"-02" {
				paid := ledgertest.Amount("CHF", "-160.00")
				_, err := b.Entries.Confirm(ctx, b.Alice, o.ID, o.Version, &paid)
				b.Must(err)
			}
		}
	}
	at("2027-01-10")
	if got := habitual(b, 3); got != "0.00" {
		t.Fatalf("spent = %s", got)
	}
}

// Rent paid by hand stays a habit until the day before its series begins, then the series alone.
func TestForecastSeriesStartingLater(t *testing.T) {
	b, _ := ledgertest.Clocked(t, "2027-01-10")
	monthly(b, b.Joint, "-100.00", "Landlord")
	b.Series(b.Alice, b.Rent(b.Joint, "2027-06-05"))
	if got := habitual(b, 3); got != "-290.00" { // 600 × 90 / 184
		t.Fatalf("3 months: %s", got)
	}
	if got := habitual(b, 6); got != "-470.00" { // 600 × 145 / 184, to 4 June
		t.Fatalf("6 months: %s", got)
	}
}

func TestForecastStoppedSeries(t *testing.T) {
	b, _ := ledgertest.Clocked(t, "2027-01-01")
	b.Series(b.Bruno, b.Rent(b.Joint, "2027-01-02"))
	b.Must(b.Accounts.SetAccess(ctx, b.Alice, b.Joint, b.Bruno.User, terms.LevelRead))
	signer, err := auth.New(b.DB.Auth, "http://localhost", time.Now)
	b.Must(err)
	_, _, _ = b.Plan.RunSchedules(ctx, signer)
	r := forecast(b, b.Alice, 12)
	l := lineOf(t, r, "CHF", b.Joint)
	// The two already written stay planned; no later day is counted.
	if l.Stopped != 1 || l.Planned.String() != "-200.00" {
		t.Fatalf("stopped = %d, planned = %s", l.Stopped, l.Planned)
	}
	if n := lineOf(t, r, "CHF", uuid.Nil()).Stopped; n != 1 {
		t.Fatalf("total: %d", n)
	}
	if n := lineOf(t, r, "CHF", b.Private).Stopped; n != 0 {
		t.Fatalf("private: %d", n)
	}
}

// The day under the minimum is exact when what is planned reaches it, and only about when habits do.
func TestForecastBelowDecidedByHabits(t *testing.T) {
	b, _ := ledgertest.Clocked(t, "2027-01-10")
	monthly(b, b.Joint, "-10.00", "Grocer") // 440 left
	floor := ledgertest.Amount("CHF", "400.00")
	b.Must(b.Accounts.SetMinimum(ctx, b.Alice, b.Joint, &floor))
	l := lineOf(t, forecast(b, b.Alice, 12), "CHF", b.Joint)
	// 440 - 60 × 123 / 184 is the first figure under 400: the exact one, not the rounded one.
	if l.Below != "2027-05-13" || !l.BelowAbout {
		t.Fatalf("habits: %s %v", l.Below, l.BelowAbout)
	}
	b.Series(b.Alice, b.Rent(b.Joint, "2027-01-15"))
	l = lineOf(t, forecast(b, b.Alice, 12), "CHF", b.Joint)
	if l.Below != "2027-01-15" || l.BelowAbout {
		t.Fatalf("planned: %s %v", l.Below, l.BelowAbout)
	}
}

// Operations of securities are no habit, and an account out of the total is not in its line.
func TestForecastTradesAndTotal(t *testing.T) {
	b, _ := ledgertest.Clocked(t, "2027-01-10")
	kind := "invest"
	_, err := b.Accounts.UpdateAccount(ctx, b.Alice, b.Joint, accounts.AccountPatch{Type: &kind})
	b.Must(err)
	h := b.Holding(b.Alice, b.Joint, "Sample Fund", "SMPL", "CHF")
	for _, m := range []string{"07", "08", "09", "10", "11", "12"} {
		b.Trade(b.Alice, ledgertest.Deal(h, "2026-"+m+"-01", "dividend", "", "50.00", "1.00"))
	}
	l := lineOf(t, forecast(b, b.Alice, 3), "CHF", b.Joint)
	if l.Habits == nil || !l.Habits.Spent.IsZero() || !l.Habits.Received.IsZero() {
		t.Fatalf("habits = %+v", l.Habits)
	}
	before := lineOf(t, forecast(b, b.Alice, 3), "CHF", uuid.Nil()).Today
	b.Must(b.Accounts.SetView(ctx, b.Alice, []accounts.View{{Account: b.Private, InTotal: new(false)}}))
	after := lineOf(t, forecast(b, b.Alice, 3), "CHF", uuid.Nil()).Today
	if before.String() == after.String() {
		t.Fatalf("total still %s", after)
	}
}

// What rounding would make zero is kept to the cent: a zero is a zero.
func TestForecastSmallEstimates(t *testing.T) {
	b, _ := ledgertest.Clocked(t, "2027-01-10")
	monthly(b, b.Joint, "-1.40", "Bank")
	if got := habitual(b, 3); got != "-4.11" { // 8.40 × 90 / 184
		t.Fatalf("spent = %s", got)
	}
	b, _ = ledgertest.Clocked(t, "2027-01-10")
	monthly(b, b.Joint, "-56.40", "Grocer") // 161.60 left
	floor := ledgertest.Amount("CHF", "0.00")
	b.Must(b.Accounts.SetMinimum(ctx, b.Alice, b.Joint, &floor))
	l := lineOf(t, forecast(b, b.Alice, 3), "CHF", b.Joint)
	// Under the minimum, the lowest point is rounded away from it.
	if l.End.String() != "-3.92" || l.Lowest.Balance.String() != "-10.00" {
		t.Fatalf("end = %s, lowest = %s", l.End, l.Lowest.Balance)
	}
}

func TestForecastLowestUnderMinimum(t *testing.T) {
	b, _ := ledgertest.Clocked(t, "2027-01-10")
	monthly(b, b.Joint, "-9.00", "Grocer") // 446 left, 419.59 in three months
	floor := ledgertest.Amount("CHF", "420.00")
	b.Must(b.Accounts.SetMinimum(ctx, b.Alice, b.Joint, &floor))
	l := lineOf(t, forecast(b, b.Alice, 3), "CHF", b.Joint)
	if l.Lowest.Balance.String() != "410.00" || l.End.String() != "420.00" {
		t.Fatalf("lowest = %s, end = %s", l.Lowest.Balance, l.End)
	}
}

// A stopped series with no day in the forecast misses nothing.
func TestForecastStoppedSeriesWithoutDay(t *testing.T) {
	b, _ := ledgertest.Clocked(t, "2027-01-01")
	rent := b.Rent(b.Joint, "2027-07-20")
	rent.Unit = "year"
	b.Series(b.Bruno, rent)
	b.Must(b.Accounts.SetAccess(ctx, b.Alice, b.Joint, b.Bruno.User, terms.LevelRead))
	signer, err := auth.New(b.DB.Auth, "http://localhost", time.Now)
	b.Must(err)
	_, _, _ = b.Plan.RunSchedules(ctx, signer)
	for months, want := range map[int]int{3: 0, 12: 1} {
		if n := lineOf(t, forecast(b, b.Alice, months), "CHF", b.Joint).Stopped; n != want {
			t.Errorf("%d months: %d stopped", months, n)
		}
	}
}
