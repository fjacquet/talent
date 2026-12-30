package httpapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/fjacquet/talent/internal/ledger/terms"
)

const (
	// exporting bounds the exports the server sends at once: each holds a connection of the pool.
	exporting = 2
	// exportTime is what a slow line gets for the whole file.
	exportTime = 10 * time.Minute
)

type countingWriter struct {
	w io.Writer
	n int
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += n
	return n, err
}

// export streams the ZIP. A browser gets here by a form, so that the file goes to its downloads; a
// refusal then brings it back to the screen instead of showing the problem as a page.
func (a *api) export(w http.ResponseWriter, r *http.Request) {
	refuse := func(err error, status int, code string) {
		if r.Header.Get("Sec-Fetch-Mode") == "navigate" {
			switch {
			case err == nil:
			case unavailable(err):
				a.log.Warn("database unavailable", "error", err)
				code = "unavailable"
			default:
				a.log.Error("request failed", "error", err)
			}
			http.Redirect(w, r, "/settings/export?error="+url.QueryEscape(code), http.StatusSeeOther)
			return
		}
		if err != nil {
			a.fail(w, err)
			return
		}
		WriteProblem(w, status, code, "")
	}
	lang, known := language(r.URL.Query().Get("language"))
	if !known {
		refuse(nil, http.StatusBadRequest, "invalid_request")
		return
	}
	who := membership(r).who
	if _, busy := a.exporters.LoadOrStore(who.User, true); busy {
		refuse(nil, http.StatusTooManyRequests, "rate_limited")
		return
	}
	defer a.exporters.Delete(who.User)
	select {
	case a.exporting <- struct{}{}:
		defer func() { <-a.exporting }()
	default:
		refuse(nil, http.StatusTooManyRequests, "rate_limited")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), exportTime)
	defer cancel()
	// The error says that there is no connection to set, as in the tests.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(exportTime))
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", "attachment; filename=talent-export-"+time.Now().UTC().Format("2006-01-02")+".zip")
	out := &countingWriter{w: w}
	err := a.ledger.Export.Export(ctx, who, lang, out)
	switch {
	case err == nil:
	case out.n == 0:
		w.Header().Del("Content-Disposition")
		// Not found is an answer of the route; anything else brings the browser back to the screen.
		if errors.Is(err, terms.ErrNotFound) {
			a.fail(w, err)
			return
		}
		refuse(err, http.StatusInternalServerError, "internal")
	default:
		a.log.Error("export cut short", "error", err)
		// Cuts the connection without the end of the body: the browser says that the download failed.
		panic(http.ErrAbortHandler)
	}
}
