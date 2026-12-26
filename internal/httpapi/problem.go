package httpapi

import (
	"encoding/json"
	"net/http"
)

// WriteProblem writes an RFC 9457 error. code is what clients translate; field names the faulty input, if any.
func WriteProblem(w http.ResponseWriter, status int, code, field string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(struct {
		Type   string `json:"type"`
		Title  string `json:"title"`
		Status int    `json:"status"`
		Code   string `json:"code"`
		Field  string `json:"field,omitempty"`
	}{"about:blank", http.StatusText(status), status, code, field})
}
