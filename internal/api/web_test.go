package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"testing/fstest"
)

func TestStaticWebServing(t *testing.T) {
	files := fstest.MapFS{
		"index.html":                 {Data: []byte("<title>SubForge</title>")},
		"assets/app.0123456789ab.js": {Data: []byte("console.log('app')")},
	}
	handler := staticHandlerWithFS(files)

	root := request(t, handler, http.MethodGet, "/")
	if root.Code != http.StatusOK || !strings.Contains(root.Body.String(), "SubForge") {
		t.Fatalf("root response status=%d body=%q", root.Code, root.Body.String())
	}
	if got := root.Header().Get("Cache-Control"); got != "no-cache" {
		t.Fatalf("root cache-control=%q, want no-cache", got)
	}

	asset := request(t, handler, http.MethodGet, "/assets/app.0123456789ab.js")
	if asset.Code != http.StatusOK || asset.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Fatalf("asset status=%d cache-control=%q", asset.Code, asset.Header().Get("Cache-Control"))
	}

	fallbackRequest := httptest.NewRequest(http.MethodGet, "/collections/42", nil)
	fallbackRequest.Header.Set("Accept", "text/html")
	fallbackRecorder := httptest.NewRecorder()
	handler.ServeHTTP(fallbackRecorder, fallbackRequest)
	fallback := fallbackRecorder
	if fallback.Code != http.StatusOK || !strings.Contains(fallback.Body.String(), "SubForge") {
		t.Fatalf("fallback status=%d body=%q", fallback.Code, fallback.Body.String())
	}

	for _, path := range []string{"/api/unknown", "/share/unknown", "/healthz-missing", "/readyz-missing", "/assets/missing.js"} {
		response := request(t, handler, http.MethodGet, path)
		if response.Code != http.StatusNotFound || strings.Contains(response.Body.String(), "SubForge") {
			t.Errorf("%s was served by SPA fallback: status=%d body=%q", path, response.Code, response.Body.String())
		}
	}
}

func TestStaticWebRejectsUnsupportedMethod(t *testing.T) {
	response := request(t, staticHandlerWithFS(fstest.MapFS{"index.html": {Data: []byte("ok")}}), http.MethodPost, "/")
	if response.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status=%d, want %d", response.Code, http.StatusMethodNotAllowed)
	}
}

func TestStaticWebRejectsTraversal(t *testing.T) {
	response := request(t, staticHandlerWithFS(fstest.MapFS{"index.html": {Data: []byte("ok")}}), http.MethodGet, "/../../etc/passwd")
	if response.Code == http.StatusOK {
		t.Fatalf("path traversal returned success: %q", response.Body.String())
	}
}
