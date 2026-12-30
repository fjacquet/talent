package statement

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/shopspring/decimal"
	"golang.org/x/text/encoding/charmap"
)

func fixture(t testing.TB, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func parse(t *testing.T, format, data string, m *Mapping) Result {
	t.Helper()
	res, err := Parse(context.Background(), format, strings.NewReader(data), m)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func is(t *testing.T, got decimal.Decimal, want string) {
	t.Helper()
	if !got.Equal(decimal.RequireFromString(want)) {
		t.Errorf("amount = %s, want %s", got, want)
	}
}

func reasons(r Result) string {
	var s []string
	for _, x := range r.Rejected {
		s = append(s, x.Reason)
	}
	return strings.Join(s, ",")
}

// The account says its currency: an entry in another one is not booked as if it were the same.
func TestCamtEntryInAnotherCurrency(t *testing.T) {
	file := strings.Replace(string(fixture(t, "camt053.xml")), `<Amt Ccy="CHF">50.00</Amt>`, `<Amt Ccy="EUR">50.00</Amt>`, 1)
	if got := reasons(parse(t, "camt053", file, nil)); got != "currency,amount,date,currency" {
		t.Fatalf("rejected = %q", got)
	}
}

func TestCamt(t *testing.T) {
	res := parse(t, "camt053", string(fixture(t, "camt053.xml")), nil)
	if got := reasons(res); got != "amount,date,currency" {
		t.Fatalf("rejected = %q", got)
	}
	s := res.Statements[0]
	if s.Account != "CH9300762011623852957" || s.Currency != "CHF" || s.From != "2026-01-01" || s.To != "2026-01-31" {
		t.Errorf("statement = %q %q %q %q", s.Account, s.Currency, s.From, s.To)
	}
	is(t, *s.Opening, "1000")
	is(t, *s.Closing, "850")
	if len(s.Rows) != 3 {
		t.Fatalf("rows = %d", len(s.Rows))
	}
	card, group, pending := s.Rows[0], s.Rows[1], s.Rows[2]
	is(t, card.Amount, "-50")
	if card.Ref != "REF-1" || card.Payee != "Coop-2231 Montreux" || card.Text != "PMT CARTE COOP-2231 MONTREUX" ||
		card.BookedOn != "2026-01-02" || card.ValueOn != "2026-01-03" || card.Line != 9 || card.Key == "" {
		t.Errorf("card = %+v", card)
	}
	if len(group.Parts) != 2 || group.Parts[0].Payee != "Acme Power" || group.Parts[1].Payee != "Blue Water" {
		t.Fatalf("parts = %+v", group.Parts)
	}
	is(t, group.Parts[0].Amount, "-60")
	is(t, group.Parts[1].Amount, "-40")
	if pending.Pending != "pending" || pending.OriginalCurrency != "EUR" || pending.Payee != "Cafe Test" {
		t.Errorf("pending = %+v", pending)
	}
	is(t, *pending.OriginalAmount, "-10")
	is(t, *pending.Rate, "0.95")

	unbalanced := strings.Replace(string(fixture(t, "camt053.xml")), ">60.00<", ">61.00<", 1)
	if p := parse(t, "camt053", unbalanced, nil).Statements[0].Rows[1].Parts; p != nil {
		t.Errorf("unbalanced parts = %+v", p)
	}
}

func TestCamtRefuses(t *testing.T) {
	doctype := `<?xml version="1.0"?><!DOCTYPE d [<!ENTITY x SYSTEM "file:///etc/passwd">]><Document><BkToCstmrStmt><Stmt/></BkToCstmrStmt></Document>`
	for name, data := range map[string]string{
		"doctype":   doctype,
		"other xml": `<html/>`,
		"no stmt":   `<Document/>`,
		"truncated": `<Document><BkToCstmrStmt><Stmt><Ntry>`,
		"empty":     ``,
		"entity":    `<Document><BkToCstmrStmt><Stmt><Acct><Nm>&secretword;</Nm></Acct></Stmt></BkToCstmrStmt></Document>`,
	} {
		_, err := Parse(context.Background(), "camt053", strings.NewReader(data), nil)
		if err == nil {
			t.Errorf("%s: no error", name)
		} else if strings.Contains(err.Error(), "secretword") {
			t.Errorf("%s: error quotes the file", name)
		}
	}
}

func TestViseca(t *testing.T) {
	res := parse(t, "viseca", "\ufeff"+string(fixture(t, "viseca.csv")), nil)
	if got := reasons(res); got != "amount,date,currency,row" {
		t.Fatalf("rejected = %q", got)
	}
	if len(res.Statements) != 3 || res.Statements[0].Account != "CARD-A" || res.Statements[1].Account != "CARD-B" ||
		res.Statements[2].Account != "" || res.Statements[2].Rows[0].Kind != "transfer" {
		t.Fatalf("statements = %+v", res.Statements)
	}
	a := res.Statements[0].Rows
	is(t, a[0].Amount, "-12.5")
	is(t, a[1].Amount, "200")
	if a[0].Ref != "T1" || a[0].Payee != "Coop-2231 Montreux" || a[0].Kind != "" || a[1].Kind != "transfer" ||
		a[0].OperatedOn != "2026-01-02" || a[0].ValueOn != "2026-01-03" || a[0].At != "2026-01-02T10:30:00" || a[0].Line != 2 {
		t.Errorf("rows = %+v", a)
	}
	b := res.Statements[1].Rows[0]
	is(t, *b.OriginalAmount, "-10")
	is(t, *b.Rate, "0.95")
	if b.Pending != "pending" || b.OriginalCurrency != "EUR" {
		t.Errorf("b = %+v", b)
	}
}

func TestRevolut(t *testing.T) {
	en := parse(t, "revolut", string(fixture(t, "revolut_en.csv")), nil)
	fr := parse(t, "revolut", string(fixture(t, "revolut_fr.csv")), nil)
	var accounts []string
	for i, s := range en.Statements {
		accounts = append(accounts, s.Account)
		f := fr.Statements[i]
		if f.Account != s.Account || len(f.Rows) != len(s.Rows) {
			t.Fatalf("fr %s %d, en %s %d", f.Account, len(f.Rows), s.Account, len(s.Rows))
		}
		for j, r := range s.Rows {
			if r.Key == "" || r.Key != f.Rows[j].Key || r.Kind != f.Rows[j].Kind || r.Pending != f.Rows[j].Pending {
				t.Errorf("%s row %d: en %+v fr %+v", s.Account, j, r, f.Rows[j])
			}
		}
	}
	if got := strings.Join(accounts, " "); got != "revolut:current:CHF revolut:savings:CHF revolut:current:EUR" {
		t.Fatalf("accounts = %s", got)
	}
	cur := en.Statements[0].Rows
	is(t, cur[2].Amount, "-30.5")
	is(t, cur[2].Fee, "0.5")
	is(t, *cur[2].Balance, "39.5")
	if cur[0].Kind != "" || cur[1].Kind != "transfer" || cur[2].Kind != "exchange" || cur[3].Pending != "pending" ||
		cur[0].OperatedOn != "2026-01-02" || cur[0].BookedOn != "2026-01-03" || cur[3].BookedOn != "" || cur[3].Balance != nil {
		t.Errorf("rows = %+v", cur)
	}
	is(t, en.Statements[2].Rows[0].Amount, "1000")
}

func TestRevolutRejects(t *testing.T) {
	head := "Type,Product,Started Date,Completed Date,Description,Amount,Fee,Currency,State,Balance\n"
	res := parse(t, "revolut", head+
		"TOPUP,Current,2026-01-07 10:00:00,2026-01-07 10:00:00,a,12,34,0,CHF,COMPLETED,1\n"+
		"TOPUP,Current,bad,2026-01-07 10:00:00,a,1,0,CHF,COMPLETED,1\n"+
		"TOPUP,Current,2026-01-07 10:00:00,,a,1,0,CHF,COMPLETED,1\n"+
		"TOPUP,Current,2026-01-07 10:00:00,2026-01-07 10:00:00,a,1,0,??,COMPLETED,1\n"+
		"TOPUP,Current,2026-01-07 10:00:00,2026-01-07 10:00:00,a,1,x,CHF,COMPLETED,1\n", nil)
	if got := reasons(res); got != "row,date,date,currency,amount" {
		t.Errorf("rejected = %q", got)
	}
	if _, err := Parse(context.Background(), "revolut", strings.NewReader("a,b\n1,2\n"), nil); err == nil {
		t.Error("foreign file accepted")
	}
}

var basic = Mapping{Encoding: "utf-8", Separator: ";", Header: true, Date: 1, Amount: 2, Text: 3, DateFormat: "02.01.2006", Decimal: ".", Money: "CHF"}

func TestCSV(t *testing.T) {
	m := basic
	data := "\ufeffDate;Amount;Text\n01.02.2026;-1'234.50;SHOP\n01.02.2026;-1'234.50;SHOP\nx;1;a\n02.02.2026;12,34;a\n02.02.2026\n\n"
	res := parse(t, "csv", data, &m)
	rows := res.Statements[0].Rows
	if len(rows) != 2 || rows[0].Key != "" || rows[0].BookedOn != "2026-02-01" || rows[1].Line != 3 {
		t.Fatalf("rows = %+v", rows)
	}
	is(t, rows[0].Amount, "-1234.5")
	if got := reasons(res); got != "date,amount,row" {
		t.Errorf("rejected = %q", got)
	}

	m.Money, m.Currency = "", 3
	if got := reasons(parse(t, "csv", "h;h;h\n01.02.2026;1;\n", &m)); got != "currency" {
		t.Errorf("rejected = %q", got)
	}

	m = basic
	m.Amount, m.Debit, m.Credit, m.Account, m.Decimal, m.Skip = 0, 2, 4, 5, ",", 1
	res = parse(t, "csv", "title\nD;Out;T;In;Acc\n01.02.2026;1.234,50;a;;X\n01.02.2026;-2;a;0;X\n01.02.2026;;a;3 000;Y\n01.02.2026;1;a;2;Y\n01.02.2026;;a;;Y\n", &m)
	if len(res.Statements) != 2 || reasons(res) != "amount,amount" {
		t.Fatalf("result = %+v", res)
	}
	is(t, res.Statements[0].Rows[0].Amount, "-1234.5")
	is(t, res.Statements[0].Rows[1].Amount, "-2")
	is(t, res.Statements[1].Rows[0].Amount, "3000")

	for name, bad := range map[string]Mapping{"no money": {Encoding: "utf-8", Separator: ";", Date: 1, Amount: 2, DateFormat: "02.01.2006", Decimal: "."}, "zero": {}} {
		if _, err := Parse(context.Background(), "csv", strings.NewReader("a;b"), &bad); err == nil {
			t.Errorf("%s: mapping accepted", name)
		}
	}
	if _, err := Parse(context.Background(), "csv", strings.NewReader("a;b"), nil); err == nil {
		t.Error("nil mapping accepted")
	}
	m = basic
	if _, err := Parse(context.Background(), "csv", strings.NewReader("h;h;h\n\"open;1;a\n01.02.2026;1;a\n"), &m); err == nil {
		t.Error("an unclosed quote swallowing rows must fail")
	}
}

func TestAmount(t *testing.T) {
	for in, want := range map[string]string{"1,234.5": "1234.5", "1’234.5": "1234.5", "1 234": "1234", "1\u202f234.00": "1234", "+2": "2", "-0.05": "-0.05"} {
		got, ok := parseAmount(in, ".")
		if !ok {
			t.Errorf("%q refused", in)
			continue
		}
		is(t, got, want)
	}
	for _, in := range []string{"", "12,34", "1e9", "1.2.3", "CHF 1", "--1", "1,23,456"} {
		if _, ok := parseAmount(in, "."); ok {
			t.Errorf("%q accepted", in)
		}
	}
}

func TestGuess(t *testing.T) {
	text := "Relevé de compte\nDate;Libellé;Montant;Devise\n31.01.2026;Café;-1'234,50;CHF\n01.02.2026;Épicerie;12,00;CHF\n"
	data, err := charmap.Windows1252.NewEncoder().String(text)
	if err != nil {
		t.Fatal(err)
	}
	m, header, sample, err := Guess([]byte(data))
	if err != nil {
		t.Fatal(err)
	}
	want := Mapping{Encoding: "windows-1252", Separator: ";", Skip: 1, Header: true, Date: 1, Text: 2, Amount: 3, Currency: 4, DateFormat: "02.01.2006", Decimal: ","}
	if m != want {
		t.Fatalf("mapping = %+v", m)
	}
	if len(header) != 4 || header[1] != "Libellé" || len(sample) != 2 || sample[1][1] != "Épicerie" {
		t.Fatalf("header %q sample %q", header, sample)
	}
	res := parse(t, "csv", data, &m)
	is(t, res.Statements[0].Rows[0].Amount, "-1234.5")
	if res.Statements[0].Rows[1].Text != "Épicerie" || len(res.Rejected) != 0 {
		t.Errorf("result = %+v", res)
	}

	m, header, _, err = Guess([]byte("\ufeff2026-01-31,Shop,-2.50\n2026-02-01,Other shop,3.00\n"))
	if err != nil || header != nil || m.Header || m.Encoding != "utf-8" || m.Date != 1 || m.Amount != 3 || m.Text != 2 || m.Money != "" {
		t.Errorf("headerless: %+v %v %v", m, header, err)
	}
	if _, _, _, err := Guess([]byte("just words\n")); err == nil {
		t.Error("one column accepted")
	}
}

func TestDetect(t *testing.T) {
	for file, want := range map[string]string{"camt053.xml": "camt053", "viseca.csv": "viseca", "revolut_en.csv": "revolut", "revolut_fr.csv": "revolut"} {
		data := fixture(t, file)
		for _, d := range [][]byte{data, append([]byte("\ufeff"), data...)} {
			if got, ok := Detect(d[:min(len(d), 512)]); !ok || got != want {
				t.Errorf("%s: %q %v", file, got, ok)
			}
		}
	}
	if got, ok := Detect([]byte("a;b;c\n1;2;3\n")); !ok || got != "csv" {
		t.Errorf("csv: %q %v", got, ok)
	}
	for _, d := range []string{"", "%PDF-1.7\n", "PK\x03\x04\x00", "<html>", "{\"a\":1,\"b\":2}", "hello"} {
		if got, ok := Detect([]byte(d)); ok {
			t.Errorf("%q detected as %q", d, got)
		}
	}
}

func TestLimits(t *testing.T) {
	m := basic
	for name, c := range map[string]struct {
		rows int
		want error
	}{"at": {5000, nil}, "beyond": {5001, ErrTooLarge}} {
		data := "D;A;T\n" + strings.Repeat("01.02.2026;1;a\n", c.rows)
		if _, err := Parse(context.Background(), "csv", strings.NewReader(data), &m); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	big := bytes.Repeat([]byte("a"), 10<<20+1)
	if _, err := Parse(context.Background(), "viseca", bytes.NewReader(big), nil); !errors.Is(err, ErrTooLarge) {
		t.Error(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Parse(ctx, "csv", strings.NewReader("D;A;T\n01.02.2026;1;a\n"), &m); !errors.Is(err, context.Canceled) {
		t.Error(err)
	}
}

func TestCleanPayee(t *testing.T) {
	for in, want := range map[string]string{
		"COOP-2231 MONTREUX":          "Coop-2231 Montreux",
		"MODELE 4029357733 AMSTERDAM": "Modele",
		"LOYER-2026 JANVIER":          "Loyer",
		"FACTURE 12345 MARS":          "Facture",
		"FACTURE 12345 MARSENS":       "Facture 12345 Marsens",
		"CLUB-2027 COTISATION":        "Club",
		"COOP PRONTO 3499":            "Coop Pronto",
		"PMT CARTE MIGROS  LAUSANNE":  "Migros Lausanne",
		"SHELL 45210":                 "Shell",
		"KIOSK XXXX 1234":             "Kiosk",
		"Route 66 Diner":              "Route 66 Diner",
		"iTunes.com":                  "iTunes.com",
		"PMT CARTE":                   "Pmt Carte",
		"1234":                        "1234",
		"":                            "",

		"coop pronto lausanne":           "coop pronto lausanne", // a town is kept: it says which shop
		"Coop Pronto, Montreux CH":       "Coop Pronto, Montreux CH",
		"Paddle.net* n8n cloud1":         "n8n cloud1",
		"SumUp  *Le Modele":              "Le Modele",
		"PMT CARTE PAYPAL *DROPBOX":      "Dropbox",
		"PayPal *":                       "PayPal *",
		"PayPal *4029357733":             "PayPal *4029357733",
		"PAYPAL ****1234":                "Paypal",
		"1234XXXXXX5678 PAYPAL *DROPBOX": "Dropbox",
		"Google *YouTube":                "Google *YouTube",
	} {
		if got := CleanPayee(in); got != want {
			t.Errorf("CleanPayee(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestAlike(t *testing.T) {
	for in, want := range map[string]string{
		"COOP PRONTO 3521, Montreux CH":     "Coop Pronto",
		"Coop Pronto, Montreux CH":          "Coop Pronto",
		"coop-2199 sion city nf, sion ch":   "coop",
		"coop pronto 4107 biel/":            "coop pronto",
		"Digitec Galaxus, 8005 Zurich CH":   "Digitec Galaxus",
		"Paddle.net* n8n cloud1, Lisboa PT": "n8n cloud1",
		"Zurich Assurances":                 "Zurich Assurances",
		"Dupont, Jean":                      "Dupont, Jean",
		"Dupont, Martin SA":                 "Dupont, Martin SA",
		"Meier, Sohn AG":                    "Meier, Sohn AG",
		"Dupont, Jean Li":                   "Dupont, Jean Li",
		"3211 Modele Sport":                 "3211 Modele Sport",
		"":                                  "",
	} {
		if got := Alike(in); got != want {
			t.Errorf("Alike(%q) = %q, want %q", in, got, want)
		}
	}
}

// A name that only its own column holds is kept as the file writes it.
func TestNamedKeepsWhatTheTextLacks(t *testing.T) {
	m := basic
	m.Payee, m.Text = 3, 4
	r, err := Parse(context.Background(), "csv", strings.NewReader("D;A;P;T\n01.02.2026;-1;PayPal *Modele;Achat en ligne\n01.02.2026;-1;Modele;Achat MODELE Sion\n"), &m)
	if err != nil {
		t.Fatal(err)
	}
	rows := r.Statements[0].Rows
	if rows[0].Payee != "Modele" || rows[0].Named != "PayPal *Modele" || rows[1].Named != "" {
		t.Errorf("%+v", rows)
	}
}

func fuzz(f *testing.F, format string, m *Mapping, seeds ...[]byte) {
	for _, s := range seeds {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, data []byte) {
		Detect(data)
		_, _ = Parse(context.Background(), format, bytes.NewReader(data), m)
		if format == "csv" {
			if g, _, _, err := Guess(data); err == nil {
				g.Money = "CHF"
				_, _ = Parse(context.Background(), format, bytes.NewReader(data), &g)
			}
		}
	})
}

func FuzzCamt(f *testing.F)   { fuzz(f, "camt053", nil, fixture(f, "camt053.xml")) }
func FuzzViseca(f *testing.F) { fuzz(f, "viseca", nil, fixture(f, "viseca.csv")) }
func FuzzRevolut(f *testing.F) {
	fuzz(f, "revolut", nil, fixture(f, "revolut_en.csv"), fixture(f, "revolut_fr.csv"))
}
func FuzzCSV(f *testing.F) { fuzz(f, "csv", &basic, []byte("D;A;T\n01.02.2026;1;a\n")) }
