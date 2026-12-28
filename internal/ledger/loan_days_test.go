package ledger

import (
	"archive/zip"
	"bytes"
	"fmt"
	"strings"
	"testing"
)

// The 31st stays the 31st wherever a month has one.
func TestLoanDays(t *testing.T) {
	for _, c := range []struct {
		first Date
		every int
		from  Date
		done  map[string]bool
		want  string
	}{
		{"2028-01-31", 1, "2028-01-01", nil, "2028-01-31 2028-02-29 2028-03-31 2028-04-30"},
		{"2029-11-30", 3, "2029-01-01", nil, "2029-11-30 2030-02-28 2030-05-30 2030-08-30"},
		// Before the opening of the account, the balance holds it already; a month recorded is done.
		{"2030-01-05", 1, "2030-02-05", map[string]bool{"2030-03": true}, "2030-02-05 2030-04-05"},
	} {
		if got := strings.Join(loanDays(c.first, c.every, 4, c.from, c.done), " "); got != c.want {
			t.Errorf("%s every %d: %s, want %s", c.first, c.every, got, c.want)
		}
	}
	if n := len(loanDays("1990-01-01", 1, 0, "2030-01-01", nil)); n != maxInstalments {
		t.Error(n)
	}
}

// An export changed by hand must not bring in a loan that no screen can compute.
func TestExportWithALoanWithoutRatesIsRefused(t *testing.T) {
	for rates, fine := range map[string]bool{`[]`: false, `[{"from_on":"2026-01-01","rate":"2"}]`: true} {
		var file bytes.Buffer
		z := zip.NewWriter(&file)
		w, err := z.Create("talent.json")
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(w, `{"format":%q,"version":%d,"loans":[{"account_id":"01920000-0000-7000-8000-000000000001","kind":"interest",
			"every_months":1,"first_on":"2026-02-01","insurance":{"amount":"0.00","currency":"CHF"},"rates":%s}]}`, exportFormat, exportVersion, rates)
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := ReadExport(bytes.NewReader(file.Bytes()), int64(file.Len())); (err == nil) != fine {
			t.Errorf("%s: %v", rates, err)
		}
	}
}
