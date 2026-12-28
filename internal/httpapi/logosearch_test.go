package httpapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"image/png"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/logo"
)

// fakeVisit stands for the web: a site that starts with "found", a brand of the tests or "zorblat"
// answers, and its page calls itself after its name.
func fakeVisit(_ context.Context, site string) ([]byte, []string, error) {
	name := strings.TrimPrefix(strings.TrimPrefix(site, "www."), "digital.")
	name, _, _ = strings.Cut(name, ".")
	switch {
	case strings.HasPrefix(name, "found"), name == "migros", name == "sbb", name == "zorblat":
		b, err := base64.StdEncoding.DecodeString(picture())
		return b, []string{"Welcome to " + name}, err
	}
	return nil, nil, logo.ErrNotFound
}

// asked records the sites that a search visits.
type asked struct {
	mu    sync.Mutex
	sites []string
}

func (a *asked) visit(ctx context.Context, site string) ([]byte, []string, error) {
	a.mu.Lock()
	a.sites = append(a.sites, site)
	a.mu.Unlock()
	return fakeVisit(ctx, site)
}

func (a *asked) all() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return slices.Sorted(slices.Values(a.sites))
}

type searchWorld struct {
	*world
	ann, bea       *client
	base           string
	joint, private string
	web            func(context.Context, string) ([]byte, []string, error)
	categories     map[string]string
}

// serve starts the server again: what it kept in memory is gone, the sessions stay.
func (w *world) serve(visit func(context.Context, string) ([]byte, []string, error)) {
	w.h = New(Deps{find: fakeFind, visit: visit, Ledger: w.ledger, Ping: ok, Log: slog.New(slog.NewTextHandler(w.log, nil)),
		Auth: w.svc, App: w.db.App})
}

// newSearchWorld has two members: Ann, who holds an account of her own, and Béa, who shares the other.
func newSearchWorld(t *testing.T, visit func(context.Context, string) ([]byte, []string, error)) *searchWorld {
	t.Helper()
	w := newWorld(t)
	w.serve(visit)
	ann, space := w.founder("Ann")
	base := "/spaces/" + space
	bea := w.client()
	bea.accept(acceptBody(ann.invite(space), "Béa"))
	account := func(name string) string {
		return ann.want(ann.do("POST", base+"/accounts", `{"name":"`+name+`","type":"current","currency":"CHF",
			"opening_balance":{"amount":"0","currency":"CHF"},"opening_date":"2020-01-01"}`), 201)["id"].(string)
	}
	s := &searchWorld{web: visit, world: w, ann: ann, bea: bea, base: base, joint: account("Joint"), private: account("Mine"), categories: map[string]string{}}
	for _, m := range ann.want(ann.do("GET", base+"/members", nil), 200)["members"].([]any) {
		if m := m.(map[string]any); m["name"] == "Béa" {
			ann.want(ann.do("PUT", base+"/accounts/"+s.joint+"/access/"+m["id"].(string), `{"level":"edit"}`), 204)
		}
	}
	for _, c := range ann.want(ann.do("GET", base+"/categories", nil), 200)["categories"].([]any) {
		c := c.(map[string]any)
		s.categories[c["name"].(string)] = c["id"].(string)
	}
	return s
}

// spend records an operation and gives its payee id.
func (s *searchWorld) spend(account, payee, category string) string {
	s.t.Helper()
	line := "null"
	if category != "" {
		line = `"` + s.categories[category] + `"`
		if s.categories[category] == "" {
			s.t.Fatal("no category " + category)
		}
	}
	name, _ := json.Marshal(payee)
	return s.ann.want(s.ann.do("POST", s.base+"/operations", `{"id":"`+uuid.NewV7().String()+`","account_id":"`+account+
		`","amount":{"amount":"-1.00","currency":"CHF"},"operated_on":"2026-02-01","payee":`+string(name)+
		`,"splits":[{"category_id":`+line+`,"amount":{"amount":"-1.00","currency":"CHF"}}]}`), 201)["payee_id"].(string)
}

type searchResult struct {
	State                string
	Total, Done, Skipped int
	Items                []struct {
		ID, Name, Site string
		Sure           bool
		Operations     int
	}
}

