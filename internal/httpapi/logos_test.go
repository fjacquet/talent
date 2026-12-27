package httpapi

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"io"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
	"uuid"

	"github.com/fjacquet/talent/internal/logo"
)

// picture is an invented image, as a member sends it.
func picture() string {
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 8, 8))); err != nil {
		panic(err)
	}
	return base64.StdEncoding.EncodeToString(b.Bytes())
}

func imageBody() string { return `{"image":"` + picture() + `"}` }

// fakeFind stands for the web: no test reaches it. A site that starts with "found" has a logo.
func fakeFind(_ context.Context, site string) ([]byte, error) {
	switch {
	case strings.HasPrefix(site, "found"):
		b, err := base64.StdEncoding.DecodeString(picture())
		return b, err
	case strings.HasPrefix(site, "broken"):
		return nil, errors.New("dial tcp 10.0.0.1:443: refused")
	}
	return nil, logo.ErrNotFound
}

// logoWorld has a founder with one account, and its path.
func logoWorld(t *testing.T) (w *world, ann *client, space, account string) {
	t.Helper()
	w = newWorld(t)
	ann, space = w.founder("Ann")
	account = ann.want(ann.do("POST", "/spaces/"+space+"/accounts", `{"name":"A","type":"current","currency":"CHF",
		"opening_balance":{"amount":"0","currency":"CHF"},"opening_date":"2026-01-01"}`), 201)["id"].(string)
	return w, ann, space, account
}

func (w *world) accountOf(c *client, space string) map[string]any {
	w.t.Helper()
	return c.want(c.do("GET", "/spaces/"+space+"/accounts", nil), 200)["accounts"].([]any)[0].(map[string]any)
}

func TestAccountLogo(t *testing.T) {
	w, ann, space, account := logoWorld(t)
	base := "/spaces/" + space
	path := base + "/accounts/" + account + "/logo"

	ann.want(ann.do("DELETE", path, nil), 204)
	got := ann.want(ann.do("PUT", path, `{"site":" Found.Example.ORG "}`), 200)
	id := got["logo"].(string)
	if got["site"] != "found.example.org" {
		t.Fatalf("got %v", got)
	}
	if a := w.accountOf(ann, space); a["logo"] != id || a["logo_site"] != "found.example.org" {
		t.Fatalf("account = %v", a)
	}
	res := ann.do("GET", base+"/logos/"+id, nil)
	h := res.Header()
	if res.Code != 200 || h.Get("Content-Type") != "image/png" || h.Get("Cache-Control") != "private, max-age=31536000, immutable" {
		t.Fatalf("%d %v", res.Code, h)
	}
	if _, err := png.Decode(res.Body); err != nil {
		t.Fatal(err)
	}

	// Replaced: a new id, the old one is gone, and an uploaded image has no site.
	before := w.count("SELECT count(*) FROM talent.change_log")
	seq := w.count("SELECT last_seq::int FROM talent.space WHERE id = $1", space)
	got = ann.want(ann.do("PUT", path, imageBody()), 200)
	if got["logo"] == id || got["site"] != nil {
		t.Fatalf("got %v", got)
	}
	ann.problem(ann.do("GET", base+"/logos/"+id, nil), 404, "not_found")
	if a := w.accountOf(ann, space); a["logo"] != got["logo"] || a["logo_site"] != nil {
		t.Fatalf("account = %v", a)
	}
	ann.want(ann.do("DELETE", path, nil), 204)
	if a := w.accountOf(ann, space); a["logo"] != nil {
		t.Fatalf("account = %v", a)
	}
	if w.count("SELECT count(*) FROM talent.change_log") != before ||
		w.count("SELECT last_seq::int FROM talent.space WHERE id = $1", space) != seq {
		t.Fatal("a logo left a trace in the history or took a number")
	}
}

func TestDeletingAnAccountDeletesItsLogo(t *testing.T) {
	w, ann, space, account := logoWorld(t)
	ann.want(ann.do("PUT", "/spaces/"+space+"/accounts/"+account+"/logo", imageBody()), 200)
	ann.want(ann.do("DELETE", "/spaces/"+space+"/accounts/"+account, nil), 204)
	if n := w.count("SELECT count(*) FROM talent.logo"); n != 0 {
		t.Fatalf("%d logos left", n)
	}
}

