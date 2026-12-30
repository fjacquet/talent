package logo

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"golang.org/x/net/dns/dnsmessage"
)

func picture(w, h int) image.Image {
	m := image.NewNRGBA(image.Rect(0, 0, w, h))
	for x := range w {
		m.Set(x, x%h, color.NRGBA{200, 10, 10, 255})
	}
	return m
}

func pngOf(t *testing.T, w, h int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, picture(w, h)); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// hugePNG is a PNG header that claims 30 000 pixels a side, and no pixel.
func hugePNG() []byte {
	ihdr := []byte("IHDR")
	ihdr = binary.BigEndian.AppendUint32(ihdr, 30000)
	ihdr = binary.BigEndian.AppendUint32(ihdr, 30000)
	ihdr = append(ihdr, 8, 6, 0, 0, 0)
	b := append([]byte("\x89PNG\r\n\x1a\n"), 0, 0, 0, 13)
	b = append(b, ihdr...)
	return binary.BigEndian.AppendUint32(b, crc32.ChecksumIEEE(ihdr))
}

// ico wraps one image in an ICO file.
func ico(data []byte) []byte {
	b := []byte{0, 0, 1, 0, 1, 0, 32, 32, 0, 0, 1, 0, 32, 0}
	b = binary.LittleEndian.AppendUint32(b, uint32(len(data)))
	b = binary.LittleEndian.AppendUint32(b, 22)
	return append(b, data...)
}

func size(t *testing.T, data []byte) image.Point {
	t.Helper()
	m, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	return m.Bounds().Size()
}

// web is an invented site on a local server, and the finder that reaches it as shop.example.com.
func web(t *testing.T, h http.Handler) (*Finder, *httptest.Server) {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	here := netip.MustParseAddrPort(srv.Listener.Addr().String())
	return &Finder{
		roots: roots,
		control: func(network, address string, c syscall.RawConn) error {
			if address == here.String() {
				return nil
			}
			return Guard.Safe(network, address, c)
		},
		route: func(string) string { return here.String() },
	}, srv
}

func files(m map[string][]byte) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if b, ok := m[r.URL.Path]; ok {
			w.Write(b)
			return
		}
		http.NotFound(w, r)
	})
}

func TestSite(t *testing.T) {
	for in, want := range map[string]string{"example.org": "example.org", " WWW.Example.ORG ": "www.example.org",
		"a-b.example.co": "a-b.example.co", "xn--bcher-kva.example": "xn--bcher-kva.example",
		"https://example.org/": "example.org", "HTTP://www.example.org/fr?a=b#c": "www.example.org", "example.org/x": "example.org"} {
		if got, err := Site(in); err != nil || got != want {
			t.Errorf("Site(%q) = %q, %v, want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "localhost", "intranet", "a.localhost", "db.internal", "printer.local", "DB.INTERNAL",
		"127.0.0.1", "10.0.0.1", "[::1]", "::1", "0x7f.0.0.1", "1.2.3", "example.org.", "example.org:443", "https://", "https://127.0.0.1/", "http://localhost/x", "ftp://example.org",
		"https://example.org@10.0.0.1/", "https://user@example.org/", "https://example.org:8443/", "user@example.org", "exa mple.org", "-a.example", "a..example", "bücher.example",
		strings.Repeat("a", 64) + ".example", strings.Repeat("abcdefgh.", 30) + "example"} {
		if got, err := Site(in); !errors.Is(err, ErrSite) {
			t.Errorf("Site(%q) = %q, %v, want ErrSite", in, got, err)
		}
	}
}

func TestPrivateAddressesAreRefused(t *testing.T) {
	for _, a := range []string{"0.0.0.0", "0.1.2.3", "10.0.0.1", "100.64.0.1", "100.127.255.254", "127.0.0.1", "127.9.9.9",
		"169.254.169.254", "172.16.0.1", "172.31.255.255", "192.0.0.1", "192.0.2.1", "192.88.99.1", "192.168.1.1", "198.18.0.1",
		"198.19.255.255", "168.63.129.16", "198.51.100.1", "203.0.113.1", "224.0.0.1", "239.255.255.250", "240.0.0.1", "255.255.255.255",
		"::", "::1", "fe80::1", "fe80::1%en0", "fc00::1", "fd7a:115c:a1e0::1", "fec0::1", "ff02::1", "64:ff9b::a00:1",
		"64:ff9b:1::1", "2002:a00:1::1", "2001::1", "2001:db8::1", "3fff::1", "100::1", "5f00::1", "::ffff:8.8.8.8",
		"::ffff:127.0.0.1", "::8.8.8.8"} {
		if Guard.SafeAddrPort(netip.AddrPortFrom(netip.MustParseAddr(a), 443)) == nil {
			t.Errorf("%s is accepted", a)
		}
	}
	for _, a := range []string{"8.8.8.8", "1.1.1.1", "100.63.0.1", "100.128.0.1", "172.32.0.1", "2001:4860:4860::8888", "2606:4700::1111"} {
		addr := netip.MustParseAddr(a)
		if Guard.SafeAddrPort(netip.AddrPortFrom(addr, 443)) != nil {
			t.Errorf("%s is refused", a)
		}
		if Guard.SafeAddrPort(netip.AddrPortFrom(addr, 8443)) == nil {
			t.Errorf("%s is accepted on another port than 443", a)
		}
	}
}

// A proxy named in the environment would connect in our place, unjudged.
func TestNoProxy(t *testing.T) {
	if Transport(nil, nil, nil, nil).Proxy != nil {
		t.Fatal("a proxy is used")
	}
}

func TestRedirectToAPrivateAddress(t *testing.T) {
	var reached atomic.Int32
	inside := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		reached.Add(1)
		w.Write(pngOf(t, 32, 32))
	}))
	defer inside.Close()
	f, srv := web(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://intra.example.com"+r.URL.Path, http.StatusFound)
	}))
	f.route = func(address string) string {
		if address == "intra.example.com:443" {
			return inside.Listener.Addr().String()
		}
		return srv.Listener.Addr().String()
	}
	if _, err := f.Find(context.Background(), "shop.example.com"); err != ErrNotFound {
		t.Fatalf("err = %v", err)
	}
	if reached.Load() != 0 {
		t.Fatalf("the internal server got %d requests", reached.Load())
	}
}

