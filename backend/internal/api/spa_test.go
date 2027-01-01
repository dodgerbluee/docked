package api

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSPAHandler(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"index.html": "<html>app</html>", "assets/index-new.js": "script"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	for _, tc := range []struct {
		path   string
		status int
		body   string
	}{
		{"/", http.StatusOK, "app"},
		{"/apps", http.StatusOK, "app"},
		{"/assets/index-new.js", http.StatusOK, "script"},
		{"/assets/index-old.js", http.StatusNotFound, "Not found"},
		{"/static/js/bundle.js", http.StatusNotFound, "Not found"},
		{"/api/missing", http.StatusNotFound, "Not found"},
	} {
		t.Run(tc.path, func(t *testing.T) {
			rec := httptest.NewRecorder()
			spaHandler(dir)(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
			if rec.Code != tc.status || !strings.Contains(rec.Body.String(), tc.body) {
				t.Fatalf("got %d %q, want %d containing %q", rec.Code, rec.Body.String(), tc.status, tc.body)
			}
			// Only a build file may be kept: its name changes with its content.
			kept := strings.Contains(rec.Header().Get("Cache-Control"), "immutable")
			if want := tc.path == "/assets/index-new.js"; kept != want {
				t.Errorf("kept by the browser = %v, want %v", kept, want)
			}
		})
	}
}
