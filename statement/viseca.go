package statement

import (
	"slices"
	"strings"
)

var visecaHeaders = []string{"TransactionId", "CardId", "Date", "ValutaDate", "Amount", "Currency", "MerchantName", "StateType", "Details", "Type"}

// The settlement descriptors, one per portal language.
var paymentDescriptors = []string{"votre paiement", "ihre zahlung", "your payment", "suo pagamento", "vostro pagamento"}

func parseViseca(b *builder, data []byte) error {
	return readNamed(b, data, columns, visecaHeaders, func(h header, rec record) {
		get := func(name string) string { return strings.TrimSpace(h.get(rec.fields, name)) }
		reject := func(reason string) { b.reject(rec.line, rec.raw, reason) }

		id, card := get("TransactionId"), get("CardId")
		if id == "" { // settlement rows name no card
			reject("row")
			return
		}
		issuer, ok := parseAmount(get("Amount"), ".")
		if !ok {
			reject("amount")
			return
		}
		operated, at, ok := parseTime(get("Date"))
		if !ok {
			reject("date")
			return
		}
		var value string
		if v := get("ValutaDate"); v != "" {
			if value, _, ok = parseTime(v); !ok {
				reject("date")
				return
			}
		}
		cur, ok := parseCurrency(get("Currency"))
		if !ok {
			reject("currency")
			return
		}

		merchant, details := get("MerchantName"), get("Details")
		row := Row{
			Line: rec.line, Ref: id, OperatedOn: operated, ValueOn: value, At: at,
			Amount:   issuer.Neg(), // Viseca writes expenses as positive
			Currency: cur, Text: details,
		}
		if row.Text == "" {
			row.Text = merchant
		}
		if merchant == "" {
			merchant = details
		}
		row.Payee, row.Named = CleanPayee(merchant), unsaid(merchant, row.Text)
		if name := get("MerchantName"); name != "" && issuer.IsPositive() {
			row.Merchant = shopName(name, details)
		}
		row.Key = key(card, operated, at, row.Amount.String(), cur, details)

		if state := get("StateType"); strings.EqualFold(state, "BOOKED") {
			row.BookedOn = value
		} else if row.Pending = strings.ToLower(state); row.Pending == "" {
			row.Pending = "pending"
		}
		lower := strings.ToLower(details)
		if issuer.IsNegative() && get("MerchantName") == "" &&
			slices.ContainsFunc(paymentDescriptors, func(d string) bool { return strings.Contains(lower, d) }) {
			row.Kind = "transfer"
		}

		if orig := get("OriginalCurrency"); orig != "" && orig != get("Currency") {
			if row.OriginalCurrency, ok = parseCurrency(orig); !ok {
				reject("currency")
				return
			}
			amount, ok := parseAmount(get("OriginalAmount"), ".")
			if !ok {
				reject("amount")
				return
			}
			amount = amount.Abs()
			if row.Amount.IsNegative() {
				amount = amount.Neg()
			}
			row.OriginalAmount = &amount
			if s := get("Exchange Rate"); s != "" {
				rate, ok := parseAmount(s, ".")
				if !ok {
					reject("amount")
					return
				}
				row.Rate = &rate
			}
		}
		b.add(card, cur, row)
	})
}
