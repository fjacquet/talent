package httpapi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
)

// copy answers the books that a device keeps. The tag is a digest of the content, so it says nothing
// of what the caller does not see.
func (a *api) copy(w http.ResponseWriter, r *http.Request) {
	books, err := a.ledger.Export.Copy(r.Context(), membership(r).who)
	if err != nil {
		a.fail(w, err)
		return
	}
	body, err := json.Marshal(books)
	if err != nil {
		a.fail(w, err)
		return
	}
	sum := sha256.Sum256(body)
	tag := `"` + hex.EncodeToString(sum[:]) + `"`
	w.Header().Set("ETag", tag)
	if r.Header.Get("If-None-Match") == tag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(body)
}
