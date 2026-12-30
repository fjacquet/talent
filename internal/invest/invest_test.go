package invest

import (
	"cmp"
	"errors"
	"math/big"
	"math/rand/v2"
	"slices"
	"strconv"
	"testing"
	"time"
)

func rat(s string) *big.Rat {
	r, ok := new(big.Rat).SetString(s)
	if !ok {
		panic(s)
	}
	return r
}

func trade(day, kind, quantity, amount, fee string) Trade {
	t := Trade{Day: day, Kind: kind, Quantity: rat(quantity), Amount: rat(amount), Fee: rat(fee), Per: rat("1")}
	return t
}

func entered(trades []Trade) []Trade {
	for i := range trades {
		trades[i].Entered = time.Unix(int64(i), 0)
	}
	return trades
}

func compute(t *testing.T, trades []Trade, prices ...Price) Position {
	t.Helper()
	p, err := Compute(entered(trades), prices)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func is(t *testing.T, name string, got *big.Rat, want string) {
	t.Helper()
	if got.Cmp(rat(want)) != 0 {
		t.Errorf("%s = %s, want %s", name, got.FloatString(20), want)
	}
}

// The example of section 14 of the specification.
func Test1Lot2ReferenceExample(t *testing.T) {
	p := compute(t, []Trade{
		trade("2026-01-05", "buy", "10", "1000", "5"),
		trade("2026-01-06", "buy", "10", "1200", "5"),
		trade("2026-02-01", "sell", "8", "1040", "4"),
	})
	is(t, "average cost", p.Average(), "110.50")
	is(t, "realised", p.Realised, "152.00")
	is(t, "cost left", p.Cost, "1326.00")
	is(t, "unrealised", new(big.Rat).Sub(new(big.Rat).Mul(p.Quantity, rat("125")), p.Cost), "174.00")
}

func TestCryptoQuantityIsExact(t *testing.T) {
	split := trade("2026-01-06", "split", "1", "0", "0")
	p := compute(t, []Trade{
		trade("2026-01-05", "buy", "0.00012345", "7.00", "0.10"),
		split,
		trade("2026-01-07", "buy", "0.000000000000000001", "0.01", "0"),
		trade("2026-01-08", "reward", "0.000000000000000002", "0", "0"),
		trade("2026-01-09", "fee", "0.000000000000000001", "0", "0"),
		trade("2026-01-10", "sell", "0.00002345", "2.00", "0"), // a swap is a sale and a buy
		trade("2026-01-11", "out", "0.0001", "0", "0"),
	})
	is(t, "quantity", p.Quantity, "0.000000000000000002")
	if !p.UnpricedReward {
		t.Error("a reward without a price of its day is not said")
	}
}

func TestRewardEntersAtThePriceOfItsDay(t *testing.T) {
	trades := []Trade{trade("2026-01-05", "reward", "2", "0", "0")}
	p := compute(t, trades, Price{Day: "2026-01-05", Price: rat("10")})
	is(t, "cost", p.Cost, "20")
	is(t, "rewards", p.Rewards, "20")
	// The price of another day is not that of the day.
	p = compute(t, trades, Price{Day: "2026-01-04", Price: rat("10")})
	is(t, "cost", p.Cost, "0")
	if !p.UnpricedReward {
		t.Error("not said")
	}
}

func TestFeeInKindIsARealisedLoss(t *testing.T) {
	p := compute(t, []Trade{trade("2026-01-05", "in", "4", "100", "0"), trade("2026-01-06", "fee", "1", "0", "0"),
		trade("2026-01-07", "out", "1", "0", "0"), trade("2026-01-08", "dividend", "0", "12", "2")})
	is(t, "quantity", p.Quantity, "2")
	is(t, "cost", p.Cost, "50")
	is(t, "realised", p.Realised, "-25")
	is(t, "dividends", p.Dividends, "12")
	is(t, "withheld", p.Withheld, "2")
}

func TestSplitKeepsTheCostAndComesFirstInItsDay(t *testing.T) {
	split := trade("2026-02-01", "split", "3", "0", "0")
	p := compute(t, []Trade{trade("2026-01-05", "buy", "10", "100", "0"),
		trade("2026-02-01", "sell", "30", "200", "0"), split})
	is(t, "quantity", p.Quantity, "0")
	is(t, "realised", p.Realised, "100")
	reverse := trade("2026-02-01", "split", "1", "0", "0")
	reverse.Per = rat("3")
	p = compute(t, []Trade{trade("2026-01-05", "buy", "9", "90", "0"), reverse})
	is(t, "quantity after one for three", p.Quantity, "3")
	p = compute(t, []Trade{trade("2026-01-05", "buy", "10", "90", "0"), reverse})
	is(t, "cut at 18 decimals", p.Quantity, "3.333333333333333333")
	is(t, "cost", p.Cost, "90")
}

func TestSellingMoreThanHeldIsRefusedAtEveryDate(t *testing.T) {
	history := []Trade{trade("2026-01-05", "buy", "10", "100", "0"), trade("2026-03-01", "sell", "10", "100", "0")}
	compute(t, history)
	for _, old := range []Trade{trade("2026-02-01", "sell", "1", "10", "0"), trade("2026-01-04", "out", "1", "0", "0"),
		trade("2026-02-01", "fee", "0.000000000000000001", "0", "0")} {
		if _, err := Compute(entered(append(slices.Clone(history), old)), nil); !errors.Is(err, ErrOversold) {
			t.Errorf("%s on %s: %v", old.Kind, old.Day, err)
		}
	}
	// Entries come before exits on the same day.
	compute(t, []Trade{trade("2026-01-05", "sell", "1", "10", "0"), trade("2026-01-05", "buy", "1", "10", "0")})
}

// Another way to the same figures: a unit cost that is kept, not a total.
func reference(trades []Trade) (quantity, cost, realised *big.Rat) {
	quantity, average, realised := new(big.Rat), new(big.Rat), new(big.Rat)
	for _, t := range trades {
		switch t.Kind {
		case "buy", "in":
			total := new(big.Rat).Mul(average, quantity)
			total.Add(total, t.Amount)
			if t.Kind == "buy" {
				total.Add(total, t.Fee)
			}
			quantity.Add(quantity, t.Quantity)
			average.Quo(total, quantity)
		case "sell", "out", "fee":
			basis := new(big.Rat).Mul(average, t.Quantity)
			if t.Kind == "sell" {
				realised.Add(realised, new(big.Rat).Sub(t.Amount, t.Fee))
				realised.Sub(realised, basis)
			}
			if t.Kind == "fee" {
				realised.Sub(realised, basis)
			}
			quantity.Sub(quantity, t.Quantity)
		case "split":
			quantity.Mul(quantity, t.Quantity)
			average.Quo(average, t.Quantity)
		}
	}
	return quantity, new(big.Rat).Mul(average, quantity), realised
}

func TestRandomHistoriesMatchTheReference(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 4))
	money := func() string { return strconv.Itoa(r.IntN(10000)) + "." + strconv.Itoa(10+r.IntN(90)) }
	for range 500 {
		var trades []Trade
		held := new(big.Rat)
		for day := range 40 {
			d := time.Date(2026, 1, 1+day, 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
			switch kind := []string{"buy", "in", "sell", "out", "fee", "split"}[r.IntN(6)]; kind {
			case "buy", "in":
				q := strconv.Itoa(1+r.IntN(50)) + ".12345678"
				trades = append(trades, trade(d, kind, q, money(), "1.5"))
				held.Add(held, rat(q))
			case "split":
				f := []string{"2", "10", "0.5"}[r.IntN(3)]
				trades = append(trades, trade(d, kind, f, "0", "0"))
				held = cut(held.Mul(held, rat(f)))
			default:
				q := cut(new(big.Rat).Mul(held, big.NewRat(int64(r.IntN(5)), 4)))
				if q.Sign() == 0 || q.Cmp(held) > 0 {
					continue
				}
				trades = append(trades, trade(d, kind, q.FloatString(18), money(), "0.5"))
				held.Sub(held, rat(q.FloatString(18)))
			}
		}
		p := compute(t, trades)
		q, c, g := reference(trades)
		for _, x := range []struct{ got, want *big.Rat }{{p.Quantity, q}, {p.Cost, c}, {p.Realised, g}} {
			// The quantity of a sale is cut to 18 decimals above, the splits are not.
			if d := new(big.Rat).Sub(x.got, x.want); d.Abs(d).Cmp(rat("0.000000001")) > 0 {
				t.Fatalf("got %s, want %s: %v", x.got.FloatString(12), x.want.FloatString(12), trades)
			}
		}
	}
}

