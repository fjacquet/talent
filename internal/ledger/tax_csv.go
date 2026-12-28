package ledger

import (
	"bytes"
	"encoding/csv"
	"strconv"
	"strings"

	"github.com/fjacquet/talent/internal/money"
)

var taxWords = map[string]map[string]string{
	"fr": {"header": "code;rubrique;nom;détail;montant;devise", "missing": "Il manque", "late": "compte commencé le", "uncategorized": "opérations sans catégorie",
		"unpriced": "titre sans cours", "old_price": "cours ancien du", "split": "fractionnement non saisi", "balance_only": "compte dont seul le solde est visible",
		"interest_unknown": "intérêts du prêt inconnus", "out_of_range": "montants trop grands, absents", "provisional": "année provisoire, chiffres au",
		"balance": "solde au 31.12", "interest": "intérêts bruts reçus", "closed": "solde, compte clôturé", "value": "valeur au 31.12",
		"dividends": "dividendes bruts", "withheld": "impôt retenu", "rewards": "récompenses reçues", "quantity": "quantité au 31.12", "price": "cours du",
		"buy": "achat le", "sell": "vente le", "in": "entrée le", "out": "sortie le", "due": "dette au 31.12", "paid_interest": "intérêts payés",
		"paid": "payé, moins le remboursé", "contribution": "versé", "expected": "encore attendu", "pension": "Prévoyance (hors fortune)",
		"securities": "titres"},
	"en": {"header": "code;heading;name;detail;amount;currency", "missing": "Missing", "late": "account starting on", "uncategorized": "operations without category",
		"unpriced": "security without price", "old_price": "old price of", "split": "split not entered", "balance_only": "account of which only the balance is visible",
		"interest_unknown": "loan interest unknown", "out_of_range": "amounts too large, left out", "provisional": "provisional year, figures of",
		"balance": "balance on 31 December", "interest": "gross interest received", "closed": "balance, closed account", "value": "value on 31 December",
		"dividends": "gross dividends", "withheld": "tax withheld", "rewards": "rewards received", "quantity": "quantity on 31 December", "price": "price of",
		"buy": "bought on", "sell": "sold on", "in": "came in on", "out": "went out on", "due": "debt on 31 December", "paid_interest": "interest paid",
		"paid": "paid, less what was paid back", "contribution": "paid in", "expected": "still expected", "pension": "Pension (not part of the wealth)",
		"securities": "securities"},
}

// CSV writes the report one figure a line, its code first, what is missing before all, for a spreadsheet of language "fr" or
// "en".
func (r TaxReport) CSV(language string) []byte {
	words := taxWords[language]
	var file bytes.Buffer
	file.WriteString("\ufeff")
	out := csv.NewWriter(&file)
	out.Comma, out.UseCRLF = ';', true
	// Writing to a buffer does not fail.
	line := func(code, title, name, detail, amount, currency string) {
		_ = out.Write([]string{code, spreadsheetSafe(title), spreadsheetSafe(name), spreadsheetSafe(detail), amount, currency})
	}
	// The titles are those of the codes; what has no code says its own.
	title := func(code string) string {
		for _, c := range r.Codes {
			if c.Code == code {
				return map[string]string{"fr": c.FR, "en": c.EN}[language]
			}
		}
		return words["pension"]
	}
	figure := func(code, name, detail string, m *money.Money) {
		if m != nil {
			line(code, title(code), name, detail, m.String(), m.Currency)
		}
	}
	_ = out.Write(strings.Split(words["header"], ";"))
	missing := words["missing"]
	if r.Provisional {
		line("", missing, strconv.Itoa(r.Year), words["provisional"]+" "+string(r.Day), "", "")
	}
	named := func(key string, list []TaxNamed) {
		for _, n := range list {
			line("", missing, n.Name, strings.TrimSpace(words[key]+" "+string(n.Day)), "", "")
		}
	}
	m := r.Missing
	named("late", m.Late)
	if m.Uncategorized > 0 {
		line("", missing, strconv.Itoa(m.Uncategorized), words["uncategorized"], "", "")
	}
	// Only an old price has a day to say.
	undated := func(list []TaxNamed) []TaxNamed {
		out := make([]TaxNamed, len(list))
		for i, n := range list {
			n.Day = ""
			out[i] = n
		}
		return out
	}
	named("unpriced", undated(m.Unpriced))
	named("old_price", m.OldPrices)
	named("split", undated(m.Splits))
	named("balance_only", m.BalanceOnly)
	named("interest_unknown", m.InterestUnknown)
	for _, currency := range m.OutOfRange {
		line("", missing, currency, words["out_of_range"], "", "")
	}
	// The blocks follow one another in the order of the codes.
	for _, c := range r.Codes {
		for _, d := range r.Deductions {
			if d.Code == c.Code {
				figure(c.Code, "", words["paid"], &d.Total)
				figure(c.Code, "", words["expected"], d.Expected)
			}
		}
		if c.Key == "pillar3a" {
			for _, x := range r.Contributions {
				figure(c.Code, x.Name, words["contribution"], &x.Paid)
			}
		}
		if c.Key == "debts" {
			for _, d := range r.Debts {
				figure(c.Code, d.Name, words["due"], &d.Due)
				figure(c.Code, d.Name, words["paid_interest"], d.Interest)
			}
		}
		for _, a := range r.Accounts {
			if a.Code != c.Code {
				continue
			}
			name := strings.TrimSpace(a.Name + " " + a.Number)
			detail := words["balance"]
			if a.Closed {
				detail = words["closed"]
			}
			figure(c.Code, name, detail, a.Balance)
			figure(c.Code, name, words["interest"], a.Interest)
		}
		for _, h := range r.Holdings {
			if h.Code != c.Code {
				continue
			}
			name := strings.TrimSpace(h.Name + " " + h.ISIN)
			line(c.Code, title(c.Code), name, words["quantity"], h.Quantity, "")
			if h.Value != nil && h.PriceDay != "" {
				line(c.Code, title(c.Code), name, words["price"]+" "+string(h.PriceDay), h.Price, h.Value.Currency)
			}
			figure(c.Code, name, words["value"], h.Value)
			figure(c.Code, name, words["dividends"], &h.Dividends)
			figure(c.Code, name, words["withheld"], &h.Withheld)
			figure(c.Code, name, words["rewards"], h.Rewards)
			for _, t := range h.Moves {
				line(c.Code, title(c.Code), name, words[t.Kind]+" "+string(t.Day), t.Quantity, "")
			}
		}
	}
	for _, a := range r.Pension {
		figure("", a.Name, words["balance"], a.Balance)
		for _, v := range a.Values {
			figure("", a.Name, words["securities"], &v)
		}
	}
	out.Flush()
	return file.Bytes()
}
