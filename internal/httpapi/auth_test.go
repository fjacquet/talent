package httpapi

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/descope/virtualwebauthn"
	"github.com/fjacquet/talent/internal/auth"
	"github.com/fjacquet/talent/internal/ledger"
	"github.com/fjacquet/talent/internal/testdb"
)

const testOrigin = "https://talent.example.org"

var rp = virtualwebauthn.RelyingParty{ID: "talent.example.org", Name: "Talent", Origin: testOrigin}

type world struct {
	t       *testing.T
	db      *testdb.DB
	svc     *auth.Service
	ledger  *ledger.Service
	h       http.Handler
	log     *strings.Builder
	mu      sync.Mutex
	now     time.Time
	clients int
}

func newWorld(t *testing.T) *world {
	t.Helper()
	// Linux counts nanoseconds and PostgreSQL keeps microseconds: without this, a limit reached exactly is missed.
	return worldOn(t, testdb.New(t), time.Now().Truncate(time.Microsecond))
}

func worldOn(t *testing.T, db *testdb.DB, now time.Time) *world {
	t.Helper()
	w := &world{t: t, db: db, now: now, log: &strings.Builder{}}
	svc, err := auth.New(w.db.Auth, testOrigin, func() time.Time {
		w.mu.Lock()
		defer w.mu.Unlock()
		return w.now
	})
	if err != nil {
		t.Fatal(err)
	}
	svc.Operator = "Alex"
	svc.Log = slog.New(slog.NewTextHandler(w.log, nil))
	w.svc = svc
	w.ledger = ledger.New(w.db.App, svc.Now)
	w.newHandler()
	return w
}

func (w *world) newHandler() {
	log := slog.New(slog.NewTextHandler(w.log, nil))
	w.h = New(Deps{find: fakeFind, visit: fakeVisit, Ledger: w.ledger, Suggest: fakeSuggest, MCP: true, Origin: testOrigin, Ping: ok, Log: log, Auth: w.svc, App: w.db.App})
}

// forget drops the counts of the rate limits, which run on the real clock: what a window gives back is
// TestLimiterForgets.
func (w *world) forget() { w.newHandler() }

// fakeSuggest stands for the AI service: no test calls a real one.
func fakeSuggest(context.Context, []string, []string) (map[int]string, error) {
	return map[int]string{0: "Food"}, nil
}

func (w *world) pass(d time.Duration) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.now = w.now.Add(d)
}

func (w *world) count(sql string, args ...any) (n int) {
	w.t.Helper()
	if err := w.db.Super.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		w.t.Fatal(err)
	}
	return n
}

// client is one browser with its authenticator.
type client struct {
	w       *world
	ip      string
	cookies map[string]*http.Cookie
	// headers go with every request.
	headers map[string]string
	key     virtualwebauthn.Authenticator
	codes   []string
	// breaks is for the one test that provokes a failure of the server.
	breaks bool
}

func (w *world) client() *client {
	w.clients++
	return &client{w: w, ip: "192.0.2." + itoa(w.clients), cookies: map[string]*http.Cookie{}, key: virtualwebauthn.NewAuthenticator()}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func (c *client) request(method, path, body string) *http.Request {
	r := httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(body))
	if body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	r.Header.Set("X-Forwarded-For", c.ip)
	r.Header.Set("User-Agent", "Mozilla/5.0 (iPhone) Version/19.0 Safari/605.1")
	for _, k := range c.cookies {
		r.AddCookie(k)
	}
	for name, value := range c.headers {
		r.Header.Set(name, value)
	}
	return r
}

func (c *client) send(r *http.Request) *httptest.ResponseRecorder {
	res := httptest.NewRecorder()
	c.w.h.ServeHTTP(res, r)
	if !c.breaks {
		checkContract(c.w.t, r, res)
	}
	for _, k := range res.Result().Cookies() {
		if k.MaxAge < 0 {
			delete(c.cookies, k.Name)
		} else {
			c.cookies[k.Name] = k
		}
	}
	return res
}

func (c *client) do(method, path string, body any) *httptest.ResponseRecorder {
	s := ""
	switch b := body.(type) {
	case nil:
	case string:
		s = b
	default:
		j, err := json.Marshal(b)
		if err != nil {
			c.w.t.Fatal(err)
		}
		s = string(j)
	}
	return c.send(c.request(method, path, s))
}

// want fails unless res has the status, and returns its decoded body.
func (c *client) want(res *httptest.ResponseRecorder, status int) map[string]any {
	c.w.t.Helper()
	if res.Code != status {
		c.w.t.Fatalf("status = %d %s, want %d\n%s", res.Code, res.Body, status, c.w.log)
	}
	var m map[string]any
	if res.Body.Len() > 0 {
		if err := json.Unmarshal(res.Body.Bytes(), &m); err != nil {
			c.w.t.Fatal(err)
		}
	}
	return m
}

