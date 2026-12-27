package httpapi

import (
	"testing"
	"time"
)

// A full table stays full, and is swept at most once per window.
func TestLimiterStaysBounded(t *testing.T) {
	now := time.Now()
	l := &limiter{max: attempts, window: attemptWindow, now: func() time.Time { return now }, clients: map[string]*window{}}
	for i := range maxClients + 100 {
		if !l.allow(itoa(i)) {
			t.Fatalf("client %d refused", i)
		}
	}
	if len(l.clients) != maxClients || l.swept != now {
		t.Fatalf("%d entries, swept %v", len(l.clients), l.swept)
	}
	first := now
	now = now.Add(time.Second)
	l.allow("one more")
	if l.swept != first {
		t.Fatal("swept twice in one window")
	}
	now = now.Add(attemptWindow)
	l.allow("later")
	if len(l.clients) != 1 {
		t.Fatalf("%d entries after the sweep", len(l.clients))
	}
}