func (s *searchWorld) view(c *client, method string, status int) (v searchResult) {
	s.t.Helper()
	res := c.do(method, s.base+"/logos/search", nil)
	if res.Code != status {
		s.t.Fatalf("%s: %d %s", method, res.Code, res.Body)
	}
	if err := json.Unmarshal(res.Body.Bytes(), &v); err != nil {
		s.t.Fatal(err)
	}
	return v
}

func (s *searchWorld) finished(c *client) searchResult {
	s.t.Helper()
	for range 500 {
		if v := s.view(c, "GET", 200); v.State != "running" {
			return v
		}
		time.Sleep(10 * time.Millisecond)
	}
	s.t.Fatal("the search did not end")
	return searchResult{}
}

func (v searchResult) names() (out []string) {
	for _, i := range v.Items {
		out = append(out, i.Name)
	}
	return out
}

func (s *searchWorld) logoOf(c *client, prefix string) any {
	s.t.Helper()
	list := c.want(c.do("GET", s.base+"/payees?prefix="+prefix, nil), 200)["payees"].([]any)
	if len(list) == 0 {
		s.t.Fatal("no payee " + prefix)
	}
	return list[0].(map[string]any)["logo"]
}

func TestSearchProposesAndApplies(t *testing.T) {
	web := &asked{}
	s := newSearchWorld(t, web.visit)
	s.spend(s.joint, "Zorblat Quimper SA", "Courses")
	s.spend(s.joint, "MIGROS Lausanne", "Courses")
	s.spend(s.joint, "MIGROS Lausanne", "Courses")
	s.spend(s.joint, "Migros Geneve", "Courses")
	// Persons: by the category of the operation, of a known name, or of its mother.
	s.spend(s.joint, "Jeanne Exemple", "Famille")
	s.spend(s.joint, "Paul Exemple", "")
	s.spend(s.joint, "Luc Exemple", "Courses")
	// A person under an ordinary category, or a shop one: no guess.
	s.spend(s.joint, "Zorblat Medecin", "Santé")
	s.spend(s.joint, "Zorblat Marthe", "Courses")
	// A renamed category keeps its mark, one that the family made has none.
	s.ann.want(s.ann.do("PATCH", s.base+"/categories/"+s.categories["Animaux"], `{"name":"Nos bêtes"}`), 200)
	s.spend(s.joint, "Zorblat", "Animaux")
	made := s.ann.want(s.ann.do("POST", s.base+"/categories", `{"name":"Jardinage","sense":"expense"}`), 201)["id"].(string)
	s.categories["Jardinage"] = made
	s.spend(s.joint, "Zorblatte", "Jardinage")
	s.ann.want(s.ann.do("PUT", s.base+"/known-labels",
		`{"kind":"name","sense":"expense","label":"luc exemple","category_id":"`+s.categories["Virements"]+`"}`), 204)
	s.ann.want(s.ann.do("PUT", s.base+"/known-labels",
		`{"kind":"name","sense":"expense","label":"SBB Exemple","category_id":"`+s.categories["Transports Publics"]+`"}`), 204)
	if n := len(web.all()); n != 0 {
		t.Fatalf("%d sites asked before the button", n)
	}

	s.view(s.ann, "POST", 202)
	got := s.finished(s.ann)
	if got.State != "done" || got.Total != got.Done || got.Skipped != 0 {
		t.Fatalf("%+v", got)
	}
	// Sure ones first, by number of operations; the guess last.
	if want := []string{"MIGROS Lausanne", "Migros Geneve", "SBB Exemple", "Zorblat", "Zorblat Quimper SA"}; !slices.Equal(got.names(), want) {
		t.Fatalf("%v, want %v", got.names(), want)
	}
	if i := got.Items[0]; !i.Sure || i.Site != "www.migros.ch" || i.Operations != 2 {
		t.Fatalf("%+v", i)
	}
	if i := got.Items[4]; i.Sure || i.Site != "zorblat.ch" {
		t.Fatalf("%+v", i)
	}
	sites := web.all()
	for _, site := range sites {
		if strings.Contains(site, "medecin") || strings.Contains(site, "marthe") || strings.Contains(site, "zorblatte") {
			t.Errorf("a person, or a category without the mark: %s", site)
		}
		if strings.Contains(site, "exemple") && !strings.HasPrefix(site, "sbb") {
			t.Errorf("a person was looked up: %s", site)
		}
		if strings.Contains(site, "jeanne") || strings.Contains(site, "paul") || strings.Contains(site, "luc") {
			t.Errorf("a person was looked up: %s", site)
		}
	}
	// Two names of one brand: the site is asked once.
	if len(slices.Compact(slices.Clone(sites))) != len(sites) {
		t.Errorf("a site asked twice: %v", sites)
	}
	if log := s.log.String(); strings.Contains(log, "igros") || strings.Contains(log, "orblat") {
		t.Errorf("the log says what: %s", log)
	}
	res := s.ann.do("GET", s.base+"/logos/search/"+got.Items[0].ID+"/image?site=example.org", nil)
	if res.Code != 200 || res.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("%d %v", res.Code, res.Header())
	}
	if _, err := png.Decode(res.Body); err != nil {
		t.Fatal(err)
	}

	// Another address for the guess; then two applied, one refused.
	path := s.base + "/logos/search/" + got.Items[4].ID
	s.ann.problem(s.ann.do("PUT", path, `{"site":"localhost"}`), 422, "site_invalid")
	s.ann.problem(s.ann.do("PUT", path, `{"site":"missing.example.org"}`), 422, "logo_not_found")
	if p := s.ann.want(s.ann.do("PUT", path, `{"site":"found.example.org"}`), 200); p["sure"] != true || p["site"] != "found.example.org" {
		t.Fatalf("%v", p)
	}
	body := map[string]any{"apply": []string{got.Items[0].ID, got.Items[2].ID, got.Items[3].ID, got.Items[4].ID}, "refuse": []string{got.Items[1].ID}}
	// Another member can do nothing with the items of Ann.
	if r := s.bea.want(s.bea.do("POST", s.base+"/logos/search/apply", body), 200); r["applied"] != 0.0 || r["refused"] != 0.0 {
		t.Fatalf("%v", r)
	}
	if r := s.ann.want(s.ann.do("POST", s.base+"/logos/search/apply", body), 200); r["applied"] != 4.0 || r["refused"] != 1.0 {
		t.Fatalf("%v", r)
	}
	if v := s.view(s.ann, "GET", 200); len(v.Items) != 0 {
		t.Fatalf("%+v", v)
	}
	if s.logoOf(s.ann, "migros%20lausanne") == nil || s.logoOf(s.ann, "zorblat") == nil || s.logoOf(s.ann, "migros%20geneve") != nil {
		t.Fatal("the payees do not have what was chosen")
	}

	// A payee made later takes the logo of its name, by hand and by import, with no visit.
	before := len(web.all())
	s.spend(s.joint, "Sbb  EXEMPLE!", "Courses")
	if s.logoOf(s.ann, "sbb") == nil {
		t.Fatal("no logo on the new payee")
	}
	if len(web.all()) != before {
		t.Fatal("a site was visited for a new payee")
	}

	// The fourth file: out, and in again.
	out := s.ann.do("GET", s.base+"/known-labels/sites.yaml", nil)
	for _, line := range []string{"migros lausanne: www.migros.ch", "sbb exemple: digital.sbb.ch", "zorblat quimper sa: found.example.org"} {
		if !strings.Contains(out.Body.String(), line) {
			t.Errorf("sites.yaml lacks %q: %s", line, out.Body)
		}
	}
	if strings.Contains(out.Body.String(), "geneve") {
		t.Errorf("a refusal was exported: %s", out.Body)
	}
	if r := s.ann.want(s.ann.do("POST", s.base+"/categories/known", map[string]string{"sites": "Migros Geneve: www.migros.ch\n"}), 200); r["sites"] != 1.0 {
		t.Fatalf("%v", r)
	}
	s.ann.problem(s.ann.do("POST", s.base+"/categories/known", map[string]string{"sites": "a: localhost\n"}), 400, "invalid_request")

	// An imported site has no picture yet: a payee of that name has none until a search fetches it.
	s.ann.want(s.ann.do("POST", s.base+"/categories/known", map[string]string{"sites": "Kiosk Exemple: found.example.org\n"}), 200)
	s.spend(s.joint, "Kiosk Exemple", "Courses")
	if s.logoOf(s.ann, "kiosk") != nil {
		t.Fatal("a logo with no picture")
	}

	// One run an hour and family; refused names do not come back.
	s.ann.problem(s.ann.do("POST", s.base+"/logos/search", nil), 429, "rate_limited")
	s.bea.problem(s.bea.do("POST", s.base+"/logos/search", nil), 429, "rate_limited")
	s.pass(time.Hour)
	s.view(s.ann, "POST", 202)
	if got := s.finished(s.ann); !slices.Equal(got.names(), []string{"Kiosk Exemple"}) || !got.Items[0].Sure {
		t.Fatalf("%+v", got)
	}
}