func (c *client) problem(res *httptest.ResponseRecorder, status int, code string) {
	c.w.t.Helper()
	assertProblem(c.w.t, res, status, code)
}

// attest answers registration options and returns the body of the finish step.
// The key is kept by the authenticator, as a passkey is.
func (c *client) attest(options *httptest.ResponseRecorder) string {
	c.w.t.Helper()
	c.want(options, 200)
	o, err := virtualwebauthn.ParseAttestationOptions(options.Body.String())
	if err != nil {
		c.w.t.Fatal(err)
	}
	cred := virtualwebauthn.NewCredential(virtualwebauthn.KeyTypeEC2)
	response := virtualwebauthn.CreateAttestationResponse(rp, c.key, cred, *o)
	c.key.Options.UserHandle = []byte(o.UserID)
	c.key.AddCredential(cred)
	return `{"credential":` + response + `}`
}

// assert answers login options with the last key and returns the body of the finish step.
func (c *client) assert(options *httptest.ResponseRecorder) string {
	c.w.t.Helper()
	c.want(options, 200)
	o, err := virtualwebauthn.ParseAssertionOptions(options.Body.String())
	if err != nil {
		c.w.t.Fatal(err)
	}
	return `{"credential":` + virtualwebauthn.CreateAssertionResponse(rp, c.key, c.key.Credentials[len(c.key.Credentials)-1], *o) + `}`
}

func tokenOf(url string) string { _, t, _ := strings.Cut(url, "#"); return t }

func (w *world) spaceInvitation() string {
	w.t.Helper()
	url, err := w.svc.InviteSpace(context.Background())
	if err != nil {
		w.t.Fatal(err)
	}
	return tokenOf(url)
}

func acceptBody(token, name string) map[string]string {
	return map[string]string{"token": token, "name": name, "space_name": name + "'s home", "timezone": "Europe/Zurich"}
}

func (c *client) begin(body map[string]string) string {
	c.w.t.Helper()
	return c.attest(c.do("POST", "/invitations/accept/begin", body))
}

func (c *client) finish(body string) *httptest.ResponseRecorder {
	return c.do("POST", "/invitations/accept/finish", body)
}

func (c *client) keepCodes(m map[string]any) {
	c.codes = nil
	for _, code := range m["recovery_codes"].([]any) {
		c.codes = append(c.codes, code.(string))
	}
}

func (c *client) accept(body map[string]string) {
	c.w.t.Helper()
	c.keepCodes(c.want(c.finish(c.begin(body)), 201))
}

// founder is a new client who owns a new space.
func (w *world) founder(name string) (*client, string) {
	w.t.Helper()
	c := w.client()
	c.accept(acceptBody(w.spaceInvitation(), name))
	return c, c.spaces()[0]
}

func (c *client) spaces() (ids []string) {
	c.w.t.Helper()
	for _, s := range c.want(c.do("GET", "/me", nil), 200)["spaces"].([]any) {
		ids = append(ids, s.(map[string]any)["id"].(string))
	}
	return ids
}

func (c *client) invite(space string) string {
	c.w.t.Helper()
	return tokenOf(c.want(c.do("POST", "/spaces/"+space+"/invitations", nil), 201)["url"].(string))
}

func (c *client) login() *httptest.ResponseRecorder {
	c.w.t.Helper()
	return c.do("POST", "/auth/login/finish", c.assert(c.do("POST", "/auth/login/begin", nil)))
}

func (c *client) sessions() []any {
	c.w.t.Helper()
	return c.want(c.do("GET", "/me/sessions", nil), 200)["sessions"].([]any)
}

func TestInvitationSingleUse(t *testing.T) {
	w := newWorld(t)
	token := w.spaceInvitation()
	first, second, late := w.client(), w.client(), w.client()
	pending := second.begin(acceptBody(token, "Bob"))
	first.accept(acceptBody(token, "Ann"))
	second.problem(second.finish(pending), 410, "invitation_unusable")
	late.problem(late.do("POST", "/invitations/accept/begin", acceptBody(token, "Cy")), 410, "invitation_unusable")
	late.problem(late.do("POST", "/invitations/inspect", map[string]string{"token": token}), 410, "invitation_unusable")
}

