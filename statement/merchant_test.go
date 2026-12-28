package statement

import (
	"strings"
	"testing"
)

// Merchant is set only where the file itself says that a card paid a shop: nothing is guessed from the words.
func TestMerchantIsSaidByTheFileAlone(t *testing.T) {
	const code = `<BkTxCd><Domn><Cd>PMNT</Cd><Fmly><Cd>%F</Cd><SubFmlyCd>%S</SubFmlyCd></Fmly></Domn></BkTxCd>`
	bank := func(family, sub string) string { return strings.NewReplacer("%F", family, "%S", sub).Replace(code) }
	party := func(name string) string {
		return `<NtryDtls><TxDtls><RltdPties><Cdtr><Nm>` + name + `</Nm></Cdtr></RltdPties></TxDtls></NtryDtls>`
	}
	entry := func(sign, inner, info string) string {
		return `<Ntry><Amt Ccy="CHF">1.00</Amt><CdtDbtInd>` + sign + `</CdtDbtInd><Sts>BOOK</Sts><BookgDt><Dt>2026-01-02</Dt></BookgDt>` +
			inner + `<AddtlNtryInf>` + info + `</AddtlNtryInf></Ntry>`
	}
	camt := []struct{ entry, want string }{
		{entry("DBIT", "", "PMT CARTE Boulangerie Modele"), "Boulangerie Modele"},
		{entry("DBIT", bank("CCRD", "POSD")+party("Kiosque Modele"), "Achat 02.01 Jean Modele"), "Kiosque Modele"},
		{entry("DBIT", `<NtryDtls><TxDtls>`+bank("CCRD", "POSC")+`<RltdPties><Cdtr><Nm>Kiosque Modele</Nm></Cdtr></RltdPties></TxDtls></NtryDtls>`, "x"), "Kiosque Modele"},
		// A card by its code, and no name apart: the text of the bank is never taken for one.
		{entry("DBIT", bank("CCRD", "POSD"), "Achat Jean Modele"), ""},
		{entry("DBIT", bank("CCRD", "CWDL")+party("Jean Modele"), "Retrait"), ""},
		{entry("DBIT", bank("ICDT", "STDO")+party("Jean Modele"), "Ordre permanent"), ""},
		{entry("DBIT", party("Jean Modele"), "Ordre permanent Jean Modele"), ""},
		{entry("DBIT", bank("CCRD", "POSD")+party("Jean Modele"), "PMT TWINT Jean Modele"), ""},
		{entry("DBIT", "", "PMT CARTE TWINT Jean Modele"), ""},
		{entry("DBIT", "", "VIRT BANC Jean Modele"), ""},
		// The line says a card and the code says otherwise: not marked.
		{entry("DBIT", bank("ICDT", "ESCT"), "PMT CARTE Jean Modele"), ""},
		{entry("DBIT", bank("CCRD", "CWDL"), "PMT CARTE Jean Modele"), ""},
		{entry("DBIT", bank("CCRD", "POSD"), "PMT CARTE Kiosque Modele"), "Kiosque Modele"},
		// As the file gives it: who reads it counts its words before cleaning.
		{entry("DBIT", "", "PMT CARTE Jean 4471 Modele"), "Jean 4471 Modele"},
		{entry("CRDT", "", "PMT CARTE Boulangerie Modele"), ""},
	}
	var body strings.Builder
	for _, c := range camt {
		body.WriteString(c.entry)
	}
	res := parse(t, "camt053", `<?xml version="1.0"?><Document><BkToCstmrStmt><Stmt><Acct><Id><IBAN>CH9300762011623852957</IBAN></Id><Ccy>CHF</Ccy></Acct>`+
		body.String()+`</Stmt></BkToCstmrStmt></Document>`, nil)
	rows := res.Statements[0].Rows
	if len(rows) != len(camt) {
		t.Fatalf("rows = %d, %v", len(rows), res.Rejected)
	}
	for i, c := range camt {
		if rows[i].Merchant != c.want {
			t.Errorf("camt %d %q: merchant %q, want %q", i, rows[i].Text, rows[i].Merchant, c.want)
		}
	}

	viseca := parse(t, "viseca", "TransactionId,CardId,Date,ValutaDate,Amount,Currency,MerchantName,StateType,Details,Type\n"+
		"1,C,2026-01-02 10:00:00,2026-01-03,5,CHF,Boulangerie Modele,booked,Boulangerie Modele Lausanne,merchant\n"+
		"2,C,2026-01-02 10:00:00,2026-01-03,5,CHF,,booked,Jean Modele,merchant\n"+
		"3,C,2026-01-02 10:00:00,2026-01-03,-5,CHF,Boulangerie Modele,booked,Boulangerie Modele,merchant\n"+
		"4,C,2026-01-02 10:00:00,2026-01-03,5,CHF,TWINT Jean Modele,booked,x,merchant\n", nil)
	for i, want := range []string{"Boulangerie Modele", "", "", ""} {
		if got := viseca.Statements[0].Rows[i].Merchant; got != want {
			t.Errorf("viseca %d: %q, want %q", i, got, want)
		}
	}

	revolut := parse(t, "revolut", "Type,Product,Started Date,Completed Date,Description,Amount,Fee,Currency,State,Balance\n"+
		"CARD_PAYMENT,Current,2026-01-02 10:00:00,2026-01-02 10:00:00,Boulangerie Modele,-5,0,CHF,COMPLETED,1\n"+
		"Paiement par carte,Current,2026-01-02 11:00:00,2026-01-02 11:00:00,Kiosque Modele,-5,0,CHF,COMPLETED,1\n"+
		"CARD_PAYMENT,Current,2026-01-02 12:00:00,2026-01-02 12:00:00,Boulangerie Modele,5,0,CHF,COMPLETED,1\n"+
		"TRANSFER,Current,2026-01-02 13:00:00,2026-01-02 13:00:00,Jean Modele,-5,0,CHF,COMPLETED,1\n"+
		"TOPUP,Current,2026-01-02 14:00:00,2026-01-02 14:00:00,Jean Modele,-5,0,CHF,COMPLETED,1\n", nil)
	for i, want := range []string{"Boulangerie Modele", "Kiosque Modele", "", "", ""} {
		if got := revolut.Statements[0].Rows[i].Merchant; got != want {
			t.Errorf("revolut %d: %q, want %q", i, got, want)
		}
	}

	m := basic
	if got := parse(t, "csv", "Date;Amount;Text\n01.02.2026;-1;PMT CARTE Boulangerie Modele\n", &m).Statements[0].Rows[0].Merchant; got != "" {
		t.Errorf("a mapped CSV says no kind: %q", got)
	}
}
