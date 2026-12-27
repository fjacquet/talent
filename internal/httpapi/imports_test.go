package httpapi

import (
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// camtFile is a statement of one invented entry. A negative amount is money going out.
func camtFile(iban, day, amount, text string) []byte {
	sign := "CRDT"
	if a, out := strings.CutPrefix(amount, "-"); out {
		sign, amount = "DBIT", a
	}
	return fmt.Appendf(nil, `<?xml version="1.0"?><Document xmlns="urn:iso:std:iso:20022:tech:xsd:camt.053.001.04"><BkToCstmrStmt><Stmt>`+
		`<Acct><Id><IBAN>%s</IBAN></Id><Ccy>CHF</Ccy></Acct><Ntry><Amt Ccy="CHF">%s</Amt><CdtDbtInd>%s</CdtDbtInd><Sts>BOOK</Sts>`+
		`<BookgDt><Dt>%s</Dt></BookgDt><AcctSvcrRef>R1</AcctSvcrRef><AddtlNtryInf>%s</AddtlNtryInf></Ntry></Stmt></BkToCstmrStmt></Document>`,
		iban, amount, sign, day, text)
}

func upload(name string, data []byte) string {
	return `{"name":"` + name + `","data":"` + base64.StdEncoding.EncodeToString(data) + `"}`
}

// importWorld has a founder, the path of the imports of her space and one account of hers with an IBAN.
func importWorld(t *testing.T) (w *world, ann *client, path, account string) {
	t.Helper()
	w = newWorld(t)
	ann, space := w.founder("Ann")
	account = ann.want(ann.do("POST", "/spaces/"+space+"/accounts", `{"name":"A","type":"current","currency":"CHF",
		"iban":"CH9300762011623852957","opening_balance":{"amount":"0","currency":"CHF"},"opening_date":"2026-01-01"}`), 201)["id"].(string)
	return w, ann, "/spaces/" + space + "/imports", account
}

func TestImportRoundTrip(t *testing.T) {
	_, ann, path, _ := importWorld(t)
	file := upload("jan.xml", camtFile("CH9300762011623852957", "2026-01-05", "-12.50", "Secret shop"))
	preview := ann.want(ann.do("POST", path, file), 200)
	if preview["rows"] != nil || preview["counts"].(map[string]any)["new"] != 1.0 {
		t.Fatalf("preview = %v", preview)
	}
	ann.want(ann.do("GET", path+"/preview", nil), 200)

	// Another digest: nothing is written, and the preview comes back without its rows.
	res := ann.do("POST", path+"/preview/commit", `{"digest":"old"}`)
	current := ann.want(res, 409)
	if current["code"] != "preview_changed" || current["current"].(map[string]any)["digest"] != preview["digest"] ||
		strings.Contains(res.Body.String(), "Secret shop") {
		t.Fatalf("%s", res.Body)
	}
	done := ann.want(ann.do("POST", path+"/preview/commit", `{"digest":"`+preview["digest"].(string)+`"}`), 200)
	ann.problem(ann.do("GET", path+"/preview", nil), 404, "not_found")
	if list := ann.want(ann.do("GET", path, nil), 200)["imports"].([]any); len(list) != 1 {
		t.Fatalf("imports = %v", list)
	}

	space := strings.TrimSuffix(path, "/imports")
	next := ann.want(ann.do("GET", space+"/undo", nil), 200)
	got, _ := next["import"].(map[string]any)
	if got["id"] != done["id"] || got["file_name"] != "jan.xml" || got["operations"] != 1.0 {
		t.Fatalf("undo = %v", next)
	}
	// An operation changed since: the import stays.
	op := ann.want(ann.do("GET", space+"/operations", nil), 200)["operations"].([]any)[0].(map[string]any)
	ann.want(ann.do("PATCH", space+"/operations/"+op["id"].(string), `{"version":1,"note":"n"}`), 200)
	ann.problem(ann.do("DELETE", path+"/"+done["id"].(string), nil), 422, "undo_changed")
}

func TestImportRefusals(t *testing.T) {
	w, ann, path, _ := importWorld(t)
	for _, c := range []struct {
		data []byte
		code string
	}{
		{[]byte("%PDF-1.7 Secret-content"), "import_format"},
		{[]byte(`<BkToCstmrStmt>Secret-content`), "unreadable_file"},
	} {
		res := ann.do("POST", path, upload("f", c.data))
		ann.problem(res, 422, c.code)
		if strings.Contains(res.Body.String()+w.log.String(), "Secret-content") {
			t.Errorf("the content of the file is shown: %s", res.Body)
		}
	}
	got := ann.want(ann.do("POST", path, upload("f.csv", []byte("Day;Sum\n05.01.2026;-1.00\n"))), 200)
	if len(got) != 1 || got["needs_mapping"] == nil {
		t.Fatalf("got %v", got)
	}
	ann.problem(ann.do("POST", path, `{"name":"f","data":"`+strings.Repeat("A", maxImportBody)+`"}`), 413, "too_large")
}

func TestImportRowsByPage(t *testing.T) {
	_, ann, path, _ := importWorld(t)
	var csv strings.Builder
	csv.WriteString("Date;Amount;Text\n")
	for i := range 150 {
		fmt.Fprintf(&csv, "05.01.2026;-%d.00;row %d\n", i, i)
	}
	ann.want(ann.do("POST", path, `{"name":"f.csv","data":"`+base64.StdEncoding.EncodeToString([]byte(csv.String()))+`",
		"mapping":{"encoding":"utf-8","separator":";","header":true,"date":1,"amount":2,"text":3,"date_format":"02.01.2006","decimal":".","money":"CHF"}}`), 200)
	page := func(query string) (rows []any, next string) {
		t.Helper()
		got := ann.want(ann.do("GET", path+"/preview/rows"+query, nil), 200)
		next, _ = got["next_cursor"].(string)
		return got["rows"].([]any), next
	}
	rows, next := page("")
	if len(rows) != 100 || next != "100" {
		t.Fatalf("%d rows, next %q", len(rows), next)
	}
	if rows, next = page("?cursor=" + next); len(rows) != 50 || next != "" {
		t.Fatalf("%d rows, next %q", len(rows), next)
	}
	// The first row is of nothing.
	if rows, _ = page("?decision=ignored"); len(rows) != 1 {
		t.Fatalf("%d ignored", len(rows))
	}
	ann.problem(ann.do("GET", path+"/preview/rows?cursor=x", nil), 400, "invalid_request")
	ann.problem(ann.do("GET", path+"/preview/rows?decision=x", nil), 400, "invalid_request")
}

func TestImportsAreLimited(t *testing.T) {
	w, ann, path, _ := importWorld(t)
	for i := range imports {
		if res := ann.do("POST", path, upload("f", nil)); res.Code != 422 {
			t.Fatalf("file %d: %d %s", i, res.Code, res.Body)
		}
	}
	ann.problem(ann.do("POST", path, upload("f", nil)), 429, "rate_limited")
	w.pass(time.Hour)
	ann.problem(ann.do("POST", path, upload("f", nil)), 422, "import_format")

	// Two files at a time in the whole server, and no body is read beyond them.
	var done sync.WaitGroup
	var bodies []*io.PipeWriter
	for range reading {
		body, send := io.Pipe()
		r := ann.request("POST", path, "{}")
		r.Body, r.ContentLength = body, -1
		done.Go(func() {
			w.h.ServeHTTP(httptest.NewRecorder(), r)
			body.Close()
		})
		if _, err := send.Write([]byte("{")); err != nil {
			t.Fatalf("not admitted: %v", err)
		}
		bodies = append(bodies, send)
	}
	r := ann.request("POST", path, "{}")
	r.Body = io.NopCloser(unread{t})
	ann.problem(ann.send(r), 429, "rate_limited")
	for _, send := range bodies {
		send.Close()
	}
	done.Wait()
}

// A file that arrives more slowly than the server lets other requests arrive is still read.
func TestSlowUploadIsNotCut(t *testing.T) {
	w, ann, path, _ := importWorld(t)
	server := httptest.NewUnstartedServer(w.h)
	server.Config.ReadTimeout = 300 * time.Millisecond
	server.Start()
	defer server.Close()

	body, send := io.Pipe()
	go func() {
		text := upload("f", camtFile("CH9300762011623852957", "2026-01-05", "-1.00", "t"))
		io.WriteString(send, text[:10])
		time.Sleep(600 * time.Millisecond)
		io.WriteString(send, text[10:])
		send.Close()
	}()
	r, err := http.NewRequest("POST", server.URL+"/api/v1"+path, body)
	if err != nil {
		t.Fatal(err)
	}
	r.Header = ann.request("POST", path, "{}").Header
	res, err := server.Client().Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		t.Fatalf("status = %d", res.StatusCode)
	}
}

