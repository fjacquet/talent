package statement

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

func TestHistoryGroupsSplitsAndTakesMoreRows(t *testing.T) {
	m := &Mapping{Encoding: "utf-8", Separator: ";", Header: true, History: true, Date: 1, Amount: 2, Ref: 3, Note: 4,
		DateFormat: "2006-01-02", Decimal: ".", Money: "CHF"}
	read := func(data string) (Result, error) {
		return Parse(context.Background(), "csv", strings.NewReader("Date;Amount;Number;Note\n"+data), m)
	}
	res, err := read("2026-01-05;-3.00;7;a\n2026-01-05;-4.00;7;b\n2026-01-06;-1.00;7;\n2026-01-05;5.00;8;\n2026-01-05;-5.00;8;\n")
	if err != nil {
		t.Fatal(err)
	}
	rows := res.Statements[0].Rows
	// Two parts make one row; another day, or parts that add up to nothing, stay apart.
	if len(rows) != 4 || rows[0].Amount.String() != "-7" || len(rows[0].Parts) != 2 || rows[0].Parts[1].Note != "b" {
		t.Fatalf("rows = %+v", rows)
	}
	long := &strings.Builder{}
	for i := range maxRows + 1 {
		fmt.Fprintf(long, "2026-01-05;-1.00;;%d\n", i)
	}
	if _, err := read(long.String()); err != nil {
		t.Fatal(err)
	}
	m.History = false
	if _, err := read(long.String()); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("a bank file of %d rows: %v", maxRows+1, err)
	}
}

// A column titled as a reference may hold a payment type: it is never proposed as the operation number.
func TestHistoryGuessesNoOperationNumber(t *testing.T) {
	m, _, _, err := Guess([]byte("Date;Montant;Catégorie;Référence\n2026-01-05;-3.00;Food;CB\n"))
	if err != nil {
		t.Fatal(err)
	}
	if !m.History || m.Ref != 0 {
		t.Fatalf("mapping = %+v", m)
	}
}