func TestInvitationExpired(t *testing.T) {
	w := newWorld(t)
	used, expired := w.spaceInvitation(), w.spaceInvitation()
	w.client().accept(acceptBody(used, "Ann"))
	c := w.client()
	pending := c.begin(acceptBody(expired, "Bob"))
	w.pass(48*time.Hour + time.Second)
	// The ceremony is long gone too: a fresh one cannot be started.
	c.problem(c.finish(pending), 401, "ceremony_failed")
	answers := []string{}
	for _, token := range []string{used, expired, "unknown"} {
		res := c.do("POST", "/invitations/accept/begin", acceptBody(token, "Bob"))
		c.problem(res, 410, "invitation_unusable")
		answers = append(answers, res.Body.String())
	}
	if len(slices.Compact(answers)) != 1 {
		t.Fatalf("used, expired and unknown differ: %q", answers)
	}
}

// The invitation expires while the ceremony is still alive.
func TestInvitationExpiresDuringCeremony(t *testing.T) {
	w := newWorld(t)
	token := w.spaceInvitation()
	w.pass(48*time.Hour - time.Minute)
	c := w.client()
	pending := c.begin(acceptBody(token, "Ann"))
	w.pass(2 * time.Minute)
	c.problem(c.finish(pending), 410, "invitation_unusable")
	if n := w.count("SELECT count(*) FROM talent.app_user"); n != 0 {
		t.Fatalf("%d users", n)
	}
}

func TestInvitationConcurrentAccept(t *testing.T) {
	w := newWorld(t)
	token := w.spaceInvitation()
	a, b := w.client(), w.client()
	bodies := []string{a.begin(acceptBody(token, "Ann")), b.begin(acceptBody(token, "Bob"))}
	codes := make([]int, 2)
	var wg sync.WaitGroup
	for i, c := range []*client{a, b} {
		r := c.request("POST", "/invitations/accept/finish", bodies[i])
		wg.Go(func() {
			res := httptest.NewRecorder()
			w.h.ServeHTTP(res, r)
			codes[i] = res.Code
		})
	}
	wg.Wait()
	slices.Sort(codes)
	if !slices.Equal(codes, []int{201, 410}) {
		t.Fatalf("statuses = %v", codes)
	}
	if n := w.count("SELECT count(*) FROM talent.app_user"); n != 1 {
		t.Fatalf("%d users", n)
	}
}

func TestInspectAnnouncesTheHost(t *testing.T) {
	w := newWorld(t)
	token := w.spaceInvitation()
	c := w.client()
	for range 2 { // inspecting does not consume
		m := c.want(c.do("POST", "/invitations/inspect", map[string]string{"token": token}), 200)
		if m["kind"] != "space" || m["operator"] != "Alex" || m["space_name"] != nil {
			t.Fatalf("inspect = %v", m)
		}
	}
	ann, space := w.founder("Ann")
	m := c.want(c.do("POST", "/invitations/inspect", map[string]string{"token": ann.invite(space)}), 200)
	if m["kind"] != "member" || m["space_name"] != "Ann's home" {
		t.Fatalf("inspect = %v", m)
	}
}

func TestAcceptCreatesSpaceAdmin(t *testing.T) {
	w := newWorld(t)
	c, space := w.founder("Ann")
	if w.count("SELECT count(*) FROM talent.space") != 1 || w.count("SELECT count(*) FROM talent.membership WHERE role = 'admin'") != 1 ||
		w.count("SELECT count(*) FROM talent.membership") != 1 {
		t.Fatal("want one space with one admin")
	}
	if len(c.codes) != 10 || len(slices.Compact(slices.Sorted(slices.Values(c.codes)))) != 10 || w.count("SELECT count(*) FROM talent.recovery_code") != 10 {
		t.Fatalf("codes = %v", c.codes)
	}
	for _, code := range c.codes {
		// Four groups of four symbols of five bits: 80 bits.
		if len(code) != 19 || strings.ContainsAny(code, "ILOU") || strings.Count(code, "-") != 3 {
			t.Fatalf("code %q", code)
		}
		if w.count("SELECT count(*) FROM talent.recovery_code WHERE hash = convert_to($1, 'UTF8')", strings.ReplaceAll(code, "-", "")) != 0 {
			t.Fatal("a code is stored in clear")
		}
		if strings.Contains(w.log.String(), code) || strings.Contains(w.log.String(), "Ann") {
			t.Fatal("a code or a name is in the log")
		}
	}
	m := c.want(c.do("GET", "/spaces/"+space, nil), 200)
	if m["name"] != "Ann's home" || m["role"] != "admin" {
		t.Fatalf("space = %v", m)
	}
}