func TestSearchKeepsPrivatePayeesPrivate(t *testing.T) {
	web := &asked{}
	s := newSearchWorld(t, web.visit)
	s.spend(s.private, "Found Secret SA", "Courses")
	s.spend(s.joint, "Migros", "Courses")

	// Béa's search knows nothing of Ann's private payee, and Ann's search is not shown to her.
	s.view(s.ann, "POST", 202)
	got := s.finished(s.ann)
	if !slices.Contains(got.names(), "Found Secret SA") {
		t.Fatalf("%+v", got)
	}
	if v := s.view(s.bea, "GET", 200); v.State != "none" || v.Total != 0 || len(v.Items) != 0 {
		t.Fatalf("Béa sees %+v", v)
	}
	for _, i := range got.Items {
		s.bea.problem(s.bea.do("GET", s.base+"/logos/search/"+i.ID+"/image", nil), 404, "not_found")
		s.bea.problem(s.bea.do("PUT", s.base+"/logos/search/"+i.ID, `{"site":"found.example.org"}`), 404, "not_found")
	}
	ids := []string{}
	for _, i := range got.Items {
		ids = append(ids, i.ID)
	}
	s.ann.want(s.ann.do("POST", s.base+"/logos/search/apply", map[string]any{"apply": ids, "refuse": []string{}}), 200)
	if s.logoOf(s.ann, "found") == nil {
		t.Fatal("no logo")
	}
	if n := s.count("SELECT count(*) FROM talent.known_site WHERE label <> 'migros'"); n != 0 {
		t.Fatal("a private payee was written where the family reads")
	}
	s.pass(time.Hour)
	web.sites = nil
	s.view(s.bea, "POST", 202)
	if v := s.finished(s.bea); v.Total != 0 || len(web.all()) != 0 {
		t.Fatalf("%+v %v", v, web.all())
	}

	// Refused for good, a private payee stays without, and nothing is written for the family.
	s.spend(s.private, "Found Other SA", "Courses")
	s.pass(time.Hour)
	s.view(s.ann, "POST", 202)
	got = s.finished(s.ann)
	s.ann.want(s.ann.do("POST", s.base+"/logos/search/apply", map[string]any{"apply": []string{}, "refuse": []string{got.Items[0].ID}}), 200)
	s.pass(time.Hour)
	if v := s.view(s.ann, "POST", 202); v.Total != 0 {
		t.Fatalf("%+v", v)
	}
	if n := s.count("SELECT count(*) FROM talent.known_site WHERE label <> 'migros'"); n != 0 {
		t.Fatal("a private refusal was written where the family reads")
	}
}

