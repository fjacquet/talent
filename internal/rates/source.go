package rates

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/fjacquet/talent/internal/logo"
)

const (
	address = "https://www.ecb.europa.eu/stats/eurofxref/eurofxref-hist.zip"
	// maxZipped is well above the file: 630 KB at the end of 2026.
	maxZipped = 4 << 20
	budget    = 30 * time.Second
	// kept is what a year of a curve and the month before it need.
	kept = 13
	// again is how long a failure is left alone.
	again = time.Hour
)

// Source keeps the rates in memory and asks for them every six hours at most, when someone needs them; after a
// failure, every hour. The zero value but for
// Log is what the server uses.
type Source struct {
	Log *slog.Logger
	// fetch is a seam for the tests.
	fetch func(ctx context.Context) ([]byte, error)

	mu      sync.Mutex
	table   *Table
	next    time.Time // no question before
	running bool
	asking  sync.WaitGroup
}

// Table gives the rates there are, nil before the first answer and when they are too old for today, and whether
// new ones are on their way then. It never waits. A nil Source has none and asks nothing.
func (s *Source) Table(now time.Time) (t *Table, pending bool) {
	if s == nil {
		return nil, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.running && !now.Before(s.next) {
		s.running = true
		s.asking.Go(func() { s.refresh(now) })
	}
	if !s.table.good(now) {
		return nil, s.running
	}
	return s.table, false
}

// Wait returns once nothing is being asked.
func (s *Source) Wait() { s.asking.Wait() }

func (s *Source) refresh(now time.Time) {
	ctx, cancel := context.WithTimeout(context.Background(), budget)
	defer cancel()
	fetch := s.fetch
	if fetch == nil {
		fetch = download
	}
	data, err := fetch(ctx)
	var t *Table
	if err == nil {
		t, err = unzip(data, now.AddDate(0, -kept, 0).Format(time.DateOnly))
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.running = false
	if err != nil {
		// What was there stays: a rate is good for some days.
		s.next = now.Add(again)
		if s.Log != nil {
			s.Log.Warn("rates", "error", err)
		}
		return
	}
	// The bank publishes in the afternoon: a few hours are enough to have the rate of the day in the evening.
	s.table, s.next = t, now.Add(6*time.Hour)
}

// download asks for the file, by the guard of the logos: no private address, no redirect, no cookie.
func download(ctx context.Context) ([]byte, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, errFile
	}
	client := http.Client{
		Transport:     logo.Transport(nil, nil, nil, nil),
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	res, err := client.Do(r)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, maxZipped+1))
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK || len(data) > maxZipped {
		return nil, errFile
	}
	return data, nil
}
