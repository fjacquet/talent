package httpapi

// What the matrix does not reach: the body of a conflict, patches with null, a creation sent twice,
// and what Bruno can learn of Alice's private account.

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
	"uuid"
)

// Every version starts at 1: what is below is refused before anything is read.
func TestVersionBelowOne(t *testing.T) {
	for body, want := range map[string]int{`{"version":0}`: 400, `{"version":-1}`: 400, `{}`: 400, `{"version":1}`: 200} {
		r := httptest.NewRequest("POST", "/", strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.SetPathValue("id", uuid.NewV7().String())
		w := httptest.NewRecorder()
		if _, _, ok := versioned(w, r); ok != (want == 200) || w.Code != want {
			t.Errorf("%s: %d, taken %v", body, w.Code, ok)
		}
	}
}

func TestOperationRoundTrip(t *testing.T) {
	s := newStage(t, false)
	alice, bruno := s.clients[holder], s.clients[editor]
	path := func(p string) string { return s.fill("/spaces/{space}"+p, holder) }
	body := func(id string) string {
		return s.fill(`{"id":"`+id+`","account_id":"{joint}","amount":{"amount":"-3.00","currency":"CHF"},"operated_on":"2026-02-01",
			"value_on":"2026-02-02","note":"n","splits":[{"amount":{"amount":"-3.00","currency":"CHF"},"category_id":"{food}"}]}`, holder)
	}
	id := uuid.NewV7().String()
	for i, want := range []int{201, 200} {
		if res := alice.do("POST", path("/operations"), body(id)); res.Code != want {
			t.Fatalf("send %d: %d %s", i+1, res.Code, res.Body)
		}
	}
	// null removes, absent leaves.
	res := alice.do("PATCH", path("/operations/"+id), `{"version":1,"value_on":null}`)
	if res.Code != 200 || strings.Contains(res.Body.String(), "value_on") || !strings.Contains(res.Body.String(), `"note":"n"`) {
		t.Fatalf("patch: %d %s", res.Code, res.Body)
	}
	// A conflict carries the operation exactly as GET gives it.
	res = bruno.do("PATCH", path("/operations/"+id), `{"version":1,"note":"mine"}`)
	var problem struct {
		Code    string
		Current json.RawMessage
	}
	if err := json.Unmarshal(res.Body.Bytes(), &problem); err != nil {
		t.Fatal(err)
	}
	got := strings.TrimSpace(bruno.do("GET", path("/operations/"+id), nil).Body.String())
	if res.Code != 409 || problem.Code != "version_conflict" || string(problem.Current) != got {
		t.Fatalf("conflict: %d %s, GET gives %s", res.Code, res.Body, got)
	}
	for request, want := range map[string]string{
		`{"version":2,"state":"cancelled"}`: "invalid_request", `{"note":"x"}`: "invalid_request",
		`{"version":2,"amount":{"amount":"-1.00"}}`: "invalid_request", `{"version":2,"splits":[]}`: "invalid_request",
		`{"version":2,"splits":[{"amount":{"amount":"-3.00","currency":"CHF"},"id":"x"}]}`: "invalid_request",
	} {
		if res := alice.do("PATCH", path("/operations/"+id), request); res.Code != 400 || !strings.Contains(res.Body.String(), want) {
			t.Errorf("%s: %d %s", request, res.Code, res.Body)
		}
	}
	for _, query := range []string{"limit=0", "limit=501", "cursor=x", "account=x", "category=x", "from=x", "state=cleared"} {
		if res := alice.do("GET", path("/operations?"+query), nil); res.Code != 400 {
			t.Errorf("%s: %d %s", query, res.Code, res.Body)
		}
	}
	// Sent twice, a delete says that it is done.
	for i, want := range []int{200, 410} {
		if res := alice.do("DELETE", path("/operations/"+id), `{"version":2}`); res.Code != want {
			t.Fatalf("delete %d: %d %s", i+1, res.Code, res.Body)
		}
	}
	if res := alice.do("POST", path("/operations"), body(id)); res.Code != 410 {
		t.Fatalf("recreate: %d %s", res.Code, res.Body)
	}
}

// Bruno looks everywhere while Alice works on her private account and moves things in and out of it.
func TestBrunoLearnsNothing(t *testing.T) {
	s := newStage(t, false)
	alice, bruno := s.clients[holder], s.clients[editor]
	path := func(p string) string { return s.fill("/spaces/{space}"+p, holder) }
	must := func(c *client, method, p, body string, want int) string {
		t.Helper()
		res := c.do(method, path(p), body)
		if res.Code != want {
			t.Fatalf("%s %s: %d %s", method, p, res.Code, res.Body)
		}
		return res.Body.String()
	}
	// The operation on the joint account goes into the private one, gets a secret, and stays there.
	must(alice, "PATCH", "/operations/{jointOp}", s.fill(`{"version":1,"account_id":"{private}","payee":"Secret-payee","note":"secret-note"}`, holder), 200)
	for p, want := range map[string]int{
		"/operations": 200, "/operations?text=secret": 200, "/operations/{jointOp}": 404, "/operations/{jointOp}/history": 200,
		"/payees": 200, "/payees?prefix=secret": 200, "/summary": 200, "/undo": 200, "/operations/{privateOp}/history": 404,
	} {
		out := must(bruno, "GET", p, "", want)
		for _, hidden := range []string{"Secret-payee", "secret-note", s.values["private"], "70958.56", "-41.57"} {
			if strings.Contains(out, hidden) {
				t.Errorf("%s holds %q: %s", p, hidden, out)
			}
		}
	}
	// The history he keeps says that it left, and nothing of where.
	if out := must(bruno, "GET", "/operations/{jointOp}/history", "", 200); !strings.Contains(out, `"action":"moved"`) {
		t.Errorf("history = %s", out)
	}
}
