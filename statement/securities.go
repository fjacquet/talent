package statement

import (
	"regexp"
	"slices"
	"strings"
	"time"
	_ "time/tzdata" // the zone of Revolut, wherever this package runs
	"unicode"

	"github.com/shopspring/decimal"
)

// The files of securities and crypto. Each row moves a position, or is money of the same account.

// Movement is what such a row says beyond its money. Row.Amount is what the account receives, negative
// when it pays, and Row.Fee what of it is a fee or a tax withheld.
type Movement struct {
	// Kind is "buy", "sell", "dividend" or "reward", which moves no money; "" for money alone.
	Kind string
	// Charge of money alone that is no transfer: "fee", "tax" or "income".
	Charge             string `json:",omitempty"`
	ISIN, Symbol, Name string `json:",omitempty"`
	Quantity           decimal.Decimal
	Crypto             bool `json:",omitempty"`
	// Label names money alone: "transfer", "fee", "duty", "withholding", "tax_back", "dividend_back" or
	// "compensation".
	Label string `json:",omitempty"`
	// Attached are the charges that the fee of the movement holds, as each would be alone.
	Attached []Charge `json:",omitempty"`
}

// Charge is a duty or a tax joined to its movement: what identifies its row, and its money.
type Charge struct {
	Key    string
	Amount decimal.Decimal
}

var (
	selmaHeaders   = []string{"Date", "Description", "Bookkeeping No.", "Fund", "Amount", "Currency", "Number of Shares"}
	selmaFrHeaders = []string{"Date", "Description", "Tenue des comptes n°", "Nom du fonds", "ISIN", "Montant", "Devise", "Nombre d’actions"}
	investHeaders  = []string{"Date", "Ticker", "Type", "Quantity", "Price per share", "Total Amount", "Currency", "FX Rate"}
	cryptoHeaders  = []string{"Symbol", "Type", "Quantity", "Price", "Value", "Fees", "Date"}
)

// securitiesFormat names the format of a file of securities from its header.
func securitiesFormat(h header) (string, bool) {
	switch {
	case h.has(selmaHeaders...), h.has(selmaFrHeaders...):
		return "selma", true
	case h.has(investHeaders...):
		return "revolut-invest", true
	case h.has(cryptoHeaders...):
		return "revolut-crypto", true
	}
	return "", false
}

// movement is one row on the account of its currency; the file names no account. at is its moment, "" when
// the file gives none.
func movement(b *builder, line int, day, at, cur, text string, amount, fee decimal.Decimal, m Movement, keys ...string) {
	// Money that enters or leaves the account by itself is neither spent nor earned: one side of a transfer.
	kind := ""
	if m.Kind == "" && m.Charge == "" {
		kind = "transfer"
	}
	row := Row{Kind: kind, Line: line, OperatedOn: day, At: at, Amount: amount, Fee: fee, Currency: cur, Text: text, Security: &m,
		// What the movement is, whatever the language of the file.
		Key: movementKey(day, cur, m, amount.Add(fee), keys...)}
	b.add("", cur, row)
}

func movementKey(day, cur string, m Movement, gross decimal.Decimal, keys ...string) string {
	return key(append([]string{day, cur, m.Kind, m.Charge, m.ISIN, m.Symbol, m.Quantity.String(), gross.String()}, keys...)...)
}

// What the books take: an ISIN as they check it, a quantity of 15 digits and 18 decimals at most.
var (
	isin        = regexp.MustCompile(`^[A-Z]{2}[A-Z0-9]{9}[0-9]$`)
	maxQuantity = decimal.New(1, 15)
)

func fits(q decimal.Decimal) bool {
	return !q.IsNegative() && q.LessThan(maxQuantity) && q.Equal(q.Truncate(18))
}

