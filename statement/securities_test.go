package statement

import (
	"strconv"
	"testing"
)

const (
	selmaEN = "Date,Description,Bookkeeping No.,Fund,Amount,Currency,Number of Shares\n"
	selmaFR = "Date,Description,Tenue des comptes n°,Nom du fonds,ISIN,Montant,Devise,Nombre d’actions\n"
	invHead = "Date,Ticker,Type,Quantity,Price per share,Total Amount,Currency,FX Rate\n"
	coinHed = "Symbol,Type,Quantity,Price,Value,Fees,Date\n"
)

func movements(t *testing.T, r Result) (out []string) {
	t.Helper()
	for _, st := range r.Statements {
		for _, row := range st.Rows {
			s := row.Security
			if s == nil {
				t.Fatalf("line %d carries no security part", row.Line)
			}
			what := s.Kind
			if what == "" {
				what = s.Charge + row.Kind
			}
			out = append(out, row.OperatedOn+" "+what+" "+s.ISIN+s.Symbol+" "+s.Quantity.String()+" "+
				row.Amount.String()+" fee "+row.Fee.String()+" "+st.Currency)
		}
	}
	return out
}

func same(t *testing.T, got []string, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("rows = %d, want %d:\n%q", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("row %d = %q, want %q", i+1, got[i], want[i])
		}
	}
}

func TestSecuritiesDetected(t *testing.T) {
	for head, want := range map[string]string{selmaEN: "selma", selmaFR: "selma", invHead: "revolut-invest", coinHed: "revolut-crypto",
		"Type,Product,Started Date,Completed Date,Description,Amount,Fee,Currency,State,Balance\n": "revolut"} {
		if got, ok := Detect([]byte("\ufeff" + head)); !ok || got != want {
			t.Errorf("detected %q, want %q", got, want)
		}
	}
}

const selmaRows = `2024-01-02,cash_transfer,1,,500,CHF,
2024-01-03,trade,2,XX0000000001,-100.50,CHF,4
2024-01-03,stamp_duty,3,XX0000000001,-0.15,CHF,4
2024-01-04,trade,4,XX0000000001,-50,CHF,2
2024-01-04,stamp_duty,5,XX0000000001,-0.10,CHF,0
2024-02-01,trade,6,XX0000000001,60,CHF,2
2024-02-01,stamp_duty,7,XX0000000001,-0.09,CHF,2
2024-03-01,dividend,8,XX0000000001,10,CHF,
2024-03-01,withholding_tax,9,XX0000000001,-3.50,CHF,
2024-03-02,dividend,10,XX0000000001,-1,CHF,
2024-03-03,withholding_tax,11,XX0000000001,0.20,CHF,
2024-03-04,corporate_action_cash_compensation,12,XX0000000001,2,CHF,0
2024-03-05,selma_fee,13,,-4,CHF,
2024-03-06,trade,14,XX0000000001,7,CHF,
2024-03-07,merger,15,XX0000000001,7,CHF,1
2024-03-08,trade,16,not an isin,-7,CHF,1
2024-03-09,trade,17,XX0000000001,x,CHF,1
`

func TestSelma(t *testing.T) {
	res := parse(t, "selma", selmaEN+selmaRows, nil)
	same(t, movements(t, res),
		"2024-01-02 transfer  0 500 fee 0 CHF",
		// The duty of the same day, position and quantity is the fee of the trade.
		"2024-01-03 buy XX0000000001XX0000000001 4 -100.65 fee 0.15 CHF",
		"2024-01-04 buy XX0000000001XX0000000001 2 -50.1 fee 0.1 CHF",
		"2024-02-01 sell XX0000000001XX0000000001 2 59.91 fee 0.09 CHF",
		"2024-03-01 dividend XX0000000001XX0000000001 0 6.5 fee 3.5 CHF",
		"2024-03-02 income XX0000000001XX0000000001 0 -1 fee 0 CHF",
		"2024-03-03 tax XX0000000001XX0000000001 0 0.2 fee 0 CHF",
		"2024-03-04 income XX0000000001XX0000000001 0 2 fee 0 CHF",
		"2024-03-05 fee  0 -4 fee 0 CHF",
	)
	if got := reasons(res); got != "quantity,kind,row,amount" {
		t.Errorf("rejected = %q", got)
	}
	// Both languages say the same movements: the French one adds the name.
	fr := parse(t, "selma", selmaFR+"2024-01-03,trade,900,Fonds Inventé,XX0000000001,-100.50,CHF,4\n"+
		"2024-01-03,stamp_duty,901,Fonds Inventé,XX0000000001,-0.15,CHF,4\n", nil)
	row := fr.Statements[0].Rows[0]
	if row.Key != res.Statements[0].Rows[1].Key || row.Security.Name != "Fonds Inventé" || res.Statements[0].Rows[1].Security.Name != "" {
		t.Errorf("the French row is not the English one: %+v", row.Security)
	}
}

