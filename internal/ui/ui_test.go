package ui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestThePageAndItsFilesAreServedAndNothingElseMayLoad(t *testing.T) {
	for path, want := range map[string]string{
		"/":            `<div id="app">`,
		"/ui/mark.svg": "<svg",
	} {
		res := httptest.NewRecorder()
		Handler().ServeHTTP(res, httptest.NewRequest(http.MethodGet, path, nil))
		if res.Code != http.StatusOK || !strings.Contains(res.Body.String(), want) {
			t.Fatalf("GET %s answered %d without %q", path, res.Code, want)
		}
		policy := res.Header().Get("Content-Security-Policy")
		if !strings.Contains(policy, "default-src 'none'") || !strings.Contains(policy, "frame-ancestors 'none'") || strings.Contains(policy, "unsafe") {
			t.Fatalf("GET %s came with the policy %q, want only RAS's own files allowed", path, policy)
		}
	}
	res := httptest.NewRecorder()
	Handler().ServeHTTP(res, httptest.NewRequest(http.MethodGet, "/ui/../ui.go", nil))
	if res.Code == http.StatusOK {
		t.Fatal("a file outside the page's folder was served")
	}
}

// The page runs under a policy that allows no inline script or style, so
// none may be written into it.
func TestThePageHoldsNoInlineScriptOrStyle(t *testing.T) {
	page, err := files.ReadFile("app/index.html")
	if err != nil {
		t.Fatal(err)
	}
	if text := string(page); strings.Contains(text, "<style") || strings.Contains(text, " style=") || strings.Contains(text, "onclick=") || strings.Count(text, "<script") != 1 || !strings.Contains(text, `src="/ui/assets/`) {
		t.Fatal("the page has inline script or style, which its own policy forbids")
	}
}