func TestSameAnswerForEveryLogoFailure(t *testing.T) {
	w, ann, space, account := logoWorld(t)
	path := "/spaces/" + space + "/accounts/" + account + "/logo"
	first := ann.do("PUT", path, `{"site":"missing.example.org"}`)
	ann.problem(first, 422, "logo_not_found")
	// Whatever the finder says, the answer is the same.
	second := ann.do("PUT", path, `{"site":"broken.example.org"}`)
	if second.Code != first.Code || second.Body.String() != first.Body.String() {
		t.Fatalf("%d %s, %d %s", first.Code, first.Body, second.Code, second.Body)
	}
	if log := w.log.String(); strings.Contains(log, "example.org") || strings.Contains(log, "10.0.0.1") {
		t.Fatalf("the log says where: %s", log)
	}
}

func TestLogoRequests(t *testing.T) {
	w, ann, space, account := logoWorld(t)
	path := "/spaces/" + space + "/accounts/" + account + "/logo"
	ann.problem(ann.do("PUT", path, `{}`), 400, "invalid_request")
	ann.problem(ann.do("PUT", path, `{"site":"found.example.org","image":"`+picture()+`"}`), 400, "invalid_request")
	ann.problem(ann.do("PUT", path, `{"image":"not base64"}`), 400, "invalid_request")
	for _, site := range []string{"", "127.0.0.1", "localhost", "db.internal", "https://found.example.org"} {
		ann.problem(ann.do("PUT", path, map[string]string{"site": site}), 422, "site_invalid")
	}
	ann.problem(ann.do("PUT", path, `{"image":""}`), 422, "image_invalid")
	ann.problem(ann.do("PUT", path, `{"image":"aGVsbG8="}`), 422, "image_invalid")
	// The route takes 700 KB and no more.
	ann.problem(ann.do("PUT", path, `{"image":"`+strings.Repeat("A", 690<<10)+`"}`), 422, "image_invalid")
	ann.problem(ann.do("PUT", path, `{"image":"`+strings.Repeat("A", 700<<10)+`"}`), 413, "too_large")

	// Twenty searches an hour and per person; refused names and images are not searches.
	for i := range searches {
		if res := ann.do("PUT", path, `{"site":"found.example.org"}`); res.Code != 200 {
			t.Fatalf("search %d: %d %s", i, res.Code, res.Body)
		}
	}
	ann.problem(ann.do("PUT", path, `{"site":"found.example.org"}`), 429, "rate_limited")
	ann.want(ann.do("PUT", path, imageBody()), 200)
	w.pass(59 * time.Minute)
	ann.problem(ann.do("PUT", path, `{"site":"found.example.org"}`), 429, "rate_limited")
	w.pass(time.Minute)
	ann.want(ann.do("PUT", path, `{"site":"found.example.org"}`), 200)
}

