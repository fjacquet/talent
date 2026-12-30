package httpapi

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/ledger/entries"
	"github.com/fjacquet/talent/internal/ledger/export"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/money"
	"github.com/fjacquet/talent/internal/store"
)

func unzip(t *testing.T, data []byte) map[string]string {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		files[f.Name] = string(b)
	}
	return files
}

func (s *stage) export(t *testing.T, person int, language string) []byte {
	t.Helper()
	res := s.clients[person].do("POST", s.fill("/spaces/{space}/export?language="+language, person), "")
	if res.Code != http.StatusOK {
		t.Fatalf("%s: %d %s", personNames[person], res.Code, res.Body)
	}
	return res.Body.Bytes()
}

var moments = regexp.MustCompile(`\d{4}-\d\d-\d\dT[0-9:.]+Z`)

// The whole ZIP of each kind of person holds no name, amount, IBAN or id that they may not know.
func TestExportHoldsNothingHidden(t *testing.T) {
	for _, skip := range []bool{false, true} {
		s := newStage(t, skip)
		for _, person := range []int{holder, editor, reader, balance, none, admin, ownSpace} {
			files := unzip(t, s.export(t, person, "fr"))
			var all strings.Builder
			for name, text := range files {
				all.WriteString(name + "\n" + moments.ReplaceAllString(text, "*") + "\n")
			}
			body := all.String()
			for _, x := range s.secrets {
				// Who reads an account has its IBAN in full; nobody else has any of it.
				if x.iban != "" && x.levels[person] >= 2 {
					if !strings.Contains(body, x.iban) {
						t.Errorf("%s: the IBAN of an account that is read is missing", personNames[person])
					}
					body = strings.ReplaceAll(body, x.iban, "")
				}
			}
			s.t = t
			s.leaks(t, person, body)
			var d export.Document
			if err := json.Unmarshal([]byte(files["talent.json"]), &d); err != nil {
				t.Fatalf("%s: %v", personNames[person], err)
			}
			seen, csvs := 0, 0
			for _, x := range s.secrets {
				if x.levels[person] > 0 {
					seen++
				}
				if x.levels[person] >= 2 {
					csvs++
				}
			}
			if person == ownSpace {
				seen, csvs = 1, 1
			}
			got := 0
			for name := range files {
				if strings.HasPrefix(name, "comptes/") {
					got++
				}
			}
			if len(d.Accounts) != seen || got != csvs || files["LISEZMOI.txt"] == "" {
				t.Errorf("%s: %d accounts and %d CSV, want %d and %d", personNames[person], len(d.Accounts), got, seen, csvs)
			}
		}
	}
}

// A merge makes a private name common in the database. It still is nobody else's to read, and nothing of
// it shows in their export.
func TestExportHidesMergedNames(t *testing.T) {
	for _, skip := range []bool{false, true} {
		s := newStage(t, skip)
		s.t = t
		c := s.clients[editor]
		space := s.fill("/spaces/{space}", editor)
		// The account is older than the merge, so that only what the merge did differs.
		own := c.want(c.do("POST", space+"/accounts",
			`{"name":"Bruno-own","type":"cash","currency":"CHF","opening_balance":{"amount":"0","currency":"CHF"},"opening_date":"2026-01-01"}`), http.StatusCreated)["id"].(string)
		others := []int{holder, reader, balance, none, admin}
		talent := func(person int) string {
			return moments.ReplaceAllString(unzip(t, s.export(t, person, "fr"))["talent.json"], "*")
		}
		before := map[int]string{}
		for _, person := range others {
			before[person] = talent(person)
		}
		id := uuid.NewV7().String()
		spent := c.want(c.do("POST", space+"/operations", `{"id":"`+id+`","account_id":"`+own+`","amount":{"amount":"-1.00","currency":"CHF"},"operated_on":"2026-02-03","payee":"Bruno-private-name"}`), http.StatusCreated)
		c.want(c.do("POST", space+"/payees/"+spent["payee_id"].(string)+"/merge", s.fill(`{"into":"{sharedPayee}"}`, editor)), http.StatusNoContent)
		for _, person := range others {
			all := ""
			for name, text := range unzip(t, s.export(t, person, "fr")) {
				all += name + "\n" + text
			}
			for _, hidden := range []string{"Bruno-private-name", spent["payee_id"].(string), "Bruno-own", id} {
				if strings.Contains(all, hidden) {
					t.Errorf("%s reads %q", personNames[person], hidden)
				}
			}
			if after := talent(person); after != before[person] {
				t.Errorf("%s: the export tells that something was merged\n%s\n%s", personNames[person], before[person], after)
			}
		}
		// Who merged it keeps the name and where it leads.
		if got := talent(editor); !strings.Contains(got, "Bruno-private-name") || !strings.Contains(got, `"merged_into":"`+s.values["sharedPayee"]) {
			t.Errorf("the editor's own old name is missing: %s", got)
		}
	}
}

