// Package logo finds the icon of a web site and redraws a picture as a small PNG.
//
// The server sits on networks that hold things a member must not reach: the name they type is
// theirs to choose, and so is what it resolves to and where it redirects.
package logo

import (
	"bytes"
	"cmp"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"errors"
	"image"
	"image/color"
	_ "image/gif"
	_ "image/jpeg"
	"image/png"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
	"golang.org/x/net/html"
)

var (
	// ErrSite: not the name of a public web site.
	ErrSite = errors.New("site_invalid")
	// ErrImage: not a picture that is accepted.
	ErrImage = errors.New("image_invalid")
	// ErrNotFound is the only failure of a search: the cause would tell what an internal name leads to.
	ErrNotFound = errors.New("logo_not_found")
	// ErrBusy: another picture was being decoded for as long as one may wait.
	ErrBusy = errors.New("rate_limited")
)

const (
	// maxBytes bounds a page and a picture.
	maxBytes = 512 << 10
	MaxSide  = 1024
	// maxScans bounds the time a JPEG takes: each scan of a progressive one walks every block,
	// and a few bytes make a scan.
	maxScans     = 100
	outputSide   = 192
	maxRedirects = 3
	// maxLinks keeps a page from making the server ask for thousands of files.
	maxLinks = 8
	// maxEntries bounds the pictures of an ICO file that are tried.
	maxEntries = 16
	budget     = 8 * time.Second
	userAgent  = "Mozilla/5.0 (compatible)"
)

var label = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

// Site cleans the name of a web site: a DNS name with a dot, never an address nor a local name.
func Site(s string) (string, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	labels := strings.Split(s, ".")
	if len(s) > 253 || len(labels) < 2 || slices.ContainsFunc(labels, func(l string) bool { return !label.MatchString(l) }) {
		return "", ErrSite
	}
	// A last label that starts with a digit is an address, in one notation or another.
	switch last := labels[len(labels)-1]; {
	case last[0] >= '0' && last[0] <= '9', last == "local", last == "localhost", last == "internal":
		return "", ErrSite
	}
	return s, nil
}

func prefixes(list ...string) (out []netip.Prefix) {
	for _, p := range list {
		out = append(out, netip.MustParsePrefix(p))
	}
	return out
}

// Besides loopback, private, link-local and multicast, which netip knows.
var reserved4 = prefixes("0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24",
	"198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4",
	"168.63.129.16/32") // Azure reaches its host platform by this public address

// IPv6 is public in 2000::/3 only, which leaves out NAT64 and the mapped and compatible IPv4.
var global6, reserved6 = netip.MustParsePrefix("2000::/3"), prefixes("2001::/23", "2001:db8::/32", "2002::/16", "3fff::/20")

// Public judges an address at the moment of the connection.
func Public(a netip.AddrPort) bool {
	ip := a.Addr()
	if a.Port() != 443 || ip.Zone() != "" || !ip.IsGlobalUnicast() || ip.IsPrivate() {
		return false
	}
	reserved := reserved4
	if !ip.Is4() {
		if !global6.Contains(ip) {
			return false
		}
		reserved = reserved6
	}
	return !slices.ContainsFunc(reserved, func(p netip.Prefix) bool { return p.Contains(ip) })
}

// Finder looks for logos on the web. Its fields are seams for the tests of this package: the zero
// value is what the server uses.
type Finder struct {
	allow    func(netip.AddrPort) bool
	route    func(address string) string
	resolver *net.Resolver
	roots    *x509.CertPool
	timeout  time.Duration
}

// Transport connects only to the addresses that allow accepts, Public when nil: no proxy from the
// environment. route, roots and resolver are seams for tests, nil on the server.
func Transport(allow func(netip.AddrPort) bool, route func(string) string, roots *x509.CertPool, resolver *net.Resolver) *http.Transport {
	if allow == nil {
		allow = Public
	}
	// Control sees the address that is about to be connected to: no second DNS answer gets past it.
	dialer := &net.Dialer{Resolver: resolver, Control: func(_, address string, _ syscall.RawConn) error {
		if a, err := netip.ParseAddrPort(address); err != nil || !allow(a) {
			return ErrNotFound
		}
		return nil
	}}
	return &http.Transport{
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			if route != nil {
				address = route(address)
			}
			return dialer.DialContext(ctx, network, address)
		},
		TLSClientConfig:        &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12},
		DisableKeepAlives:      true,
		ForceAttemptHTTP2:      true, // lost with a DialContext of one's own; some sites leave HTTP/1.1 waiting
		MaxResponseHeaderBytes: 32 << 10,
	}
}

func (f *Finder) client() *http.Client {
	return &http.Client{
		// No cookie jar.
		Transport: Transport(f.allow, f.route, f.roots, f.resolver),
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			r.Header.Del("Referer")
			if len(via) > maxRedirects || !followable(r.URL) {
				return ErrNotFound
			}
			return nil
		},
	}
}

func followable(u *url.URL) bool {
	_, err := Site(u.Hostname())
	return err == nil && u.Scheme == "https" && u.User == nil && (u.Port() == "" || u.Port() == "443")
}