// A logo of a payee that a member does not see: neither its image nor its id reaches them.
func TestPrivatePayeeLogo(t *testing.T) {
	s := newStage(t, false)
	alice, chloe := s.clients[holder], s.clients[reader]
	base := "/spaces/" + s.spaces[holder]
	body := chloe.want(chloe.do("GET", base+"/payees?prefix=hidden", nil), 200)
	mine := alice.want(alice.do("GET", base+"/payees?prefix=hidden-payee-1", nil), 200)
	private := mine["payees"].([]any)[0].(map[string]any)["id"].(string)
	id := alice.want(alice.do("PUT", base+"/payees/"+private+"/logo", imageBody()), 200)["logo"].(string)

	chloe.problem(chloe.do("GET", base+"/logos/"+id, nil), 404, "not_found")
	chloe.problem(chloe.do("PUT", base+"/payees/"+private+"/logo", imageBody()), 404, "not_found")
	chloe.problem(chloe.do("DELETE", base+"/payees/"+private+"/logo", nil), 404, "not_found")
	for _, path := range []string{"/payees?prefix=hidden", "/operations", "/accounts"} {
		res := chloe.do("GET", base+path, nil)
		if res.Code != 200 || strings.Contains(res.Body.String(), id) || strings.Contains(res.Body.String(), private) {
			t.Fatalf("%s: %d %s", path, res.Code, res.Body)
		}
	}
	if len(body["payees"].([]any)) == 0 {
		t.Fatal("Chloe has no suggestion at all")
	}

	// Alice finds it beside the payee: suggested, listed, in detail and in the history.
	mine = alice.want(alice.do("GET", base+"/payees?prefix=hidden-payee-1", nil), 200)
	if mine["payees"].([]any)[0].(map[string]any)["logo"] != id {
		t.Fatalf("suggestion = %v", mine)
	}
	op := s.values["privateOp"]
	for _, path := range []string{"/operations?account=" + s.values["private"], "/operations/" + op, "/operations/" + op + "/history"} {
		if res := alice.do("GET", base+path, nil); !strings.Contains(res.Body.String(), `"logo":"`+id+`"`) {
			t.Fatalf("%s: %s", path, res.Body)
		}
	}
	// A change answers with it too, and the history keeps none.
	res := alice.do("PATCH", base+"/operations/"+op, `{"version":1,"note":"n"}`)
	var got struct{ Logo string }
	if err := json.Unmarshal(res.Body.Bytes(), &got); err != nil || got.Logo != id {
		t.Fatalf("%d %s", res.Code, res.Body)
	}
	res = alice.do("POST", base+"/operations", `{"id":"`+uuid.NewV7().String()+`","account_id":"`+s.values["private"]+
		`","amount":{"amount":"-1.00","currency":"CHF"},"operated_on":"2026-02-01","payee":"Hidden-payee-1"}`)
	if !strings.Contains(res.Body.String(), `"logo":"`+id+`"`) {
		t.Fatalf("%d %s", res.Code, res.Body)
	}
	if n := s.count("SELECT count(*) FROM talent.change_log WHERE before ? 'logo' OR after ? 'logo'"); n != 0 {
		t.Fatalf("%d rows of the history hold a logo", n)
	}
}

// Images count apart from searches: 60 an hour and per person, refused ones included.
func TestLogoUploadsAreLimited(t *testing.T) {
	w, ann, space, account := logoWorld(t)
	path := "/spaces/" + space + "/accounts/" + account + "/logo"
	for i := range uploads {
		if res := ann.do("PUT", path, `{"image":""}`); res.Code != 422 {
			t.Fatalf("upload %d: %d %s", i, res.Code, res.Body)
		}
	}
	ann.problem(ann.do("PUT", path, imageBody()), 429, "rate_limited")
	ann.want(ann.do("PUT", path, `{"site":"found.example.org"}`), 200)
	w.pass(time.Hour)
	ann.want(ann.do("PUT", path, imageBody()), 200)
}

type unread struct{ t *testing.T }

func (u unread) Read([]byte) (int, error) {
	u.t.Error("the body was read")
	return 0, io.EOF
}

// The server handles a few changes of logo at a time, and reads no body beyond them.
func TestLogoRequestsAtATime(t *testing.T) {
	w, ann, space, account := logoWorld(t)
	path := "/spaces/" + space + "/accounts/" + account + "/logo"
	var done sync.WaitGroup
	var bodies []*io.PipeWriter
	for range puts {
		body, send := io.Pipe()
		r := ann.request("PUT", path, "{}")
		r.Body, r.ContentLength = body, -1
		done.Go(func() {
			res := httptest.NewRecorder()
			w.h.ServeHTTP(res, r)
			body.Close() // a refusal before the body is read must not leave the writer waiting
		})
		// Write returns once the handler has read: it holds its place.
		if _, err := send.Write([]byte("{")); err != nil {
			t.Fatalf("not admitted: %v", err)
		}
		bodies = append(bodies, send)
	}
	r := ann.request("PUT", path, "{}")
	r.Body = io.NopCloser(unread{t})
	ann.problem(ann.send(r), 429, "rate_limited")
	for _, send := range bodies {
		send.Close()
	}
	done.Wait()
	ann.want(ann.do("PUT", path, imageBody()), 200)
}
