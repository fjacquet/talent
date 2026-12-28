package httpapi

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"sync"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/logo"
)

// The search for the sites and logos of many names. It lives in memory: a restart loses the run, and
// nothing else. It holds names that its starter alone may see, so no one else reads it.

const (
	logoWorkers = 4
	// logoSites bounds the sites that one run visits.
	logoSites = 300
	// logoEvery is the wait between two runs of one space.
	logoEvery = time.Hour
)

type logoRuns struct {
	mu  sync.Mutex
	now func() time.Time
	of  map[uuid.UUID]*logoRun // by space
}

// logoRun is one search; the mutex of logoRuns guards all that changes.
type logoRun struct {
	owner   uuid.UUID
	started time.Time
	cancel  context.CancelFunc
	state   string
	total   int
	done    int
	skipped int
	items   []*proposal
}

type proposal struct {
	ID         uuid.UUID `json:"id"`
	Name       string    `json:"name"`
	Site       string    `json:"site"`
	Sure       bool      `json:"sure"`
	Operations int       `json:"operations"`
	rank       int       // the place of the name in the run
	choice     ledger.LogoChoice
}

type searchView struct {
	State   string     `json:"state"`
	Total   int        `json:"total"`
	Done    int        `json:"done"`
	Skipped int        `json:"skipped"`
	Items   []proposal `json:"items"`
}

// view copies what may be read; r may be nil. The mutex is held.
func view(r *logoRun) searchView {
	out := searchView{State: "none", Items: []proposal{}}
	if r == nil {
		return out
	}
	out.State, out.Total, out.Done, out.Skipped = r.state, r.total, r.done, r.skipped
	for _, p := range r.items {
		out.Items = append(out.Items, *p)
	}
	// In the order of the run, sure ones and most used first, however the visits ended.
	slices.SortFunc(out.Items, func(a, b proposal) int { return a.rank - b.rank })
	return out
}

// own is the run of this space if the caller started it. The mutex is held.
func (a *api) own(r *http.Request) *logoRun {
	who := membership(r).who
	if run := a.runs.of[who.Space]; run != nil && run.owner == who.User {
		return run
	}
	return nil
}

// running says whether a new run of this space has to wait. The mutex is held.
func (a *api) running(space uuid.UUID) bool {
	run := a.runs.of[space]
	return run != nil && (run.state == "running" || a.runs.now().Sub(run.started) < logoEvery)
}

func (a *api) startLogoSearch(w http.ResponseWriter, r *http.Request) {
	who := membership(r).who
	wanted, err := a.ledger.LogoWanted(r.Context(), who)
	if err != nil {
		a.fail(w, err)
		return
	}
	a.runs.mu.Lock()
	defer a.runs.mu.Unlock()
	if a.running(who.Space) {
		WriteProblem(w, http.StatusTooManyRequests, "rate_limited", "")
		return
	}
	run := &logoRun{owner: who.User, started: a.runs.now(), state: "done", total: len(wanted), cancel: func() {}}
	// Nothing to look up takes nothing of the hour.
	if len(wanted) > 0 {
		var ctx context.Context
		ctx, run.cancel = context.WithCancel(context.Background())
		run.state = "running"
		a.runs.of[who.Space] = run
		go a.search(ctx, run, wanted)
	}
	writeJSON(w, http.StatusAccepted, view(run))
}

// visited is what one site answered, asked once a run however many names lead to it.
type visited struct {
	once   sync.Once
	image  []byte
	titles []string
}

func (a *api) search(ctx context.Context, run *logoRun, wanted []ledger.Wanted) {
	defer run.cancel()
	var mu sync.Mutex
	sites := map[string]*visited{}
	// visit gives nil once the run has asked all the sites it may.
	visit := func(site string) *visited {
		mu.Lock()
		v := sites[site]
		if v == nil && len(sites) < logoSites {
			v = &visited{}
			sites[site] = v
		}
		mu.Unlock()
		if v != nil {
			// The other names of this site wait here: one request at a time for a site.
			v.once.Do(func() {
				if image, titles, err := a.visit(ctx, site); err == nil {
					v.image, v.titles = image, titles
				}
			})
		}
		return v
	}
	look := func(rank int) {
		if ctx.Err() != nil {
			return
		}
		n := wanted[rank]
		var found *proposal
		skipped := false
		keep := func(site string, sure bool, image []byte) {
			found = &proposal{ID: uuid.New(), Name: n.Name, Site: site, Sure: sure, Operations: n.Operations, rank: rank,
				choice: ledger.LogoChoice{Key: n.Key, Payees: n.Payees, Family: n.Family, Site: site, Image: image}}
		}
		for _, site := range n.Sure {
			if v := visit(site); v == nil {
				skipped = true
			} else if v.image != nil && found == nil {
				keep(site, true, v.image)
			}
			if found != nil {
				break
			}
		}
		for _, g := range n.Guess {
			if found != nil || ctx.Err() != nil {
				break
			}
			if v := visit(g.Site); v == nil {
				skipped = true
			} else if v.image != nil && ledger.Titled(v.titles, g.Words) {
				keep(g.Site, false, v.image)
			}
		}
		a.runs.mu.Lock()
		defer a.runs.mu.Unlock()
		if ctx.Err() != nil {
			return
		}
		run.done++
		if found != nil {
			run.items = append(run.items, found)
		} else if skipped {
			run.skipped++
		}
	}
	next := make(chan int)
	var workers sync.WaitGroup
	for range logoWorkers {
		workers.Go(func() {
			for rank := range next {
				look(rank)
			}
		})
	}
	for rank := range wanted {
		if ctx.Err() != nil {
			break
		}
		next <- rank
	}
	close(next)
	workers.Wait()
	a.runs.mu.Lock()
	defer a.runs.mu.Unlock()
	if run.state == "running" {
		run.state = "done"
	}
}

