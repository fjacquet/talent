package httpapi

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

var built = fstest.MapFS{
	"index.html":           {Data: []byte("<!doctype html><title>shell</title>")},
	"sw.js":                {Data: []byte("self.x = 1")},
	"manifest.webmanifest": {Data: []byte(`{"name":"Talent"}`)},
	"assets/app-1.js":      {Data: []byte("export {}")},
	"assets/worker-1.mjs":  {Data: []byte("export {}")},
	"assets/reader-1.wasm": {Data: []byte("\x00asm")},
}

func web(files fstest.MapFS, method, path string) *httptest.ResponseRecorder {
	h := New(Deps{Ping: ok, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Web: files})
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(method, path, nil))
	return w
}

func TestDeepLinkServesIndex(t *testing.T) {
	for _, path := range []string{"/", "/operations", "/a/b/", "/index.html", "/assets"} {
		w := web(built, http.MethodGet, path)
		if w.Code != http.StatusOK || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") ||
			!strings.Contains(w.Body.String(), "shell") {
			t.Errorf("%s: %d %q %q", path, w.Code, w.Header().Get("Content-Type"), w.Body)
		}
	}
}

func TestMissingAssetIs404(t *testing.T) {
	for _, path := range []string{"/assets/nope.js", "/assets/nope", "/nope.png"} {
		w := web(built, http.MethodGet, path)
		assertProblem(t, w, http.StatusNotFound, "not_found")
		if cc := w.Header().Get("Cache-Control"); strings.Contains(cc, "immutable") {
			t.Errorf("%s: Cache-Control = %q", path, cc)
		}
	}
}

func TestCaching(t *testing.T) {
	for path, want := range map[string]string{
		"/assets/app-1.js":      "public, max-age=31536000, immutable",
		"/":                     "no-cache",
		"/operations":           "no-cache",
		"/sw.js":                "no-cache",
		"/manifest.webmanifest": "no-cache",
	} {
		if got := web(built, http.MethodGet, path).Header().Get("Cache-Control"); got != want {
			t.Errorf("%s: Cache-Control = %q, want %q", path, got, want)
		}
	}
}

func TestContentTypes(t *testing.T) {
	for path, want := range map[string]string{
		"/sw.js":                "text/javascript; charset=utf-8",
		"/manifest.webmanifest": "application/manifest+json",
		// A browser refuses them under any other.
		"/assets/worker-1.mjs":  "text/javascript; charset=utf-8",
		"/assets/reader-1.wasm": "application/wasm",
	} {
		if got := web(built, http.MethodGet, path).Header().Get("Content-Type"); got != want {
			t.Errorf("%s: Content-Type = %q, want %q", path, got, want)
		}
	}
}

func TestWebNotBuilt(t *testing.T) {
	for _, path := range []string{"/", "/operations", "/sw.js"} {
		assertProblem(t, web(fstest.MapFS{".gitkeep": {}}, http.MethodGet, path), http.StatusServiceUnavailable, "web_not_built")
	}
}

func TestWebRejectsWrites(t *testing.T) {
	w := web(built, http.MethodPost, "/operations")
	assertProblem(t, w, http.StatusMethodNotAllowed, "method_not_allowed")
	if got := w.Header().Get("Allow"); got != "GET, HEAD" {
		t.Errorf("Allow = %q", got)
	}
}
