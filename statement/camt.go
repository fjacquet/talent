package statement

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/shopspring/decimal"
	"golang.org/x/text/encoding/charmap"
)

// The subset of CAMT.053 (001.02 to 001.08) that is read, matched by local names.

type camtAmount struct {
	Value    string `xml:",chardata"`
	Currency string `xml:"Ccy,attr"`
}

type camtDate struct {
	Date     string `xml:"Dt"`
	DateTime string `xml:"DtTm"`
}

// parse gives the day and, from DtTm, the timestamp; "" for an absent date.
func (d camtDate) parse() (date, at string, ok bool) {
	s := strings.TrimSpace(d.Date)
	if s == "" {
		s = strings.TrimSpace(d.DateTime)
	}
	if s == "" {
		return "", "", true
	}
	day, clock, timed := strings.Cut(s, "T")
	day = day[:min(len(day), 10)] // a date may carry a zone
	if _, err := time.Parse(time.DateOnly, day); err != nil {
		return "", "", false
	}
	if timed {
		t, err := time.Parse(time.TimeOnly, clock[:min(len(clock), 8)])
		if err != nil {
			return "", "", false
		}
		at = day + "T" + t.Format(time.TimeOnly)
	}
	return day, at, true
}

type camtBalance struct {
	Code   string     `xml:"Tp>CdOrPrtry>Cd"`
	Amount camtAmount `xml:"Amt"`
	Sign   string     `xml:"CdtDbtInd"`
}

type camtAccount struct {
	IBAN     string `xml:"Id>IBAN"`
	Other    string `xml:"Id>Othr>Id"`
	Currency string `xml:"Ccy"`
	Name     string `xml:"Nm"`
}

// camtParty is a name, directly (to 001.02) or under Pty (from 001.08).
type camtParty struct {
	Name  string `xml:"Nm"`
	Party string `xml:"Pty>Nm"`
}

func (p camtParty) name() string { return strings.TrimSpace(p.Name + p.Party) }

type camtConverted struct {
	Amount camtAmount `xml:"Amt"`
	Rate   string     `xml:"CcyXchg>XchgRate"`
}

type camtAmounts struct {
	Instructed  camtConverted `xml:"InstdAmt"`
	Transaction camtConverted `xml:"TxAmt"`
}

// camtCode is the ISO 20022 bank transaction code.
type camtCode struct {
	Family string `xml:"Domn>Fmly>Cd"`
	Sub    string `xml:"Domn>Fmly>SubFmlyCd"`
}

// card reports a payment in a shop by debit or credit card: PMNT CCRD POSD or POSC.
func (c camtCode) card() bool { return c.Family == "CCRD" && (c.Sub == "POSD" || c.Sub == "POSC") }

type camtDetail struct {
	Code     camtCode    `xml:"BkTxCd"`
	Amount   camtAmount  `xml:"Amt"`
	Sign     string      `xml:"CdtDbtInd"`
	Amounts  camtAmounts `xml:"AmtDtls"`
	Debtor   camtParty   `xml:"RltdPties>Dbtr"`
	Creditor camtParty   `xml:"RltdPties>Cdtr"`
	Ustrd    []string    `xml:"RmtInf>Ustrd"`
	Extra    []string    `xml:"RmtInf>Strd>AddtlRmtInf"`
	Info     string      `xml:"AddtlTxInf"`
}

func (d camtDetail) text() string {
	return joinTexts(slices.Concat(d.Ustrd, d.Extra, []string{d.Info})...)
}

type camtEntry struct {
	Amount   camtAmount `xml:"Amt"`
	Sign     string     `xml:"CdtDbtInd"`
	Reversal string     `xml:"RvslInd"`
	Status   struct {
		Text string `xml:",chardata"`
		Code string `xml:"Cd"` // from 001.08
	} `xml:"Sts"`
	Booked  camtDate     `xml:"BookgDt"`
	Value   camtDate     `xml:"ValDt"`
	Ref     string       `xml:"AcctSvcrRef"`
	Amounts camtAmounts  `xml:"AmtDtls"`
	Details []camtDetail `xml:"NtryDtls>TxDtls"`
	Info    string       `xml:"AddtlNtryInf"`
	Code    camtCode     `xml:"BkTxCd"`
}

func joinTexts(texts ...string) string {
	var kept []string
	seen := map[string]bool{}
	for _, t := range texts {
		if t = strings.TrimSpace(t); t != "" && !seen[t] {
			seen[t] = true
			kept = append(kept, t)
		}
	}
	return strings.Join(kept, " ")
}

// camtSigned reads an unsigned amount and its CdtDbtInd.
func camtSigned(value, sign string) (decimal.Decimal, bool) {
	d, ok := parseAmount(value, ".")
	if !ok || d.IsNegative() || (sign != "DBIT" && sign != "CRDT") {
		return decimal.Zero, false
	}
	if sign == "DBIT" {
		d = d.Neg()
	}
	return d, true
}