func TestOtherFamilySeesNothing(t *testing.T) {
	w := newWorld(t)
	ann, space := w.founder("Ann")
	cleo, _ := w.founder("Cleo")
	nobody := w.client()
	for _, path := range []string{space, "not-a-uuid", "00000000-0000-0000-0000-000000000000"} {
		cleo.problem(cleo.do("GET", "/spaces/"+path, nil), 404, "not_found")
		cleo.problem(cleo.do("POST", "/spaces/"+path+"/invitations", nil), 404, "not_found")
		nobody.problem(nobody.do("GET", "/spaces/"+path, nil), 401, "unauthenticated")
	}
	id := ann.sessions()[0].(map[string]any)["id"].(string)
	cleo.problem(cleo.do("DELETE", "/me/sessions/"+id, nil), 404, "not_found")
	cleo.problem(cleo.do("DELETE", "/me/sessions/not-a-uuid", nil), 404, "not_found")
	ann.want(ann.do("GET", "/me", nil), 200)
	if spaces := cleo.spaces(); slices.Contains(spaces, space) {
		t.Fatal("Cleo sees Ann's space")
	}
}

func TestMemberInvitation(t *testing.T) {
	w := newWorld(t)
	ann, space := w.founder("Ann")
	ben := w.client()
	ben.accept(map[string]string{"token": ann.invite(space), "name": "Ben"})
	if got := ben.spaces(); !slices.Equal(got, []string{space}) {
		t.Fatalf("spaces = %v", got)
	}
	if m := ben.want(ben.do("GET", "/spaces/"+space, nil), 200); m["role"] != "member" {
		t.Fatalf("role = %v", m["role"])
	}
	ben.problem(ben.do("POST", "/spaces/"+space+"/invitations", nil), 403, "admin_required")
}

// An invitation dies with the administrator's right to give it.
func TestInvitationOfAFormerAdmin(t *testing.T) {
	w := newWorld(t)
	ann, space := w.founder("Ann")
	token := ann.invite(space)
	// Another administrator takes over: a space keeps one.
	for _, sql := range []string{
		"INSERT INTO talent.app_user (id, name) VALUES ('018f0000-0000-7000-8000-000000000001', 'Zed')",
		"INSERT INTO talent.membership (space_id, user_id, role) SELECT space_id, '018f0000-0000-7000-8000-000000000001', 'admin' FROM talent.membership",
		"UPDATE talent.membership SET role = 'member' WHERE user_id <> '018f0000-0000-7000-8000-000000000001'",
	} {
		if _, err := w.db.Super.Exec(context.Background(), sql); err != nil {
			t.Fatal(err)
		}
	}
	c := w.client()
	c.problem(c.do("POST", "/invitations/accept/begin", map[string]string{"token": token, "name": "Ben"}), 410, "invitation_unusable")
}

func TestCreateASecondSpace(t *testing.T) {
	w := newWorld(t)
	ann, first := w.founder("Ann")
	cleo, _ := w.founder("Cleo")
	chalet := map[string]string{"name": " Chalet ", "timezone": "UTC", "language": "de"}
	second := ann.want(ann.do("POST", "/spaces", chalet), 201)["space_id"].(string)
	if got := ann.spaces(); len(got) != 2 || !slices.Contains(got, first) || !slices.Contains(got, second) {
		t.Fatalf("spaces = %v", got)
	}
	if n := w.count("SELECT count(*) FROM talent.membership WHERE space_id = $1 AND role = 'admin'", second); n != 1 {
		t.Fatalf("%d administrators", n)
	}
	if n := w.count("SELECT count(*) FROM talent.category WHERE space_id = $1 AND name = 'Lebensmittel'", second); n != 1 {
		t.Fatalf("starting categories in German: %d", n)
	}
	cleo.problem(cleo.do("GET", "/spaces/"+second, nil), 404, "not_found")
	ann.problem(ann.do("POST", "/spaces", map[string]string{"name": " ", "timezone": "UTC"}), 400, "invalid_request")

	w.pass(time.Hour)
	ann.problem(ann.do("POST", "/spaces", chalet), 403, "reauth_required")
}

