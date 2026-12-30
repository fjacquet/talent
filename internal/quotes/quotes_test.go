package quotes

import (
	"context"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// source is a client whose fixed host is served here.
func source(t *testing.T, serve http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewTLSServer(serve)
	t.Cleanup(srv.Close)
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	// The certificate of httptest names example.com.
	return &Client{host: "example.com", roots: roots, pause: time.Millisecond,
		control: func(string, string, syscall.RawConn) error { return nil },
		route:   func(string) string { return srv.Listener.Addr().String() }}
}

func file(t *testing.T, name string) http.HandlerFunc {
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return func(w http.ResponseWriter, _ *http.Request) { w.Write(b) }
}

func history(t *testing.T, name, symbol string) History {
	t.Helper()
	h, err := source(t, file(t, name)).History(context.Background(), symbol, time.Date(2020, 8, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// The source corrects its history for later splits: each close is brought back to that of its day.
func TestSplitIsTakenBackOutOfTheHistory(t *testing.T) {
	h := history(t, "split.json", "INVA")
	want := []Close{{"2020-08-27", "500.04"}, {"2020-08-28", "499.24"}, {"2020-08-31", "129.04"}, {"2020-09-02", "131.4"}}
	if !slices.Equal(h.Closes, want) {
		t.Fatalf("closes = %v", h.Closes)
	}
	if h.Listing != (Listing{Symbol: "INVA", Name: "Invented Company", Exchange: "Example Exchange", Currency: "USD"}) {
		t.Fatalf("listing = %+v", h.Listing)
	}
}

// Pence become pounds; the last value of a day wins.
func TestPenceBecomeTheCurrency(t *testing.T) {
	h := history(t, "pence.json", "INVB.L")
	want := []Close{{"2025-01-02", "12.345"}, {"2025-01-03", "12.3625"}}
	if h.Currency != "GBP" || h.Name != "Invented Pence" || !slices.Equal(h.Closes, want) {
		t.Fatalf("history = %+v", h)
	}
}

func TestSearchGivesTheSymbols(t *testing.T) {
	var asked *http.Request
	answer := file(t, "search.json")
	got, err := source(t, func(w http.ResponseWriter, r *http.Request) { asked = r; answer(w, r) }).
		Search(context.Background(), "CH0000000001")
	if err != nil || !slices.Equal(got, []string{"INVA.SW", "INVA"}) {
		t.Fatalf("%v %v", got, err)
	}
	if asked.URL.Path != "/v1/finance/search" || asked.URL.Query().Get("q") != "CH0000000001" {
		t.Fatalf("asked %s", asked.URL)
	}
}

// An ISIN that the source does not know is looked up in the directory, which gets the ISIN alone. A symbol
// never goes there, and a refusal of the directory is not one of the source.
func TestUnknownISINIsLookedUp(t *testing.T) {
	const listed = `[{"data":[{"ticker":"INVB","exchCode":"LN"},{"ticker":"INVD","exchCode":"GY"},{"ticker":"INVXEUR","exchCode":"XA"},
		{"ticker":"INVA","exchCode":"SE"},{"ticker":"INVA","exchCode":"SE"},{"ticker":"INVU","exchCode":"US"}]}]`
	for name, x := range map[string]struct {
		query, answer string
		status        int
		want          []string
		err           error
		sent          []string
	}{
		"listed":  {"CH0000000001", listed, 200, []string{"INVA.SW", "INVD.DE", "INVB.L", "INVU"}, nil, []string{`[{"idType":"ID_ISIN","idValue":"CH0000000001"}]`}},
		"unknown": {"CH0000000001", `[{"warning":"No identifier found."}]`, 200, nil, nil, []string{`[{"idType":"ID_ISIN","idValue":"CH0000000001"}]`}},
		"refused": {"CH0000000001", ``, 429, nil, ErrFailed, []string{`[{"idType":"ID_ISIN","idValue":"CH0000000001"}]`}},
		"symbol":  {"INVA", listed, 200, nil, nil, nil},
	} {
		var sent []string
		got, err := source(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/v3/mapping" {
				w.Write([]byte(`{"quotes":[]}`))
				return
			}
			b, _ := io.ReadAll(r.Body)
			sent = append(sent, string(b))
			if r.Method != http.MethodPost || r.URL.RawQuery != "" || r.Header.Get("Content-Type") != "application/json" {
				t.Errorf("%s: sent %s %s %v", name, r.Method, r.URL, r.Header)
			}
			w.WriteHeader(x.status)
			w.Write([]byte(x.answer))
		}).Search(context.Background(), x.query)
		if !slices.Equal(got, x.want) || err != x.err || !slices.Equal(sent, x.sent) {
			t.Errorf("%s: %v %v, sent %v", name, got, err, sent)
		}
	}
}

// What leaves: the symbol and the days, no cookie, nothing of a person.
func TestWhatLeaves(t *testing.T) {
	var seen []*http.Request
	answer := file(t, "pence.json")
	c := source(t, func(w http.ResponseWriter, r *http.Request) {
		seen = append(seen, r)
		http.SetCookie(w, &http.Cookie{Name: "id", Value: "1"})
		answer(w, r)
	})
	for range 2 {
		if _, err := c.History(context.Background(), "INVB.L", time.Unix(1000, 0)); err != nil {
			t.Fatal(err)
		}
	}
	r := seen[1]
	q := r.URL.Query()
	if r.URL.Path != "/v8/finance/chart/INVB.L" || q.Get("period1") != "1000" || q.Get("interval") != "1d" || q.Get("events") != "split" ||
		len(q) != 4 || r.Header.Get("Cookie") != "" || r.Header.Get("Referer") != "" {
		t.Fatalf("sent %s %v", r.URL, r.Header)
	}
}

func TestRefusalsAndBadAnswers(t *testing.T) {
	status := func(code int) http.HandlerFunc {
		return func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(code) }
	}
	for name, x := range map[string]struct {
		serve http.HandlerFunc
		want  error
	}{
		"429": {status(429), ErrRefused},
		"500": {status(500), ErrRefused},
		"503": {status(503), ErrRefused},
		"404": {status(404), ErrFailed},
		// The target answers well: only the refusal to follow can fail.
		"redirect": {func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/there" {
				http.Redirect(w, r, "https://example.com/there", http.StatusFound)
				return
			}
			w.Write([]byte(`{"chart":{"result":[{"meta":{"currency":"CHF"}}]}}`))
		}, ErrFailed},
		"too big":  {func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(strings.Repeat(" ", maxBytes+1))) }, ErrFailed},
		"not json": {func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte("<html>")) }, ErrFailed},
		"empty":    {func(w http.ResponseWriter, _ *http.Request) { w.Write([]byte(`{"chart":{"result":null}}`)) }, ErrFailed},
	} {
		_, err := source(t, x.serve).History(context.Background(), "SECRETSYM", time.Now())
		if !errors.Is(err, x.want) {
			t.Errorf("%s: %v", name, err)
		}
		// No symbol in what may be logged.
		if err != nil && strings.Contains(err.Error(), "SECRETSYM") {
			t.Errorf("%s names the symbol: %v", name, err)
		}
	}
}

