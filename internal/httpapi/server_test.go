package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
)

func ok(context.Context) error { return nil }

func serve(ping func(context.Context) error, log io.Writer, r *http.Request) *httptest.ResponseRecorder {
	h := New(Deps{Ping: ping, Log: slog.New(slog.NewTextHandler(log, nil))})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func get(path string) *http.Request { return httptest.NewRequest(http.MethodGet, path, nil) }

func assertProblem(t *testing.T, w *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if w.Code != status {
		t.Fatalf("status = %d, want %d", w.Code, status)
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Fatalf("Content-Type = %q", ct)
	}
	var p map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	if p["code"] != code || p["status"] != float64(status) || p["type"] != "about:blank" || p["title"] != http.StatusText(status) {
		t.Fatalf("problem = %v", p)
	}
}

func TestHealthOK(t *testing.T) {
	w := serve(ok, io.Discard, get("/healthz"))
	if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != `{"status":"ok"}` {
		t.Fatalf("got %d %q", w.Code, w.Body)
	}
}

func TestHealthDatabaseDown(t *testing.T) {
	var log bytes.Buffer
	w := serve(func(context.Context) error { return errors.New("secret-host refused") }, &log, get("/healthz"))
	if strings.Contains(w.Body.String(), "secret-host") {
		t.Fatalf("original error leaked: %s", w.Body)
	}
	assertProblem(t, w, http.StatusServiceUnavailable, "database_unavailable")
	if !strings.Contains(log.String(), "secret-host refused") {
		t.Fatalf("error not logged: %s", log.String())
	}
}

func TestHealthTimeout(t *testing.T) {
	start := time.Now()
	w := serve(func(ctx context.Context) error { <-ctx.Done(); return ctx.Err() }, io.Discard, get("/healthz"))
	if d := time.Since(start); d >= 3*time.Second {
		t.Fatalf("took %v", d)
	}
	assertProblem(t, w, http.StatusServiceUnavailable, "database_unavailable")
}

func TestUnknownAPIRoute(t *testing.T) {
	assertProblem(t, serve(ok, io.Discard, get("/api/v1/nope")), http.StatusNotFound, "not_found")
}

func TestSecurityHeaders(t *testing.T) {
	w := serve(ok, io.Discard, get("/healthz"))
	for k, v := range map[string]string{
		"Content-Security-Policy": "default-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'",
		"X-Content-Type-Options":  "nosniff",
		"Referrer-Policy":         "no-referrer",
	} {
		if got := w.Header().Get(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
}

func TestCrossOriginPostRejected(t *testing.T) {
	r := httptest.NewRequest(http.MethodPost, "/api/v1/nope", nil)
	r.Header.Set("Sec-Fetch-Site", "same-site")
	assertProblem(t, serve(ok, io.Discard, r), http.StatusForbidden, "cross_origin")
}

func TestRequestLogHasNoQuery(t *testing.T) {
	var log bytes.Buffer
	serve(ok, &log, get("/api/v1/nope?token=hunter2"))
	got := log.String()
	for _, want := range []string{"method=GET", "path=/api/v1/nope", "status=404", "duration=", "request=1"} {
		if !strings.Contains(got, want) {
			t.Errorf("log misses %q: %s", want, got)
		}
	}
	if strings.Contains(got, "token") || strings.Contains(got, "hunter2") {
		t.Errorf("query string logged: %s", got)
	}
}

func TestStrictTransportOverHTTPS(t *testing.T) {
	h := New(Deps{Log: slog.New(slog.DiscardHandler)})
	for proto, want := range map[string]string{"https": "max-age=31536000", "http": "", "": ""} {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("X-Forwarded-Proto", proto)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if got := w.Header().Get("Strict-Transport-Security"); got != want {
			t.Errorf("%q: %q", proto, got)
		}
	}
}

func TestTimeoutInTheDatabaseIsBusy(t *testing.T) {
	a := &api{log: slog.New(slog.DiscardHandler)}
	w := httptest.NewRecorder()
	a.fail(w, fmt.Errorf("next_seq: %w", &pgconn.PgError{Code: "57014"}))
	if w.Code != 503 || !strings.Contains(w.Body.String(), `"busy"`) {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}
