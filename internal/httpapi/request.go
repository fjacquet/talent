package httpapi

import (
	jsonv2 "encoding/json/v2"
	"errors"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/fjacquet/talent/internal/ledger"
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
	maxClients    = 10_000
	// Logo searches of one person.
	searches     = 20
	searchWindow = time.Hour
	// Images a person sends, counted apart: they do not eat into the searches.
	uploads = 60
	// Ten funds take a search and a confirmation each.
	quoteRequests = ledger.QuoteChoices
	uploadWindow  = time.Hour
	// puts bounds the changes of logo the server handles at once: each holds a body and a picture.
	puts = 8
)

// limiter counts attempts per client, max of them per window, in memory: there is one process.
type limiter struct {
	max     int
	window  time.Duration
	now     func() time.Time
	mu      sync.Mutex
	clients map[string]*window
	swept   time.Time
}

type window struct {
	start time.Time
	count int
}

func (l *limiter) allow(key string) bool {
	now := l.now()
	l.mu.Lock()
	defer l.mu.Unlock()
	c := l.clients[key]
	if c == nil || now.Sub(c.start) >= l.window {
		if c == nil && len(l.clients) >= maxClients {
			l.evict(now)
		}
		c = &window{start: now}
		l.clients[key] = c
	}
	c.count++
	return c.count <= l.max
}

// evict makes room. It drops the finished windows at most once per window, so that a flood of
// new addresses does not scan the table each time, and otherwise any one entry: forgetting a
// count is harmless against 80-bit codes, locking everyone out would not be.
func (l *limiter) evict(now time.Time) {
	if now.Sub(l.swept) >= l.window {
		l.swept = now
		for k, c := range l.clients {
			if now.Sub(c.start) >= l.window {
				delete(l.clients, k)
			}
		}
	}
	for k := range l.clients {
		if len(l.clients) < maxClients {
			return
		}
		delete(l.clients, k)
	}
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
	addr = addr.Unmap().WithZone("")
	// One IPv6 subscriber holds a whole /64.
	if addr.Is6() {
		return netip.PrefixFrom(addr, 64).Masked().String()
	}
	return addr.String()
}
