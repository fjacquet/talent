package statement

import (
	"bytes"
	"context"
	"errors"
	"runtime"
	"strings"
	"testing"
)

func allocated(f func()) uint64 {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// A line, or a record that quotes make of many lines, is bounded before its cells are built.
func TestLongLinesAreTooLarge(t *testing.T) {
	m := &Mapping{Encoding: "utf-8", Separator: ";", Date: 1, Amount: 2, DateFormat: "02.01.2006", Decimal: ".", Money: "CHF"}
	cells := strings.Repeat(";", 60_000)
	for name, data := range map[string]string{
		"one line":      "a;b\n" + strings.Repeat(";", 10<<20-4),
		"one record":    "a;b\n\"" + strings.Repeat("\n\";"+cells+"\"", 170) + "\"\n",
		"quoted breaks": "a;b\n\"" + strings.Repeat("x\n", 40_000) + "\"\n",
	} {
		t.Run(name, func(t *testing.T) {
			data := []byte(data)
			n := allocated(func() {
				if _, err := Parse(context.Background(), "csv", bytes.NewReader(data), m); !errors.Is(err, ErrTooLarge) {
					t.Errorf("Parse: %v", err)
				}
			})
			if n > 64<<20 {
				t.Errorf("Parse allocated %d MB", n>>20)
			}
		})
	}
	if _, _, _, err := Guess([]byte("a;b\n" + strings.Repeat(";", 70_000))); !errors.Is(err, ErrTooLarge) {
		t.Errorf("Guess: %v", err)
	}
}

func TestEmptyLinesCostLittle(t *testing.T) {
	data := bytes.Repeat([]byte("\n"), 10<<20)
	m := &Mapping{Encoding: "utf-8", Separator: ";", Date: 1, Amount: 2, DateFormat: "02.01.2006", Decimal: ".", Money: "CHF"}
	if n := allocated(func() { _, _ = Parse(context.Background(), "csv", bytes.NewReader(data), m) }); n > 64<<20 {
		t.Errorf("allocated %d MB", n>>20)
	}
}
