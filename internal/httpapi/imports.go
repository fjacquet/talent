package httpapi

import (
	"cmp"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/fjacquet/go-bankfiles/statement"
	"github.com/fjacquet/talent/internal/ledger/imports"
	"github.com/fjacquet/talent/internal/ledger/terms"
)

const (
	// maxImportBody takes a file of 10 MB in base64.
	maxImportBody = 14 << 20
	// reading bounds the files the server reads at once: each holds its body and its rows.
	reading = 2
	// Files one person sends.
	importLimit  = 300
	importWindow = time.Hour
	// uploadTime replaces the ReadTimeout of the server, too short for such a body on a slow line.
	uploadTime = 2 * time.Minute
	rowsByPage = 100
)

// Every answer is a preview without its rows, which come by pages. The rows that the person leaves out
// are counted here, as a screen holds only some of the rows.
func bare(p imports.Preview) imports.Preview {
	for _, row := range p.Rows {
		// A row that is rejected now is counted there, whatever was answered before.
		if row.Choice != nil && row.Choice.Ignore && row.Decision != "rejected" {
			p.Counts["left_out"]++
		}
	}
	p.Rows = nil
	return p
}

func (a *api) previewImport(w http.ResponseWriter, r *http.Request) {
	// Before the body is read: what waits here holds memory.
	select {
	case a.reading <- struct{}{}:
		defer func() { <-a.reading }()
	default:
		WriteProblem(w, http.StatusTooManyRequests, "rate_limited", "")
		return
	}
	who := membership(r).who
	if a.imports.OnLimit(w, r, who.User.String()) {
		WriteProblem(w, http.StatusTooManyRequests, "rate_limited", "")
		return
	}
	// The error says that there is no connection to set, as in the tests.
	_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(uploadTime))
	var body struct {
		Name    string             `json:"name"`
		Data    []byte             `json:"data"`
		Mapping *statement.Mapping `json:"mapping"`
		Remap   bool               `json:"remap"`
		Peek    bool               `json:"peek"`
	}
	if !decodeUpTo(w, r, &body, maxImportBody) {
		return
	}
	preview, err := a.ledger.Imports.PreviewImport(r.Context(), who, imports.ImportFile{Name: body.Name, Data: body.Data, Mapping: body.Mapping, Remap: body.Remap, Peek: body.Peek})
	a.reply(w, http.StatusOK, bare(preview), err)
}

func (a *api) importPreview(w http.ResponseWriter, r *http.Request) {
	preview, err := a.ledger.Imports.CurrentPreview(r.Context(), membership(r).who)
	a.reply(w, http.StatusOK, bare(preview), err)
}

// The decisions of a row.
var decisions = []string{"new", "link", "check", "known", "ignored", "rejected"}

func (a *api) importRows(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	decision, after := q.Get("decision"), 0
	if decision != "" && decision != "doubt" && !slices.Contains(decisions, decision) {
		WriteProblem(w, http.StatusBadRequest, "invalid_request", "decision")
		return
	}
	if text := q.Get("cursor"); text != "" {
		n, err := strconv.Atoi(text)
		if err != nil || n < 1 {
			WriteProblem(w, http.StatusBadRequest, "invalid_request", "cursor")
			return
		}
		after = n
	}
	order := q.Get("order")
	if order != "" && order != "date" {
		WriteProblem(w, http.StatusBadRequest, "invalid_request", "order")
		return
	}
	preview, err := a.ledger.Imports.CurrentPreview(r.Context(), membership(r).who)
	if order == "date" {
		// The latest first; a row without a date comes last.
		slices.SortStableFunc(preview.Rows, func(x, y imports.PreviewRow) int {
			return strings.Compare(cmp.Or(y.OperatedOn, y.BookedOn), cmp.Or(x.OperatedOn, x.BookedOn))
		})
	}
	// The cursor names the last row sent: the page starts after it, in whatever order.
	start := 0
	if after > 0 {
		start = slices.IndexFunc(preview.Rows, func(row imports.PreviewRow) bool { return row.Position == after }) + 1
	}
	var page struct {
		Rows []imports.PreviewRow `json:"rows"`
		Next string               `json:"next_cursor,omitempty"`
	}
	page.Rows = []imports.PreviewRow{}
	for _, row := range preview.Rows[start:] {
		// "doubt": held already, though it may be another movement, or waiting for its bank line.
		doubt := row.Decision == "known" && (row.Reason == "edge_day" || row.Reason == "unlinked") || row.Decision == "ignored" && row.Reason == "no_bank_line"
		if decision == "doubt" && !doubt || decision != "" && decision != "doubt" && row.Decision != decision {
			continue
		}
		if len(page.Rows) == rowsByPage {
			page.Next = strconv.Itoa(page.Rows[rowsByPage-1].Position)
			break
		}
		page.Rows = append(page.Rows, row)
	}
	a.reply(w, http.StatusOK, page, err)
}

func (a *api) chooseImport(w http.ResponseWriter, r *http.Request) {
	var body imports.ImportChoices
	if !decode(w, r, &body) {
		return
	}
	preview, err := a.ledger.Imports.ChooseImport(r.Context(), membership(r).who, body)
	a.reply(w, http.StatusOK, bare(preview), err)
}

func (a *api) commitImport(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Digest   string `json:"digest"`
		Compared bool   `json:"compared"`
	}
	if !decode(w, r, &body) {
		return
	}
	result, err := a.ledger.Imports.CommitImport(r.Context(), membership(r).who, body.Digest, body.Compared)
	var conflict *terms.ErrConflict
	if errors.As(err, &conflict) {
		if preview, ok := conflict.Current.(imports.Preview); ok {
			conflict.Current = bare(preview)
		}
	}
	a.reply(w, http.StatusOK, result, err)
}

func (a *api) dropPreview(w http.ResponseWriter, r *http.Request) {
	a.reply(w, 0, nil, a.ledger.Imports.DropPreview(r.Context(), membership(r).who))
}

func (a *api) pastImports(w http.ResponseWriter, r *http.Request) {
	list, err := a.ledger.Imports.Imports(r.Context(), membership(r).who)
	a.reply(w, http.StatusOK, map[string]any{"imports": list}, err)
}

func (a *api) historyCheck(w http.ResponseWriter, r *http.Request) {
	list, err := a.ledger.Imports.HistoryCheck(r.Context(), membership(r).who)
	a.reply(w, http.StatusOK, map[string]any{"accounts": list}, err)
}

func (a *api) undoImport(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(w, r, "id")
	if !ok {
		return
	}
	err := a.ledger.Imports.UndoImport(r.Context(), membership(r).who, id)
	// Nothing to reload and try again: the books refuse to take this import back.
	var conflict *terms.ErrConflict
	if errors.As(err, &conflict) && strings.HasPrefix(conflict.Code, "undo_") {
		WriteProblem(w, http.StatusUnprocessableEntity, conflict.Code, "")
		return
	}
	a.reply(w, 0, nil, err)
}
