package httpapi

import (
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"
)

// A key that is spent stays spent however many others come, and is given back once two windows have
// passed: the count of the one before weighs on the next.
func TestLimiterForgets(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := newLimiter(3, time.Minute)
		refused := func(key string) bool {
			return l.OnLimit(httptest.NewRecorder(), httptest.NewRequest("POST", "/", nil), key)
		}
		for i := range 3 {
			if refused("a") {
				t.Fatalf("request %d refused", i+1)
			}
		}
		for i := range 20_000 {
			refused(itoa(i))
		}
		if !refused("a") {
			t.Fatal("a 4th request in the window")
		}
		time.Sleep(time.Minute)
		if !refused("a") {
			t.Fatal("the window before counts for nothing")
		}
		time.Sleep(time.Minute)
		if refused("a") {
			t.Fatal("still refused two windows later")
		}
	})
}