func (a *api) logoSearch(w http.ResponseWriter, r *http.Request) {
	a.runs.mu.Lock()
	out := view(a.own(r))
	a.runs.mu.Unlock()
	writeJSON(w, http.StatusOK, out)
}

func (a *api) stopLogoSearch(w http.ResponseWriter, r *http.Request) {
	a.runs.mu.Lock()
	defer a.runs.mu.Unlock()
	if run := a.own(r); run != nil && run.state == "running" {
		run.state = "stopped"
		run.cancel()
	}
	w.WriteHeader(http.StatusNoContent)
}

// proposal gives a copy of one of the caller's proposals, and whether there is one.
func (a *api) proposal(r *http.Request, id uuid.UUID) (proposal, bool) {
	a.runs.mu.Lock()
	defer a.runs.mu.Unlock()
	if run := a.own(r); run != nil {
		for _, p := range run.items {
			if p.ID == id {
				return *p, true
			}
		}
	}
	return proposal{}, false
}

func (a *api) proposalImage(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "item")
	if !ok {
		return
	}
	p, there := a.proposal(r, id)
	if !there {
		a.fail(w, ledger.ErrNotFound)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Write(p.choice.Image)
}

func (a *api) changeProposal(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "item")
	if !ok {
		return
	}
	var body struct {
		Site string `json:"site"`
	}
	if !decode(w, r, &body) {
		return
	}
	if _, there := a.proposal(r, id); !there {
		a.fail(w, ledger.ErrNotFound)
		return
	}
	site, err := logo.Site(body.Site)
	if err != nil {
		WriteProblem(w, http.StatusUnprocessableEntity, err.Error(), "")
		return
	}
	if a.searches.OnLimit(w, r, membership(r).who.User.String()) {
		WriteProblem(w, http.StatusTooManyRequests, "rate_limited", "")
		return
	}
	image, err := a.find(r.Context(), site)
	if errors.Is(err, logo.ErrBusy) {
		WriteProblem(w, http.StatusTooManyRequests, err.Error(), "")
		return
	}
	// As for one logo: every failure says the same.
	if err != nil {
		WriteProblem(w, http.StatusUnprocessableEntity, logo.ErrNotFound.Error(), "")
		return
	}
	a.runs.mu.Lock()
	defer a.runs.mu.Unlock()
	if run := a.own(r); run != nil {
		for _, p := range run.items {
			if p.ID == id {
				p.Site, p.Sure, p.choice.Site, p.choice.Image = site, true, site, image
				writeJSON(w, http.StatusOK, *p)
				return
			}
		}
	}
	a.fail(w, ledger.ErrNotFound)
}

func (a *api) chooseLogos(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Apply  []uuid.UUID `json:"apply"`
		Refuse []uuid.UUID `json:"refuse"`
	}
	if !decode(w, r, &body) {
		return
	}
	var choices []ledger.LogoChoice
	chosen := map[uuid.UUID]bool{}
	var applied, refused int
	a.runs.mu.Lock()
	if run := a.own(r); run != nil {
		for _, p := range run.items {
			c := p.choice
			switch {
			case slices.Contains(body.Refuse, p.ID):
				c.Site, c.Image = "", nil
				refused++
			case slices.Contains(body.Apply, p.ID):
				applied++
			default:
				continue
			}
			choices, chosen[p.ID] = append(choices, c), true
		}
	}
	a.runs.mu.Unlock()
	if err := a.ledger.ChooseLogos(r.Context(), membership(r).who, choices); err != nil {
		a.fail(w, err)
		return
	}
	a.runs.mu.Lock()
	if run := a.own(r); run != nil {
		run.items = slices.DeleteFunc(run.items, func(p *proposal) bool { return chosen[p.ID] })
	}
	a.runs.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]int{"applied": applied, "refused": refused})
}
