package logo

import (
	"bytes"
	"context"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"math/rand/v2"
	"net/http"
	"testing"
	"time"
)

// dib is the bitmap of an icon of 9 by 3: red, and green for the pixel (1, 0); (0, 2) is transparent.
func dib(bits int, opacity bool) []byte {
	const w, h = 9, 3
	b := binary.LittleEndian.AppendUint32(nil, 40)
	b = binary.LittleEndian.AppendUint32(b, w)
	b = binary.LittleEndian.AppendUint32(b, 2*h)
	b = append(b, 1, 0, byte(bits), 0)
	b = append(b, make([]byte, 24)...)
	if bits <= 8 {
		palette := make([]byte, 4<<bits)
		copy(palette, []byte{0, 0, 255, 0, 0, 255, 0, 0}) // blue, green, red: red then green
		b = append(b, palette...)
	}
	for y := h - 1; y >= 0; y-- {
		row := make([]byte, (w*bits+31)/32*4)
		for x := range w {
			green := x == 1 && y == 0
			switch {
			case bits <= 8 && green:
				row[x*bits/8] |= 1 << (8 - bits - x*bits%8)
			case bits > 8:
				i := 2
				if green {
					i = 1
				}
				row[x*bits/8+i] = 255
				if bits == 32 && opacity && !(x == 0 && y == 2) {
					row[x*4+3] = 255
				}
			}
		}
		b = append(b, row...)
	}
	for y := h - 1; y >= 0; y-- {
		row := make([]byte, 4)
		if y == 2 && !opacity {
			row[0] = 0x80
		}
		b = append(b, row...)
	}
	return b
}

func TestOldIcons(t *testing.T) {
	red, green := color.NRGBA{255, 0, 0, 255}, color.NRGBA{0, 255, 0, 255}
	for _, c := range []struct {
		bits    int
		opacity bool
	}{{1, false}, {4, false}, {8, false}, {24, false}, {32, false}, {32, true}} {
		out := fromICO(ico(dib(c.bits, c.opacity)))
		m, err := png.Decode(bytes.NewReader(out))
		if err != nil {
			t.Fatalf("%d bits: %v", c.bits, err)
		}
		if m.Bounds().Size() != image.Pt(9, 3) {
			t.Fatalf("%d bits: size %v", c.bits, m.Bounds())
		}
		at := func(x, y int) color.NRGBA { return color.NRGBAModel.Convert(m.At(x, y)).(color.NRGBA) }
		if at(0, 0) != red || at(1, 0) != green || at(8, 2) != red || at(1, 1) != red || at(0, 2).A != 0 {
			t.Errorf("%d bits, opacity %v: %v %v %v %v %v", c.bits, c.opacity, at(0, 0), at(1, 0), at(8, 2), at(1, 1), at(0, 2))
		}
	}
}

// The largest that is read wins, and a broken one does not hide the next.
func TestOldIconAmongOthers(t *testing.T) {
	broken, good := dib(32, true)[:60], dib(8, false)
	b := []byte{0, 0, 1, 0, 2, 0}
	for i, x := range [][]byte{broken, good} {
		b = append(b, byte(64-32*i), 0, 0, 0, 1, 0, 32, 0)
		b = binary.LittleEndian.AppendUint32(b, uint32(len(x)))
		b = binary.LittleEndian.AppendUint32(b, uint32(38+i*len(broken)))
	}
	if s := size(t, fromICO(append(append(b, broken...), good...))); s != image.Pt(9, 3) {
		t.Fatalf("size %v", s)
	}
}

// Whatever a site sends, no panic and no picture larger than an icon.
func TestOldIconsDamaged(t *testing.T) {
	r := rand.New(rand.NewPCG(1, 2))
	for range 200_000 {
		b := ico(dib([]int{1, 4, 8, 24, 32}[r.IntN(5)], r.IntN(2) == 0))
		for range 1 + r.IntN(4) {
			b[r.IntN(min(len(b), 80))] = byte(r.Uint32())
		}
		if out := fromICO(b[:r.IntN(len(b)+1)]); out != nil && !bytes.HasPrefix(out, []byte("\x89PNG")) {
			t.Fatal("not a PNG")
		}
		if m := fromDIB(b[22:]); m != nil && (m.Rect.Dx() > 256 || m.Rect.Dy() > 256) {
			t.Fatalf("size %v", m.Rect)
		}
	}
}

// A site that only answers under www, and one whose page never comes.
func TestOtherWaysToAnIcon(t *testing.T) {
	icon := ico(dib(32, true))
	for name, page := range map[string]http.HandlerFunc{
		"www only": func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) },
		"no page":  func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() },
	} {
		f, _ := web(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Host == "www.example.com" && r.URL.Path == "/favicon.ico" {
				w.Write(icon)
				return
			}
			if r.URL.Path == "/" {
				page(w, r)
				return
			}
			http.NotFound(w, r)
		}))
		f.timeout = 2 * time.Second
		out, err := f.Find(context.Background(), "example.com")
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if s := size(t, out); s != image.Pt(9, 3) {
			t.Errorf("%s: size %v", name, s)
		}
	}
}