func TestExportForms(t *testing.T) {
	s := newStage(t, false)
	ctx := context.Background()
	var alice store.Who
	if err := s.db.Super.QueryRow(ctx, "SELECT space_id, user_id FROM talent.account_access WHERE account_id = $1",
		s.values["private"]).Scan(&alice.Space, &alice.User); err != nil {
		t.Fatal(err)
	}
	m, err := money.Parse("-3.00", "CHF")
	if err != nil {
		t.Fatal(err)
	}
	day := terms.Date("2026-02-02")
	if _, err := s.ledger.Entries.CreateOperation(ctx, alice, entries.OperationInput{ID: uuid.NewV7(), Account: uuid.MustParse(s.values["private"]),
		Amount: m, OperatedOn: &day, Payee: "=HYPERLINK(1)", Note: "+1;\"two\""}); err != nil {
		t.Fatal(err)
	}
	files := unzip(t, s.export(t, holder, "en"))
	text, ok := files["comptes/Hidden-name-1.csv"]
	if !ok || !strings.HasPrefix(text, "\ufeffdate;payee;category;note;amount;currency;state;transfer to\r\n") {
		t.Fatalf("CSV = %q", text)
	}
	r := csv.NewReader(strings.NewReader(strings.TrimPrefix(text, "\ufeff")))
	r.Comma = ';'
	rows, err := r.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	// A formula is defused; an amount stays a number.
	want := []string{"2026-02-02", "'=HYPERLINK(1)", "", `'+1;"two"`, "-3.00", "CHF", "posted", ""}
	if !slices.ContainsFunc(rows, func(row []string) bool { return slices.Equal(row, want) }) {
		t.Errorf("rows = %q, want %q among them", rows, want)
	}
	if !strings.Contains(files["comptes/Hidden-name-4.csv"], ";Hidden-name-2\r\n") {
		t.Errorf("the transfer names no account: %q", files["comptes/Hidden-name-4.csv"])
	}
	// The reader of the arrival is told no more than the app says.
	if got := unzip(t, s.export(t, reader, "fr"))["comptes/Hidden-name-2.csv"]; !strings.Contains(got, ";compte non partagé\r\n") {
		t.Errorf("CSV of the reader = %q", got)
	}
}

func TestExportNeedsARecentVerification(t *testing.T) {
	s := newStage(t, false)
	s.pass(time.Hour)
	c := s.clients[holder]
	c.problem(c.do("POST", s.fill("/spaces/{space}/export", holder), ""), http.StatusForbidden, "reauth_required")
}

func TestExportOneAtATime(t *testing.T) {
	s := newStage(t, false)
	path := s.fill("/spaces/{space}/export", holder)
	started, release := make(chan struct{}), make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.h.ServeHTTP(&stalled{ResponseRecorder: httptest.NewRecorder(), started: started, release: release},
			s.clients[holder].request("POST", path, ""))
	}()
	<-started
	s.clients[holder].problem(s.clients[holder].do("POST", path, ""), http.StatusTooManyRequests, "rate_limited")
	// A browser is brought back to the screen.
	r := s.clients[holder].request("POST", path, "")
	r.Header.Set("Sec-Fetch-Mode", "navigate")
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	res := s.clients[holder].send(r)
	if res.Code != http.StatusSeeOther || res.Header().Get("Location") != "/settings/export?error=rate_limited" {
		t.Errorf("navigation = %d %q", res.Code, res.Header().Get("Location"))
	}
	close(release)
	<-done
}

// stalled is a reader that does not read until released.
type stalled struct {
	*httptest.ResponseRecorder
	started, release chan struct{}
	told             bool
}

func (s *stalled) Write(p []byte) (int, error) {
	if !s.told {
		s.told = true
		close(s.started)
		<-s.release
	}
	return s.ResponseRecorder.Write(p)
}

// broken is a connection that fails once n bytes have left.
type broken struct {
	*httptest.ResponseRecorder
	n int
}

func (b *broken) Write(p []byte) (int, error) {
	if b.n -= len(p); b.n < 0 {
		return 0, io.ErrClosedPipe
	}
	return b.ResponseRecorder.Write(p)
}