func parseSelma(b *builder, data []byte) error {
	required, fund, name, amountName, currencyName, sharesName := selmaHeaders, "Fund", "", "Amount", "Currency", "Number of Shares"
	first, _, _ := strings.Cut(string(data), "\n")
	if strings.Contains(first, "Nom du fonds") {
		required, fund, name, amountName, currencyName, sharesName = selmaFrHeaders, "ISIN", "Nom du fonds", "Montant", "Devise", "Nombre d’actions"
	}
	type line struct {
		line                  int
		raw, day, kind, cur   string
		isin, name            string
		amount, quantity, fee decimal.Decimal
		attached              bool
		charges               []Charge
	}
	var lines []*line
	// Trades that are refused: still trades of their day, which the duties are not all another's.
	var refused []*line
	err := readNamed(b, data, columns, required, func(h header, rec record) {
		get := func(column string) string { return strings.TrimSpace(h.get(rec.fields, column)) }
		var l *line
		reject := func(reason string) {
			b.reject(rec.line, rec.raw, reason)
			if l.cur != "" {
				b.money(l.amount, l.cur)
			}
			if l.kind == "trade" && l.day != "" {
				refused = append(refused, l)
			}
		}
		l = &line{line: rec.line, raw: rec.raw, kind: get("Description"), isin: get(fund), name: get(name)}
		var ok bool
		if l.day, _, ok = parseTime(get("Date")); !ok {
			reject("date")
			return
		}
		if l.amount, ok = parseAmount(get(amountName), "."); !ok {
			reject("amount")
			return
		}
		if l.cur, ok = parseCurrency(get(currencyName)); !ok {
			reject("currency")
			return
		}
		if s := get(sharesName); s != "" {
			// The files write a point: a comma would be read as thousands.
			if l.quantity, ok = parseAmount(s, "."); !ok || strings.Contains(s, ",") || !fits(l.quantity) {
				reject("quantity")
				return
			}
		}
		switch l.kind {
		case "cash_transfer", "selma_fee":
		case "trade", "stamp_duty", "dividend", "withholding_tax", "corporate_action_cash_compensation":
			if !isin.MatchString(l.isin) {
				reject("row")
				return
			}
		default:
			reject("kind")
			return
		}
		// Without a quantity a trade says nothing of what moved.
		if l.kind == "trade" && (l.quantity.IsZero() || l.amount.IsZero()) {
			reject("quantity")
			return
		}
		lines = append(lines, l)
	})
	if err != nil {
		return err
	}

	// A duty is the fee of its trade, a tax that of its dividend, when the file leaves no doubt: all the
	// duties of a day with one trade of the security; with several, one duty and one trade of a quantity;
	// one tax and one dividend.
	type of struct{ day, isin, cur, kind, quantity string }
	groups := map[of][]*line{}
	at := func(l *line, kind, quantity string) []*line { return groups[of{l.day, l.isin, l.cur, kind, quantity}] }
	for _, l := range lines {
		k := of{day: l.day, isin: l.isin, cur: l.cur, kind: l.kind}
		groups[k] = append(groups[k], l)
		if l.kind == "trade" || l.kind == "stamp_duty" {
			k.quantity = l.quantity.String()
			groups[k] = append(groups[k], l)
		}
	}
	for _, l := range refused {
		k := of{day: l.day, isin: l.isin, cur: l.cur, kind: l.kind}
		groups[k] = append(groups[k], nil)
	}
	for _, l := range lines {
		var host []*line
		switch l.kind {
		case "stamp_duty":
			if host = at(l, "trade", ""); len(host) > 1 {
				host = nil
				if q := l.quantity.String(); !l.quantity.IsZero() && len(at(l, "stamp_duty", q)) == 1 {
					host = at(l, "trade", q)
				}
			} else if len(host) == 1 && host[0] != nil && !l.quantity.IsZero() && !l.quantity.Equal(host[0].quantity) {
				// The duty of a trade that the file, cut in the middle of the day, does not hold.
				host = nil
			}
		case "withholding_tax":
			if len(at(l, "withholding_tax", "")) == 1 {
				host = at(l, "dividend", "")
			}
		}
		if len(host) != 1 || host[0] == nil || !l.amount.IsNegative() {
			continue
		}
		// What is left must still be money the right way round.
		h := host[0]
		if h.amount.Sign() != h.amount.Add(l.amount).Sign() || h.kind == "dividend" && !h.amount.IsPositive() {
			continue
		}
		h.amount, h.fee, l.attached = h.amount.Add(l.amount), h.fee.Sub(l.amount), true
		h.charges = append(h.charges, Charge{movementKey(l.day, l.cur, Movement{Charge: "tax", ISIN: l.isin, Symbol: l.isin}, l.amount, l.kind), l.amount})
	}

	for _, l := range lines {
		if l.attached {
			continue
		}
		m := Movement{ISIN: l.isin, Symbol: l.isin, Name: l.name, Attached: l.charges}
		if l.isin == "" {
			m = Movement{}
		}
		switch {
		case l.kind == "trade":
			m.Kind, m.Quantity = "buy", l.quantity
			// The quantity has no sign: the money says which way it went.
			if l.amount.IsPositive() {
				m.Kind = "sell"
			}
		case l.kind == "dividend" && l.amount.IsPositive():
			m.Kind = "dividend"
		case l.kind == "selma_fee":
			m.Charge, m.Label = "fee", "fee"
		case l.kind == "stamp_duty":
			m.Charge, m.Label = "tax", "duty"
		case l.kind == "withholding_tax":
			m.Charge, m.Label = "tax", "withholding"
			if l.amount.IsPositive() {
				m.Label = "tax_back"
			}
		case l.kind == "dividend":
			m.Charge, m.Label = "income", "dividend_back"
		case l.kind == "corporate_action_cash_compensation":
			m.Charge, m.Label = "income", "compensation"
		default:
			m.Label = "transfer"
		}
		text := strings.TrimSpace(l.kind + " " + l.isin)
		movement(b, l.line, l.day, "", l.cur, text, l.amount, l.fee, m, l.kind)
	}
	return nil
}

