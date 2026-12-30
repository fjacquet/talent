package export_test

import (
	"archive/zip"
	"bytes"
	"fmt"
	"testing"

	"github.com/fjacquet/talent/internal/ledger/export"
)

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
			"every_months":1,"first_on":"2026-02-01","insurance":{"amount":"0.00","currency":"CHF"},"rates":%s}]}`, export.ExportFormat, export.ExportVersion, rates)
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := export.ReadExport(bytes.NewReader(file.Bytes()), int64(file.Len())); (err == nil) != fine {
			t.Errorf("%s: %v", rates, err)
		}
	}
}