func TestRedirects(t *testing.T) {
	icon := pngOf(t, 32, 32)
	for _, c := range []struct {
		name string
		hops int
		to   string
		ok   bool
	}{{"three", 3, "https://shop.example.com", true}, {"four", 4, "https://shop.example.com", false},
		{"plain http", 1, "http://shop.example.com", false}, {"other port", 1, "https://shop.example.com:8443", false},
		{"address", 1, "https://127.0.0.1", false}, {"local name", 1, "https://db.internal", false}} {
		t.Run(c.name, func(t *testing.T) {
			f, _ := web(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Referer() != "" || r.Header.Get("Cookie") != "" || r.UserAgent() != userAgent {
					t.Errorf("sent %v", r.Header)
				}
				http.SetCookie(w, &http.Cookie{Name: "c", Value: "1"})
				var n int
				if rest, ok := strings.CutPrefix(r.URL.Path, "/hop/"); ok {
					n = int(rest[0] - '0')
				} else if r.URL.Path != "/apple-touch-icon.png" {
					http.NotFound(w, r)
					return
				}
				if n < c.hops {
					http.Redirect(w, r, c.to+"/hop/"+string(rune('1'+n)), http.StatusFound)
					return
				}
				w.Write(icon)
			}))
			_, err := f.Find(context.Background(), "shop.example.com")
			if (err == nil) != c.ok {
				t.Fatalf("err = %v", err)
			}
		})
	}
}

// fakeDNS answers the successive A queries with addresses, the last one for ever, and no AAAA.
func fakeDNS(addresses ...netip.Addr) *net.Resolver {
	var mu sync.Mutex
	asked := 0
	return &net.Resolver{PreferGo: true, Dial: func(context.Context, string, string) (net.Conn, error) {
		client, server := net.Pipe()
		go func() {
			defer server.Close()
			var length [2]byte
			if _, err := io.ReadFull(server, length[:]); err != nil {
				return
			}
			raw := make([]byte, binary.BigEndian.Uint16(length[:]))
			if _, err := io.ReadFull(server, raw); err != nil {
				return
			}
			var m dnsmessage.Message
			if m.Unpack(raw) != nil || len(m.Questions) != 1 {
				return
			}
			m.Response, m.Additionals = true, nil
			if q := m.Questions[0]; q.Type == dnsmessage.TypeA {
				mu.Lock()
				a := addresses[min(asked, len(addresses)-1)]
				asked++
				mu.Unlock()
				m.Answers = []dnsmessage.Resource{{Header: dnsmessage.ResourceHeader{Name: q.Name, Type: q.Type, Class: q.Class},
					Body: &dnsmessage.AResource{A: a.As4()}}}
			}
			out, err := m.AppendPack(make([]byte, 2))
			if err != nil {
				return
			}
			binary.BigEndian.PutUint16(out, uint16(len(out)-2))
			server.Write(out)
		}()
		return client, nil
	}}
}