func TestLatestPrice(t *testing.T) {
	trades := entered([]Trade{trade("2026-01-05", "buy", "3", "100", "1"), trade("2026-01-07", "sell", "1", "40", "0"),
		trade("2026-01-07", "sell", "1", "41", "0")})
	stored := []Price{{Day: "2026-01-06", Price: rat("36")}, {Day: "2026-01-05", Price: rat("30")}}
	for _, x := range []struct{ day, from, price string }{
		{"2026-01-05", "2026-01-05", "30"}, // by hand replaces the trade's
		{"2026-01-06", "2026-01-06", "36"},
		{"2026-01-09", "2026-01-07", "41"}, // the last trade of the day
	} {
		p, ok := Latest(trades, stored, x.day)
		if !ok || p.Day != x.from || p.Price.Cmp(rat(x.price)) != 0 {
			t.Errorf("%s: %v %v", x.day, p, ok)
		}
	}
	if p, ok := Latest(trades, nil, "2026-01-05"); !ok || p.Price.FloatString(13) != "33.3333333333330" {
		t.Errorf("12 decimals: %v", p.Price)
	}
	if _, ok := Latest(trades, stored, "2026-01-04"); ok {
		t.Error("a price before any")
	}
}

func TestOld(t *testing.T) {
	// 2026-01-02 is a Friday.
	for _, x := range []struct {
		day, today string
		crypto     bool
		want       bool
	}{
		{"2026-01-02", "2026-01-09", false, false}, // five working days
		{"2026-01-02", "2026-01-12", false, true},
		{"2026-01-02", "2026-01-05", true, false},
		{"2026-01-02", "2026-01-06", true, true},
	} {
		if got := Old(x.day, x.today, x.crypto); got != x.want {
			t.Errorf("%v: %v", x, got)
		}
	}
}

