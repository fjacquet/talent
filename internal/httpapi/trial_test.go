package httpapi

import (
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func trialHandler(log io.Writer, on bool) http.Handler {
	return New(Deps{
		Ping:  ok,
		Log:   slog.New(slog.NewTextHandler(log, nil)),
		Web:   fstest.MapFS{"index.html": {Data: []byte("<!doctype html>")}},
		Trial: on,
	})
}

func send(h http.Handler, method, path, body string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	for _, c := range cookies {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func item(n int, text string) string {
	return fmt.Sprintf(`{"id":"00000000-0000-4000-8000-%012d","text":%q}`, n, text)
}

type state struct {
	CookieSince *time.Time `json:"cookieSince"`
	Received    int        `json:"received"`
}

func readState(t *testing.T, w *httptest.ResponseRecorder) state {
	t.Helper()
	var s state
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body)
	}
	if err := json.Unmarshal(w.Body.Bytes(), &s); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestTrialDisabled(t *testing.T) {
	h := trialHandler(io.Discard, false)
	assertProblem(t, send(h, http.MethodGet, "/essai/api/etat", ""), http.StatusNotFound, "not_found")
	assertProblem(t, send(h, http.MethodPost, "/essai/api/ajouts", item(1, "a")), http.StatusNotFound, "not_found")
}

func TestTrialIdempotent(t *testing.T) {
	var log strings.Builder
	h := trialHandler(&log, true)
	first := send(h, http.MethodPost, "/essai/api/ajouts", item(1, "hunter2"))
	cookie := first.Result().Cookies()[0]
	second := send(h, http.MethodPost, "/essai/api/ajouts", item(1, "hunter2"), cookie)
	if got := readState(t, second).Received; got != 1 {
		t.Fatalf("received = %d, want 1", got)
	}
	if got := readState(t, send(h, http.MethodGet, "/essai/api/etat", "", cookie)).Received; got != 1 {
		t.Fatalf("state received = %d, want 1", got)
	}
	// Another visitor sees only their own items.
	if got := readState(t, send(h, http.MethodGet, "/essai/api/etat", "")).Received; got != 0 {
		t.Fatalf("stranger received = %d, want 0", got)
	}
	if strings.Contains(first.Body.String()+second.Body.String()+log.String(), "hunter2") {
		t.Fatal("the text came back or was logged")
	}
}

func TestTrialCookie(t *testing.T) {
	h := trialHandler(io.Discard, true)
	w := send(h, http.MethodGet, "/essai/api/etat", "")
	if s := readState(t, w); s.CookieSince != nil {
		t.Fatalf("cookieSince = %v without a cookie", s.CookieSince)
	}
	cookies := w.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("cookies = %v", cookies)
	}
	c := cookies[0]
	if c.Name != "__Host-talent-essai" || c.Path != "/" || c.Domain != "" || !c.HttpOnly || !c.Secure ||
		c.SameSite != http.SameSiteLaxMode || c.MaxAge != 30*24*60*60 {
		t.Fatalf("cookie = %+v", c)
	}
	again := send(h, http.MethodGet, "/essai/api/etat", "", c)
	if s := readState(t, again); s.CookieSince == nil || time.Since(*s.CookieSince) > time.Minute {
		t.Fatalf("cookieSince = %v", s.CookieSince)
	}
	if got := again.Result().Cookies(); len(got) != 0 {
		t.Fatalf("cookie renewed: %v", got)
	}
}

func TestTrialRejects(t *testing.T) {
	h := trialHandler(io.Discard, true)
	for name, body := range map[string]string{
		"not json": "nope",
		"no id":    `{"text":"a"}`,
		"bad id":   `{"id":"1","text":"a"}`,
		"too long": item(1, strings.Repeat("é", 201)),
		"too big":  item(1, "a") + strings.Repeat(" ", 5000),
	} {
		t.Run(name, func(t *testing.T) {
			assertProblem(t, send(h, http.MethodPost, "/essai/api/ajouts", body), http.StatusBadRequest, "invalid_item")
		})
	}
	readState(t, send(h, http.MethodPost, "/essai/api/ajouts", item(1, strings.Repeat("é", 200))))
}

func TestTrialFull(t *testing.T) {
	h := trialHandler(io.Discard, true)
	cookie := send(h, http.MethodGet, "/essai/api/etat", "").Result().Cookies()[0]
	for n := range 1000 {
		readState(t, send(h, http.MethodPost, "/essai/api/ajouts", item(n, "a"), cookie))
	}
	// The cap is shared by all visitors, and a resend of a known item still succeeds.
	assertProblem(t, send(h, http.MethodPost, "/essai/api/ajouts", item(1000, "a")), http.StatusInsufficientStorage, "trial_full")
	readState(t, send(h, http.MethodPost, "/essai/api/ajouts", item(1, "a"), cookie))
}
