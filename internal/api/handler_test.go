package api

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestNewHandlerRoot(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	recorder := httptest.NewRecorder()

	NewHandler("test-version").ServeHTTP(recorder, req)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusOK)
	}
	if got, want := recorder.Header().Get("Content-Type"), "text/plain; charset=utf-8"; got != want {
		t.Fatalf("Content-Type = %q, want %q", got, want)
	}
	if got, want := recorder.Body.String(), "SubForge\nVersion: test-version\n"; got != want {
		t.Fatalf("body = %q, want %q", got, want)
	}
}