// get reads at most one byte more than maxBytes, so that the caller can tell a file that is too big.
// The address reached is there with ErrNotFound too.
func get(ctx context.Context, c *http.Client, u *url.URL) ([]byte, *url.URL, error) {
	r, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, nil, err
	}
	r.Header.Set("User-Agent", userAgent)
	res, err := c.Do(r)
	if err != nil {
		return nil, nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, res.Request.URL, ErrNotFound
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, maxBytes+1))
	return b, res.Request.URL, err
}

// Find gives the logo of a site as PNG: the icons that its page names, the largest first, then the
// usual places.
func (f *Finder) Find(ctx context.Context, site string) ([]byte, error) {
	image, _, err := f.Visit(ctx, site)
	return image, err
}

// Visit is Find that also gives what the home page calls itself: its title and its site name.
func (f *Finder) Visit(ctx context.Context, site string) (image []byte, titles []string, err error) {
	site, err = Site(site)
	if err != nil {
		return nil, nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, cmp.Or(f.timeout, budget))
	defer cancel()
	c := f.client()
	home := &url.URL{Scheme: "https", Host: site, Path: "/"}
	var candidates []*url.URL
	// A page that never comes leaves time for the usual places.
	first, done := context.WithTimeout(ctx, cmp.Or(f.timeout, budget)/2)
	page, at, err := get(first, c, home)
	done()
	if err == nil {
		page = page[:min(len(page), maxBytes)]
		candidates, titles = links(page, at), names(page)
	}
	// Where the site leads, then its own name: many answer under www only, or refuse their page to a
	// program and still give their icon.
	hosts := []string{site, "www." + strings.TrimPrefix(site, "www.")}
	if at != nil {
		hosts = append([]string{at.Hostname()}, hosts...)
	}
	for i, host := range hosts {
		if slices.Contains(hosts[:i], host) {
			continue
		}
		for _, path := range []string{"/apple-touch-icon.png", "/favicon.ico"} {
			candidates = append(candidates, &url.URL{Scheme: "https", Host: host, Path: path})
		}
	}
	for _, u := range candidates {
		data, _, err := get(ctx, c, u)
		if err != nil || len(data) > maxBytes {
			continue
		}
		if inner := fromICO(data); inner != nil {
			data = inner
		}
		if out, err := Render(ctx, data); err == nil {
			return out, titles, nil
		}
	}
	return nil, nil, ErrNotFound
}

// names are the title of a page and the names it gives its site.
func names(page []byte) (out []string) {
	z := html.NewTokenizer(bytes.NewReader(page))
	for t := z.Next(); t != html.ErrorToken; t = z.Next() {
		if t != html.StartTagToken && t != html.SelfClosingTagToken {
			continue
		}
		switch token := z.Token(); token.Data {
		case "title":
			if z.Next() == html.TextToken {
				out = append(out, z.Token().Data)
			}
		case "meta":
			attr := map[string]string{}
			for _, a := range token.Attr {
				attr[a.Key] = a.Val
			}
			if attr["property"] == "og:site_name" || attr["name"] == "application-name" {
				out = append(out, attr["content"])
			}
		}
	}
	return out
}

// links are the icons that a page names, the largest first. SVG is left out: it is not redrawn.
func links(page []byte, base *url.URL) []*url.URL {
	type link struct {
		url  *url.URL
		side int
	}
	var found []link
	z := html.NewTokenizer(bytes.NewReader(page))
	for t := z.Next(); t != html.ErrorToken; t = z.Next() {
		if t != html.StartTagToken && t != html.SelfClosingTagToken {
			continue
		}
		token := z.Token()
		if token.Data != "link" {
			continue
		}
		attr := map[string]string{}
		for _, a := range token.Attr {
			attr[a.Key] = a.Val
		}
		var icon bool
		var side int
		for _, rel := range strings.Fields(strings.ToLower(attr["rel"])) {
			switch rel {
			case "icon":
				icon = true
			case "apple-touch-icon", "apple-touch-icon-precomposed":
				icon, side = true, 180 // the size it has when none is said
			}
		}
		u, err := base.Parse(strings.TrimSpace(attr["href"]))
		if !icon || attr["href"] == "" || err != nil || !followable(u) || attr["type"] == "image/svg+xml" ||
			strings.HasSuffix(strings.ToLower(u.Path), ".svg") {
			continue
		}
		var said int
		for _, s := range strings.Fields(strings.ToLower(attr["sizes"])) {
			w, _, _ := strings.Cut(s, "x")
			n, _ := strconv.Atoi(w)
			said = max(said, n)
		}
		found = append(found, link{u, cmp.Or(said, side)})
	}
	slices.SortStableFunc(found, func(a, b link) int { return cmp.Compare(b.side, a.side) })
	out := make([]*url.URL, 0, maxLinks+2)
	for _, l := range found[:min(len(found), maxLinks)] {
		out = append(out, l.url)
	}
	return out
}

