package api

import (
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/caigq99/SubForge/internal/adminauth"
	"github.com/caigq99/SubForge/internal/session"
)

const sessionCookieName = "subforge_session"

type AuthOptions struct {
	Enabled         bool
	SecureCookies   bool
	SessionLifetime time.Duration
	Now             func() time.Time
	Random          io.Reader
}

type authService struct {
	password *adminauth.Service
	sessions *session.Service
	enabled  bool
	secure   bool
}

type loginRequest struct {
	Password string `json:"password"`
}

type authStatus struct {
	Authenticated bool   `json:"authenticated"`
	CSRFToken     string `json:"csrfToken,omitempty"`
}

func newAuthService(db *sql.DB, options AuthOptions) *authService {
	return &authService{
		enabled:  options.Enabled,
		password: adminauth.New(db),
		sessions: session.NewWithOptions(db, session.Options{
			Lifetime: options.SessionLifetime,
			Now:      options.Now,
			Random:   options.Random,
		}),
		secure: options.SecureCookies,
	}
}

func authRoutes(auth *authService) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/auth/login":
			if r.Method != http.MethodPost {
				methodNotAllowed(w)
				return
			}
			handleLogin(auth, w, r)
		case "/api/auth/logout":
			if r.Method != http.MethodPost {
				methodNotAllowed(w)
				return
			}
			handleLogout(auth, w, r)
		case "/api/auth/session", "/api/auth/me":
			if r.Method != http.MethodGet {
				methodNotAllowed(w)
				return
			}
			handleAuthStatus(auth, w, r)
		default:
			http.NotFound(w, r)
		}
	})
}

func handleLogin(auth *authService, w http.ResponseWriter, r *http.Request) {
	var request loginRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&request); err != nil {
		writeAPIError(w, http.StatusUnauthorized, "invalid_credentials", "invalid administrator credentials", "")
		return
	}
	if auth == nil || auth.password == nil || auth.sessions == nil || auth.password.Verify(r.Context(), request.Password) != nil {
		writeAPIError(w, http.StatusUnauthorized, "invalid_credentials", "invalid administrator credentials", "")
		return
	}
	created, err := auth.sessions.Create(r.Context())
	if err != nil {
		writeAPIError(w, http.StatusInternalServerError, "internal_error", "request failed", "")
		return
	}
	setSessionCookie(w, created.Token, created.ExpiresAt, created.ExpiresAt.Sub(created.CreatedAt), auth.secure)
	writeJSON(w, http.StatusOK, authStatus{Authenticated: true})
}

func handleLogout(auth *authService, w http.ResponseWriter, r *http.Request) {
	if auth != nil && auth.sessions != nil {
		if cookie, err := r.Cookie(sessionCookieName); err == nil {
			_ = auth.sessions.Revoke(r.Context(), cookie.Value)
		}
	}
	clearSessionCookie(w, auth != nil && auth.secure)
	w.WriteHeader(http.StatusNoContent)
}

func handleAuthStatus(auth *authService, w http.ResponseWriter, r *http.Request) {
	if auth != nil && auth.sessions != nil {
		if cookie, err := r.Cookie(sessionCookieName); err == nil {
			if _, err := auth.sessions.Validate(r.Context(), cookie.Value); err == nil {
				token, tokenErr := auth.sessions.CSRFToken(r.Context(), cookie.Value)
				if tokenErr == nil {
					writeJSON(w, http.StatusOK, authStatus{Authenticated: true, CSRFToken: token})
					return
				}
			}
		}
	}
	writeJSON(w, http.StatusOK, authStatus{Authenticated: false})
}

func authenticate(next http.Handler, auth *authService) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if auth == nil || !auth.enabled || r.URL.Path == "/api/auth/login" ||
			r.URL.Path == "/api/auth/session" || r.URL.Path == "/api/auth/me" ||
			!strings.HasPrefix(r.URL.Path, "/api/") {
			next.ServeHTTP(w, r)
			return
		}
		cookie, err := r.Cookie(sessionCookieName)
		if err != nil || auth.sessions == nil {
			writeUnauthenticated(w)
			return
		}
		if _, err := auth.sessions.Validate(r.Context(), cookie.Value); err != nil {
			writeUnauthenticated(w)
			return
		}
		if isStateChangingMethod(r.Method) {
			if err := auth.sessions.ValidateCSRF(r.Context(), cookie.Value, r.Header.Get("X-CSRF-Token")); err != nil {
				writeAPIError(w, http.StatusForbidden, "csrf_failed", "CSRF token is missing or invalid", "")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func isStateChangingMethod(method string) bool {
	switch method {
	case http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete:
		return true
	default:
		return false
	}
}

func writeUnauthenticated(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", "Cookie")
	writeAPIError(w, http.StatusUnauthorized, "unauthorized", "authentication required", "")
}

func setSessionCookie(w http.ResponseWriter, token string, expires time.Time, lifetime time.Duration, secure bool) {
	maxAge := int(lifetime.Seconds())
	if maxAge < 1 {
		maxAge = 1
	}
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		Expires:  expires.UTC(),
		MaxAge:   maxAge,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})
}

func clearSessionCookie(w http.ResponseWriter, secure bool) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		Expires:  time.Unix(1, 0).UTC(),
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
	})
}
