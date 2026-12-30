package httpapi

import (
	jsonv2 "encoding/json/v2"
	"errors"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"github.com/fjacquet/talent/internal/ledger/securities"
	"github.com/go-chi/httprate"
)

const maxBody = 1 << 20

// decode reads the one JSON value of a request into dst, and answers the request itself when it cannot.
// Every route that takes a body uses it.
func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	return decodeUpTo(w, r, dst, maxBody)
}

func decodeUpTo(w http.ResponseWriter, r *http.Request, dst any, limit int64) bool {
	if t, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || t != "application/json" {
		WriteProblem(w, http.StatusUnsupportedMediaType, "unsupported_media_type", "")
		return false
	}
	// v2 refuses duplicate names, another case and anything after the value.
	err := jsonv2.UnmarshalRead(http.MaxBytesReader(w, r.Body, limit), dst, jsonv2.RejectUnknownMembers(true))
	var large *http.MaxBytesError
	switch {
	case errors.As(err, &large):
		WriteProblem(w, http.StatusRequestEntityTooLarge, "too_large", "")
	case err != nil:
		WriteProblem(w, http.StatusBadRequest, "invalid_request", "")
	}
	return err == nil
}

const (
	attempts      = 20
	attemptWindow = time.Minute
	// Logo searches of one person.
	searches     = 20
	searchWindow = time.Hour
	// Images a person sends, counted apart: they do not eat into the searches.
	uploads = 60
	// Ten funds take a search and a confirmation each.
	quoteRequests = securities.QuoteChoices
	uploadWindow  = time.Hour
	// puts bounds the changes of logo the server handles at once: each holds a body and a picture.
	puts = 8
)

// newLimiter allows max requests per key in any window, counted in memory: there is one process.
// Its counts are gone two windows later, and it says nothing of them but Retry-After.
func newLimiter(max int, window time.Duration) *httprate.RateLimiter {
	return httprate.NewRateLimiter(max, window, httprate.WithResponseHeaders(httprate.ResponseHeaders{RetryAfter: "Retry-After"}))
}

// clientKey names the caller. Only the last element of X-Forwarded-For is trusted: our reverse
// proxy appends it, everything before it is whatever the client chose to send.
//
// This limits callers who come from the internet through that proxy. It does not limit a
// neighbouring container on the shared Docker network: that one reaches the application
// directly and may forge the header, so it has as many attempts as it likes. Against it stand
// only the size of the secrets (80-bit codes, 256-bit tokens).
func clientKey(r *http.Request) string {
	var last string
	if h := r.Header.Values("X-Forwarded-For"); len(h) > 0 {
		parts := strings.Split(h[len(h)-1], ",")
		last = strings.TrimSpace(parts[len(parts)-1])
	}
	addr, err := netip.ParseAddr(last)
	if err != nil {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err != nil {
			return r.RemoteAddr
		}
		if addr, err = netip.ParseAddr(host); err != nil {
			return host
		}
	}
	// One IPv6 subscriber holds a whole /64.
	return httprate.CanonicalizeIP(addr.WithZone("").String())
}