// fromICO is the largest picture inside an ICO file, as PNG; nil when there is none that is read.
func fromICO(data []byte) []byte {
	if len(data) < 6 || string(data[:4]) != "\x00\x00\x01\x00" {
		return nil
	}
	type entry struct {
		data        []byte
		width, bits int
	}
	var list []entry
	for i := range min(int(binary.LittleEndian.Uint16(data[4:6])), maxEntries) {
		e := 6 + 16*i
		if e+16 > len(data) {
			break
		}
		size, at := uint64(binary.LittleEndian.Uint32(data[e+8:])), uint64(binary.LittleEndian.Uint32(data[e+12:]))
		if at+size <= uint64(len(data)) {
			list = append(list, entry{data[at : at+size], cmp.Or(int(data[e]), 256), int(binary.LittleEndian.Uint16(data[e+6:]))})
		}
	}
	slices.SortStableFunc(list, func(a, b entry) int { return cmp.Or(cmp.Compare(b.width, a.width), cmp.Compare(b.bits, a.bits)) })
	for _, e := range list {
		if bytes.HasPrefix(e.data, []byte("\x89PNG")) {
			return e.data
		}
		if img := fromDIB(e.data); img != nil {
			var out bytes.Buffer
			if png.Encode(&out, img) == nil {
				return out.Bytes()
			}
		}
	}
	return nil
}

// fromDIB reads the bitmap of an icon: a header, a palette up to 8 bits, the colors from the last row
// up, then a mask of one bit that says what is transparent. nil when it is not one, or is compressed.
func fromDIB(b []byte) *image.NRGBA {
	if len(b) < 40 {
		return nil
	}
	u32 := func(at int) int { return int(int32(binary.LittleEndian.Uint32(b[at:]))) }
	header, w, h, bits, colors := u32(0), u32(4), u32(8)/2, int(binary.LittleEndian.Uint16(b[14:])), u32(32)
	if header < 40 || header > 124 || w < 1 || w > 256 || h < 1 || h > 256 || u32(16) != 0 ||
		!slices.Contains([]int{1, 4, 8, 24, 32}, bits) {
		return nil
	}
	if bits > 8 {
		colors = 0
	} else if colors == 0 {
		colors = 1 << bits
	}
	stride, maskStride := (w*bits+31)/32*4, (w+31)/32*4
	pixels := header + 4*colors
	mask := pixels + stride*h
	if colors < 0 || colors > 256 || mask > len(b) {
		return nil
	}
	palette, masked := b[header:pixels], mask+maskStride*h <= len(b)
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	seen := false // whether the fourth byte of 32 bits is an opacity: some leave it at zero
	for y := range h {
		row := b[pixels+stride*(h-1-y):]
		for x := range w {
			c := color.NRGBA{A: 255}
			if bits > 8 {
				p := row[x*bits/8:]
				c.B, c.G, c.R = p[0], p[1], p[2]
				if bits == 32 {
					c.A = p[3]
					seen = seen || c.A != 0
				}
			} else if n := 4 * int(row[x*bits/8]>>(8-bits-x*bits%8)&(1<<bits-1)); n < len(palette) {
				c.B, c.G, c.R = palette[n], palette[n+1], palette[n+2]
			}
			img.SetNRGBA(x, y, c)
		}
	}
	if seen {
		return img
	}
	for y := range h {
		for x := range w {
			at := img.PixOffset(x, y) + 3
			img.Pix[at] = 255
			if masked && b[mask+maskStride*(h-1-y)+x/8]&(0x80>>(x%8)) != 0 {
				img.Pix[at] = 0
			}
		}
	}
	return img
}

// One picture at a time: the server has little memory. A channel, so that a wait can be given up.
var decoding = make(chan struct{}, 1)

// Render redraws a PNG, JPEG, GIF or WebP as a PNG of at most outputSide a side, same proportions.
// Nothing of the file that was given is kept. It waits for its turn as long as ctx lives, budget at most.
func Render(ctx context.Context, data []byte) ([]byte, error) {
	// In the compressed data 0xff is never followed by 0xda: these are the starts of scan of a JPEG,
	// and at most a few more in what it carries.
	if len(data) > maxBytes || bytes.HasPrefix(data, []byte{0xff, 0xd8}) && bytes.Count(data, []byte{0xff, 0xda}) > maxScans {
		return nil, ErrImage
	}
	wait, cancel := context.WithTimeout(ctx, budget)
	defer cancel()
	select {
	case decoding <- struct{}{}:
		defer func() { <-decoding }()
	case <-wait.Done():
		return nil, ErrBusy
	}
	// The dimensions first: a small file may claim a picture that no memory holds.
	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || !slices.Contains([]string{"png", "jpeg", "gif", "webp"}, format) ||
		min(config.Width, config.Height) < 1 || max(config.Width, config.Height) > MaxSide {
		return nil, ErrImage
	}
	src, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, ErrImage
	}
	w, h := src.Bounds().Dx(), src.Bounds().Dy()
	if side := max(w, h); side > outputSide {
		w, h = max(1, w*outputSide/side), max(1, h*outputSide/side)
	}
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, src.Bounds(), draw.Src, nil)
	var out bytes.Buffer
	if err := png.Encode(&out, dst); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