func TestJoinWithExistingAccount(t *testing.T) {
	w := newWorld(t)
	ann, space := w.founder("Ann")
	cleo, own := w.founder("Cleo")

	token := ann.invite(space)
	ann.problem(ann.do("POST", "/invitations/join", map[string]string{"token": token}), 409, "already_member")
	// A link that has been answered is spent: it would bring the person back after a removal.
	ann.problem(ann.do("POST", "/invitations/join", map[string]string{"token": token}), 410, "invitation_unusable")
	token = ann.invite(space)
	m := cleo.want(cleo.do("POST", "/invitations/join", map[string]string{"token": token}), 200)
	if m["space_id"] != space {
		t.Fatalf("join = %v", m)
	}
	cleo.problem(cleo.do("POST", "/invitations/join", map[string]string{"token": token}), 410, "invitation_unusable")
	if got := cleo.spaces(); len(got) != 2 || !slices.Contains(got, own) || !slices.Contains(got, space) {
		t.Fatalf("spaces = %v", got)
	}

	second := w.spaceInvitation()
	cleo.problem(cleo.do("POST", "/invitations/join", map[string]string{"token": second}), 400, "invalid_request")
	cleo.want(cleo.do("POST", "/invitations/join", map[string]string{"token": second, "space_name": "Chalet", "timezone": "UTC"}), 200)
	if len(cleo.spaces()) != 3 || w.count("SELECT count(*) FROM talent.app_user") != 2 || w.count("SELECT count(*) FROM talent.credential") != 2 {
		t.Fatal("joining must add a space, neither a user nor a key")
	}
	nobody := w.client()
	nobody.problem(nobody.do("POST", "/invitations/join", map[string]string{"token": ann.invite(space)}), 401, "unauthenticated")
}

func TestLoginRoundTrip(t *testing.T) {
	w := newWorld(t)
	c, _ := w.founder("Ann")
	clear(c.cookies)
	c.problem(c.do("GET", "/me", nil), 401, "unauthenticated")
	c.want(c.login(), 204)
	m := c.want(c.do("GET", "/me", nil), 200)
	if m["name"] != "Ann" || m["recovery_codes_left"] != float64(10) || m["passkey_required"] != false {
		t.Fatalf("me = %v", m)
	}
}

func TestLoginUnknownCredential(t *testing.T) {
	w := newWorld(t)
	c, _ := w.founder("Ann")

	stranger := w.client()
	stranger.key.Options.UserHandle = c.key.Options.UserHandle
	stranger.key.AddCredential(virtualwebauthn.NewCredential(virtualwebauthn.KeyTypeEC2))
	unknown := stranger.login()
	stranger.problem(unknown, 401, "login_failed")

	forger := w.client()
	forger.key.Options.UserHandle = c.key.Options.UserHandle
	forged := virtualwebauthn.NewCredential(virtualwebauthn.KeyTypeEC2)
	forged.ID = c.key.Credentials[0].ID
	forger.key.AddCredential(forged)
	bad := forger.login()
	forger.problem(bad, 401, "login_failed")

	if unknown.Body.String() != bad.Body.String() {
		t.Fatalf("%q differs from %q", unknown.Body, bad.Body)
	}
}

// The key of one person with the user handle of another is not a login.
func TestLoginWrongUserHandle(t *testing.T) {
	w := newWorld(t)
	ann, _ := w.founder("Ann")
	ben, _ := w.founder("Ben")
	ben.key.Options.UserHandle = ann.key.Options.UserHandle
	ben.problem(ben.login(), 401, "login_failed")
}

func TestUserVerificationRequired(t *testing.T) {
	w := newWorld(t)
	c, _ := w.founder("Ann")
	c.key.Options.UserNotVerified = true
	c.problem(c.login(), 401, "login_failed")

	lazy := w.client()
	lazy.key.Options.UserNotVerified = true
	lazy.problem(lazy.finish(lazy.begin(acceptBody(w.spaceInvitation(), "Bob"))), 401, "ceremony_failed")
}

func TestCeremonySingleUse(t *testing.T) {
	w := newWorld(t)
	c, _ := w.founder("Ann")

	options := c.do("POST", "/auth/login/begin", nil)
	ceremony := c.cookies[ceremonyCookie]
	body := c.assert(options)
	c.want(c.do("POST", "/auth/login/finish", body), 204)
	c.cookies[ceremonyCookie] = ceremony
	c.problem(c.do("POST", "/auth/login/finish", body), 401, "login_failed")

	// A login ceremony does not finish a reauthentication, and is still good for the login.
	body = c.assert(c.do("POST", "/auth/login/begin", nil))
	ceremony = c.cookies[ceremonyCookie]
	c.problem(c.do("POST", "/auth/reauth/finish", body), 401, "login_failed")
	c.cookies[ceremonyCookie] = ceremony
	c.want(c.do("POST", "/auth/login/finish", body), 204)

	// Five minutes.
	body = c.assert(c.do("POST", "/auth/login/begin", nil))
	w.pass(5*time.Minute + time.Second)
	c.problem(c.do("POST", "/auth/login/finish", body), 401, "login_failed")
}

func TestSessionCookie(t *testing.T) {
	w := newWorld(t)
	c, _ := w.founder("Ann")
	res := c.login()
	var k *http.Cookie
	for _, got := range res.Result().Cookies() {
		if got.Name == "__Host-talent" {
			k = got
		}
	}
	if k == nil || !k.HttpOnly || !k.Secure || k.SameSite != http.SameSiteLaxMode || k.Path != "/" || k.Domain != "" || k.MaxAge != 30*24*3600 {
		t.Fatalf("cookie = %+v", k)
	}
	if res.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("answers with secrets must not be cached")
	}
}

