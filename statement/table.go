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

// maxLine bounds a line, and a record that quotes make of many: encoding/csv builds the cells of
// one before any row is counted. An honest line is a few hundred bytes. For a record the bound holds
// to within the reader's 4 KiB read-ahead: from 60 to 68 KiB, where its chunks fall decides.
const maxLine = 64 << 10

// maxCells bounds the cells of a record, which cost far more than their bytes. A bank writes tens.
const maxCells = 1000

// longLine reports a line beyond maxLine.
func longLine(data []byte) bool {
	for len(data) > maxLine {
		i := bytes.IndexByte(data[:maxLine+1], '\n')
		if i < 0 {
			return true
		}
		data = data[i+1:]
	}
	return false
}

// metered stops giving once maxLine bytes were taken since left was last set.
type metered struct {
	r    io.Reader
	left int
}

func (m *metered) Read(p []byte) (int, error) {
	if m.left <= 0 {
		return 0, ErrTooLarge
	}
	n, err := m.r.Read(p[:min(len(p), m.left)])
	m.left -= n
	return n, err
}

// readCSV calls row for each non-blank record after skip lines. A row that the
// CSV syntax cannot read is rejected; a quote that swallows several rows fails
// the file, so that no row is lost silently.
func readCSV(b *builder, data []byte, comma rune, skip int, row func(record) error) error {
	text := bytes.TrimPrefix(data, []byte("\ufeff"))
	skip = max(skip, 0)
	for i := 0; i < skip && len(text) > 0; i++ {
		_, text, _ = bytes.Cut(text, []byte("\n"))
	}
	m := &metered{bytes.NewReader(text), maxLine}
	r := csv.NewReader(m)
	r.Comma = comma
	r.FieldsPerRecord = -1
	for {
		start := r.InputOffset()
		fields, err := r.Read()
		// Spent, it stays so: what was read of the record that spent it is not one.
		if m.left <= 0 {
			// One quote alone in all that is left: nothing closes it, which no size explains.
			if bytes.Count(text[start:], []byte(`"`)) == 1 {
				return errors.New("statement: unreadable CSV: a quote is never closed")
			}
			return ErrTooLarge
		}
		m.left = maxLine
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
			// The row is the line that the reader has just passed.
			raw := bytes.TrimSuffix(text[:r.InputOffset()], []byte("\n"))
			raw = raw[bytes.LastIndexByte(raw, '\n')+1:]
			b.reject(skip+pe.StartLine, strings.TrimRight(string(raw), "\r"), "row")
			continue
		}
		if len(fields) > maxCells {
			return ErrTooLarge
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