func TestOneRequestAtATimeASecondApart(t *testing.T) {
	var mu sync.Mutex
	var running, most int
	var at []time.Time
	answer := file(t, "pence.json")
	c := source(t, func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		running++
		most = max(most, running)
		at = append(at, time.Now())
		mu.Unlock()
		time.Sleep(5 * time.Millisecond)
		mu.Lock()
		running--
		mu.Unlock()
		answer(w, r)
	})
	c.pause = 50 * time.Millisecond
	var wg sync.WaitGroup
	for range 3 {
		wg.Go(func() { c.History(context.Background(), "INVB.L", time.Now()) })
	}
	wg.Wait()
	if most != 1 || at[2].Sub(at[0]) < 100*time.Millisecond {
		t.Fatalf("%d at a time, %v", most, at)
	}
	if pause != time.Second {
		t.Fatal("the server waits a second")
	}
}

func TestPrivateAddressIsNeverReached(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	c := &Client{pause: time.Millisecond, route: func(string) string { return l.Addr().String() }}
	if _, err := c.History(context.Background(), "A", time.Now()); !errors.Is(err, ErrFailed) {
		t.Fatal(err)
	}
}

// An answer for another symbol than the one asked is none.
func TestAnswerForAnotherSymbol(t *testing.T) {
	_, err := source(t, file(t, "pence.json")).History(context.Background(), "OTHER", time.Now())
	if !errors.Is(err, ErrFailed) {
		t.Fatal(err)
	}
}

func TestInstrumentTypeSaysWhatIsACrypto(t *testing.T) {
	for kind, want := range map[string]bool{"CRYPTOCURRENCY": true, "ETF": false, "": false} {
		h, err := source(t, func(w http.ResponseWriter, _ *http.Request) {
			w.Write([]byte(`{"chart":{"result":[{"meta":{"currency":"CHF","instrumentType":"` + kind + `"}}]}}`))
		}).History(context.Background(), "INVC", time.Now())
		if err != nil || h.Crypto != want {
			t.Errorf("%q: %v %v", kind, h.Crypto, err)
		}
	}
}
