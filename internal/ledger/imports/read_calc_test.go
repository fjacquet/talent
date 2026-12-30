package imports

import (
	"strings"
	"testing"
)

func TestRowDataDropsNUL(t *testing.T) {
	data, err := rowData([]storedRow{{Raw: "a\x00b"}, {Raw: `a\u0000b`}})
	if err != nil {
		t.Fatal(err)
	}
	// The NUL goes; the same six characters typed as text stay.
	if !strings.Contains(data[0], `"raw":"ab"`) || !strings.Contains(data[1], `"raw":"a\\u0000b"`) {
		t.Errorf("%q", data)
	}
}
