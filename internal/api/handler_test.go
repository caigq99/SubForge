package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestHealthLiveness(t *testing.T) {
	recorder := request(t, NewHandler("test-version"), http.MethodGet, "/healthz")
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusOK)
	}
	if got, want := recorder.Header().Get("Content-Type"), "application/json"; got != want {
		t.Fatalf("Content-Type = %q, want %q", got, want)
	}
	if got, want := recorder.Body.String(), "{\"status\":\"ok\"}\n"; got != want {
		t.Fatalf("body = %q, want %q", got, want)
	}
}

func TestHealthReadinessAllChecksPass(t *testing.T) {
	handler := NewHandlerWithChecks("test-version", map[string]ReadinessCheck{
		"database": func(context.Context) error { return nil },
		"cache":    func(context.Context) error { return nil },
	})
	recorder := request(t, handler, http.MethodGet, "/readyz")
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusOK)
	}
	if got, want := recorder.Body.String(), `{"checks":{"cache":"ok","database":"ok"},"status":"ready"}`+"\n"; got != want {
		t.Fatalf("body = %q, want %q", got, want)
	}
}

func TestHealthReadinessFailedCheck(t *testing.T) {
	secretError := errors.New("database password at /private/secret.db")
	handler := NewHandlerWithChecks("test-version", map[string]ReadinessCheck{
		"database": func(context.Context) error { return secretError },
		"cache":    func(context.Context) error { return nil },
	})
	recorder := request(t, handler, http.MethodGet, "/readyz")
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusServiceUnavailable)
	}
	body := recorder.Body.String()
	if !strings.Contains(body, `"database":"error"`) {
		t.Fatalf("body = %q, want database error", body)
	}
	if !strings.Contains(body, `"cache":"ok"`) {
		t.Fatalf("body = %q, want cache ok", body)
	}
	if strings.Contains(body, secretError.Error()) {
		t.Fatalf("body contains original error: %q", body)
	}
}

func TestHealthReadinessTimeout(t *testing.T) {
	handler := NewHandlerWithChecks("test-version", map[string]ReadinessCheck{
		"database": func(context.Context) error {
			time.Sleep(readinessCheckTimeout + 100*time.Millisecond)
			return nil
		},
	})
	start := time.Now()
	recorder := request(t, handler, http.MethodGet, "/readyz")
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusServiceUnavailable)
	}
	if elapsed := time.Since(start); elapsed > readinessCheckTimeout+time.Second {
		t.Fatalf("request took %s, want timeout near %s", elapsed, readinessCheckTimeout)
	}
}

func TestHealthMethodNotAllowed(t *testing.T) {
	handler := NewHandler("test-version")
	for _, path := range []string{"/healthz", "/readyz"} {
		recorder := request(t, handler, http.MethodPost, path)
		if recorder.Code != http.StatusMethodNotAllowed {
			t.Errorf("%s status = %d, want %d", path, recorder.Code, http.StatusMethodNotAllowed)
		}
	}
}

func TestRootServesEmbeddedFrontend(t *testing.T) {
	recorder := request(t, NewHandler("test-version"), http.MethodGet, "/")
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", recorder.Code, http.StatusOK)
	}
	if got := recorder.Header().Get("Content-Type"); !strings.HasPrefix(got, "text/html") {
		t.Fatalf("Content-Type = %q, want HTML", got)
	}
	if !strings.Contains(recorder.Body.String(), "SubForge") {
		t.Fatalf("body does not contain the frontend: %q", recorder.Body.String())
	}
	if got, want := recorder.Header().Get("Cache-Control"), "no-cache"; got != want {
		t.Fatalf("Cache-Control = %q, want %q", got, want)
	}
}

func request(t *testing.T, handler http.Handler, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(method, path, nil))
	return recorder
}