// What the base holds opens nothing: only the hash of a session token is in it.
func TestSessionTokenIsStoredHashed(t *testing.T) {
	w := newWorld(t)
	c, _ := w.founder("Ann")
	token := c.cookies["__Host-talent"].Value
	if n := w.count("SELECT count(*) FROM talent.session WHERE token_hash = sha256(convert_to($1, 'UTF8'))", token); n != 1 {
		t.Fatalf("%d sessions under the hash of the cookie", n)
	}
	if n := w.count("SELECT count(*) FROM talent.session s WHERE strpos(s::text, $1) > 0", token); n != 0 {
		t.Fatal("the token itself is stored")
	}
}

func TestSessionRenewedAtMostHourly(t *testing.T) {
	w := newWorld(t)
	c, _ := w.founder("Ann")
	w.pass(59 * time.Minute)
	res := c.do("GET", "/me", nil)
	c.want(res, 200)
	if len(res.Result().Cookies()) != 0 {
		t.Fatal("renewed too early")
	}
	// 20 days of silence twice: only the use in between keeps the session alive.
	for range 2 {
		w.pass(20 * 24 * time.Hour)
		res = c.do("GET", "/me", nil)
		c.want(res, 200)
		if len(res.Result().Cookies()) != 1 {
			t.Fatal("the cookie is not renewed")
		}
	}
	w.pass(30*24*time.Hour + time.Second)
	c.problem(c.do("GET", "/me", nil), 401, "unauthenticated")
}

func TestSessionRevoked(t *testing.T) {
	w := newWorld(t)
	phone, _ := w.founder("Ann")
	laptop := w.client()
	laptop.key = phone.key
	laptop.want(laptop.login(), 204)

	list := phone.sessions()
	if len(list) != 2 {
		t.Fatalf("sessions = %v", list)
	}
	for _, s := range list {
		m := s.(map[string]any)
		if m["device"] != "Safari · iPhone" || m["created_at"] == nil || m["last_used_at"] == nil {
			t.Fatalf("session = %v", m)
		}
		if m["current"] == false {
			phone.want(phone.do("DELETE", "/me/sessions/"+m["id"].(string), nil), 204)
		}
	}
	laptop.problem(laptop.do("GET", "/me", nil), 401, "unauthenticated")
	phone.want(phone.do("GET", "/me", nil), 200)

	old := phone.cookies["__Host-talent"]
	phone.want(phone.do("POST", "/auth/logout", nil), 204)
	if len(phone.cookies) != 0 {
		t.Fatalf("cookies left: %v", phone.cookies)
	}
	phone.cookies["__Host-talent"] = old
	phone.problem(phone.do("GET", "/me", nil), 401, "unauthenticated")
}

func TestRecoveryCodeSingleUse(t *testing.T) {
	w := newWorld(t)
	c, _ := w.founder("Ann")
	clear(c.cookies)
	// Case and separators do not count.
	typed := strings.ToLower(strings.ReplaceAll(c.codes[0], "-", " "))
	c.want(c.do("POST", "/auth/recovery", map[string]string{"code": typed}), 204)
	clear(c.cookies)
	used := c.do("POST", "/auth/recovery", map[string]string{"code": c.codes[0]})
	c.problem(used, 401, "login_failed")
	c.problem(c.do("POST", "/auth/recovery", map[string]string{"code": ""}), 401, "login_failed")
}

func TestRecoverySessionIsLimited(t *testing.T) {
	w := newWorld(t)
	c, space := w.founder("Ann")
	clear(c.cookies)
	c.want(c.do("POST", "/auth/recovery", map[string]string{"code": c.codes[0]}), 204)

	m := c.want(c.do("GET", "/me", nil), 200)
	if m["passkey_required"] != true || m["recovery_codes_left"] != float64(9) {
		t.Fatalf("me = %v", m)
	}
	for _, r := range [][2]string{
		{"GET", "/spaces/" + space}, {"POST", "/spaces/" + space + "/invitations"}, {"GET", "/me/sessions"},
		{"DELETE", "/me/sessions/" + space}, {"POST", "/me/recovery-codes"}, {"POST", "/invitations/join"},
		{"POST", "/auth/reauth/begin"}, {"POST", "/auth/reauth/finish"},
	} {
		c.problem(c.do(r[0], r[1], nil), 403, "passkey_required")
	}

	c.want(c.do("POST", "/me/credentials/finish", c.attest(c.do("POST", "/me/credentials/begin", nil))), 204)
	c.want(c.do("GET", "/spaces/"+space, nil), 200)
	clear(c.cookies)
	c.want(c.login(), 204)
}