// money reads an amount with the sign or the code of its currency in front, after the minus.
func money(s string) (decimal.Decimal, bool) {
	s = strings.TrimSpace(s)
	sign := ""
	if rest, ok := strings.CutPrefix(s, "-"); ok {
		s, sign = rest, "-"
	}
	if code, rest, ok := strings.Cut(s, " "); ok && len(code) == 3 {
		if _, known := parseCurrency(code); known {
			s = rest
		}
	}
	for _, symbol := range []string{"$", "€", "£"} {
		s = strings.TrimPrefix(s, symbol)
	}
	if rest, ok := strings.CutPrefix(s, "-"); ok && sign == "" {
		s, sign = rest, "-"
	}
	return parseAmount(sign+s, ".")
}

func symbolOf(s string) (string, bool) {
	s = strings.ToUpper(strings.TrimSpace(s))
	control := func(r rune) bool { return unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp) }
	return s, s != "" && len([]rune(s)) <= 40 && !strings.ContainsFunc(s, control)
}

// moment is how a row says its time, without a zone.
const moment = "2006-01-02T15:04:05"

// zurich is the zone in which Revolut writes the accounts of a Swiss customer, and their crypto; the file of
// securities is in UTC.
var zurich = func() *time.Location {
	zone, err := time.LoadLocation("Europe/Zurich")
	if err != nil {
		panic(err) // embedded above
	}
	return zone
}()

func parseInvest(b *builder, data []byte) error {
	return readNamed(b, data, columns, investHeaders, func(h header, rec record) {
		get := func(column string) string { return strings.TrimSpace(h.get(rec.fields, column)) }
		reject := func(reason string) { b.reject(rec.line, rec.raw, reason) }
		when, err := time.Parse(time.RFC3339Nano, get("Date"))
		if err != nil {
			reject("date")
			return
		}
		cur, ok := parseCurrency(get("Currency"))
		if !ok {
			reject("currency")
			return
		}
		amount, ok := money(get("Total Amount"))
		if !ok {
			reject("amount")
			return
		}
		kind, ticker := get("Type"), get("Ticker")
		var m Movement
		order, _, _ := strings.Cut(kind, " - ")
		switch {
		case order == "BUY", order == "SELL", kind == "DIVIDEND":
			m.Kind = strings.ToLower(order)
			if m.Symbol, ok = symbolOf(ticker); !ok {
				reject("row")
				return
			}
		case kind == "CUSTODY FEE", kind == "CUSTODY_FEE", kind == "ROBO MANAGEMENT FEE":
			m.Charge, m.Label = "fee", "fee"
		case kind == "CASH TOP-UP", kind == "CASH WITHDRAWAL":
			m.Label = "transfer"
		default:
			reject("kind")
			b.money(amount, cur)
			return
		}
		// A dividend taken back or a top-up cancelled is not known to be written with a sign: nothing is
		// turned round. A fee and a withdrawal leave the account whatever their sign: the sign the
		// files give them is not known.
		out := m.Charge == "fee" || kind == "CASH WITHDRAWAL"
		if amount.IsNegative() && !out {
			reject("amount")
			b.money(amount, cur)
			return
		}
		if m.Kind == "buy" || m.Kind == "sell" {
			if m.Quantity, ok = parseAmount(get("Quantity"), "."); !ok || !m.Quantity.IsPositive() || !fits(m.Quantity) {
				reject("quantity")
				if m.Kind == "buy" {
					amount = amount.Neg()
				}
				b.money(amount, cur)
				return
			}
		}
		amount = amount.Abs()
		if m.Kind == "buy" || out {
			amount = amount.Neg()
		}
		movement(b, rec.line, when.UTC().Format(time.DateOnly), when.In(zurich).Format(moment), cur, strings.TrimSpace(kind+" "+m.Symbol), amount,
			decimal.Zero, m, kind, when.UTC().Format(time.RFC3339Nano))
	})
}

