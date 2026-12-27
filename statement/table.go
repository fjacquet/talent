package statement

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"strings"
)

// record is one CSV row with its line in the file.
type record struct {
	line   int
	fields []string
	raw    string
}

// readCSV calls row for each non-blank record after skip lines. A row that the
// CSV syntax cannot read is rejected; a quote that swallows several rows fails
// the file, so that no row is lost silently.
func readCSV(b *builder, data []byte, comma rune, skip int, row func(record) error) error {
	lines := strings.Split(string(bytes.TrimPrefix(data, []byte("\ufeff"))), "\n")
	skip = min(max(skip, 0), len(lines))
	r := csv.NewReader(strings.NewReader(strings.Join(lines[skip:], "\n")))
	r.Comma = comma
	r.FieldsPerRecord = -1
	for {
		fields, err := r.Read()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			var pe *csv.ParseError
			if !errors.As(err, &pe) || pe.Line > pe.StartLine {
				return fmt.Errorf("statement: unreadable CSV: %w", err)
			}
			if err := b.next(); err != nil {
				return err
			}
			line := skip + pe.StartLine
			b.reject(line, strings.TrimRight(lines[line-1], "\r"), "row")
			continue
		}
		if strings.TrimSpace(strings.Join(fields, "")) == "" {
			continue
		}
		line, _ := r.FieldPos(0)
		if err := row(record{line: skip + line, fields: fields, raw: strings.Join(fields, string(comma))}); err != nil {
			return err
		}
	}
}

// readNamed reads a comma-separated export that names its columns. Rows whose
// width differs from the header's are rejected rather than read shifted.
func readNamed(b *builder, data []byte, names func([]string) header, required []string, row func(header, record)) error {
	var h header
	width := 0
	err := readCSV(b, data, ',', 0, func(rec record) error {
		if h == nil {
			h, width = names(rec.fields), len(rec.fields)
			if !h.has(required...) {
				return errors.New("statement: required columns are missing")
			}
			return nil
		}
		if err := b.next(); err != nil {
			return err
		}
		if len(rec.fields) != width {
			b.reject(rec.line, rec.raw, "row")
			return nil
		}
		row(h, rec)
		return nil
	})
	if err == nil && h == nil {
		err = errors.New("statement: empty file")
	}
	return err
}