func TestDNSAnswerChanges(t *testing.T) {
	outside, loopback := netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr("127.0.0.1")
	var mu sync.Mutex
	var judged []netip.Addr
	f := &Finder{resolver: fakeDNS(outside, loopback), control: func(network, address string, c syscall.RawConn) error {
		mu.Lock()
		defer mu.Unlock()
		judged = append(judged, netip.MustParseAddrPort(address).Addr())
		return Guard.Safe(network, address, c)
	}}
	first, err := f.resolver.LookupNetIP(context.Background(), "ip4", "rebind.example.com")
	if err != nil || len(first) != 1 || first[0].Unmap() != outside {
		t.Fatalf("first answer %v, %v", first, err)
	}
	if _, err := f.Find(context.Background(), "rebind.example.com"); err != ErrNotFound {
		t.Fatalf("err = %v", err)
	}
	if len(judged) == 0 {
		t.Fatal("no address was judged")
	}
	for _, a := range judged {
		if a != loopback {
			t.Fatalf("judged %v", judged)
		}
	}
}

func TestPicksTheLargestIcon(t *testing.T) {
	var svg atomic.Int32
	page := `<html><head><base href="https://elsewhere.invalid/">
		<link rel="shortcut icon" href="small.png" sizes="32x32">
		<link rel="icon" type="image/svg+xml" href="/vector.svg" sizes="any">
		<link rel="Apple-Touch-Icon" href="/big.png">
		<link rel="stylesheet" href="/style.css"></head></html>`
	serve := files(map[string][]byte{"/": []byte(page), "/small.png": pngOf(t, 32, 32), "/big.png": pngOf(t, 180, 180)})
	f, _ := web(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".svg") || strings.HasSuffix(r.URL.Path, ".css") {
			svg.Add(1)
		}
		serve.ServeHTTP(w, r)
	}))
	got, err := f.Find(context.Background(), "shop.example.com")
	if err != nil {
		t.Fatal(err)
	}
	if s := size(t, got); s != image.Pt(180, 180) || svg.Load() != 0 {
		t.Fatalf("size %v, %d requests for what is no icon", s, svg.Load())
	}
}

func TestFallsBack(t *testing.T) {
	for _, path := range []string{"/apple-touch-icon.png", "/favicon.ico"} {
		t.Run(path, func(t *testing.T) {
			data := pngOf(t, 64, 64)
			if path == "/favicon.ico" {
				data = ico(data)
			}
			serve := files(map[string][]byte{path: data})
			f, _ := web(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/" {
					w.WriteHeader(http.StatusForbidden)
					return
				}
				serve.ServeHTTP(w, r)
			}))
			got, err := f.Find(context.Background(), "shop.example.com")
			if err != nil {
				t.Fatal(err)
			}
			if s := size(t, got); s != image.Pt(64, 64) {
				t.Fatalf("size %v", s)
			}
		})
	}
}

func TestBomb(t *testing.T) {
	endless := func(w http.ResponseWriter, _ *http.Request) {
		chunk := bytes.Repeat([]byte("<p>more</p>"), 1000)
		for {
			if _, err := w.Write(chunk); err != nil {
				return
			}
		}
	}
	for name, h := range map[string]http.HandlerFunc{
		"huge picture": files(map[string][]byte{"/apple-touch-icon.png": hugePNG()}).ServeHTTP,
		"endless page": endless,
		"endless icon": func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/" {
				http.NotFound(w, r)
				return
			}
			endless(w, r)
		},
	} {
		t.Run(name, func(t *testing.T) {
			f, _ := web(t, h)
			var before, after runtime.MemStats
			runtime.ReadMemStats(&before)
			start := time.Now()
			_, err := f.Find(context.Background(), "shop.example.com")
			runtime.ReadMemStats(&after)
			if err != ErrNotFound || time.Since(start) > 5*time.Second {
				t.Fatalf("err = %v after %v", err, time.Since(start))
			}
			if used := after.TotalAlloc - before.TotalAlloc; used > 32<<20 {
				t.Fatalf("%d bytes allocated", used)
			}
		})
	}
}

