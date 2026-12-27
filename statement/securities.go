package statement

import (
	"slices"
	"strings"
	"time"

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

// movement is one row on the account of its currency; the file names no account.
func movement(b *builder, line int, day, cur, text string, amount, fee decimal.Decimal, m Movement, keys ...string) {
	// Money that enters or leaves the account by itself is neither spent nor earned: one side of a transfer.
	kind := ""
	if m.Kind == "" && m.Charge == "" {
		kind = "transfer"
	}
	row := Row{Kind: kind, Line: line, OperatedOn: day, Amount: amount, Fee: fee, Currency: cur, Text: text, Security: &m,
		// What the movement is, whatever the language of the file.
		Key: key(append([]string{day, cur, m.Kind, m.Charge, m.ISIN, m.Symbol, m.Quantity.String(), amount.Add(fee).String()}, keys...)...)}
	b.add("", cur, row)
}

func isinOf(s string) bool {
	return len(s) == 12 && !strings.ContainsFunc(s, func(r rune) bool { return (r < 'A' || r > 'Z') && (r < '0' || r > '9') })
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
	}
	var lines []*line
	err := readNamed(b, data, columns, required, func(h header, rec record) {
		get := func(column string) string { return strings.TrimSpace(h.get(rec.fields, column)) }
		reject := func(reason string) { b.reject(rec.line, rec.raw, reason) }
		l := &line{line: rec.line, raw: rec.raw, kind: get("Description"), isin: get(fund), name: get(name)}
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
			if l.quantity, ok = parseAmount(s, "."); !ok || l.quantity.IsNegative() {
				reject("quantity")
				return
			}
		}
		switch l.kind {
		case "cash_transfer", "selma_fee":
		case "trade", "stamp_duty", "dividend", "withholding_tax", "corporate_action_cash_compensation":
			if !isinOf(l.isin) {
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

	// A charge is the fee of its trade or dividend when the file leaves no doubt: one of each on a day,
	// for a position and, for a duty, a quantity.
	type of struct{ day, isin, cur, kind, quantity string }
	groups := map[of][]*line{}
	at := func(l *line, kind string) of {
		k := of{day: l.day, isin: l.isin, cur: l.cur, kind: kind}
		if kind == "trade" || kind == "stamp_duty" {
			k.quantity = l.quantity.String()
		}
		return k
	}
	for _, l := range lines {
		groups[at(l, l.kind)] = append(groups[at(l, l.kind)], l)
	}
	for _, l := range lines {
		var host string
		switch l.kind {
		case "stamp_duty":
			host = "trade"
		case "withholding_tax":
			host = "dividend"
		default:
			continue
		}
		hosts := groups[at(l, host)]
		if len(groups[at(l, l.kind)]) != 1 || len(hosts) != 1 || !l.amount.IsNegative() || host == "trade" && l.quantity.IsZero() {
			continue
		}
		// What is left must still be money the right way round.
		if h := hosts[0]; h.amount.Sign() != h.amount.Add(l.amount).Sign() || host == "dividend" && !h.amount.IsPositive() {
			continue
		}
		hosts[0].amount, hosts[0].fee, l.attached = hosts[0].amount.Add(l.amount), l.amount.Neg(), true
	}

	for _, l := range lines {
		if l.attached {
			continue
		}
		m := Movement{ISIN: l.isin, Symbol: l.isin, Name: l.name}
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
			m.Charge = "fee"
		case l.kind == "stamp_duty", l.kind == "withholding_tax":
			m.Charge = "tax"
		case l.kind != "cash_transfer":
			m.Charge = "income"
		}
		text := strings.TrimSpace(l.kind + " " + l.isin)
		movement(b, l.line, l.day, l.cur, text, l.amount, l.fee, m, l.kind)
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
	return s, s != "" && len([]rune(s)) <= 40
}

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
		case kind == "CUSTODY FEE", kind == "CUSTODY_FEE":
			m.Charge = "fee"
		case kind == "CASH TOP-UP", kind == "CASH WITHDRAWAL":
		default:
			reject("kind")
			return
		}
		if m.Kind == "buy" || m.Kind == "sell" {
			if m.Quantity, ok = parseAmount(get("Quantity"), "."); !ok || !m.Quantity.IsPositive() {
				reject("quantity")
				return
			}
		}
		amount = amount.Abs()
		if m.Kind == "buy" || m.Charge == "fee" || kind == "CASH WITHDRAWAL" {
			amount = amount.Neg()
		}
		movement(b, rec.line, when.UTC().Format(time.DateOnly), cur, strings.TrimSpace(kind+" "+m.Symbol), amount,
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
	return t.Format(time.DateOnly), t.Format("2006-01-02T15:04:05"), true
}

// frenchMoney reads "69 924,87 CHF".
func frenchMoney(s string) (decimal.Decimal, string, bool) {
	s = strings.TrimSpace(s)
	i := strings.LastIndexFunc(s, func(r rune) bool { return r < 'A' || r > 'Z' })
	if i < 0 {
		return decimal.Zero, "", false
	}
	cur, known := parseCurrency(s[i+1:])
	amount, ok := parseAmount(s[:i+1], ",")
	return amount, cur, known && ok && !amount.IsNegative()
}

func parseCrypto(b *builder, data []byte) error {
	type reward struct {
		rec      record
		day, cur string
		m        Movement
		at       string
	}
	var rewards []reward
	var currencies []string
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
		if m.Quantity, ok = parseAmount(get("Quantity"), ","); !ok || !m.Quantity.IsPositive() {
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
		currencies = append(currencies, cur)
		movement(b, rec.line, day, cur, get("Type")+" "+m.Symbol, amount, fee, m, at)
	})
	if err != nil {
		return err
	}
	// A reward has no money, so no currency: that of the file, when it has only one.
	for _, r := range rewards {
		if len(currencies) == 0 || slices.ContainsFunc(currencies, func(c string) bool { return c != currencies[0] }) {
			b.reject(r.rec.line, r.rec.raw, "currency")
			continue
		}
		movement(b, r.rec.line, r.day, currencies[0], "Récompense de staking "+r.m.Symbol, decimal.Zero, decimal.Zero, r.m, r.at)
	}
	return nil
}