func TestSearchStopRestartAndLimits(t *testing.T) {
	release := make(chan struct{})
	var held atomic.Bool
	var at, most atomic.Int32
	var visits atomic.Int32
	s := newSearchWorld(t, func(ctx context.Context, site string) ([]byte, []string, error) {
		visits.Add(1)
		n := at.Add(1)
		defer at.Add(-1)
		for old := most.Load(); n > old && !most.CompareAndSwap(old, n); old = most.Load() {
		}
		if held.Load() {
			select {
			case <-release:
			case <-ctx.Done():
				return nil, nil, ctx.Err()
			}
		}
		return fakeVisit(ctx, site)
	})
	for i := range logoSites + 5 {
		s.ann.want(s.ann.do("PUT", s.base+"/known-labels",
			`{"kind":"name","sense":"expense","label":"found`+strconv.Itoa(i)+`.example.org","category_id":"`+s.categories["Courses"]+`"}`), 204)
	}
	held.Store(true)
	s.view(s.ann, "POST", 202)
	for at.Load() < logoWorkers {
		time.Sleep(time.Millisecond)
	}
	s.ann.problem(s.ann.do("POST", s.base+"/logos/search", nil), 429, "rate_limited")
	// Béa stops nothing of Ann's.
	s.bea.want(s.bea.do("DELETE", s.base+"/logos/search", nil), 204)
	if v := s.view(s.ann, "GET", 200); v.State != "running" {
		t.Fatalf("%+v", v.State)
	}
	s.ann.want(s.ann.do("DELETE", s.base+"/logos/search", nil), 204)
	v := s.view(s.ann, "GET", 200)
	for at.Load() > 0 {
		time.Sleep(time.Millisecond)
	}
	if v.State != "stopped" || v.Done != 0 || visits.Load() != logoWorkers || most.Load() != logoWorkers {
		t.Fatalf("%s %d: %d visits, %d at once", v.State, v.Done, visits.Load(), most.Load())
	}
	// Stopped or not, the hour is taken; a restart forgets the run.
	s.ann.problem(s.ann.do("POST", s.base+"/logos/search", nil), 429, "rate_limited")
	held.Store(false)
	s.serve(s.web)
	if v := s.view(s.ann, "GET", 200); v.State != "none" {
		t.Fatalf("%+v", v.State)
	}
	visits.Store(0)
	s.view(s.ann, "POST", 202)
	if v := s.finished(s.ann); v.Done != logoSites+5 || v.Skipped != 5 || len(v.Items) != logoSites || visits.Load() != logoSites {
		t.Fatalf("done %d, skipped %d, %d items, %d visits", v.Done, v.Skipped, len(v.Items), visits.Load())
	}
}