// What the screens of the import need beyond its eight routes.
func TestImportForTheScreens(t *testing.T) {
	_, ann, path, account := importWorld(t)
	space := strings.TrimSuffix(path, "/imports")
	csv := "Date;Amount;Text\n01.06.2026;-1.00;old\n03.06.2026;-2.00;late\n02.06.2026;-3.00;middle\n"
	ann.want(ann.do("POST", path, `{"name":"f.csv","data":"`+base64.StdEncoding.EncodeToString([]byte(csv))+`",
		"mapping":{"encoding":"utf-8","separator":";","header":true,"date":1,"amount":2,"text":3,"date_format":"02.01.2006","decimal":".","money":"CHF"}}`), 200)
	ann.want(ann.do("PATCH", path+"/preview", `{"accounts":[{"key":"","currency":"CHF","account_id":"`+account+`"}]}`), 200)

	positions := func(query string) (got []float64) {
		t.Helper()
		for _, r := range ann.want(ann.do("GET", path+"/preview/rows"+query, nil), 200)["rows"].([]any) {
			got = append(got, r.(map[string]any)["position"].(float64))
		}
		return got
	}
	if got := positions("?order=date"); !slices.Equal(got, []float64{2, 3, 1}) {
		t.Fatalf("by date: %v", got)
	}
	if got := positions("?order=date&cursor=3"); !slices.Equal(got, []float64{1}) {
		t.Fatalf("after a row: %v", got)
	}

	preview := ann.want(ann.do("PATCH", path+"/preview", `{"rows":[{"position":1,"choice":{"ignore":true}}]}`), 200)
	if preview["counts"].(map[string]any)["left_out"] != 1.0 {
		t.Fatalf("counts = %v", preview["counts"])
	}
	ann.want(ann.do("POST", path+"/preview/commit", `{"digest":"`+preview["digest"].(string)+`"}`), 200)

	list := ann.want(ann.do("GET", space+"/operations?only=uncategorised", nil), 200)["operations"].([]any)
	if len(list) != 2 {
		t.Fatalf("uncategorised: %v", list)
	}
	if got := ann.want(ann.do("GET", space+"/operations?only=awaiting", nil), 200)["operations"].([]any); len(got) != 0 {
		t.Fatalf("awaiting: %v", got)
	}
	ann.problem(ann.do("GET", space+"/operations?only=x", nil), 400, "invalid_request")
	one := ann.want(ann.do("GET", space+"/operations/"+list[0].(map[string]any)["id"].(string), nil), 200)
	if bank, _ := one["bank"].(map[string]any); bank["text"] != "late" || bank["file_name"] != "f.csv" || bank["date"] == nil {
		t.Fatalf("bank = %v", one["bank"])
	}
}
