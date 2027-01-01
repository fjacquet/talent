package httpapi

import (
	"context"
	"strconv"
	"testing"

	"github.com/fjacquet/talent/internal/ledger/names"
)

// Pictures as large as they come: the run stops before they fill the memory, with what it found.
func TestSearchStopsBeforeItFillsTheMemory(t *testing.T) {
	const size = 1 << 20
	a := &api{visit: func(context.Context, string) ([]byte, []string, error) { return make([]byte, size), nil, nil }}
	wanted := make([]names.Wanted, 200)
	for i := range wanted {
		wanted[i] = names.Wanted{Name: strconv.Itoa(i), Sure: []string{strconv.Itoa(i) + ".example.org"}}
	}
	ctx, cancel := context.WithCancel(context.Background())
	run := &logoRun{state: "running", total: len(wanted), cancel: cancel}
	a.search(ctx, run, wanted)
	if run.state != "stopped" || len(run.items) == 0 || run.bytes > maxRunPictures+logoWorkers*size {
		t.Errorf("%s with %d pictures, %d bytes", run.state, len(run.items), run.bytes)
	}
}

// Each start counts with the searches of the person.
func TestSearchStartsAreCounted(t *testing.T) {
	s := newSearchWorld(t, fakeVisit)
	for range searches {
		s.view(s.ann, "POST", 202)
		s.finished(s.ann)
	}
	s.ann.problem(s.ann.do("POST", s.base+"/logos/search", nil), 429, "rate_limited")
	s.view(s.bea, "POST", 202)
}