// party names the other side: the creditor of money that left, the debtor of
// money that came in, the other way round for a reversal. A direct-debit order
// ("ORDRE LSV +") names the creditor.
func (e camtEntry) party(d camtDetail) string {
	if (e.Sign == "DBIT") != (e.Reversal == "true") || strings.Contains(e.Info, "ORDRE LSV +") {
		return d.Creditor.name()
	}
	return d.Debtor.name()
}

// shop is the name of the shop that a card paid, when the entry says both: the method written before the
// name, or the bank's code with the other side named apart.
func (e camtEntry) shop(texts []string) string {
	if e.Sign != "DBIT" || e.Reversal == "true" || len(e.Details) > 1 {
		return ""
	}
	info := strings.TrimSpace(e.Info)
	code, party := e.Code, ""
	if len(e.Details) == 1 {
		if e.Details[0].Code.Family != "" {
			code = e.Details[0].Code
		}
		party = e.party(e.Details[0])
	}
	// A code that says something else than a card payment contradicts the line: not marked.
	if code.Family != "" && !code.card() {
		return ""
	}
	switch prefix := strings.ToUpper(paymentPrefix.FindString(info)); {
	case strings.HasPrefix(prefix, "PMT CARTE"):
		return shopName(merchant(info), texts...)
	// Another method written out is not a card, whatever the code says.
	case prefix == "" && code.card() && party != "":
		return shopName(party, texts...)
	}
	return ""
}

// merchant is the name Swiss banks write after the payment method.
func merchant(info string) string {
	info = strings.TrimSpace(info)
	if m := paymentPrefix.FindString(info); m != "" {
		return info[len(m):]
	}
	return ""
}

// camtTokens gives the tokens of a file and stops at what no bank writes. An element read takes a hundred
// times the bytes that write it, so what repeats is counted before it is built, and so is the depth.
type camtTokens struct {
	*xml.Decoder
	depth, statements, details, texts int
}

const (
	maxDepth = 100
	// maxDetails is the most payments that the grouped entries of a file hold together.
	maxDetails = 4 * maxRows
	// maxTexts is the most lines of text that its payments hold together.
	maxTexts = 20 * maxRows
)

// Token is the raw one: the decoder that reads this one matches the ends and resolves the names.
func (c *camtTokens) Token() (xml.Token, error) {
	token, err := c.RawToken()
	switch t := token.(type) {
	case xml.StartElement:
		c.depth++
		switch t.Name.Local {
		case "Stmt":
			c.statements++
		case "TxDtls":
			c.details++
		case "Ustrd", "AddtlRmtInf":
			c.texts++
		}
	case xml.EndElement:
		c.depth--
	}
	if c.depth > maxDepth || c.statements > maxRows || c.details > maxDetails || c.texts > maxTexts {
		return nil, ErrTooLarge
	}
	return token, err
}

func parseCamt(b *builder, data []byte) error {
	source := &camtTokens{Decoder: xml.NewDecoder(bytes.NewReader(data))}
	source.CharsetReader = func(name string, r io.Reader) (io.Reader, error) {
		switch strings.ToLower(name) {
		case "iso-8859-1", "windows-1252":
			return charmap.Windows1252.NewDecoder().Reader(r), nil
		}
		return nil, errors.New("unknown charset")
	}
	d := xml.NewTokenDecoder(source)
	// The decoder's own errors quote the file, so only the line is reported.
	invalid := func(err error) error {
		if errors.Is(err, ErrTooLarge) {
			return err
		}
		line, _ := source.InputPos()
		return fmt.Errorf("statement: camt053: invalid XML at line %d", line)
	}

	var st *Statement
	var path []string
	for {
		token, err := d.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return invalid(err)
		}
		switch t := token.(type) {
		case xml.Directive:
			return errors.New("statement: camt053: a document type is not accepted")
		case xml.EndElement:
			path = path[:len(path)-1]
			if t.Name.Local == "Stmt" && st != nil && len(path) == 2 {
				b.res.Statements = append(b.res.Statements, *st)
				st = nil
			}
		case xml.StartElement:
			name := t.Name.Local
			if len(path) == 0 && name != "Document" {
				return errors.New("statement: camt053: not a CAMT.053 document")
			}
			inStatement := st != nil && len(path) == 3
			line, _ := source.InputPos()
			var err error
			switch {
			case name == "Stmt" && len(path) == 2 && path[1] == "BkToCstmrStmt":
				st = &Statement{}
			case inStatement && name == "FrToDt":
				var period struct {
					From string `xml:"FrDtTm"`
					To   string `xml:"ToDtTm"`
				}
				if err = d.DecodeElement(&period, &t); err == nil {
					st.From, _, _ = camtDate{DateTime: period.From}.parse()
					st.To, _, _ = camtDate{DateTime: period.To}.parse()
				}
				if err != nil {
					return invalid(err)
				}
				continue
			case inStatement && name == "Acct":
				var a camtAccount
				if err = d.DecodeElement(&a, &t); err != nil {
					return invalid(err)
				}
				st.Account, st.Name = strings.TrimSpace(a.IBAN), strings.TrimSpace(a.Name)
				if st.Account == "" {
					st.Account = strings.TrimSpace(a.Other)
				}
				if cur, ok := parseCurrency(a.Currency); ok {
					st.Currency = cur
				}
				continue
			case inStatement && name == "Bal":
				var bal camtBalance
				if err = d.DecodeElement(&bal, &t); err != nil {
					return invalid(err)
				}
				b.balance(st, line, bal)
				continue
			case inStatement && name == "Ntry":
				var e camtEntry
				if err = d.DecodeElement(&e, &t); err != nil {
					return invalid(err)
				}
				if err := b.next(); err != nil {
					return err
				}
				b.entry(st, line, e)
				continue
			}
			path = append(path, name)
		}
	}
	if len(path) != 0 || len(b.res.Statements) == 0 {
		return errors.New("statement: camt053: no statement found")
	}
	return nil
}

