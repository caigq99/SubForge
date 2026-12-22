package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"sort"
	"sync"
	"time"

	"github.com/caigq99/SubForge/internal/build"
)

// mutationMu covers each configuration write and its synchronous rebuild.
var mutationMu sync.Mutex

const readinessCheckTimeout = 2 * time.Second

// ReadinessCheck reports whether a named dependency is ready to serve traffic.
type ReadinessCheck func(context.Context) error

// NewHandler returns the HTTP handler for the application API.
func NewHandler(version string) http.Handler {
	return NewHandlerWithChecks(version, nil)
}

// NewHandlerWithChecks returns the HTTP handler with the supplied readiness checks.
func NewHandlerWithChecks(version string, checks map[string]ReadinessCheck) http.Handler {
	return NewHandlerWithDeps(version, checks, nil)
}

// NewHandlerWithDeps builds the application handler with its storage dependency.
// It keeps the historical test constructor behavior: management routes are
// unauthenticated. Production uses NewHandlerWithDepsAndAuth below.
func NewHandlerWithDeps(version string, checks map[string]ReadinessCheck, db *sql.DB) http.Handler {
	return NewHandlerWithDepsAndAuth(version, checks, db, AuthOptions{})
}

// NewHandlerWithDepsAndAuth builds the application handler with explicit
// authentication settings. The production entry point enables this.
func NewHandlerWithDepsAndAuth(version string, checks map[string]ReadinessCheck, db *sql.DB, options AuthOptions) http.Handler {
	checkNames := make([]string, 0, len(checks))
	checkers := make(map[string]ReadinessCheck, len(checks))
	for name, check := range checks {
		checkers[name] = check
		checkNames = append(checkNames, name)
	}
	sort.Strings(checkNames)

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", healthHandler)
	mux.HandleFunc("/readyz", readinessHandler(checkers, checkNames))
	mux.Handle("/share/", publicShareRoutes(db))
	var auth *authService
	if db != nil {
		auth = newAuthService(db, options)
		mux.Handle("/api/auth/", authRoutes(auth))
	}
	builder := build.New(db)
	mux.Handle("/api/subscriptions", subscriptionRoutes(db, builder))
	mux.Handle("/api/subscriptions/", subscriptionRoutes(db, builder))
	mux.Handle("/api/collections", collectionRoutes(db, builder))
	mux.Handle("/api/collections/", collectionRoutes(db, builder))
	mux.Handle("/api/files", fileRoutes(db, builder))
	mux.Handle("/api/files/", fileRoutes(db, builder))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/" {
			http.NotFound(w, r)
			return
		}

		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = fmt.Fprintf(w, "SubForge\nVersion: %s\n", version)
	})
	return authenticate(mux, auth)
}

func healthHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func readinessHandler(checkers map[string]ReadinessCheck, checkNames []string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}

		checks := make(map[string]string, len(checkNames))
		ready := true
		for _, name := range checkNames {
			if err := runReadinessCheck(r.Context(), name, checkers[name]); err != nil {
				slog.Error("readiness check failed", "check", name, "error", err)
				checks[name] = "error"
				ready = false
				continue
			}
			checks[name] = "ok"
		}

		status := "ready"
		code := http.StatusOK
		if !ready {
			status = "not_ready"
			code = http.StatusServiceUnavailable
		}
		writeJSON(w, code, map[string]any{
			"status": status,
			"checks": checks,
		})
	}
}

func runReadinessCheck(parent context.Context, name string, check ReadinessCheck) error {
	if check == nil {
		return fmt.Errorf("readiness check %q is nil", name)
	}

	ctx, cancel := context.WithTimeout(parent, readinessCheckTimeout)
	defer cancel()

	result := make(chan error, 1)
	go func() {
		var err error
		defer func() {
			if recovered := recover(); recovered != nil {
				err = fmt.Errorf("readiness check %q panicked: %v", name, recovered)
			}
			result <- err
		}()
		err = check(ctx)
	}()

	select {
	case err := <-result:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
