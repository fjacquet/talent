package httpapi

import (
	"encoding/json"
	"net/http"
)

// WriteProblem writes an RFC 9457 error. code is what clients translate; field names the faulty input, if any.
func WriteProblem(w http.ResponseWriter, status int, code, field string) {
	writeProblem(w, status, code, field, nil)
}

// writeProblem adds, on a version conflict, the object as it is now.
func writeProblem(w http.ResponseWriter, status int, code, field string, current any) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(struct {
		Type    string `json:"type"`
		Title   string `json:"title"`
		Status  int    `json:"status"`
		Code    string `json:"code"`
		Field   string `json:"field,omitempty"`
		Current any    `json:"current,omitempty"`
	}{"about:blank", http.StatusText(status), status, code, field, current})
}