func (b *builder) balance(st *Statement, line int, bal camtBalance) {
	opening := bal.Code == "OPBD" || (bal.Code == "PRCD" && st.Opening == nil)
	if !opening && bal.Code != "CLBD" {
		return
	}
	v, ok := camtSigned(bal.Amount.Value, bal.Sign)
	if !ok {
		b.reject(line, bal.Code+" "+bal.Amount.Value, "amount")
		return
	}
	if cur, ok := parseCurrency(bal.Amount.Currency); ok && st.Currency == "" {
		st.Currency = cur
	}
	if opening {
		st.Opening = &v
	} else {
		st.Closing = &v
	}
}

func (b *builder) entry(st *Statement, line int, e camtEntry) {
	reject := func(reason string) {
		b.reject(line, strings.Join([]string{e.Ref, e.Booked.Date, e.Amount.Value, e.Amount.Currency, e.Sign, e.Info}, " | "), reason)
	}
	amount, ok := camtSigned(e.Amount.Value, e.Sign)
	if !ok {
		reject("amount")
		return
	}
	status := strings.TrimSpace(e.Status.Code)
	if status == "" {
		status = strings.TrimSpace(e.Status.Text)
	}
	booked, at, ok := e.Booked.parse()
	value, _, ok2 := e.Value.parse()
	if !ok || !ok2 || (status == "BOOK" && booked == "" && value == "") {
		reject("date")
		return
	}
	cur, ok := parseCurrency(e.Amount.Currency)
	if !ok || st.Currency != "" && cur != st.Currency {
		reject("currency")
		return
	}

	row := Row{
		Line: line, Ref: strings.TrimSpace(e.Ref), BookedOn: booked, ValueOn: value, At: at,
		Amount: amount, Currency: cur,
	}
	switch status {
	case "BOOK":
	case "PDNG", "":
		row.Pending = "pending"
	default:
		row.Pending = strings.ToLower(status)
	}

	texts := []string{e.Info}
	name := merchant(e.Info)
	amounts := e.Amounts
	if len(e.Details) == 1 {
		d := e.Details[0]
		texts = append(texts, d.text())
		if name == "" {
			name = e.party(d)
		}
		if amounts.Instructed.Amount.Value == "" {
			amounts = d.Amounts
		}
	} else if len(e.Details) > 1 {
		row.Parts = e.parts(amount)
		common := e.party(e.Details[0])
		for _, d := range e.Details {
			texts = append(texts, d.text())
			if e.party(d) != common {
				common = ""
			}
		}
		if name == "" {
			name = common
		}
	}
	row.Text = joinTexts(texts...)
	if name == "" {
		name = row.Text
	}
	row.Payee, row.Named = CleanPayee(name), unsaid(name, row.Text)
	row.Merchant = e.shop(texts)

	if a := amounts.Instructed.Amount; a.Value != "" && a.Currency != e.Amount.Currency {
		original, ok := parseAmount(a.Value, ".")
		if !ok {
			reject("amount")
			return
		}
		if row.OriginalCurrency, ok = parseCurrency(a.Currency); !ok {
			reject("currency")
			return
		}
		original = original.Abs()
		if amount.IsNegative() {
			original = original.Neg()
		}
		row.OriginalAmount = &original
		rate := amounts.Instructed.Rate
		if rate == "" {
			rate = amounts.Transaction.Rate
		}
		if rate != "" {
			v, ok := parseAmount(rate, ".")
			if !ok {
				reject("amount")
				return
			}
			row.Rate = &v
		}
	}
	row.Key = key(st.Account, booked, value, amount.String(), cur, row.Text)
	st.Rows = append(st.Rows, row)
}

// parts splits a grouped entry, or gives nil when the details do not add up to it.
func (e camtEntry) parts(total decimal.Decimal) []Part {
	var parts []Part
	var sum decimal.Decimal
	for _, d := range e.Details {
		a := d.Amount
		if a.Value == "" { // 001.02 has no Amt on the detail
			a = d.Amounts.Transaction.Amount
		}
		sign := d.Sign
		if sign == "" {
			sign = e.Sign
		}
		v, ok := camtSigned(a.Value, sign)
		if !ok || a.Currency != e.Amount.Currency {
			return nil
		}
		name := e.party(d)
		if name == "" {
			name = d.text()
		}
		sum = sum.Add(v)
		parts = append(parts, Part{Amount: v, Payee: CleanPayee(name), Text: d.text()})
	}
	if !sum.Equal(total) {
		return nil
	}
	return parts
}