// An import: a preview shows the logo of a payee already known, and a new payee whose name has a site
// gets its logo, with no visit.
func TestImportUsesSitesAndLogos(t *testing.T) {
	web := &asked{}
	s := newSearchWorld(t, web.visit)
	s.ann.want(s.ann.do("PUT", s.base+"/known-labels",
		`{"kind":"name","sense":"expense","label":"SBB Exemple","category_id":"`+s.categories["Transports Publics"]+`"}`), 204)
	s.view(s.ann, "POST", 202)
	got := s.finished(s.ann)
	s.ann.want(s.ann.do("POST", s.base+"/logos/search/apply", map[string]any{"apply": []string{got.Items[0].ID}, "refuse": []string{}}), 200)
	payee := s.spend(s.private, "Zorblat", "Courses")
	logo := s.ann.want(s.ann.do("PUT", s.base+"/payees/"+payee+"/logo", imageBody()), 200)["logo"]
	visits := len(web.all())

	path := s.base + "/imports"
	s.ann.want(s.ann.do("PATCH", s.base+"/accounts/"+s.private, `{"iban":"CH9300762011623852957"}`), 200)
	s.ann.want(s.ann.do("POST", path, upload("f.xml", camtFile("CH9300762011623852957", "2026-02-05", "-4.00", "t"))), 200)
	row := func(payee string) map[string]any {
		t.Helper()
		preview := s.ann.want(s.ann.do("PATCH", path+"/preview", `{"rows":[{"position":1,"choice":{"payee":"`+payee+`"}}]}`), 200)
		page := s.ann.want(s.ann.do("GET", path+"/preview/rows", nil), 200)
		if page["rows"] == nil {
			t.Fatal(preview)
		}
		return page["rows"].([]any)[0].(map[string]any)
	}
	if r := row("ZORBLAT"); r["logo"] != logo {
		t.Fatalf("%v, want %v", r, logo)
	}
	if r := row("Sbb Exemple"); r["logo"] != nil {
		t.Fatalf("a payee to come has no logo yet: %v", r)
	}
	digest := s.ann.want(s.ann.do("GET", path+"/preview", nil), 200)["digest"].(string)
	s.ann.want(s.ann.do("POST", path+"/preview/commit", `{"digest":"`+digest+`"}`), 200)
	if s.logoOf(s.ann, "sbb") == nil || len(web.all()) != visits {
		t.Fatal("the new payee lacks its logo, or a site was visited")
	}
}