// Two dividends and one tax, or two trades and one duty: which goes with which is not said.
func TestSelmaChargeAttachedWhenCertain(t *testing.T) {
	res := parse(t, "selma", selmaEN+`2024-03-01,dividend,1,XX0000000001,10,CHF,
2024-03-01,dividend,2,XX0000000001,11,CHF,
2024-03-01,withholding_tax,3,XX0000000001,-3,CHF,
2024-03-02,trade,4,XX0000000001,-10,CHF,1
2024-03-02,trade,5,XX0000000001,-11,CHF,1
2024-03-02,stamp_duty,6,XX0000000001,-0.1,CHF,1
`, nil)
	same(t, movements(t, res),
		"2024-03-01 dividend XX0000000001XX0000000001 0 10 fee 0 CHF",
		"2024-03-01 dividend XX0000000001XX0000000001 0 11 fee 0 CHF",
		"2024-03-01 tax XX0000000001XX0000000001 0 -3 fee 0 CHF",
		"2024-03-02 buy XX0000000001XX0000000001 1 -10 fee 0 CHF",
		"2024-03-02 buy XX0000000001XX0000000001 1 -11 fee 0 CHF",
		"2024-03-02 tax XX0000000001XX0000000001 0 -0.1 fee 0 CHF",
	)
}

func TestRevolutInvest(t *testing.T) {
	res := parse(t, "revolut-invest", invHead+`2024-01-02T10:00:00.000001Z,,CASH TOP-UP,,,"$1,000",USD,1.10
2024-01-03T10:00:00Z,abc,BUY - MARKET,2.5,$40,$100.20,USD,1.10
2024-01-04T10:00:00Z,ABC,SELL - LIMIT,1,$41,$41,USD,1.10
2024-01-05T10:00:00Z,ABC,DIVIDEND,,,$1.20,USD,1.10
2024-01-06T10:00:00Z,,CUSTODY FEE,,,-$0.50,USD,1.10
2024-01-07T10:00:00Z,,CASH WITHDRAWAL,,,-$10,USD,1.10
2024-01-08T10:00:00Z,ABC,BUY - MARKET,3,€5,€15,EUR,1
2024-01-09T10:00:00Z,ABC,STOCK SPLIT,3,,$0,USD,1
2024-01-10T10:00:00Z,ABC,BUY - MARKET,,$5,$15,USD,1
2024-01-11T10:00:00Z,,CASH TOP-UP,,,$7,USD,1
2024-01-12T10:00:00Z,,ROBO MANAGEMENT FEE,,,EUR -0.05,EUR,1
`, nil)
	same(t, movements(t, res),
		"2024-01-02 transfer  0 1000 fee 0 USD",
		"2024-01-03 buy ABC 2.5 -100.2 fee 0 USD",
		"2024-01-04 sell ABC 1 41 fee 0 USD",
		"2024-01-05 dividend ABC 0 1.2 fee 0 USD",
		"2024-01-06 fee  0 -0.5 fee 0 USD",
		"2024-01-07 transfer  0 -10 fee 0 USD",
		"2024-01-11 transfer  0 7 fee 0 USD",
		"2024-01-08 buy ABC 3 -15 fee 0 EUR",
		"2024-01-12 fee  0 -0.05 fee 0 EUR",
	)
	if got := reasons(res); got != "kind,quantity" {
		t.Errorf("rejected = %q", got)
	}
}

