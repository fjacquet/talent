package statement

import (
	"bytes"
	"context"
	"errors"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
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

// The texts of an entry are compared once each, however many its details bring.
func TestManyTextsOfAnEntryJoinFast(t *testing.T) {
	texts := make([]string, 200_000)
	for i := range texts {
		texts[i] = strconv.Itoa(i)
	}
	start := time.Now()
	if got := joinTexts(append(texts, " 0 ", "")...); !strings.HasSuffix(got, " 199999") || !strings.HasPrefix(got, "0 1 ") {
		t.Errorf("joined %d bytes", len(got))
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("took %v", d)
	}
}

// Figures and currency may be kept apart by spaces that a line break does not cut.
func TestMoneyWithNoBreakSpaces(t *testing.T) {
	for _, s := range []string{"69 924,87 CHF", "69\u202f924,87\u00a0CHF", "69\u00a0924,87\u202fCHF"} {
		amount, cur, ok := frenchMoney(s)
		if !ok || cur != "CHF" || amount.String() != "69924.87" {
			t.Errorf("%q = %s %q %v", s, amount, cur, ok)
		}
	}
}

// Lines just under the limit, all of cells: neither reading may build them all.
func TestManyCellsCostLittle(t *testing.T) {
	data := []byte(strings.Repeat(strings.Repeat(";", 60_000)+"\n", 174))
	m := &Mapping{Encoding: "utf-8", Separator: ";", Date: 1, Amount: 2, DateFormat: "02.01.2006", Decimal: ".", Money: "CHF"}
	if n := allocated(func() { _, _, _, _ = Guess(data) }); n > 128<<20 {
		t.Errorf("Guess allocated %d MB", n>>20)
	}
	if n := allocated(func() {
		if _, err := Parse(context.Background(), "csv", bytes.NewReader(data), m); !errors.Is(err, ErrTooLarge) {
			t.Errorf("Parse: %v", err)
		}
	}); n > 64<<20 {
		t.Errorf("Parse allocated %d MB", n>>20)
	}
}

// A quote that nothing closes is a broken file, however large.
func TestStrayQuoteInALargeFileIsUnreadable(t *testing.T) {
	data := []byte("a;b\n\"oops;1\n" + strings.Repeat("x;1\n", 40_000))
	m := &Mapping{Encoding: "utf-8", Separator: ";", Date: 1, Amount: 2, DateFormat: "02.01.2006", Decimal: ".", Money: "CHF", Header: true}
	_, err := Parse(context.Background(), "csv", bytes.NewReader(data), m)
	if err == nil || errors.Is(err, ErrTooLarge) {
		t.Errorf("err = %v", err)
	}
}

// What is under the limit is read: a long line, a long quoted field, wherever the reader's chunks fall.
func TestLongHonestLinesAreRead(t *testing.T) {
	m := &Mapping{Encoding: "utf-8", Separator: ";", Date: 1, Amount: 2, Text: 3, DateFormat: "02.01.2006", Decimal: ".", Money: "CHF"}
	for name, text := range map[string]string{
		"line":   strings.Repeat("x", 60_000),
		"quoted": "\"" + strings.Repeat("x\n", 30_000) + "\"",
	} {
		t.Run(name, func(t *testing.T) {
			data := strings.Repeat("01.01.2026;1;"+text+"\n", 3)
			res, err := Parse(context.Background(), "csv", strings.NewReader(data), m)
			if err != nil || len(res.Statements) != 1 || len(res.Statements[0].Rows) != 3 {
				t.Fatalf("err = %v, rejected %d", err, len(res.Rejected))
			}
		})
	}
}

// An element costs far more once read than the few bytes that write it: what an honest file repeats is counted.
func TestManyCamtElementsAreTooLarge(t *testing.T) {
	const open, shut = "<Document><BkToCstmrStmt>", "</BkToCstmrStmt></Document>"
	for name, data := range map[string]string{
		"details":                open + "<Stmt><Ntry><NtryDtls>" + strings.Repeat("<TxDtls/>", 1_000_000) + "</NtryDtls></Ntry></Stmt>" + shut,
		"prefixed":               open + "<Stmt><Ntry><NtryDtls>" + strings.Repeat("<n:TxDtls/>", 900_000) + "</NtryDtls></Ntry></Stmt>" + shut,
		"statements":             open + strings.Repeat("<Stmt/>", 1_300_000) + shut,
		"texts":                  open + "<Stmt><Ntry><NtryDtls><TxDtls><RmtInf>" + strings.Repeat("<Ustrd/>", 1_200_000) + "</RmtInf></TxDtls></NtryDtls></Ntry></Stmt>" + shut,
		"depth":                  open + "<Stmt><Ntry>" + strings.Repeat("<a>", 3_000_000),
		"depth, out of an entry": open + strings.Repeat("<a>", 3_000_000),
	} {
		t.Run(name, func(t *testing.T) {
			data := []byte(data)
			n := allocated(func() {
				if _, err := Parse(context.Background(), "camt053", bytes.NewReader(data), nil); !errors.Is(err, ErrTooLarge) {
					t.Errorf("err = %v", err)
				}
			})
			// Twice what it takes: the race detector allocates more.
			if n > 128<<20 {
				t.Errorf("allocated %d MB", n>>20)
			}
		})
	}
}
