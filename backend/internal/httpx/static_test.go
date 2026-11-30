package httpx

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSPA(t *testing.T) {
	dir := t.TempDir() // removed automatically after the test
	os.WriteFile(filepath.Join(dir, "index.html"), []byte("<html>app</html>"), 0o644)
	os.Mkdir(filepath.Join(dir, "assets"), 0o755)
	os.WriteFile(filepath.Join(dir, "assets", "app.js"), []byte("console.log(1)"), 0o644)
	h := SPA(dir)

	tests := []struct {
		path       string
		wantStatus int
		wantBody   string
	}{
		{"/", 200, "<html>app</html>"},
		{"/assets/app.js", 200, "console.log(1)"},
		{"/quizzes", 200, "<html>app</html>"},           // client-side route
		{"/play/K7QX2M", 200, "<html>app</html>"},       // client-side route
		{"/assets/missing.js", 200, "<html>app</html>"}, // unknown file: the app decides
		{"/../../etc/passwd", 400, "invalid URL path"},  // ServeFile refuses ".." outright
		{"/api/nope", 404, `"not_found"`},
	}
	for _, tt := range tests {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tt.path, nil))
		if rec.Code != tt.wantStatus || !strings.Contains(rec.Body.String(), tt.wantBody) {
			t.Errorf("%s: got %d %q, want %d containing %q", tt.path, rec.Code, rec.Body.String(), tt.wantStatus, tt.wantBody)
		}
	}
}