func TestSecondKey(t *testing.T) {
	w := newWorld(t)
	c, _ := w.founder("Ann")
	first := c.key.Credentials[0]
	options := c.do("POST", "/me/credentials/begin", nil)
	o, err := virtualwebauthn.ParseAttestationOptions(options.Body.String())
	if err != nil || len(o.ExcludeCredentials) != 1 || !first.IsExcludedForAttestation(*o) {
		t.Fatalf("known keys are not excluded: %v %v", err, o)
	}
	c.want(c.do("POST", "/me/credentials/finish", c.attest(options)), 204)
	clear(c.cookies)
	c.want(c.login(), 204)
}

func TestReauthWindow(t *testing.T) {
	w := newWorld(t)
	c, space := w.founder("Ann")
	w.pass(10 * time.Minute)
	c.invite(space)
	w.pass(time.Second)
	for _, path := range []string{"/spaces/" + space + "/invitations", "/me/recovery-codes", "/me/credentials/begin", "/me/credentials/finish"} {
		c.problem(c.do("POST", path, nil), 403, "reauth_required")
	}
	c.want(c.do("POST", "/auth/reauth/finish", c.assert(c.do("POST", "/auth/reauth/begin", nil))), 204)
	c.invite(space)
}

// Someone else's key does not refresh one's verification.
func TestReauthNeedsOwnKey(t *testing.T) {
	w := newWorld(t)
	ann, space := w.founder("Ann")
	ben, _ := w.founder("Ben")
	w.pass(11 * time.Minute)
	options := ann.do("POST", "/auth/reauth/begin", nil)
	ann.key = ben.key
	ann.problem(ann.do("POST", "/auth/reauth/finish", ann.assert(options)), 401, "login_failed")
	ann.problem(ann.do("POST", "/spaces/"+space+"/invitations", nil), 403, "reauth_required")
}

func TestRegenerateRecoveryCodes(t *testing.T) {
	w := newWorld(t)
	c, _ := w.founder("Ann")
	old := c.codes[0]
	c.keepCodes(c.want(c.do("POST", "/me/recovery-codes", nil), 200))
	if len(c.codes) != 10 || w.count("SELECT count(*) FROM talent.recovery_code") != 10 {
		t.Fatalf("codes = %v", c.codes)
	}
	clear(c.cookies)
	c.problem(c.do("POST", "/auth/recovery", map[string]string{"code": old}), 401, "login_failed")
	c.want(c.do("POST", "/auth/recovery", map[string]string{"code": c.codes[9]}), 204)
}

func TestRecoveryLink(t *testing.T) {
	w := newWorld(t)
	c, space := w.founder("Ann")
	ben := w.client()
	ben.accept(map[string]string{"token": c.invite(space), "name": "Ben"})
	pendingByAnn := c.invite(space)
	var id string
	if err := w.db.Super.QueryRow(context.Background(), "SELECT id::text FROM talent.app_user WHERE name = 'Ann'").Scan(&id); err != nil {
		t.Fatal(err)
	}
	link := func() string {
		url, err := w.svc.InviteRecovery(context.Background(), uuidOf(t, id))
		if err != nil {
			t.Fatal(err)
		}
		return tokenOf(url)
	}
	older, newer := link(), link()

	thief := w.client()
	thief.problem(thief.do("POST", "/invitations/accept/begin", map[string]string{"token": older}), 410, "invitation_unusable")
	ben.problem(ben.do("POST", "/invitations/join", map[string]string{"token": newer}), 410, "invitation_unusable")

	stolen := w.client()
	stolen.key, stolen.cookies = c.key, map[string]*http.Cookie{"__Host-talent": c.cookies["__Host-talent"]}
	fresh := w.client()
	old := c.codes[0]
	fresh.accept(map[string]string{"token": newer})

	m := fresh.want(fresh.do("GET", "/me", nil), 200)
	if m["name"] != "Ann" || m["recovery_codes_left"] != float64(10) || len(fresh.codes) != 10 {
		t.Fatalf("me = %v", m)
	}
	stolen.problem(stolen.do("GET", "/me", nil), 401, "unauthenticated")
	clear(stolen.cookies)
	stolen.problem(stolen.login(), 401, "login_failed")
	stolen.problem(stolen.do("POST", "/auth/recovery", map[string]string{"code": old}), 401, "login_failed")
	thief.problem(thief.do("POST", "/invitations/accept/begin", map[string]string{"token": pendingByAnn, "name": "Eve"}), 410, "invitation_unusable")
	ben.want(ben.do("GET", "/me", nil), 200)
}

