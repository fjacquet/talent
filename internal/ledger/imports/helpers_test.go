package imports_test

import (
	"context"
	"os/exec"
	"strings"
	"testing"
)

var ctx = context.Background()

// library is the folder of go-bankfiles that this build uses: only the go command knows where its sources and testdata are.
func library(t testing.TB) string {
	t.Helper()
	out, err := exec.Command("go", "list", "-m", "-f", "{{.Dir}}", "github.com/fjacquet/go-bankfiles").Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}
