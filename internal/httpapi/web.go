package httpapi

import (
	"bytes"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
)

// webHandler serves the built interface; paths without a file are screens, so they get index.html.
func webHandler(files fs.FS) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			WriteProblem(w, http.StatusMethodNotAllowed, "method_not_allowed", "")
			return
		}
		index, err := fs.ReadFile(files, "index.html")
		if err != nil {
			WriteProblem(w, http.StatusServiceUnavailable, "web_not_built", "")
			return
		}
		// An fs.FS refuses to leave its root.
		// nosemgrep: go.lang.security.filepath-clean-misuse.filepath-clean-misuse
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		body, err := fs.ReadFile(files, name)
		switch {
		case err == nil:
		// A missing file must fail: index.html served as a script would be cached and break the app.
		case strings.HasPrefix(name, "assets/") || path.Ext(name) != "":
			WriteProblem(w, http.StatusNotFound, "not_found", "")
			return
		default:
			name, body = "index.html", index
		}
		// Vite puts a content hash in every name under assets/, and nowhere else that we rely on.
		if strings.HasPrefix(name, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		// The runtime image has no /etc/mime.types, and Go does not know this extension.
		if path.Ext(name) == ".webmanifest" {
			w.Header().Set("Content-Type", "application/manifest+json")
		}
		http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(body))
	}
}
