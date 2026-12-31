package statement

import (
	"regexp"
	"slices"
	"strings"

	"github.com/shopspring/decimal"
)

var revolutHeaders = []string{"Type", "Product", "Started Date", "Description", "Amount", "Currency", "State"}

var (
	revolutFrench = map[string]string{
		"Produit": "Product", "Date de début": "Started Date", "Date de fin": "Completed Date",
		"Montant": "Amount", "Frais": "Fee", "Devise": "Currency", "État": "State", "Solde": "Balance",
	}
	revolutStates = map[string]string{
		"TERMINÉ": "COMPLETED", "ANNULÉ": "REVERTED", "RÉVISÉ": "REVERTED", "EN ATTENTE": "PENDING", "DÉCLINÉ": "DECLINED",
	}
	// Keyed by the type in capitals with underscores, so that "Card Payment",
	// "CARD_PAYMENT" and the French name are one type.
	revolutTypes = map[string]string{
		"PAIEMENT_PAR_CARTE": "CARD_PAYMENT", "VALIDER_LE_PAIEMENT": "CARD_PAYMENT",
		"REMBOURSEMENT_SUR_CARTE": "CARD_REFUND", "VIREMENT": "TRANSFER", "CHANGES": "EXCHANGE",
		"AJOUT_DE_FONDS": "TOPUP", "DEPOSIT": "TOPUP", "REMBOURSEMENT_DES_FRAIS": "FEE_REFUND",
		"RETRAIT_D'ESPÈCES": "ATM", "PAIEMENT_REV": "REV_PAYMENT",
		"REMBOURSEMENT_DE_PAIEMENT_REV": "REV_PAYMENT_REFUND",
	}
	revolutProducts = map[string]string{"valeur actuelle": "current", "épargne": "savings", "dépôt": "deposit"}

	// "To CHF <pocket>" is how a move between one's own pockets is described.
	pocketMove = regexp.MustCompile(`^(?:To|From|Vers) (?:pocket )?([A-Z]{3})\b(.*)$`)
	// The French app says both ends: « Sur la Pocket CHF <its name> depuis CHF ».
	frenchPocket = regexp.MustCompile(`^Sur la Pocket ([A-Z]{3}) .+ depuis ([A-Z]{3})$`)
	ownWords     = regexp.MustCompile(`^(?:Vers le compte d['’]investissement|Retrait depuis une Pocket|To Robo portfolio)$`)
)

// OwnMove tells a move between one's own accounts at Revolut by its words.
func OwnMove(text, currency string) bool {
	if m := frenchPocket.FindStringSubmatch(text); m != nil {
		_, to := parseCurrency(m[1])
		_, from := parseCurrency(m[2])
		return to && from
	}
	return ownWords.MatchString(text) || isPocketMove(text, currency)
}

// isPocketMove tells a pocket, named by its currency, from a person in capitals whose first name is a
// currency code too: the code must be all that follows, unless it is that of the row or one of the
// four that pockets usually have, which a pocket's own name may follow.
func isPocketMove(text, currency string) bool {
	m := pocketMove.FindStringSubmatch(text)
	if m == nil {
		return false
	}
	_, ok := parseCurrency(m[1])
	return ok && (strings.TrimSpace(m[2]) == "" || m[1] == currency || slices.Contains([]string{"CHF", "EUR", "USD", "GBP"}, m[1]))
}

func revolutColumns(names []string) header {
	h := columns(names)
	for fr, en := range revolutFrench {
		if i, ok := h[fr]; ok {
			h[en] = i
		}
	}
	return h
}

func translate(m map[string]string, s string) string {
	if t, ok := m[s]; ok {
		return t
	}
	return s
}

func parseRevolut(b *builder, data []byte) error {
	return readNamed(b, data, revolutColumns, revolutHeaders, func(h header, rec record) {
		get := func(name string) string { return strings.TrimSpace(h.get(rec.fields, name)) }
		reject := func(reason string) { b.reject(rec.line, rec.raw, reason) }

		amount, ok := parseAmount(get("Amount"), ".")
		if !ok {
			reject("amount")
			return
		}
		var fee decimal.Decimal
		if s := get("Fee"); s != "" {
			if fee, ok = parseAmount(s, "."); !ok {
				reject("amount")
				return
			}
		}
		var balance *decimal.Decimal
		balanceKey := ""
		if s := get("Balance"); s != "" {
			v, ok := parseAmount(s, ".")
			if !ok {
				reject("amount")
				return
			}
			balance, balanceKey = &v, v.String()
		}

		state := translate(revolutStates, strings.ToUpper(get("State")))
		started, at, ok := parseTime(get("Started Date"))
		if !ok {
			reject("date")
			return
		}
		var completed string
		if s := get("Completed Date"); s != "" || state == "COMPLETED" {
			if completed, _, ok = parseTime(s); !ok {
				reject("date")
				return
			}
		}
		cur, ok := parseCurrency(get("Currency"))
		if !ok {
			reject("currency")
			return
		}

		product := strings.ToLower(get("Product"))
		product = translate(revolutProducts, product)
		kindOf := translate(revolutTypes, strings.ReplaceAll(strings.ToUpper(get("Type")), " ", "_"))
		text := get("Description")
		startedKey := at
		if startedKey == "" {
			startedKey = started
		}

		row := Row{
			Line: rec.line, OperatedOn: started, BookedOn: completed, At: at,
			Key:    key(product, cur, startedKey, amount.String(), fee.String(), balanceKey, kindOf),
			Amount: amount.Sub(fee), Fee: decimal.Max(fee, decimal.Zero),
			Currency: cur, Balance: balance, Text: text, Payee: CleanPayee(text),
		}
		if kindOf == "CARD_PAYMENT" && amount.IsNegative() {
			row.Merchant = shopName(text)
		}
		switch {
		case kindOf == "EXCHANGE":
			row.Kind = "exchange"
		case kindOf == "TRANSFER" && (product != "current" || OwnMove(text, cur)):
			row.Kind = "transfer"
		}
		if state != "COMPLETED" {
			if row.Pending = strings.ToLower(state); row.Pending == "" {
				row.Pending = "pending"
			}
		}
		b.add("revolut:"+product+":"+cur, cur, row)
	})
}
