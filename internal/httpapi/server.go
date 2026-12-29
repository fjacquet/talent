// Package httpapi serves the JSON API and the web interface.
package httpapi

import (
	"context"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/auth"
	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/logo"
	"github.com/fjacquet/talent/internal/store"
	"github.com/go-chi/httprate"
)

type Deps struct {
	Ping func(context.Context) error
	Log  *slog.Logger
	Web  fs.FS
	// Origin is where browsers reach the server.
	Origin string
	// Auth, App and Ledger serve the API; without Auth there is none.
	Auth   *auth.Service
	App    *store.Store
	Ledger *ledger.Service
	// Suggest asks an AI service to file merchants under categories; without it nothing is offered or sent.
	Suggest func(ctx context.Context, categories, merchants []string) (map[int]string, error)
	// MCP serves /mcp and the personal tokens that open it; without it neither exists.
	MCP bool
	// find stands for the web in the tests; the server has none and searches.
	find func(context.Context, string) ([]byte, error)
	// visit is find for the search of many names, which also reads what the page calls itself.
	visit func(context.Context, string) ([]byte, []string, error)
}

func New(d Deps) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := d.Ping(ctx); err != nil {
			d.Log.Error("database ping failed", "error", err)
			WriteProblem(w, http.StatusServiceUnavailable, "database_unavailable", "")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"status":"ok"}`)
	})
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		WriteProblem(w, http.StatusNotFound, "not_found", "")
	})
	if d.Auth != nil {
		a := &api{runs: logoRuns{now: d.Auth.Now, of: map[uuid.UUID]*logoRun{}}, visit: d.visit,
			auth: d.Auth, app: d.App, ledger: d.Ledger, log: d.Log, find: d.find,
			limiter:   newLimiter(attempts, attemptWindow),
			searches:  newLimiter(searches, searchWindow),
			quoting:   newLimiter(quoteRequests, searchWindow),
			uploads:   newLimiter(uploads, uploadWindow),
			puts:      make(chan struct{}, puts),
			imports:   newLimiter(imports, importWindow),
			reading:   make(chan struct{}, reading),
			exporting: make(chan struct{}, exporting),
			suggest:   d.Suggest,
			suggested: newLimiter(suggestions, suggestionWindow),
			mcpOn:     d.MCP, origin: d.Origin,
			asked:     newLimiter(mcpRequests, attemptWindow),
			questions: httprate.NewRateLimiter(mcpRequests, attemptWindow, httprate.WithResponseHeaders(httprate.ResponseHeaders{}))}
		if d.Suggest != nil {
			d.Ledger.Suggests = true
		}
		if a.find == nil {
			a.find = new(logo.Finder).Find
		}
		if a.visit == nil {
			a.visit = new(logo.Finder).Visit
		}
		for _, r := range a.routes() {
			// Answers hold names, codes and links: no cache keeps them.
			mux.HandleFunc(r.pattern, func(w http.ResponseWriter, req *http.Request) {
				w.Header().Set("Cache-Control", "no-store")
				// A misspelt filter would otherwise give an unfiltered answer.
				query, err := url.ParseQuery(req.URL.RawQuery)
				if err != nil {
					WriteProblem(w, http.StatusBadRequest, "invalid_request", "query")
					return
				}
				for name := range query {
					if !slices.Contains(r.query, name) {
						WriteProblem(w, http.StatusBadRequest, "invalid_request", "query")
						return
					}
				}
				r.handler(w, req)
			})
		}
		// Off, the address is left to the web interface, like any unknown one.
		if d.MCP {
			mux.Handle("/mcp", a.mcp())
		}
	}
	if d.Web != nil {
		mux.Handle("/", webHandler(d.Web))
	}

	csrf := http.NewCrossOriginProtection()
	csrf.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		WriteProblem(w, http.StatusForbidden, "cross_origin", "")
	}))

	return logRequests(d.Log, securityHeaders(d.Origin, csrf.Handler(mux)))
}

func securityHeaders(origin string, next http.Handler) http.Handler {
	// Only over TLS, and for this host alone: neither includeSubDomains nor preload, the domain is shared.
	secure := strings.HasPrefix(origin, "https://")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'wasm-unsafe-eval'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		if secure {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		next.ServeHTTP(w, r)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(status int) {
	s.status = status
	s.ResponseWriter.WriteHeader(status)
}

func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

func logRequests(log *slog.Logger, next http.Handler) http.Handler {
	var count atomic.Uint64
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start, n := time.Now(), count.Add(1)
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		log.Info("request", "request", n, "method", r.Method, "path", r.URL.Path,
			"status", rec.status, "duration", time.Since(start))
	})
}
