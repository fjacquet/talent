package rates

import (
	"archive/zip"
	"bytes"
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/cockroachdb/apd/v3"
)

// Invented rates. The 5th of January 2026 is a Monday.
const sample = `Date,USD,CHF,XXX,
2026-01-05,1.25,0.8,N/A,
2026-01-02,1.20,0.9,N/A,
2025-12-31,1.10,1.0,2,
2024-01-02,1.00,1.0,2,
`

func zipped(t *testing.T, text string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	f, err := w.Create("eurofxref-hist.csv")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write([]byte(text)); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func table(t *testing.T) *Table {
	t.Helper()
	x, err := Parse(strings.NewReader(sample), "2025-01-01")
	if err != nil {
		t.Fatal(err)
	}
	return x
}

func TestConvert(t *testing.T) {
	x := table(t)
	for name, c := range map[string]struct {
		amount, from, to, day, want, on string
	}{
		"from the euro":         {"100", "EUR", "CHF", "2026-01-05", "80", "2026-01-05"},
		"to the euro":           {"80", "CHF", "EUR", "2026-01-05", "100", "2026-01-05"},
		"through the euro":      {"125", "USD", "CHF", "2026-01-05", "80", "2026-01-05"},
		"below zero":            {"-125", "USD", "CHF", "2026-01-05", "-80", "2026-01-05"},
		"a Sunday takes Friday": {"120", "USD", "CHF", "2026-01-04", "90", "2026-01-02"},
		"after the last":        {"125", "USD", "CHF", "2026-01-15", "80", "2026-01-05"},
		"too long after":        {"125", "USD", "CHF", "2026-01-16", "", ""},
		"before the first":      {"1", "USD", "CHF", "2025-12-30", "", ""},
		"one currency":          {"7", "ZZZ", "ZZZ", "1990-01-01", "7", ""},
		"unknown":               {"1", "ZZZ", "CHF", "2026-01-05", "", ""},
		"no rate that day":      {"2", "XXX", "EUR", "2026-01-05", "1", "2025-12-31"},
	} {
		amount, _, err := apd.NewFromString(c.amount)
		if err != nil {
			t.Fatal(err)
		}
		got, on, ok := x.Convert(amount, c.from, c.to, c.day)
		if !ok {
			if c.want != "" {
				t.Errorf("%s: no rate", name)
			}
			continue
		}
		want, _, _ := apd.NewFromString(cmpOr(c.want, "0"))
		if c.want == "" || got.Cmp(want) != 0 || on != c.on {
			t.Errorf("%s: %s on %q, want %q on %q", name, got.String(), on, c.want, c.on)
		}
	}
	if (*Table)(nil).Known("CHF") || !x.Known("EUR") || !x.Known("CHF") || x.Known("ZZZ") {
		t.Error("what is known")
	}
}

func cmpOr(a, b string) string {
	if a == "" {
		return b
	}
	return a
}

func TestParseRefuses(t *testing.T) {
	for name, text := range map[string]string{
		"no header":      "",
		"another file":   "<html>\n",
		"a bad day":      "Date,CHF,\n5 January,1,\n",
		"a bad rate":     "Date,CHF,\n2026-01-05,one,\n",
		"a rate of zero": "Date,CHF,\n2026-01-05,0,\n",
		"cut short":      "Date,USD,CHF,\n2026-01-05,1\n",
		"too old":        "Date,CHF,\n2020-01-05,1,\n",
	} {
		if _, err := Parse(strings.NewReader(text), "2025-01-01"); err == nil {
			t.Errorf("%s: read", name)
		}
	}
}

func TestUnzip(t *testing.T) {
	if x, err := unzip(zipped(t, sample), "2025-01-01"); err != nil || !x.Known("CHF") {
		t.Fatalf("%v", err)
	}
	if _, err := unzip([]byte("not an archive"), "2025-01-01"); err == nil {
		t.Error("not an archive")
	}
	// A small archive that opens into a huge file.
	if _, err := unzip(zipped(t, sample+strings.Repeat("\n", maxOpened)), "2025-01-01"); err == nil {
		t.Error("too large once open")
	}
}

func TestSourceAsksOnceAndKeepsWhatItHas(t *testing.T) {
	now := time.Date(2026, 1, 5, 18, 0, 0, 0, time.UTC)
	asked, broken := 0, false
	s := &Source{fetch: func(context.Context) ([]byte, error) {
		asked++
		if broken {
			return nil, errFile
		}
		return zipped(t, sample), nil
	}}
	if x, pending := s.Table(now); x != nil || !pending {
		t.Fatal("the first question does not wait")
	}
	s.Wait()
	if x, pending := s.Table(now.Add(time.Hour)); !x.Known("CHF") || pending || asked != 1 {
		t.Fatalf("pending %v, asked %d", pending, asked)
	}
	broken = true
	s.Table(now.Add(7 * time.Hour))
	s.Wait()
	if x, pending := s.Table(now.Add(7*time.Hour + time.Minute)); !x.Known("CHF") || pending || asked != 2 {
		t.Fatalf("after a failure: pending %v, asked %d", pending, asked)
	}
	// Rates that are good for nothing any more are none, and the block waits for the new ones.
	broken = false
	idle := now.AddDate(0, 0, 12)
	if x, pending := s.Table(idle); x != nil || !pending {
		t.Fatalf("after an idle time: %v, pending %v", x, pending)
	}
	if x, pending := (*Source)(nil).Table(now); x != nil || pending {
		t.Fatal("without a source")
	}
}

// The file of the bank itself, on request: RATES_REAL=1 go test ./internal/rates -run Real
func TestRealFile(t *testing.T) {
	if os.Getenv("RATES_REAL") == "" {
		t.Skip("RATES_REAL is not set")
	}
	data, err := download(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	x, err := unzip(data, now.AddDate(0, -kept, 0).Format(time.DateOnly))
	if err != nil {
		t.Fatal(err)
	}
	chf, on, ok := x.Convert(apd.New(100, 0), "USD", "CHF", now.Format(time.DateOnly))
	t.Logf("%d currencies, %d days; 100 USD = %s CHF on %s (%v)", len(x.of), len(x.of["CHF"]), chf.Text('f')[:8], on, ok)
}