func TestDecimal(t *testing.T) {
	for _, bad := range []string{"", "-1", "1,5", "1e3", "1/3", "0.0000000000000000001", "1000000000000000"} {
		if _, err := Decimal(bad, QuantityDecimals); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	r, err := Decimal("0.000123450000000000000000", QuantityDecimals)
	if err != nil || Text(r) != "0.00012345" {
		t.Errorf("%v %v", r, err)
	}
	for _, x := range []struct{ in, want string }{{"0.125", "0.12"}, {"0.135", "0.14"}, {"-0.125", "-0.12"}, {"2", "2.00"}} {
		if got, err := Round(rat(x.in), "CHF"); err != nil || got.String() != x.want {
			t.Errorf("round %s = %s %v", x.in, got, err)
		}
	}
}

func TestParsePrices(t *testing.T) {
	rows, rejected := ParsePrices("Date;ISIN;Symbol;Price;Currency\n2026-01-05;XX0000000001;;101,25;CHF\n06.01.2026;;abc;1.5;usd\n2026-13-01;;ABC;1;CHF\n2026-01-05;;;1;CHF\n2026-01-05;;ABC;;CHF\n2026-01-05;;ABC;1'000;CHF\n")
	want := []PriceRow{{Line: 2, ISIN: "XX0000000001", Day: "2026-01-05", Price: "101.25", Currency: "CHF"},
		{Line: 3, Symbol: "ABC", Day: "2026-01-06", Price: "1.5", Currency: "USD"}}
	if !slices.Equal(rows, want) {
		t.Errorf("rows = %v", rows)
	}
	var got []string
	for _, r := range rejected {
		got = append(got, strconv.Itoa(r.Line)+" "+r.Reason)
	}
	if !slices.Equal(got, []string{"4 day", "5 holding", "6 price", "7 price"}) {
		t.Errorf("rejected = %v", got)
	}
	if rows, rejected := ParsePrices("a,b\n1,2\n"); len(rows) != 0 || len(rejected) != 1 || rejected[0].Reason != "columns" {
		t.Errorf("%v %v", rows, rejected)
	}
}

// The quantity changes at a split, and so does what one unit is worth.
func TestPriceFollowsASplit(t *testing.T) {
	split := trade("2026-02-01", "split", "4", "0", "0")
	reverse := trade("2026-03-01", "split", "1", "0", "0")
	reverse.Per = rat("8")
	trades := entered([]Trade{trade("2026-01-05", "buy", "10", "1000", "0"), split, reverse})
	stored := []Price{{Day: "2026-01-10", Price: rat("120")}}
	for _, x := range []struct{ day, from, price string }{
		{"2026-01-09", "2026-01-05", "100"},
		{"2026-01-31", "2026-01-10", "120"}, // typed before the split: the price of its day
		{"2026-02-01", "2026-01-10", "30"},
		{"2026-03-01", "2026-01-10", "240"},
	} {
		p, ok := Latest(trades, stored, x.day)
		if !ok || p.Day != x.from || p.Price.Cmp(rat(x.price)) != 0 {
			t.Errorf("%s: %s %s %v", x.day, p.Day, p.Price.FloatString(12), ok)
		}
	}
	// A price of the day of the split is that of the new units.
	p, _ := Latest(trades, []Price{{Day: "2026-02-01", Price: rat("31")}}, "2026-02-02")
	is(t, "price of the day of the split", p.Price, "31")
	three := trade("2026-02-01", "split", "3", "0", "0")
	p, _ = Latest(entered([]Trade{trade("2026-01-05", "buy", "10", "1000", "0"), three}), nil, "2026-02-01")
	is(t, "12 decimals", p.Price, "33.333333333333")
}

func TestAPriceOfZeroIsNone(t *testing.T) {
	free := entered([]Trade{trade("2026-01-05", "buy", "3", "0", "1")})
	if p, ok := Latest(free, nil, "2026-01-05"); ok {
		t.Errorf("price = %s", p.Price.FloatString(12))
	}
	cheap := entered([]Trade{trade("2026-01-04", "buy", "1", "5", "0"), trade("2026-01-05", "buy", "50000000000000", "20", "0")})
	p, ok := Latest(cheap, nil, "2026-01-05")
	if !ok || p.Price.Cmp(rat("5")) != 0 {
		t.Errorf("a price too small to write replaces one: %v %v", p, ok)
	}
}

// Fractions that grow with every sale would hold the books of a family for seconds.
func TestALongHistoryStaysQuick(t *testing.T) {
	var trades []Trade
	for i := range 4000 {
		day := time.Date(2000, 1, 1+i, 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
		switch i % 4 {
		case 0:
			trades = append(trades, trade(day, "buy", "7.3", "1013.17", "0.07"))
		case 1, 2:
			trades = append(trades, trade(day, "reward", "0.011", "0", "0"))
		default:
			trades = append(trades, trade(day, "sell", "3.1", "517.01", "0.03"))
		}
	}
	trades = entered(trades)
	start := time.Now()
	p, err := Compute(trades, []Price{{Day: "2000-01-02", Price: rat("3")}})
	if err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("%v", d)
	}
	is(t, "rewards", p.Rewards, "0.033")
}

func TestABadLineDoesNotEndTheFile(t *testing.T) {
	rows, rejected := ParsePrices("symbol;day;price;currency\nA;2026-01-05;1;CHF\nB;2026-01-05;\"a;CHF\nC;2026-01-05;1;CHF\nD;2026-01-05;1;CHF\n")
	if len(rows) != 3 || len(rejected) != 1 || rejected[0].Line != 3 {
		t.Errorf("rows %v, rejected %v", rows, rejected)
	}
}

// Each point of the curve says what Latest says at the end of its day, seen from today: the splits
// since are taken in, a stored price replaces that of a purchase, another currency stays out.
func TestCurve(t *testing.T) {
	split := trade("2026-03-01", "split", "4", "0", "0")
	trades := entered([]Trade{
		trade("2026-01-10", "buy", "10", "1000", "0"), trade("2026-01-20", "buy", "1", "90", "0"), split,
		trade("2026-03-01", "buy", "1", "26", "0"), trade("2026-09-01", "split", "2", "0", "0"),
	})
	prices := []Price{
		{Day: "2026-04-02", Price: rat("30")}, {Day: "2026-01-20", Price: rat("120")},
		{Day: "2026-02-28", Price: rat("7"), Currency: "EUR"}, {Day: "2026-05-01", Price: rat("99")},
	}
	var got []string
	for _, p := range Curve(trades, prices, "2026-04-30") {
		got = append(got, p.Day+" "+Text(p.Price))
	}
	if want := []string{"2026-01-10 25", "2026-01-20 30", "2026-03-01 26", "2026-04-02 30"}; !slices.Equal(got, want) {
		t.Fatalf("curve = %v, want %v", got, want)
	}
	if got := Curve(nil, nil, "2026-04-30"); len(got) != 0 {
		t.Fatalf("curve of nothing = %v", got)
	}
}

func TestMoved(t *testing.T) {
	two := []Price{{Day: "2026-04-13", Price: rat("100")}, {Day: "2026-04-14", Price: rat("102")}}
	tenfold := trade("2026-04-14", "split", "10", "0", "0")
	for name, c := range map[string]struct {
		trades []Trade
		prices []Price
		today  string
		crypto bool
		want   string
	}{
		"two prices":              {prices: two, want: "0.020000"},
		"a purchase between":      {trades: []Trade{trade("2026-04-13", "buy", "1", "90", "0")}, prices: two, want: "0.020000"},
		"a purchase the last day": {trades: []Trade{trade("2026-04-14", "buy", "1", "90", "0")}, prices: two, want: "0.020000"},
		"a split":                 {trades: []Trade{tenfold}, prices: []Price{two[0], {Day: "2026-04-14", Price: rat("10.2")}}, want: "0.020000"},
		"a price after the day":   {prices: append([]Price{{Day: "2026-04-17", Price: rat("1")}}, two...), want: "0.020000"},
		"one price":               {prices: two[1:]},
		"an old last price":       {prices: two, today: "2026-04-30"},
		"six weeks apart":         {prices: []Price{{Day: "2026-03-02", Price: rat("100")}, two[1]}},
		"five days of a crypto":   {prices: []Price{{Day: "2026-04-09", Price: rat("100")}, two[1]}, crypto: true},
		"another currency":        {prices: []Price{two[0], {Day: "2026-04-14", Price: rat("102"), Currency: "EUR"}}},
	} {
		last, before, ok := Moved(entered(c.trades), c.prices, "2026-04-16", cmp.Or(c.today, "2026-04-15"), c.crypto)
		got := ""
		if ok {
			got = new(big.Rat).Sub(new(big.Rat).Quo(last.Price, before.Price), rat("1")).FloatString(6)
		}
		if got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

func TestGain(t *testing.T) {
	for _, c := range []struct{ quantity, last, before, want string }{
		{"3", "102", "100", "6.00 300.00 0.020000"},
		{"3", "99", "100", "-3.00 300.00 -0.010000"},
		// The ratio is that of the prices, whatever the amounts round to.
		{"0.001", "102", "100", "0.00 0.10 0.020000"},
		{"1000000000000000000", "102", "100", ""},
	} {
		change, before, ratio, ok := Gain(rat(c.quantity), rat(c.last), rat(c.before), "CHF")
		got := ""
		if ok {
			got = change.Amount.Text('f') + " " + before.Amount.Text('f') + " " + ratio
		}
		if got != c.want {
			t.Errorf("%v: %q, want %q", c, got, c.want)
		}
	}
}

func TestOversold(t *testing.T) {
	move := func(day, kind, quantity string) Trade { return trade(day, kind, quantity, "0", "0") }
	split := func(day, quantity, per string) Trade {
		s := move(day, "split", quantity)
		s.Per = rat(per)
		return s
	}
	for _, c := range []struct {
		name        string
		held, asked []Trade
		want        []int
	}{
		{"nothing held", nil, []Trade{move("2026-01-02", "sell", "1")}, []int{0}},
		{"bought the same day in the file", nil, []Trade{move("2026-01-02", "sell", "1"), move("2026-01-02", "buy", "1")}, nil},
		{"bought later", nil, []Trade{move("2026-01-02", "sell", "1"), move("2026-01-03", "buy", "1")}, []int{0}},
		{"needed by a later sale of the books", []Trade{move("2026-01-01", "buy", "2"), move("2026-03-01", "sell", "2")},
			[]Trade{move("2026-02-01", "sell", "1")}, []int{0}},
		{"the first sales of the file are served", []Trade{move("2026-01-01", "buy", "2")},
			[]Trade{move("2026-02-02", "sell", "2"), move("2026-02-01", "sell", "1")}, []int{0}},
		{"a split makes room", []Trade{move("2026-01-01", "buy", "1"), split("2026-02-01", "2", "1")},
			[]Trade{move("2026-02-01", "sell", "2")}, nil},
		{"a sale before a split, in its units", []Trade{move("2026-01-01", "buy", "1"), split("2026-02-01", "2", "1")},
			[]Trade{move("2026-01-15", "sell", "1"), move("2026-03-01", "sell", "1")}, []int{1}},
	} {
		if got := Oversold(c.held, c.asked); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// A long holding: one walk back and one forward, not the history again for each sale.
func TestOversoldLongHolding(t *testing.T) {
	asked := []Trade{trade("2020-01-01", "sell", "1", "0", "0")}
	for i := range 4998 {
		day := time.Date(2020, 1, 2, 0, 0, 0, 0, time.UTC).AddDate(0, 0, i/3).Format(time.DateOnly)
		asked = append(asked, trade(day, []string{"buy", "sell"}[i%2], strconv.Itoa(i+2), "0", "0"))
	}
	start := time.Now()
	if got := Oversold(nil, asked); len(got) == 0 || got[0] != 0 {
		t.Fatalf("over = %v", got)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("took %s", d)
	}
}
