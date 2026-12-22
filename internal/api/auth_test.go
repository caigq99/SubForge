package api

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/caigq99/SubForge/internal/adminauth"
	"github.com/caigq99/SubForge/internal/storage"
)

type authTestClock struct{ now time.Time }

func (c *authTestClock) Now() time.Time { return c.now }

func authTestDB(t *testing.T) *sql.DB {
	t.Helper()
	db, err := storage.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	if err := storage.Migrate(context.Background(), db, storage.DefaultMigrations); err != nil {
		db.Close()
		t.Fatal(err)
	}
	passwords := adminauth.NewWithParameters(db, adminauth.Parameters{MemoryKiB: 8 * 1024, Time: 1, Threads: 1})
	if err := passwords.SetInitial(context.Background(), "correct horse battery staple"); err != nil {
		db.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func authRequest(handler http.Handler, method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	if body != "" {
		req.Body = http.NoBody
		req = httptest.NewRequest(method, path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	return response
}

func authRequestWithCSRF(handler http.Handler, method, path, body string, cookie *http.Cookie, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	if body != "" {
		req = httptest.NewRequest(method, path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	if token != "" {
		req.Header.Set("X-CSRF-Token", token)
	}
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	return response
}

func authStateWithCSRF(t *testing.T, h http.Handler, cookie *http.Cookie) authStatus {
	t.Helper()
	r := authRequest(h, http.MethodGet, "/api/auth/session", "", cookie)
	var state authStatus
	if err := json.Unmarshal(r.Body.Bytes(), &state); err != nil || r.Code != http.StatusOK || !state.Authenticated || state.CSRFToken == "" {
		t.Fatalf("auth status=%d body=%s state=%+v err=%v", r.Code, r.Body, state, err)
	}
	return state
}

func TestAuthSessionCookieLifecycleAndMiddleware(t *testing.T) {
	db := authTestDB(t)
	clock := &authTestClock{now: time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)}
	const lifetime = 2 * time.Hour
	h := NewHandlerWithDepsAndAuth("test", nil, db, AuthOptions{
		Enabled:         true,
		SecureCookies:   true,
		SessionLifetime: lifetime,
		Now:             clock.Now,
	})

	bad := authRequest(h, http.MethodPost, "/api/auth/login", `{"password":"wrong password"}`, nil)
	if bad.Code != http.StatusUnauthorized {
		t.Fatalf("bad login status=%d body=%s", bad.Code, bad.Body)
	}
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sessions`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("sessions after bad login=%d err=%v", count, err)
	}

	login := authRequest(h, http.MethodPost, "/api/auth/login", `{"password":"correct horse battery staple"}`, nil)
	if login.Code != http.StatusOK {
		t.Fatalf("login status=%d body=%s", login.Code, login.Body)
	}
	cookies := login.Result().Cookies()
	if len(cookies) != 1 {
		t.Fatalf("cookies=%v", cookies)
	}
	cookie := cookies[0]
	loginState := authStateWithCSRF(t, h, cookie)
	if cookie.Name != sessionCookieName || cookie.Value == "" || !cookie.HttpOnly || !cookie.Secure || cookie.SameSite != http.SameSiteLaxMode || cookie.Path != "/" {
		t.Fatalf("session cookie=%+v", cookie)
	}
	if cookie.MaxAge != int(lifetime.Seconds()) {
		t.Fatalf("Max-Age=%d want=%d", cookie.MaxAge, int(lifetime.Seconds()))
	}
	if !cookie.Expires.Equal(clock.now.Add(lifetime)) {
		t.Fatalf("Expires=%s want=%s", cookie.Expires, clock.now.Add(lifetime))
	}
	if err := db.QueryRow(`SELECT COUNT(*) FROM sessions`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("sessions after login=%d err=%v", count, err)
	}

	management := authRequest(h, http.MethodGet, "/api/subscriptions", "", cookie)
	if management.Code != http.StatusOK {
		t.Fatalf("authenticated management status=%d body=%s", management.Code, management.Body)
	}
	unauthorized := authRequest(h, http.MethodGet, "/api/subscriptions", "", nil)
	if unauthorized.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated management status=%d body=%s", unauthorized.Code, unauthorized.Body)
	}
	if health := authRequest(h, http.MethodGet, "/healthz", "", nil); health.Code != http.StatusOK {
		t.Fatalf("health status=%d", health.Code)
	}
	if share := authRequest(h, http.MethodGet, "/share/not-a-token/clash", "", nil); share.Code != http.StatusNotFound {
		t.Fatalf("public share status=%d body=%s", share.Code, share.Body)
	}

	status := authRequest(h, http.MethodGet, "/api/auth/session", "", cookie)
	var state authStatus
	if status.Code != http.StatusOK || json.Unmarshal(status.Body.Bytes(), &state) != nil || !state.Authenticated {
		t.Fatalf("auth status=%d body=%s state=%+v", status.Code, status.Body, state)
	}

	logout := authRequestWithCSRF(h, http.MethodPost, "/api/auth/logout", "", cookie, loginState.CSRFToken)
	if logout.Code != http.StatusNoContent {
		t.Fatalf("logout status=%d body=%s", logout.Code, logout.Body)
	}
	cleared := logout.Result().Cookies()
	if len(cleared) != 1 || cleared[0].Name != sessionCookieName || cleared[0].MaxAge != -1 || !cleared[0].HttpOnly || cleared[0].SameSite != http.SameSiteLaxMode || cleared[0].Path != "/" {
		t.Fatalf("clear cookie=%v", cleared)
	}
	if after := authRequest(h, http.MethodGet, "/api/subscriptions", "", cookie); after.Code != http.StatusUnauthorized {
		t.Fatalf("revoked session status=%d body=%s", after.Code, after.Body)
	}
}

func TestAuthSessionExpiryAndStatus(t *testing.T) {
	db := authTestDB(t)
	clock := &authTestClock{now: time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)}
	h := NewHandlerWithDepsAndAuth("test", nil, db, AuthOptions{Enabled: true, SessionLifetime: time.Minute, Now: clock.Now})
	login := authRequest(h, http.MethodPost, "/api/auth/login", `{"password":"correct horse battery staple"}`, nil)
	if login.Code != http.StatusOK {
		t.Fatal(login.Code, login.Body)
	}
	cookie := login.Result().Cookies()[0]
	clock.now = clock.now.Add(time.Minute)
	if got := authRequest(h, http.MethodGet, "/api/subscriptions", "", cookie).Code; got != http.StatusUnauthorized {
		t.Fatalf("expired management status=%d", got)
	}
	status := authRequest(h, http.MethodGet, "/api/auth/session", "", cookie)
	if status.Code != http.StatusOK || status.Body.String() != `{"authenticated":false}`+"\n" {
		t.Fatalf("expired status=%d body=%s", status.Code, status.Body)
	}
}

func TestCSRFApiIntegration(t *testing.T) {
	db := authTestDB(t)
	h := NewHandlerWithDepsAndAuth("test", nil, db, AuthOptions{Enabled: true})
	login := func() (*http.Cookie, string) {
		t.Helper()
		r := authRequest(h, http.MethodPost, "/api/auth/login", `{"password":"correct horse battery staple"}`, nil)
		if r.Code != http.StatusOK {
			t.Fatalf("login status=%d body=%s", r.Code, r.Body)
		}
		cookie := r.Result().Cookies()[0]
		return cookie, authStateWithCSRF(t, h, cookie).CSRFToken
	}
	firstCookie, firstToken := login()
	secondCookie, _ := login()
	body := `{"name":"csrf-check","sourceType":"text","content":"x"}`

	if got := authRequestWithCSRF(h, http.MethodPost, "/api/subscriptions", body, nil, firstToken); got.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated mutation should fail before CSRF: status=%d body=%s", got.Code, got.Body)
	}
	for name, token := range map[string]string{"missing": "", "wrong": "wrong-token"} {
		t.Run(name, func(t *testing.T) {
			r := authRequestWithCSRF(h, http.MethodPost, "/api/subscriptions", body, firstCookie, token)
			var got apiError
			if err := json.Unmarshal(r.Body.Bytes(), &got); err != nil || r.Code != http.StatusForbidden || got.Error.Code != "csrf_failed" {
				t.Fatalf("status=%d body=%s decoded=%+v err=%v", r.Code, r.Body, got, err)
			}
			if bytes.Contains(r.Body.Bytes(), []byte(firstToken)) {
				t.Fatal("error response leaked expected token")
			}
		})
	}
	if r := authRequestWithCSRF(h, http.MethodPost, "/api/subscriptions", body, secondCookie, firstToken); r.Code != http.StatusForbidden {
		t.Fatalf("cross-session token status=%d body=%s", r.Code, r.Body)
	}
	if r := authRequestWithCSRF(h, http.MethodPost, "/api/subscriptions", body, firstCookie, firstToken); r.Code != http.StatusCreated {
		t.Fatalf("valid token status=%d body=%s", r.Code, r.Body)
	}
	if r := authRequest(h, http.MethodGet, "/api/subscriptions", "", firstCookie); r.Code != http.StatusOK {
		t.Fatalf("read-only request should not require token: status=%d body=%s", r.Code, r.Body)
	}
	if r := authRequest(h, http.MethodGet, "/share/not-a-token/clash", "", nil); r.Code != http.StatusNotFound {
		t.Fatalf("public share route was affected: status=%d body=%s", r.Code, r.Body)
	}
	if r := authRequest(h, http.MethodPost, "/api/auth/logout", "", firstCookie); r.Code != http.StatusForbidden {
		t.Fatalf("logout without CSRF status=%d body=%s", r.Code, r.Body)
	}
	if r := authRequestWithCSRF(h, http.MethodPost, "/api/auth/logout", "", firstCookie, firstToken); r.Code != http.StatusNoContent {
		t.Fatalf("logout with CSRF status=%d body=%s", r.Code, r.Body)
	}
	if r := authRequestWithCSRF(h, http.MethodPost, "/api/subscriptions", body, firstCookie, firstToken); r.Code != http.StatusUnauthorized {
		t.Fatalf("revoked session status=%d body=%s", r.Code, r.Body)
	}
}