func TestSameAnswerForEveryFailure(t *testing.T) {
	notFound, _ := web(t, http.NotFoundHandler())
	slow, _ := web(t, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	slow.timeout = 200 * time.Millisecond
	internal, _ := web(t, files(map[string][]byte{"/apple-touch-icon.png": pngOf(t, 32, 32)}))
	internal.control = nil // the real rule: the server is on the loopback
	for name, f := range map[string]*Finder{"internal address": internal, "404": notFound, "timeout": slow} {
		if got, err := f.Find(context.Background(), "shop.example.com"); err != ErrNotFound || got != nil {
			t.Errorf("%s: %d bytes, err = %v", name, len(got), err)
		}
	}
}

func TestRender(t *testing.T) {
	var j, g bytes.Buffer
	if err := errors.Join(jpeg.Encode(&j, picture(400, 200), nil), gif.Encode(&g, picture(20, 30), nil)); err != nil {
		t.Fatal(err)
	}
	webp, err := base64.StdEncoding.DecodeString("UklGRhoAAABXRUJQVlA4TA0AAAAvAAAAEAcQERGIiP4HAA==")
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		in   []byte
		want image.Point
	}{"jpeg": {j.Bytes(), image.Pt(192, 96)}, "gif": {g.Bytes(), image.Pt(20, 30)}, "webp": {webp, image.Pt(1, 1)},
		"largest side": {pngOf(t, 1024, 2), image.Pt(192, 1)}} {
		got, err := Render(context.Background(), c.in)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if s := size(t, got); s != c.want {
			t.Errorf("%s: %v, want %v", name, s, c.want)
		}
	}
	tail := "<script>SECRET-TAIL</script>"
	got, err := Render(context.Background(), append(j.Bytes(), tail...))
	if err != nil || bytes.Contains(got, []byte("SECRET-TAIL")) || !bytes.HasPrefix(got, []byte("\x89PNG")) {
		t.Fatalf("re-encoded: %v, %q", err, got[:min(8, len(got))])
	}
	for name, in := range map[string][]byte{"empty": nil, "text": []byte("hello"), "svg": []byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`),
		"too wide": pngOf(t, 1025, 2), "bomb": hugePNG(), "too heavy": append(pngOf(t, 2, 2), make([]byte, maxBytes)...),
		"ico": ico(pngOf(t, 8, 8))} {
		if _, err := Render(context.Background(), in); !errors.Is(err, ErrImage) {
			t.Errorf("%s: %v, want ErrImage", name, err)
		}
	}
}

// scanned is a progressive 1024x1024 grey JPEG of a few bytes a scan: each scan walks every block,
// so that decoding time grows with their number and not with the size of the file.
func scanned(scans int) []byte {
	seg := func(b []byte, marker byte, payload ...byte) []byte {
		return append(append(b, 0xff, marker, byte((len(payload)+2)>>8), byte(len(payload)+2)), payload...)
	}
	q := make([]byte, 65)
	for i := range q[1:] {
		q[i+1] = 1
	}
	h := make([]byte, 18) // one AC code of one bit: a run of 16 384 ended blocks and more
	h[0], h[1], h[17] = 0x10, 1, 0xe0
	b := seg([]byte{0xff, 0xd8}, 0xdb, q...)
	b = seg(b, 0xc2, 8, 4, 0, 4, 0, 1, 1, 0x11, 0)
	b = seg(b, 0xc4, h...)
	for range scans {
		b = seg(b, 0xda, 1, 1, 0x00, 1, 63, 0)
		// Three runs, each a zero bit and 14 one bits, then ones up to the byte; 0xff is stuffed.
		b = append(b, 0x3f, 0xff, 0, 0x9f, 0xff, 0, 0xcf, 0xff, 0, 0xff, 0)
	}
	return append(b, 0xff, 0xd9)
}

func TestManyScans(t *testing.T) {
	if _, err := Render(context.Background(), scanned(maxScans)); err != nil {
		t.Fatalf("%d scans: %v", maxScans, err)
	}
	for _, n := range []int{maxScans + 1, 30000} {
		data := scanned(n)
		start := time.Now()
		_, err := Render(context.Background(), data)
		if d := time.Since(start); err != ErrImage || d > 100*time.Millisecond {
			t.Fatalf("%d scans, %d bytes: %v after %v", n, len(data), err, d)
		}
	}
}

func TestBusy(t *testing.T) {
	decoding <- struct{}{}
	defer func() { <-decoding }()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Render(ctx, pngOf(t, 2, 2)); err != ErrBusy {
		t.Fatalf("cancelled: %v", err)
	}
	// A search counts the wait in its budget.
	f, _ := web(t, files(map[string][]byte{"/apple-touch-icon.png": pngOf(t, 32, 32)}))
	f.timeout = 300 * time.Millisecond
	start := time.Now()
	if _, err := f.Find(context.Background(), "shop.example.com"); err != ErrNotFound || time.Since(start) > 3*time.Second {
		t.Fatalf("search: %v after %v", err, time.Since(start))
	}
}

func TestVisitSaysWhatThePageCallsItself(t *testing.T) {
	f, _ := web(t, files(map[string][]byte{
		"/": []byte(`<html><head><title>Zorblat &amp; fils</title>
			<meta property="og:site_name" content="Zorblat"><meta name="application-name" content="Shop"></head></html>`),
		"/favicon.ico": pngOf(t, 8, 8),
	}))
	image, titles, err := f.Visit(t.Context(), "shop.example.com")
	if err != nil || len(image) == 0 || strings.Join(titles, "|") != "Zorblat & fils|Zorblat|Shop" {
		t.Fatalf("%d %q %v", len(image), titles, err)
	}
}
