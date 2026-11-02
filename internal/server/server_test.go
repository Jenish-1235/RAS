package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestRoutes(t *testing.T) {
	builtUI := fstest.MapFS{
		"index.html":    {Data: []byte("<title>RAS</title>")},
		"assets/app.js": {Data: []byte("console.log('app')")},
	}

	tests := []struct {
		name     string
		ui       fstest.MapFS
		path     string
		wantCode int
		wantBody string
	}{
		{"health check answers ok", builtUI, "/healthz", http.StatusOK, "ok"},
		{"root serves the dashboard", builtUI, "/", http.StatusOK, "<title>RAS</title>"},
		{"assets are served as files", builtUI, "/assets/app.js", http.StatusOK, "console.log('app')"},
		{"client-side routes fall back to the dashboard", builtUI, "/releases/r-1", http.StatusOK, "<title>RAS</title>"},
		{"a binary without the dashboard says how to build it", fstest.MapFS{}, "/", http.StatusOK, "run `make web`"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			routes(tt.ui).ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, tt.path, http.NoBody))

			body, _ := io.ReadAll(rec.Body)
			if rec.Code != tt.wantCode {
				t.Fatalf("status = %d, want %d", rec.Code, tt.wantCode)
			}
			if !strings.Contains(string(body), tt.wantBody) {
				t.Fatalf("body = %q, want it to contain %q", body, tt.wantBody)
			}
		})
	}
}
