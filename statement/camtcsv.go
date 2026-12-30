package statement

import (
	"slices"
	"strings"
	"time"

	"golang.org/x/text/unicode/norm"
)

// The standard CSV of camt-csv: 29 columns, comma separated, dates as DD.MM.YYYY, amounts signed. It is
// recognised by the names of those that are read, in any order.
var camtcsvHeaders = []string{"Status", "Date", "ValueDate", "Name", "PartyName", "Description", "RemittanceInfo",
	"Amount", "CreditDebit", "Currency", "Product", "Category", "Fund", "NumberOfShares", "IBAN", "EntryReference",
	"AccountServicer", "OriginalCurrency", "OriginalAmount"}

// The categories by which camt-csv says that nobody decided.
var camtcsvUnknown = map[string]bool{
	"": true, "uncategorized": true, "uncategorized (ai)": true, "non classé": true, "divers": true, "autre": true,
}

// unescape takes back the apostrophe that camt-csv writes before a text a spreadsheet would read as a
// formula, and that one only.
func unescape(s string) string {
	formula := func(s string) bool { return s != "" && strings.IndexByte("=+-@\t\r", s[0]) >= 0 }
	if rest, ok := strings.CutPrefix(s, "'"); ok && (formula(rest) || strings.HasPrefix(rest, "'") && formula(rest[1:])) {
		return rest
	}
	return s
}

func camtcsvDate(s string) (string, bool) {
	if s == "" {
		return "", true
	}
	t, err := time.Parse("02.01.2006", s)
	return t.Format(time.DateOnly), err == nil
}

func parseCamtCSV(b *builder, data []byte) error {
	return readNamed(b, data, columns, camtcsvHeaders, func(h header, rec record) {
		get := func(name string) string { return strings.TrimSpace(unescape(h.get(rec.fields, name))) }
		reject := func(reason string) { b.reject(rec.line, rec.raw, reason) }

		// A movement of securities has no price, fee or side that this format carries faithfully.
		if shares := get("NumberOfShares"); get("Fund") != "" || shares != "" && shares != "0" {
			reject("investment")
			return
		}
		amount, ok := parseAmount(get("Amount"), ".")
		sign := get("CreditDebit")
		if !ok || !(sign == "DBIT" && !amount.IsPositive() || sign == "CRDT" && !amount.IsNegative()) {
			reject("amount")
			return
		}
		date, ok := camtcsvDate(get("Date"))
		value, ok2 := camtcsvDate(get("ValueDate"))
		if !ok || !ok2 || date == "" {
			reject("date")
			return
		}
		cur, ok := parseCurrency(get("Currency"))
		if !ok {
			reject("currency")
			return
		}

		info := get("Description")
		text := joinTexts(info, get("RemittanceInfo"))
		name := get("Name")
		if name == "" {
			name = get("PartyName")
		}
		if text == "" {
			text = name
		}
		if name == "" {
			name = text
		}
		row := Row{
			Line: rec.line, BookedOn: date, ValueOn: value, Amount: amount, Currency: cur,
			Payee: CleanPayee(name), Named: unsaid(name, text), Text: text,
		}
		// The reference of the bank, which its own camt.053 file gives too. "Reference" may name a whole
		// message, so it identifies nothing.
		if row.Ref = get("AccountServicer"); row.Ref == "" {
			row.Ref = get("EntryReference")
		}
		if c := norm.NFC.String(get("Category")); !camtcsvUnknown[strings.ToLower(c)] {
			row.Category = c
		}

		// The dates say what they said in the file of the bank, so that the same row has the same days.
		account := get("IBAN")
		product := translate(revolutProducts, strings.ToLower(get("Product")))
		switch {
		case account != "" || get("AccountServicer") != "": // camt.053: booked, value
		case product == "current" || product == "savings" || product == "deposit": // Revolut: completed, started
			account = "revolut:" + product + ":" + cur
			row.OperatedOn, row.ValueOn = value, ""
			kind := translate(revolutTypes, strings.ReplaceAll(strings.ToUpper(get("Type")), " ", "_"))
			switch {
			case kind == "EXCHANGE":
				row.Kind = "exchange"
			case kind == "TRANSFER" && (product != "current" || isPocketMove(info, cur)):
				row.Kind = "transfer"
			}
		default: // a card: bought, taken from the account
			row.OperatedOn = date
			if value != "" {
				row.BookedOn = value
			}
			lower := strings.ToLower(info)
			if amount.IsPositive() && slices.ContainsFunc(paymentDescriptors, func(d string) bool { return strings.Contains(lower, d) }) {
				row.Kind = "transfer"
			}
		}

		switch status := strings.ToUpper(get("Status")); status {
		case "", "BOOK", "BOOKED", "COMPLETED":
		case "PDNG":
			row.Pending = "pending"
		default:
			row.Pending = strings.ToLower(status)
		}

		if orig := get("OriginalCurrency"); orig != "" && orig != get("Currency") {
			original, ok := parseAmount(get("OriginalAmount"), ".")
			if !ok {
				reject("amount")
				return
			}
			// Zero is how the format says nothing. The rate is rounded to two decimals there: not kept.
			if !original.IsZero() {
				if row.OriginalCurrency, ok = parseCurrency(orig); !ok {
					reject("currency")
					return
				}
				original = original.Abs()
				if amount.IsNegative() {
					original = original.Neg()
				}
				row.OriginalAmount = &original
			}
		}
		b.add(account, cur, row)
	})
}