// A failure in the middle cuts the connection, and what had left does not open.
func TestExportCutDoesNotLookWhole(t *testing.T) {
	s := newStage(t, false)
	whole := len(s.export(t, holder, "fr"))
	// Past the first 4096 bytes, which the ZIP holds back: before that, nothing has left.
	for _, at := range []int{4200, whole - 10} {
		w := &broken{ResponseRecorder: httptest.NewRecorder(), n: at}
		func() {
			defer func() {
				if v := recover(); v != http.ErrAbortHandler {
					t.Errorf("cut at %d of %d: recovered %v, want the connection aborted", at, whole, v)
				}
			}()
			s.h.ServeHTTP(w, s.clients[holder].request("POST", s.fill("/spaces/{space}/export", holder), ""))
		}()
		if _, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len())); err == nil {
			t.Errorf("cut at %d of %d: the ZIP opens", at, whole)
		}
	}
	// The books failing late in the file, not the line: the same.
	for _, sql := range []string{"REVOKE SELECT ON talent.logo FROM talent_app",
		"GRANT SELECT (space_id, id, account_id, payee_id, site) ON talent.logo TO talent_app"} {
		if _, err := s.db.Super.Exec(context.Background(), sql); err != nil {
			t.Fatal(err)
		}
	}
	w := httptest.NewRecorder()
	defer func() {
		if v := recover(); v != http.ErrAbortHandler || w.Body.Len() == 0 {
			t.Errorf("recovered %v after %d bytes, want the connection aborted", v, w.Body.Len())
		}
		if _, err := zip.NewReader(bytes.NewReader(w.Body.Bytes()), int64(w.Body.Len())); err == nil {
			t.Error("the ZIP of a failed export opens")
		}
	}()
	s.h.ServeHTTP(w, s.clients[holder].request("POST", s.fill("/spaces/{space}/export", holder), ""))
}

