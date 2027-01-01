package httpapi

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"sync"
	"uuid"

	"github.com/fjacquet/talent/internal/ledger/names"
	"github.com/fjacquet/talent/internal/ledger/terms"
	"github.com/fjacquet/talent/internal/logo"
	"github.com/fjacquet/talent/internal/store"
)

// The search for the sites and logos of many names. It lives in memory: a restart loses the run, and
// nothing else. It holds names that its starter alone may see, so no one else reads it.

const (
	logoWorkers = 4
	// maxRunPictures is what the pictures of one run may hold in memory: thousands of ordinary logos.
	maxRunPictures = 20 << 20
)

type logoRuns struct {
	mu sync.Mutex
	of map[store.Who]*logoRun
}

// logoRun is one search; the mutex of logoRuns guards all that changes.
type logoRun struct {
	cancel context.CancelFunc
	state  string
	total  int
	done   int
	bytes  int // of the pictures met
	items  []*proposal
}

type proposal struct {
	ID         uuid.UUID `json:"id"`
	Name       string    `json:"name"`
	Site       string    `json:"site"`
	Sure       bool      `json:"sure"`
	Operations int       `json:"operations"`
	rank       int       // the place of the name in the run
	choice     names.LogoChoice
}

type searchView struct {
	State string     `json:"state"`
	Total int        `json:"total"`
	Done  int        `json:"done"`
	Items []proposal `json:"items"`
}

// view copies what may be read; r may be nil. The mutex is held.
func view(r *logoRun) searchView {
	out := searchView{State: "none", Items: []proposal{}}
	if r == nil {
		return out
	}
	out.State, out.Total, out.Done = r.state, r.total, r.done
	for _, p := range r.items {
		out.Items = append(out.Items, *p)
	}
	// In the order of the run, sure ones and most used first, however the visits ended.
	slices.SortFunc(out.Items, func(a, b proposal) int { return a.rank - b.rank })
	return out
}

// own is the caller's run in this space, or nil. The mutex is held.
func (a *api) own(r *http.Request) *logoRun { return a.runs.of[membership(r).who] }

func (a *api) startLogoSearch(w http.ResponseWriter, r *http.Request) {
	who := membership(r).who
	wanted, err := a.ledger.Names.LogoWanted(r.Context(), who)
	if err != nil {
		a.fail(w, err)
		return
	}
	a.runs.mu.Lock()
	defer a.runs.mu.Unlock()
	// A second press joins the run that goes on.
	if run := a.own(r); run != nil && run.state == "running" {
		writeJSON(w, http.StatusAccepted, view(run))
		return
	}
	if a.searches.OnLimit(w, r, who.User.String()) {
		WriteProblem(w, http.StatusTooManyRequests, "rate_limited", "")
		return
	}
	// One run a person: that of another family of theirs goes.
	for other, run := range a.runs.of {
		if other.User == who.User {
			run.cancel()
			delete(a.runs.of, other)
		}
	}
	run := &logoRun{state: "done", total: len(wanted), cancel: func() {}}
	a.runs.of[who] = run
	if len(wanted) > 0 {
		var ctx context.Context
		ctx, run.cancel = context.WithCancel(context.Background())
		run.state = "running"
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

func (a *api) search(ctx context.Context, run *logoRun, wanted []names.Wanted) {
	defer run.cancel()
	var mu sync.Mutex
	sites := map[string]*visited{}
	visit := func(site string) *visited {
		mu.Lock()
		v := sites[site]
		if v == nil {
			v = &visited{}
			sites[site] = v
		}
		mu.Unlock()
		// The other names of this site wait here: one request at a time for a site.
		v.once.Do(func() {
			if image, titles, err := a.visit(ctx, site); err == nil {
				v.image, v.titles = image, titles
				a.runs.mu.Lock()
				defer a.runs.mu.Unlock()
				if run.bytes += len(image); run.bytes > maxRunPictures && run.state == "running" {
					run.state = "stopped"
					run.cancel()
				}
			}
		})
		return v
	}
	look := func(rank int) {
		if ctx.Err() != nil {
			return
		}
		n := wanted[rank]
		var found *proposal
		keep := func(site string, sure bool, image []byte) {
			found = &proposal{ID: uuid.New(), Name: n.Name, Site: site, Sure: sure, Operations: n.Operations, rank: rank,
				choice: names.LogoChoice{Key: n.Key, Payees: n.Payees, Family: n.Family, Site: site, Image: image}}
		}
		for _, site := range n.Sure {
			if v := visit(site); v.image != nil {
				keep(site, true, v.image)
				break
			}
		}
		for _, g := range n.Guess {
			if found != nil || ctx.Err() != nil {
				break
			}
			if v := visit(g.Site); v.image != nil && names.Titled(v.titles, g.Words) {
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
		a.fail(w, terms.ErrNotFound)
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
		a.fail(w, terms.ErrNotFound)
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
	a.fail(w, terms.ErrNotFound)
}

func (a *api) chooseLogos(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Apply  []uuid.UUID `json:"apply"`
		Refuse []uuid.UUID `json:"refuse"`
	}
	if !decode(w, r, &body) {
		return
	}
	var choices []names.LogoChoice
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
	if err := a.ledger.Names.ChooseLogos(r.Context(), membership(r).who, choices); err != nil {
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
