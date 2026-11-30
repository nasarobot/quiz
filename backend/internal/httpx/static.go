package httpx

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// SPA serves the built frontend from dir, for deployments where the Go server is also the web
// server (one service on Render, so the browser still talks to a single origin).
//
//   - A path that is an existing file (e.g. /assets/index-abc.js) is served as-is.
//   - Any other path gets index.html, so client-side routes such as /quizzes or /play/K7QX2M work
//     when the page is reloaded or opened from a link.
//   - Unknown /api/ paths still get a JSON 404, never the HTML page.
//
// More specific routes registered on the same mux (/api/..., /ws) take precedence over this one.
func SPA(dir string) http.Handler {
	files := http.FileServer(http.Dir(dir))
	index := filepath.Join(dir, "index.html")

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") {
			WriteError(w, http.StatusNotFound, CodeNotFound, "No such endpoint")
			return
		}

		// Clean("/" + path) resolves any ".." against the root, so the result always stays
		// inside dir.
		path := filepath.Join(dir, filepath.Clean("/"+r.URL.Path))
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			files.ServeHTTP(w, r)
			return
		}
		http.ServeFile(w, r, index)
	})
}