// Acceptance tests 20 and 35: what is read back into an empty installation exports the same.
func TestExportReadBack(t *testing.T) {
	s := newStage(t, false)
	ctx := context.Background()
	// The stage's logos are not pictures: a restore reads pictures only.
	png, err := base64.StdEncoding.DecodeString(picture())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.db.Super.Exec(ctx, "UPDATE talent.logo SET image = $1", png); err != nil {
		t.Fatal(err)
	}
	// An action undone, so that the history holds one.
	c := s.clients[holder]
	preview := c.do("GET", s.fill("/spaces/{space}/undo", holder), "")
	c.want(c.do("POST", s.fill("/spaces/{space}/undo", holder), undoBody(t, preview.Body.String())), http.StatusOK)
	// A series, and a minimum.
	c.want(c.do("POST", s.fill("/spaces/{space}/schedules", holder), s.fill(`{"id":"01920000-0000-7000-8000-00000000000a",`+
		`"account_id":"{joint}","amount":{"amount":"-9.00","currency":"CHF"},"every":1,"unit":"month","start":"2026-03-01"}`, holder)),
		http.StatusCreated)
	c.want(c.do("PUT", s.fill("/spaces/{space}/accounts/{joint}/minimum", holder), `{"minimum":{"amount":"10.00","currency":"CHF"}}`),
		http.StatusNoContent)
	// Lines of the bank linked to operations, a closed account that was used, a cleared operation.
	c.want(c.do("POST", s.fill("/spaces/{space}/operations/{jointOp}/clear", holder), `{"version":1}`), http.StatusOK)
	sent := c.want(c.do("POST", s.fill("/spaces/{space}/imports", holder), s.fill(`{"name":"linked.xml","data":"`+
		base64Of(camtFile(s.secrets[1].iban, "2026-02-01", "-42.57", "Some shop"))+`"}`, holder)), http.StatusOK)
	c.want(c.do("POST", s.fill("/spaces/{space}/imports/preview/commit", holder), `{"digest":"`+sent["digest"].(string)+`"}`), http.StatusOK)

	// The history of another application on the shared account.
	c.want(c.do("POST", s.fill("/spaces/{space}/imports", holder), `{"name":"history.csv","data":"`+
		base64Of([]byte("Date;Amount\n2026-02-03;-7.00\n"))+`","mapping":{"encoding":"utf-8","separator":";","header":true,`+
		`"history":true,"date":1,"amount":2,"date_format":"2006-01-02","decimal":".","money":"CHF"}}`), http.StatusOK)
	c.want(c.do("PATCH", s.fill("/spaces/{space}/imports/preview", holder), s.fill(
		`{"accounts":[{"key":"","currency":"CHF","account_id":"{joint}"}]}`, holder)), http.StatusOK)
	sent = c.want(c.do("GET", s.fill("/spaces/{space}/imports/preview", holder), ""), http.StatusOK)
	c.want(c.do("POST", s.fill("/spaces/{space}/imports/preview/commit", holder), `{"digest":"`+sent["digest"].(string)+`"}`), http.StatusOK)

	// An earlier recovery, whose line has to come back with the history.
	trace := "SELECT talent.trace_recovery((SELECT user_id FROM talent.membership WHERE space_id = $1 AND role = 'admin' LIMIT 1))"
	if _, err := s.db.Super.Exec(ctx, trace, s.spaces[holder]); err != nil {
		t.Fatal(err)
	}
	first := s.export(t, holder, "fr")
	other := newWorld(t)
	// A try that fails in the middle writes nothing of the books, and can be run again.
	grant := func(sql string) {
		t.Helper()
		if _, err := other.db.Super.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	grant("REVOKE INSERT ON talent.split FROM talent_app")
	if _, err := ledger.ImportExport(ctx, other.svc, other.ledger, bytes.NewReader(first), int64(len(first))); err == nil {
		t.Fatal("a restore that could not write succeeded")
	}
	if n := other.count("SELECT count(*) FROM talent.account"); n != 0 {
		t.Fatalf("%d accounts left by a failed restore", n)
	}
	grant("GRANT INSERT ON talent.split TO talent_app")
	link, err := ledger.ImportExport(ctx, other.svc, other.ledger, bytes.NewReader(first), int64(len(first)))
	if err != nil {
		t.Fatal(err)
	}
	// The link is an ordinary one: the person gets a key and sees their family.
	again := other.client()
	again.want(again.do("POST", "/invitations/accept/begin", map[string]any{"token": tokenOf(link)}), http.StatusOK)
	options := again.do("POST", "/invitations/accept/begin", map[string]any{"token": tokenOf(link)})
	again.want(again.finish(again.attest(options)), http.StatusCreated)
	space := again.spaces()[0]
	res := again.do("POST", "/spaces/"+space+"/export", "")
	if res.Code != http.StatusOK {
		t.Fatalf("second export: %d %s", res.Code, res.Body)
	}
	a, b := unzip(t, first), unzip(t, res.Body.Bytes())
	one, two := comparable(t, a["talent.json"]), comparable(t, b["talent.json"])
	// Nothing is equal for want of being there.
	for _, key := range []string{"accounts", "payees", "operations", "bank_lines", "allocations", "history_entries", "imports", "history", "schedules"} {
		if list, _ := one[key].([]any); len(list) == 0 {
			t.Errorf("the export holds no %s", key)
		}
	}
	for _, key := range []string{`"undo_of"`, `"transfer_id"`, `"cleared_by"`, `"closed_at"`, `"rights"`, `"logo"`} {
		if !strings.Contains(a["talent.json"], key) {
			t.Errorf("the export holds no %s", key)
		}
	}
	for key := range one {
		if !reflect.DeepEqual(one[key], two[key]) {
			x, _ := json.Marshal(one[key])
			y, _ := json.Marshal(two[key])
			t.Errorf("%s differs:\n%s\n%s", key, x, y)
		}
	}
	delete(a, "talent.json")
	delete(b, "talent.json")
	if !reflect.DeepEqual(a, b) {
		t.Errorf("the other files differ: %v\n%v", a, b)
	}
	// What the screens say is the same too.
	for _, path := range []string{"/accounts", "/operations", "/categories", "/reports/spending?by=category", "/imports", "/history"} {
		was := c.do("GET", "/spaces/"+s.spaces[holder]+path, "").Body.String()
		is := again.do("GET", "/spaces/"+space+path, "").Body.String()
		if moments.ReplaceAllString(was, "*") != moments.ReplaceAllString(is, "*") {
			t.Errorf("%s differs:\n%s\n%s", path, was, is)
		}
	}
	if n := other.count("SELECT count(*) FROM talent.change_log WHERE object = 'recovery'"); n != 2 {
		t.Errorf("%d lines of recovery", n)
	}
	// No key for the others, the space closed to restoring, and the family not there twice.
	if n := other.count("SELECT count(*) FROM talent.credential"); n != 1 {
		t.Errorf("%d keys", n)
	}
	if n := other.count("SELECT count(*) FROM talent.space WHERE restoring"); n != 0 {
		t.Error("the space is left open to restoring")
	}
	if _, err := ledger.ImportExport(ctx, other.svc, other.ledger, bytes.NewReader(first), int64(len(first))); err == nil ||
		!strings.Contains(err.Error(), "already on this server") {
		t.Errorf("twice: %v", err)
	}
	if _, err := ledger.ImportExport(ctx, other.svc, other.ledger, bytes.NewReader(first[:len(first)-30]), int64(len(first)-30)); err == nil {
		t.Error("a cut export is read")
	}
}

// comparable is talent.json without what is new by nature: its own date, and that of the links.
func comparable(t *testing.T, text string) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(text), &m); err != nil {
		t.Fatal(err)
	}
	delete(m, "exported_at")
	for _, l := range m["allocations"].([]any) {
		delete(l.(map[string]any), "at")
	}
	// The link by which a restored family is entered is one of the operator's: its history says so, once more.
	m["history"] = slices.DeleteFunc(m["history"].([]any), func(l any) bool { return l.(map[string]any)["object"] == "recovery" })
	return m
}

func base64Of(b []byte) string { return base64.StdEncoding.EncodeToString(b) }
