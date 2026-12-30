//go:build volume

package ledger_test

import (
	"io"
	"runtime"
	"testing"
	"time"

	"github.com/fjacquet/talent/internal/ledger/ledgertest"
	"github.com/fjacquet/talent/internal/store"
)

type counter int64

func (c *counter) Write(p []byte) (int, error) {
	*c += counter(len(p))
	return len(p), nil
}

// measureExport logs the time of an export and the most the heap grew while it was written.
func measureExport(t *testing.T, b *ledgertest.Book, name string, who store.Who) {
	t.Helper()
	var m runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&m)
	base, peak := m.HeapAlloc, m.HeapAlloc
	done, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		for {
			select {
			case <-done:
				return
			case <-time.After(5 * time.Millisecond):
				var m runtime.MemStats
				runtime.ReadMemStats(&m)
				peak = max(peak, m.HeapAlloc)
			}
		}
	}()
	var size counter
	begin := time.Now()
	b.Must(b.Export.Export(ctx, who, "fr", io.Writer(&size)))
	took := time.Since(begin)
	close(done)
	<-stopped
	t.Logf("export %s: %.1f MB in %v, heap %.1f MB before, %.1f MB at its highest", name, float64(size)/1e6, took.Round(100*time.Millisecond),
		float64(base)/1e6, float64(peak)/1e6)
}