var frenchMonths = map[string]time.Month{"janv.": 1, "févr.": 2, "mars": 3, "avr.": 4, "mai": 5, "juin": 6, "juil.": 7,
	"août": 8, "sept.": 9, "oct.": 10, "nov.": 11, "déc.": 12}

// frenchTime reads "25 janv. 2026, 13:15:23".
func frenchTime(s string) (day, at string, ok bool) {
	parts := strings.Fields(strings.ReplaceAll(s, ",", ""))
	if len(parts) != 4 || frenchMonths[parts[1]] == 0 {
		return "", "", false
	}
	t, err := time.Parse("2 1 2006 15:04:05", parts[0]+" "+
		[]string{"", "1", "2", "3", "4", "5", "6", "7", "8", "9", "10", "11", "12"}[frenchMonths[parts[1]]]+" "+parts[2]+" "+parts[3])
	if err != nil {
		return "", "", false
	}
	return t.Format(time.DateOnly), t.Format(moment), true
}

// frenchMoney reads "69 924,87 CHF".
func frenchMoney(s string) (decimal.Decimal, string, bool) {
	s = strings.TrimSpace(s)
	// The space before the code may be a no-break one, of several bytes.
	figure := strings.TrimRightFunc(s, func(r rune) bool { return r >= 'A' && r <= 'Z' })
	cur, known := parseCurrency(s[len(figure):])
	amount, ok := parseAmount(figure, ",")
	return amount, cur, known && ok && !amount.IsNegative()
}

func parseCrypto(b *builder, data []byte) error {
	type reward struct {
		rec record
		day string
		m   Movement
		at  string
	}
	var rewards []reward
	paidIn := map[string][]string{} // the currencies of the trades of each coin, "" for those of the file
	err := readNamed(b, data, columns, cryptoHeaders, func(h header, rec record) {
		get := func(column string) string { return strings.TrimSpace(h.get(rec.fields, column)) }
		reject := func(reason string) { b.reject(rec.line, rec.raw, reason) }
		m := Movement{Crypto: true}
		var paid bool
		switch get("Type") {
		case "Achat":
			m.Kind, paid = "buy", true
		case "Vente":
			m.Kind, paid = "sell", true
		case "Récompense de staking":
			m.Kind = "reward"
		default:
			reject("kind")
			return
		}
		day, at, ok := frenchTime(get("Date"))
		if !ok {
			reject("date")
			return
		}
		if m.Symbol, ok = symbolOf(get("Symbol")); !ok {
			reject("row")
			return
		}
		if m.Quantity, ok = parseAmount(get("Quantity"), ","); !ok || !m.Quantity.IsPositive() || !fits(m.Quantity) {
			reject("quantity")
			return
		}
		if !paid {
			rewards = append(rewards, reward{rec: rec, day: day, at: at, m: m})
			return
		}
		value, cur, ok := frenchMoney(get("Value"))
		if !ok {
			reject("amount")
			return
		}
		var fee decimal.Decimal
		if s := get("Fees"); s != "" {
			var in string
			if fee, in, ok = frenchMoney(s); !ok || in != cur {
				reject("amount")
				return
			}
		}
		// Value is quantity times price: the fees are paid on top of a buy, and taken from a sale.
		amount := value.Sub(fee)
		if m.Kind == "buy" {
			amount = value.Add(fee).Neg()
		}
		for _, k := range []string{m.Symbol, ""} {
			if !slices.Contains(paidIn[k], cur) {
				paidIn[k] = append(paidIn[k], cur)
			}
		}
		movement(b, rec.line, day, at, cur, get("Type")+" "+m.Symbol, amount, fee, m, at)
	})
	if err != nil {
		return err
	}
	// A reward has no money, so no currency: that of the trades of its coin, else that of the file, when there is
	// only one.
	for _, r := range rewards {
		in := paidIn[r.m.Symbol]
		if len(in) == 0 {
			in = paidIn[""]
		}
		if len(in) != 1 {
			b.reject(r.rec.line, r.rec.raw, "currency")
			continue
		}
		movement(b, r.rec.line, r.day, r.at, in[0], "Récompense de staking "+r.m.Symbol, decimal.Zero, decimal.Zero, r.m, r.at)
	}
	return nil
}