func TestRevolutCrypto(t *testing.T) {
	res := parse(t, "revolut-crypto", coinHed+`BTC,Achat,"0,00012345","69 924,87 CHF","8,63 CHF","0,13 CHF","25 janv. 2024, 13:15:23"
BTC,Vente,"0,00002","70 000,00 CHF","1,40 CHF","0,02 CHF","2 févr. 2024, 09:00:00"
ETH,Récompense de staking,"0,000000012",,,,"3 déc. 2024, 09:00:00"
BTC,Envoi,"0,00001",,,,"4 déc. 2024, 09:00:00"
BTC,Achat,"0,00001",,"1,00 CHF",,"4 nope 2024, 09:00:00"
`, nil)
	same(t, movements(t, res),
		"2024-01-25 buy BTC 0.00012345 -8.76 fee 0.13 CHF",
		"2024-02-02 sell BTC 0.00002 1.38 fee 0.02 CHF",
		"2024-12-03 reward ETH 0.000000012 0 fee 0 CHF",
	)
	if got := reasons(res); got != "kind,date" {
		t.Errorf("rejected = %q", got)
	}
	// A file of rewards alone names no currency.
	alone := parse(t, "revolut-crypto", coinHed+`ETH,Récompense de staking,"1",,,,"3 déc. 2024, 09:00:00"`+"\n", nil)
	if got := reasons(alone); got != "currency" || len(alone.Statements) != 0 {
		t.Errorf("rewards alone: %q, %s statements", got, strconv.Itoa(len(alone.Statements)))
	}
}

// A day with one trade: every duty of that security is its fee, whatever quantity it repeats.
func TestSelmaDutiesOfTheOnlyTradeOfADay(t *testing.T) {
	res := parse(t, "selma", selmaEN+`2024-03-02,trade,1,XX0000000001,-10,CHF,1
2024-03-02,stamp_duty,2,XX0000000001,-0.1,CHF,
2024-03-02,stamp_duty,3,XX0000000001,-0.2,CHF,0
`, nil)
	same(t, movements(t, res), "2024-03-02 buy XX0000000001XX0000000001 1 -10.3 fee 0.3 CHF")
	row := res.Statements[0].Rows[0]
	// What was attached is named, so that the books can tell a duty they hold already.
	alone := parse(t, "selma", selmaEN+"2024-03-02,stamp_duty,2,XX0000000001,-0.1,CHF,\n", nil).Statements[0].Rows[0]
	if len(row.Security.Attached) != 2 || row.Security.Attached[0].Key != alone.Key || alone.Security.Label != "duty" {
		t.Fatalf("attached = %+v, alone = %+v", row.Security.Attached, alone.Security)
	}
}

func TestSecuritiesValuesTheBooksCannotHold(t *testing.T) {
	res := parse(t, "selma", selmaEN+`2024-01-02,trade,1,123456789012,-1,CHF,1
2024-01-02,trade,2,XX0000000001,-1,CHF,0.0000000000000000001
2024-01-02,trade,3,XX0000000001,-1,CHF,1000000000000000
2024-01-02,trade,4,XX0000000001,-1,CHF,"1,234"
`, nil)
	if got := reasons(res); got != "row,quantity,quantity,quantity" || len(res.Statements) != 0 {
		t.Errorf("rejected = %q", got)
	}
	res = parse(t, "revolut-invest", invHead+"2024-01-03T10:00:00Z,A\x00B,BUY - MARKET,1,$1,$1,USD,1\n"+
		// Which way such a sign goes is not known: nothing is turned round.
		"2024-01-03T10:00:00Z,ABC,DIVIDEND,,,-USD 5,USD,1\n"+
		"2024-01-03T10:00:00Z,,CASH TOP-UP,,,-USD 100,USD,1\n"+
		"2024-01-03T10:00:00Z,ABC,SELL - MARKET,1,$1,-$1,USD,1\n"+
		"2024-01-03T10:00:00Z,ABC,BUY - MARKET,1,$1,-$1,USD,1\n", nil)
	if got := reasons(res); got != "row,amount,amount,amount,amount" || len(res.Statements) != 0 {
		t.Errorf("rejected = %q", got)
	}
}

// The money of a row that the reader refuses is missing from the balance: it says how much.
func TestSecuritiesRefusedMoneyIsSaid(t *testing.T) {
	res := parse(t, "selma", selmaEN+"2024-01-02,trade,1,XX0000000001,-7.50,CHF,\n", nil)
	r := res.Rejected[0]
	if r.Currency != "CHF" || r.Amount == nil || r.Amount.String() != "-7.5" {
		t.Errorf("rejected = %+v", r)
	}
}