func TestLoginRateLimit(t *testing.T) {
	w := newWorld(t)
	try := func(forwarded, peer string) int {
		r := httptest.NewRequest("POST", "/api/v1/auth/recovery", strings.NewReader(`{"code":"x"}`))
		r.Header.Set("Content-Type", "application/json")
		if forwarded != "" {
			r.Header.Set("X-Forwarded-For", forwarded)
		}
		if peer != "" {
			r.RemoteAddr = peer
		}
		res := httptest.NewRecorder()
		w.h.ServeHTTP(res, r)
		return res.Code
	}
	spend := func(forwarded func(int) string, peer string) {
		t.Helper()
		for i := range 20 {
			if code := try(forwarded(i), peer); code != 401 {
				t.Fatalf("attempt %d: %d", i+1, code)
			}
		}
	}
	// The elements before the last one are the client's to invent.
	spend(func(i int) string { return "198.51.100." + itoa(i) + ", 203.0.113.7" }, "")
	if code := try("192.0.2.200, 203.0.113.7", ""); code != 429 {
		t.Fatalf("21st attempt: %d", code)
	}
	if code := try("203.0.113.8", ""); code != 401 {
		t.Fatalf("another address: %d", code)
	}
	// One IPv6 /64 is one client.
	spend(func(i int) string { return "2001:db8:1:2::" + itoa(i+1) }, "")
	if a, b := try("2001:db8:1:2:ffff::1", ""), try("2001:db8:1:3::1", ""); a != 429 || b != 401 {
		t.Fatalf("same /64 %d, next /64 %d", a, b)
	}
	spend(func(int) string { return "" }, "203.0.113.9:5000")
	if code := try("", "203.0.113.9:6000"); code != 429 {
		t.Fatalf("peer address: %d", code)
	}
	w.forget()

	c := w.client()
	for _, path := range []string{"/invitations/inspect", "/invitations/accept/begin", "/invitations/accept/finish", "/auth/login/begin", "/auth/login/finish"} {
		c.ip = "203.0.113.50"
		for range 20 {
			c.do("POST", path, `{}`)
		}
		c.problem(c.do("POST", path, `{}`), 429, "rate_limited")
		w.forget()
	}
}

func TestRequestBodies(t *testing.T) {
	w := newWorld(t)
	c := w.client()
	for _, tc := range []struct {
		contentType, body, code string
		status                  int
	}{
		{"text/plain", `{"code":"x"}`, "unsupported_media_type", 415},
		{"", `{"code":"x"}`, "unsupported_media_type", 415},
		{"application/json", `{"code":"x","extra":1}`, "invalid_request", 400},
		{"application/json", `{"Code":"x"}`, "invalid_request", 400},
		{"application/json", `{"code":"x","code":"y"}`, "invalid_request", 400},
		{"application/json", `{"code":"x"}{}`, "invalid_request", 400},
		{"application/json", ``, "invalid_request", 400},
		{"application/json", `{"code":"` + strings.Repeat("x", 1<<20) + `"}`, "too_large", 413},
	} {
		r := httptest.NewRequest("POST", "/api/v1/auth/recovery", strings.NewReader(tc.body))
		if tc.contentType != "" {
			r.Header.Set("Content-Type", tc.contentType)
		}
		c.problem(c.send(r), tc.status, tc.code)
	}
	token := w.spaceInvitation()
	for field, body := range map[string]map[string]string{
		"name":       {"token": token, "name": " ", "space_name": "Home", "timezone": "UTC"},
		"space_name": {"token": token, "name": "Ann", "space_name": "a\x00b", "timezone": "UTC"},
		"timezone":   {"token": token, "name": "Ann", "space_name": "Home", "timezone": "Mars/Olympus"},
	} {
		m := c.want(c.do("POST", "/invitations/accept/begin", body), 400)
		if m["field"] != field {
			t.Errorf("%s: %v", field, m)
		}
	}
}

func TestInternalErrorsStayInTheLog(t *testing.T) {
	w := newWorld(t)
	w.db.Auth.Close()
	c := w.client()
	c.breaks = true
	res := c.do("POST", "/auth/login/begin", nil)
	c.problem(res, 500, "internal")
	if !strings.Contains(w.log.String(), "closed pool") || strings.Contains(res.Body.String(), "closed pool") {
		t.Fatalf("answer %s, log %s", res.Body, w.log)
	}
}

func uuidOf(t *testing.T, s string) uuid.UUID {
	t.Helper()
	id, err := uuid.Parse(s)
	if err != nil {
		t.Fatal(err)
	}
	return id
}