// With one trade, a duty that names another quantity is that of another trade, which the file lacks.
func TestSelmaDutyOfAnotherQuantityStaysApart(t *testing.T) {
	res := parse(t, "selma", selmaEN+`2024-03-02,trade,1,XX0000000001,-10,CHF,4
2024-03-02,stamp_duty,2,XX0000000001,-1,CHF,4
2024-03-02,stamp_duty,3,XX0000000001,-0.75,CHF,3
`, nil)
	same(t, movements(t, res),
		"2024-03-02 buy XX0000000001XX0000000001 4 -11 fee 1 CHF",
		"2024-03-02 tax XX0000000001XX0000000001 0 -0.75 fee 0 CHF")
}

// A trade that is refused is a trade of its day all the same: its duty is not another's.
func TestSelmaDutyOfARefusedTrade(t *testing.T) {
	res := parse(t, "selma", selmaEN+`2024-03-02,trade,1,XX0000000001,-10,CHF,4
2024-03-02,trade,2,XX0000000001,-5,CHF,
2024-03-02,stamp_duty,3,XX0000000001,-1,CHF,
`, nil)
	same(t, movements(t, res),
		"2024-03-02 buy XX0000000001XX0000000001 4 -10 fee 0 CHF",
		"2024-03-02 tax XX0000000001XX0000000001 0 -1 fee 0 CHF")
}

func TestRevolutInvestRefusedMoneyIsSaid(t *testing.T) {
	res := parse(t, "revolut-invest", invHead+"2024-01-03T10:00:00Z,ABC,DIVIDEND,,,-USD 3,USD,1\n"+
		"2024-01-03T10:00:00Z,ABC,SOMETHING ELSE,,,USD 11,USD,1\n", nil)
	var got []string
	for _, r := range res.Rejected {
		if r.Amount != nil {
			got = append(got, r.Amount.String()+" "+r.Currency)
		}
	}
	same(t, got, "-3 USD", "11 USD")
}

// The moment of a row, in the time of Switzerland, which the file of the accounts writes.
func TestRevolutInvestMoment(t *testing.T) {
	rows := parse(t, "revolut-invest", invHead+`2024-01-02T10:00:00.9Z,,CASH TOP-UP,,,$1,USD,1
2024-07-02T23:30:00Z,,CASH TOP-UP,,,$2,USD,1
`, nil).Statements[0].Rows
	if rows[0].At != "2024-01-02T11:00:00" || rows[1].At != "2024-07-03T01:30:00" || rows[1].OperatedOn != "2024-07-02" {
		t.Fatalf("moments = %q, %q on %s", rows[0].At, rows[1].At, rows[1].OperatedOn)
	}
}

func TestRevolutCryptoMoment(t *testing.T) {
	rows := parse(t, "revolut-crypto", coinHed+`BTC,Achat,"0,1","10,00 CHF","1,00 CHF",,"25 janv. 2024, 13:15:23"`+"\n", nil).Statements[0].Rows
	if rows[0].At != "2024-01-25T13:15:23" {
		t.Fatalf("moment = %q", rows[0].At)
	}
}

// A reward names no currency: that of the trades of its coin, when they have one.
func TestRevolutCryptoRewardsOfSeveralCurrencies(t *testing.T) {
	res := parse(t, "revolut-crypto", coinHed+`BTC,Achat,"1",,"1,00 CHF",,"1 janv. 2024, 09:00:00"
ETH,Achat,"1",,"1,00 EUR",,"1 janv. 2024, 10:00:00"
BTC,Récompense de staking,"2",,,,"2 janv. 2024, 09:00:00"
ETH,Récompense de staking,"3",,,,"2 janv. 2024, 09:00:00"
DOT,Récompense de staking,"4",,,,"2 janv. 2024, 09:00:00"
`, nil)
	same(t, movements(t, res),
		"2024-01-01 buy BTC 1 -1 fee 0 CHF",
		"2024-01-02 reward BTC 2 0 fee 0 CHF",
		"2024-01-01 buy ETH 1 -1 fee 0 EUR",
		"2024-01-02 reward ETH 3 0 fee 0 EUR",
	)
	if got := reasons(res); got != "currency" {
		t.Errorf("rejected = %q", got)
	}
}
